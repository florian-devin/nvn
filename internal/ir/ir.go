// Package ir defines the parsed netlist, the intermediate representation
// every dialect parser produces (specs/parsing/intermediate-representation.md).
package ir

import (
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/expr"
)

// Side is the side of the comparison a netlist belongs to.
type Side uint8

// Sides.
const (
	SideNone Side = iota
	SideA
	SideB
)

func (s Side) String() string {
	switch s {
	case SideA:
		return "A"
	case SideB:
		return "B"
	}
	return ""
}

// MarshalJSON writes "A", "B" or "".
func (s Side) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

// UnmarshalJSON reads what MarshalJSON writes, so that a written
// document can be read back.
func (s *Side) UnmarshalJSON(b []byte) error {
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch v {
	case "A", "a":
		*s = SideA
	case "B", "b":
		*s = SideB
	case "":
		*s = SideNone
	default:
		return fmt.Errorf("invalid side %q", v)
	}
	return nil
}

// Dialect is a netlist dialect (specs/input/format-detection.md).
type Dialect string

// Dialects.
const (
	Spice   Dialect = "spice"
	HSpice  Dialect = "hspice"
	Eldo    Dialect = "eldo"
	CDL     Dialect = "cdl"
	Spectre Dialect = "spectre"
	DSPF    Dialect = "dspf"
	SPEF    Dialect = "spef"
)

// Dialects lists every dialect in display order.
var Dialects = []Dialect{Spice, HSpice, Eldo, CDL, Spectre, DSPF, SPEF}

// ParseDialect returns the dialect named s (case-insensitive).
func ParseDialect(s string) (Dialect, bool) {
	for _, d := range Dialects {
		if strings.EqualFold(s, string(d)) {
			return d, true
		}
	}
	return "", false
}

// SpiceFamily reports whether d uses the SPICE family name rules (names
// compare without case). SPEF, read by its own parser, follows them too.
func (d Dialect) SpiceFamily() bool { return d != Spectre && d != "" }

// Confidence says how a file's dialect was chosen (REQ-IN-012).
type Confidence string

// Confidences.
const (
	Forced   Confidence = "forced"
	Detected Confidence = "detected"
	Assumed  Confidence = "assumed"
)

// ReadMode says how much of a file was read (REQ-INC-007).
type ReadMode string

// Read modes.
const (
	ReadFull         ReadMode = "full"
	ReadDeclarations ReadMode = "declarations"
	ReadSkipped      ReadMode = "skipped"
)

// FileID indexes Netlist.Files.
type FileID int32

// NoFile is the FileID of a location that is not in a file.
const NoFile FileID = -1

// Loc is a source location. Lines and columns start at 1; EndLine is the
// last physical line of a statement spread over continuation lines.
type Loc struct {
	File    FileID
	Line    int32
	Col     int32
	EndLine int32
}

// String writes "file:line:col", with "-endline" when the statement spans
// several lines. The file is its ID.
func (l Loc) String() string {
	if !l.Valid() {
		return "-"
	}
	s := strconv.Itoa(int(l.File)) + ":" + strconv.Itoa(int(l.Line)) + ":" + strconv.Itoa(int(l.Col))
	if l.EndLine > l.Line {
		s += "-" + strconv.Itoa(int(l.EndLine))
	}
	return s
}

// MarshalJSON writes the compact form of String.
func (l Loc) MarshalJSON() ([]byte, error) { return json.Marshal(l.String()) }

// UnmarshalJSON reads the form String writes ("-" for no location).
func (l *Loc) UnmarshalJSON(b []byte) error {
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*l = NoLoc
	if v == "" || v == "-" {
		return nil
	}
	parts := strings.SplitN(v, ":", 3)
	if len(parts) != 3 {
		return fmt.Errorf("invalid location %q", v)
	}
	col, end, _ := strings.Cut(parts[2], "-")
	var n [4]int64
	var err error
	for i, p := range []string{parts[0], parts[1], col, end} {
		if p == "" && i == 3 {
			break
		}
		if n[i], err = strconv.ParseInt(p, 10, 32); err != nil {
			return fmt.Errorf("invalid location %q", v)
		}
	}
	*l = Loc{File: FileID(n[0]), Line: int32(n[1]), Col: int32(n[2]), EndLine: int32(n[3])}
	return nil
}

// Valid reports whether the location points into a file.
func (l Loc) Valid() bool { return l.File >= 0 && l.Line > 0 }

// NoLoc is the location of objects that do not come from a file.
var NoLoc = Loc{File: NoFile}

// Value is a parameter or element value
// (specs/parsing/values-units-expressions.md#value).
type Value struct {
	Raw   string     // text as written
	Num   float64    // SI value when numeric
	IsNum bool       // Num is known
	Expr  *expr.Node // parsed expression when not a literal
	Str   string     // non-numeric value (a name or a string)
}

type valueJSON struct {
	Raw  string   `json:"raw"`
	Num  *float64 `json:"num,omitempty"`
	Expr string   `json:"expr,omitempty"`
	Str  string   `json:"str,omitempty"`
}

// MarshalJSON writes raw text, number, normalised expression and string.
func (v Value) MarshalJSON() ([]byte, error) {
	j := valueJSON{Raw: v.Raw, Str: v.Str}
	if v.IsNum {
		n := v.Num
		j.Num = &n
	}
	if v.Expr != nil {
		j.Expr = v.Expr.Text()
	}
	return json.Marshal(j)
}

// Param is a name=value pair on an element or a model.
type Param struct {
	Name  string `json:"name"`
	Value Value  `json:"value"`
	Loc   Loc    `json:"loc"`
}

// ParamDef is a parameter definition with its default value.
type ParamDef struct {
	Name    string `json:"name"`
	Default Value  `json:"default"`
	Loc     Loc    `json:"loc"`
	// Library marks a top-level definition read from a model library
	// file, with the library section that reached it
	// (specs/comparison/options-and-parameters.md#global-parameters).
	Library bool   `json:"library,omitempty"`
	Section string `json:"section,omitempty"`
	// Origin is "define" for a -D override, "" for a definition read
	// from a file.
	Origin string `json:"origin,omitempty"`
}

// OptionDef is one option set by an option statement (.option, Spectre
// options, .temp), or by nvn itself (REQ-PAR-060).
type OptionDef struct {
	Name  string `json:"name"`
	Value Value  `json:"value"`
	// Flag is set for an option written without a value (.option post).
	Flag    bool    `json:"flag,omitempty"`
	Dialect Dialect `json:"dialect,omitempty"`
	// Statement is the Spectre statement name ("opts" in "opts options").
	Statement string `json:"statement,omitempty"`
	// Subckt is the enclosing subcircuit, "" at top level.
	Subckt string `json:"subckt,omitempty"`
	// Origin is "config" for a definition nvn adds (--set netlist.scale),
	// "" for one read from a file.
	Origin string `json:"origin,omitempty"`
	Loc    Loc    `json:"loc"`
}

// FuncDef is a user function (.func).
type FuncDef struct {
	Name string     `json:"name"`
	Args []string   `json:"args"`
	Body string     `json:"body"`
	Loc  Loc        `json:"loc"`
	Func *expr.Func `json:"-"`
}

// PinDir is a port direction from *.PININFO.
type PinDir string

// BodyState says whether a subcircuit body was read.
type BodyState string

// Body states.
const (
	BodyFull         BodyState = "full"
	BodyDeclarations BodyState = "declarations"
	BodyUndefined    BodyState = "undefined"
)

// DeviceKind is the kind of a device (specs/parsing/device-classification.md).
type DeviceKind string

// Device kinds. Instance is an X element of a subcircuit that is expanded.
const (
	KindNone     DeviceKind = ""
	KindNMOS     DeviceKind = "nmos"
	KindPMOS     DeviceKind = "pmos"
	KindMOS      DeviceKind = "mos"
	KindRes      DeviceKind = "res"
	KindCap      DeviceKind = "cap"
	KindInd      DeviceKind = "ind"
	KindMutual   DeviceKind = "mutual"
	KindDiode    DeviceKind = "diode"
	KindBJT      DeviceKind = "bjt"
	KindJFET     DeviceKind = "jfet"
	KindVSrc     DeviceKind = "vsrc"
	KindISrc     DeviceKind = "isrc"
	KindCtrl     DeviceKind = "ctrl"
	KindBlackBox DeviceKind = "blackbox"
	KindInstance DeviceKind = "instance"
	KindOther    DeviceKind = "other"
)

// Element is one element statement.
type Element struct {
	Name      string     `json:"name"`
	Prefix    string     `json:"-"`
	Nodes     []string   `json:"nodes"`
	Master    string     `json:"master,omitempty"`
	Value     *Value     `json:"value,omitempty"`
	Params    []Param    `json:"params,omitempty"`
	Sub       string     `json:"sub,omitempty"` // CDL $SUB= substrate pin
	Parasitic bool       `json:"parasitic,omitempty"`
	Kind      DeviceKind `json:"kind"`
	Loc       Loc        `json:"loc"`
	// Written holds the nodes as written when parasitic folding replaced
	// them by their nets (a DSPF instance pin "XI0/MN12:D", a sub-node).
	Written []string `json:"written_nodes,omitempty"`
	// Spectre is set for an element written in Spectre syntax: its master
	// is resolved as a subcircuit, a model or a primitive.
	Spectre bool `json:"-"`

	// Pending holds the R/C/L tokens after the two nodes until the parse
	// is merged and models are known (REQ-PAR-031).
	Pending []string `json:"-"`
}

// Model is a .model statement.
type Model struct {
	Name   string     `json:"name"`
	Type   string     `json:"type"`
	Kind   DeviceKind `json:"kind"`
	Params []Param    `json:"params,omitempty"`
	BinOf  string     `json:"bin_of,omitempty"`
	Loc    Loc        `json:"loc"`
	// Spectre is set for a model written in Spectre syntax: its name is
	// case-sensitive.
	Spectre bool `json:"-"`
}

// Subckt is a subcircuit definition. The implicit top level is a Subckt
// with an empty name.
type Subckt struct {
	Name     string             `json:"name"`
	Ports    []string           `json:"ports"`
	PortDirs []PinDir           `json:"port_dirs,omitempty"`
	Params   []ParamDef         `json:"params,omitempty"`
	Body     BodyState          `json:"body"`
	Elements []Element          `json:"elements"`
	Models   map[string]*Model  `json:"models,omitempty"`
	Subckts  map[string]*Subckt `json:"subckts,omitempty"`
	// Conds are the conditional blocks of the body whose branch depends on
	// the parameters of the cell (REQ-PAR-027).
	Conds []*CondBlock `json:"conditions,omitempty"`
	// Funcs are the functions defined in the body: the cell and those
	// nested in it see them (REQ-PAR-026).
	Funcs []FuncDef `json:"funcs,omitempty"`
	// Inline is set for a Spectre inline subckt.
	Inline bool `json:"inline,omitempty"`
	// Spectre is set for a definition written in Spectre syntax: its name
	// is case-sensitive.
	Spectre bool `json:"-"`
	// Parasitics are the aggregates of the parasitic elements of the body
	// (REQ-CMP-033); nil when there are none.
	Parasitics *Parasitics `json:"parasitics,omitempty"`
	Loc        Loc         `json:"loc"`
	// End is the location of the closing .ends (or "}" in Spectre); not
	// valid when the file ended first.
	End Loc `json:"-"`
	// Parent is the enclosing subcircuit for a nested definition.
	Parent *Subckt `json:"-"`
}

// CondBlock is a conditional block (.if … .endif, Spectre if) of a cell
// whose branch is chosen for each instance: the first one whose condition
// is true, or cannot be evaluated.
type CondBlock struct {
	Loc      Loc           `json:"loc"`
	Branches []*CondBranch `json:"branches"`
}

// CondBranch is a branch of a CondBlock.
type CondBranch struct {
	// Text and Expr are the condition; Expr is nil for an else.
	Text string     `json:"condition,omitempty"`
	Expr *expr.Node `json:"-"`
	Loc  Loc        `json:"loc"`
	// Elements are the ranges [from, to) of Subckt.Elements that the
	// branch holds, nested blocks included.
	Elements [][2]int `json:"elements"`
	// Parasitics are the aggregates of its own parasitic elements.
	Parasitics *Parasitics  `json:"parasitics,omitempty"`
	Blocks     []*CondBlock `json:"conditions,omitempty"`
}

// EachBranch calls fn for every branch of the conditional blocks of the
// cell, nested ones included, in source order.
func (s *Subckt) EachBranch(fn func(*CondBranch)) {
	var walk func([]*CondBlock)
	walk = func(bs []*CondBlock) {
		for _, b := range bs {
			for _, br := range b.Branches {
				fn(br)
				walk(br.Blocks)
			}
		}
	}
	walk(s.Conds)
}

// AllParasitics lists the parasitic aggregates of the body: its own, then
// those of its conditional branches.
func (s *Subckt) AllParasitics() []*Parasitics {
	var out []*Parasitics
	if s.Parasitics != nil {
		out = append(out, s.Parasitics)
	}
	s.EachBranch(func(br *CondBranch) {
		if br.Parasitics != nil {
			out = append(out, br.Parasitics)
		}
	})
	return out
}

// Path is the name of a definition with the names of the cells it is
// nested in: "outer.inner"; the plain name of a top-level definition.
func (s *Subckt) Path() string {
	if s.Parent == nil {
		return s.Name
	}
	return s.Parent.Path() + "." + s.Name
}

// Matches reports whether one of the globs (blackbox_cells) matches the
// name of the definition or, for a nested one, its Path, without case.
func (s *Subckt) Matches(globs []string) bool {
	if len(globs) == 0 {
		return false
	}
	names := []string{strings.ToLower(s.Name)}
	if s.Parent != nil {
		names = append(names, strings.ToLower(s.Path()))
	}
	for _, g := range globs {
		for _, n := range names {
			if ok, _ := path.Match(strings.ToLower(g), n); ok {
				return true
			}
		}
	}
	return false
}

// SubcktByPath returns the definition whose Path is path, nil when there
// is none. A top-level name that contains dots comes first.
func (nl *Netlist) SubcktByPath(path string) *Subckt { return subcktByPath(nl.Subckts, path) }

func subcktByPath(m map[string]*Subckt, path string) *Subckt {
	exact, folded := m[path], m[Key(path)]
	switch {
	case exact != nil && exact.Name == path:
		return exact
	case folded != nil && folded.Name == path:
		return folded
	case exact != nil:
		return exact
	case folded != nil:
		return folded
	}
	for i := 0; i < len(path); i++ {
		if path[i] != '.' {
			continue
		}
		if p := subcktByPath(m, path[:i]); p != nil {
			if s := subcktByPath(p.Subckts, path[i+1:]); s != nil {
				return s
			}
		}
	}
	return nil
}

// Checkpoint maps a byte offset to its line number (REQ-PAR-053).
type Checkpoint struct {
	Offset int64
	Line   int64
}

// File is one file read (or not found) for a side.
type File struct {
	ID         FileID     `json:"id"`
	Path       string     `json:"path"`
	Dialect    Dialect    `json:"dialect"`
	Confidence Confidence `json:"confidence"`
	Size       int64      `json:"size"`
	ModTime    time.Time  `json:"-"`
	IncludedAt *Loc       `json:"included_at,omitempty"`
	Resolution string     `json:"resolution,omitempty"`
	Mode       ReadMode   `json:"mode"`
	Sections   []string   `json:"sections,omitempty"`
	Lines      int64      `json:"lines"`
	Gzip       bool       `json:"gzip,omitempty"`
	// Scores are the dialect detection scores, best first (not in JSON:
	// they help debugging detection, `nvn parse` prints the top three).
	Scores []DialectScore `json:"-"`
	// Checkpoints is the sparse line index, one entry per 64 KiB.
	Checkpoints []Checkpoint `json:"-"`
	// LibPath is the library path of the file in library mode: its path
	// relative to the directory it was resolved from, with / separators
	// (specs/comparison/model-libraries.md#encrypted-blocks-and-verilog-a).
	LibPath string `json:"-"`
}

// ResolutionPrelude is the Resolution of a prelude file: text read before
// the entry files (specs/input/sources.md#parameters).
const ResolutionPrelude = "prelude"

// IsEntry reports whether a file is an entry file of its side (not
// included by another file, and not a prelude).
func (f *File) IsEntry() bool { return f.IncludedAt == nil && f.Resolution != ResolutionPrelude }

// DialectScore is the detection score of one dialect.
type DialectScore struct {
	Dialect Dialect
	Score   int
}

// IncludeStatus is the outcome of an include statement.
type IncludeStatus string

// Include statuses.
const (
	IncOK        IncludeStatus = "ok"
	IncNotFound  IncludeStatus = "not-found"
	IncNoSection IncludeStatus = "no-section"
	IncCycle     IncludeStatus = "cycle"
	IncDepth     IncludeStatus = "depth"
	IncDuplicate IncludeStatus = "duplicate"
	IncNotAFile  IncludeStatus = "not-a-file"
	IncSkipped   IncludeStatus = "skipped"
	IncEnv       IncludeStatus = "undefined-env"
	IncAHDL      IncludeStatus = "ahdl"
)

// Include is one include statement and what it resolved to: the edges of
// the include tree.
type Include struct {
	At      Loc           `json:"at"`
	Path    string        `json:"path"` // as written
	Section string        `json:"section,omitempty"`
	File    FileID        `json:"file"` // NoFile when unresolved
	Status  IncludeStatus `json:"status"`
	// Library mode only, for Verilog-A includes (REQ-CMP-088): Target is
	// the file found ("" when not found), LibPath its library path (the
	// path as written when not found) and SHA256 the digest of the file.
	Target  string `json:"-"`
	LibPath string `json:"-"`
	SHA256  string `json:"-"`
}

// Encrypted is an encrypted block (.prot … .unprot, Spectre pragma
// protect) reached by a library section (REQ-CMP-088). Its content is
// never decrypted nor parsed; it is compared by digest.
type Encrypted struct {
	// Loc is the start statement and End the end statement; End is not
	// valid when the file ended first.
	Loc Loc
	End Loc
	// Ordinal is the position of the block among the encrypted blocks of
	// its file, from 1.
	Ordinal int
	// SHA256 is the digest of the lines between the two statements, with
	// line endings normalised to LF.
	SHA256 string
}

// Stats counts statements that do not end up in the netlist.
type Stats struct {
	Statements int            `json:"statements"`
	Ignored    map[string]int `json:"ignored,omitempty"` // analysis and output statements by keyword
}

// Netlist is the parsed netlist of one side.
type Netlist struct {
	Side     Side               `json:"side"`
	Files    []*File            `json:"files"`
	Includes []Include          `json:"includes,omitempty"`
	Top      *Subckt            `json:"top"`
	Subckts  map[string]*Subckt `json:"subckts"`
	// Superseded are the top-level definitions that another definition of
	// the same name replaced (or that repeat one): nothing reaches them.
	Superseded []*Subckt         `json:"-"`
	Models     map[string]*Model `json:"models"`
	// LibSections counts the library section definitions (.lib name,
	// Spectre section) of the entry files read whole: what netlist
	// reading skips, and library detection needs (REQ-CMP-080).
	LibSections int              `json:"-"`
	Funcs       []FuncDef        `json:"funcs,omitempty"`
	Globals     []string         `json:"globals,omitempty"`
	Shorts      [][2]string      `json:"shorts,omitempty"`
	Options     map[string]Value `json:"options,omitempty"`
	// OptionDefs are every option definition of the side, in reading
	// order (REQ-PAR-060); Options holds what reading applies.
	OptionDefs []OptionDef `json:"option_defs,omitempty"`
	Params     []ParamDef  `json:"params,omitempty"`
	// Defines are the -D overrides of the side, which override the
	// parameters of the same name (REQ-PAR-061).
	Defines []ParamDef `json:"defines,omitempty"`
	// Encrypted are the encrypted blocks reached, in reading order
	// (library mode only).
	Encrypted []Encrypted `json:"-"`
	// DSPF holds the DSPF header and net sections; nil unless a DSPF file
	// was read.
	DSPF *DSPFInfo `json:"dspf,omitempty"`
	// Folders is the discovery result of folder entry paths (REQ-IN-004).
	Folders []Folder     `json:"folders,omitempty"`
	Stats   Stats        `json:"stats"`
	Diags   []Diagnostic `json:"diagnostics"`
	// DiagOverflow counts diagnostics not stored because their code
	// reached the limit (REQ-PAR-040).
	DiagOverflow map[string]int `json:"diagnostics_not_stored,omitempty"`
	// AmbiguousNames are the names without definition that look like a
	// transistor and a logic cell, by Key, with the reading parsing chose
	// (specs/parsing/device-classification.md#ambiguous-names).
	AmbiguousNames map[string]AmbiguousName `json:"ambiguous_names,omitempty"`
}

// AmbiguousName is the reading of an ambiguous name on one side.
type AmbiguousName struct {
	Name string     `json:"name"` // as first written
	Kind DeviceKind `json:"kind"` // the kind its name gives
	MOS  bool       `json:"mos"`  // read as a transistor of that kind
}

// Key returns the identity key of a SPICE family name: lower case.
func Key(name string) string { return strings.ToLower(name) }

// KeyIn returns the identity key of a name: the name as written in
// Spectre (case-sensitive), lower case otherwise.
func KeyIn(name string, spectre bool) string {
	if spectre {
		return name
	}
	return strings.ToLower(name)
}

// FilePath returns the path of a file ID, or "" when out of range.
func (n *Netlist) FilePath(id FileID) string {
	if id < 0 || int(id) >= len(n.Files) {
		return ""
	}
	return n.Files[id].Path
}

// FormatLoc writes path:line:col for a location.
func (n *Netlist) FormatLoc(l Loc) string {
	if p := n.FilePath(l.File); p != "" {
		return fmt.Sprintf("%s:%d:%d", p, l.Line, l.Col)
	}
	return "-"
}

// WriteJSON writes a netlist as indented JSON in a stable order: struct
// fields in declaration order, map keys sorted (REQ-PAR-002).
func WriteJSON(w io.Writer, nl *Netlist) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(nl)
}
