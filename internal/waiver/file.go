// Package waiver reads and writes waiver files and applies waivers to a
// comparison result (stage 9, specs/comparison/waivers.md).
//
// Waiver files are TOML (ADR-0006) and meant to be edited by hand and
// committed: nvn appends new waivers at the end of the file and rewrites
// only the block of a waiver it changes or deletes, so that the rest of
// the file, comments included, is kept.
package waiver

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/toml"
)

// Target kinds.
const (
	KindDevice = "device"
	KindCap    = "cap"
	KindNet    = "net"
	// KindRes covers the total resistance of one net
	// (specs/comparison/resistance.md#reporting).
	KindRes = "res"
)

// libraryKinds are the target kinds of library rows
// (specs/comparison/waivers.md#library-targets).
var libraryKinds = map[string]bool{"section": true, "param": true, "model": true, "family": true,
	"subckt": true, "encrypted": true, "ahdl": true}

// IsLibraryKind reports whether a target kind names library rows.
func IsLibraryKind(kind string) bool { return libraryKinds[kind] }

// KindOption names a simulator option of a netlist comparison; a param
// target with a or b (instead of name) names a global parameter
// (specs/comparison/waivers.md#settings-targets).
const KindOption = "option"

// IsSettings reports whether a target names a settings row.
func (t *Target) IsSettings() bool {
	return t != nil && (t.Kind == KindOption || t.Kind == "param" && (len(t.A) > 0 || len(t.B) > 0))
}

// Target identifies one device pair (by A and/or B path), one
// capacitance pair (by the names of its two nets on A and/or B) or one
// net pair, or the total resistance of one net (res); in a library
// comparison, one library row by kind, section
// (optional: every section) and key.
type Target struct {
	Kind string   `json:"kind"`
	A    []string `json:"a,omitempty"`
	B    []string `json:"b,omitempty"`
	// Library targets.
	Section string `json:"section,omitempty"`
	Name    string `json:"name,omitempty"`
	// Range are the bounds of a bin as written (lmin = "1u", …), in the
	// order of the file; Ordinal tells bins with equal ranges apart.
	Range   [][2]string `json:"range,omitempty"`
	Ordinal int         `json:"ordinal,omitempty"`
}

// Expect are the expected values of a value-locked waiver, as written.
type Expect struct {
	A string `json:"a"`
	B string `json:"b"`
}

// Waiver is one [[waiver]] of a file.
type Waiver struct {
	ID     string  `json:"id"`
	Target *Target `json:"target,omitempty"`
	Query  string  `json:"query,omitempty"`
	// Param limits a device waiver to one parameter.
	Param string `json:"param,omitempty"`
	// Expect makes a device waiver value-locked (with Param).
	Expect  *Expect `json:"expect,omitempty"`
	Reason  string  `json:"reason"`
	Created string  `json:"created,omitempty"`
	// Line is the line of the [[waiver]] header.
	Line int `json:"line"`

	start, end int // byte range of the block: header to last key line
	// reasonLine is the 1-based line of "reason" (0 when absent);
	// reasonOne is set when its value is on that line alone.
	reasonLine int
	reasonOne  bool
}

// File is a waiver file.
type File struct {
	Path    string
	Waivers []Waiver
	// Warnings are the unknown keys, as "file:line: message".
	Warnings []string
	// Exists is false for a file that does not exist yet (it is created
	// by the first Add).
	Exists bool

	data []byte
}

// Error is an invalid waiver file.
type Error struct {
	File string
	Line int
	Msg  string
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
	}
	return fmt.Sprintf("%s: %s", e.File, e.Msg)
}

// Load reads a waiver file; a missing file is an empty file.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{Path: path}, nil
	}
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, &Error{File: path, Msg: "cannot read: " + err.Error()}
	}
	f, err := Decode(path, data)
	if err != nil {
		return nil, err
	}
	f.Exists = true
	return f, nil
}

// Decode decodes a waiver file; path is used in messages.
func Decode(path string, data []byte) (*File, error) {
	f := &File{Path: path, data: data, Waivers: []Waiver{}}
	errf := func(line int, format string, a ...any) error {
		return &Error{File: path, Line: line, Msg: fmt.Sprintf(format, a...)}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return f, nil
	}
	root, err := toml.Parse(data)
	if err != nil {
		var te *toml.Error
		if errors.As(err, &te) {
			return nil, errf(te.Line, "%s", te.Msg)
		}
		return nil, errf(0, "%v", err)
	}
	v := root.Get("version")
	switch {
	case v == nil:
		return nil, errf(1, "missing version = 1")
	case v.Kind != toml.Integer || v.Int != 1:
		return nil, errf(v.Line, "version: expected 1")
	}
	for _, k := range root.Keys {
		switch k {
		case "version", "waiver":
		default:
			f.Warnings = append(f.Warnings, errf(root.KeyLines[k], "unknown key %s", k).Error())
		}
	}
	lines := lineStarts(data)
	ws := root.Get("waiver")
	if ws == nil {
		return f, nil
	}
	if ws.Kind != toml.Array || ws.Str != "[[]]" {
		return nil, errf(root.KeyLines["waiver"], "waiver: expected [[waiver]] tables")
	}
	ids := map[string]int{}
	for i, e := range ws.Array {
		w, err := decodeWaiver(f, e, errf)
		if err != nil {
			return nil, err
		}
		if l, ok := ids[w.ID]; ok {
			return nil, errf(w.Line, "waiver id %q is already used on line %d", w.ID, l)
		}
		ids[w.ID] = w.Line
		// The block runs from its header to its last line that is not
		// blank or a comment: comments above the next header belong to
		// what follows.
		next := len(lines) // index of the first line after the block area
		if i+1 < len(ws.Array) {
			next = ws.Array[i+1].Line - 1
		} else {
			for k := w.Line; k < len(lines); k++ {
				if strings.HasPrefix(strings.TrimSpace(lineText(data, lines, k)), "[") {
					next = k
					break
				}
			}
		}
		last := w.Line - 1
		for k := w.Line; k < next; k++ {
			t := strings.TrimSpace(lineText(data, lines, k))
			if t != "" && !strings.HasPrefix(t, "#") {
				last = k
			}
		}
		w.start = lines[w.Line-1]
		w.end = len(data)
		if last+1 < len(lines) {
			w.end = lines[last+1]
		}
		if rl := e.Table.KeyLines["reason"]; rl > 0 {
			w.reasonLine = rl
			rv := e.Table.Get("reason")
			w.reasonOne = rv.Kind == toml.String && rv.Line == rl && !strings.Contains(rv.Str, "\n") &&
				!strings.Contains(lineText(data, lines, rl-1), `"""`) && !strings.Contains(lineText(data, lines, rl-1), "'''")
		}
		f.Waivers = append(f.Waivers, w)
	}
	return f, nil
}

// lineText returns line k (0-based) without its newline.
func lineText(data []byte, starts []int, k int) string {
	end := len(data)
	if k+1 < len(starts) {
		end = starts[k+1]
	}
	return strings.TrimRight(string(data[starts[k]:end]), "\r\n")
}

func lineStarts(data []byte) []int {
	out := []int{0}
	for i, c := range data {
		if c == '\n' {
			out = append(out, i+1)
		}
	}
	return out
}

func decodeWaiver(f *File, e *toml.Value, errf func(int, string, ...any) error) (Waiver, error) {
	w := Waiver{Line: e.Line}
	t := e.Table
	str := func(k string) (string, error) {
		v := t.Get(k)
		if v == nil {
			return "", nil
		}
		switch v.Kind {
		case toml.String, toml.Datetime:
			return v.Str, nil
		case toml.Integer:
			return strconv.FormatInt(v.Int, 10), nil
		case toml.Float:
			return strconv.FormatFloat(v.Float, 'g', -1, 64), nil
		}
		return "", errf(t.KeyLines[k], "%s: expected a string", k)
	}
	for _, k := range t.Keys {
		line := t.KeyLines[k]
		var err error
		switch k {
		case "id":
			w.ID, err = str(k)
		case "query":
			w.Query, err = str(k)
		case "param":
			w.Param, err = str(k)
			w.Param = strings.ToLower(w.Param)
		case "reason":
			w.Reason, err = str(k)
		case "created":
			w.Created, err = str(k)
		case "target":
			w.Target, err = decodeTarget(t.Get(k), line, errf)
		case "expect":
			v := t.Get(k)
			if v.Kind != toml.Table {
				return w, errf(line, "expect: expected a table such as { a = \"420n\", b = \"450n\" }")
			}
			x := &Expect{}
			for _, s := range v.Table.Keys {
				val := v.Table.Values[s]
				var text string
				switch val.Kind {
				case toml.String:
					text = val.Str
				case toml.Integer:
					text = strconv.FormatInt(val.Int, 10)
				case toml.Float:
					text = strconv.FormatFloat(val.Float, 'g', -1, 64)
				default:
					return w, errf(line, "expect.%s: expected a value such as \"420n\"", s)
				}
				switch s {
				case "a":
					x.A = text
				case "b":
					x.B = text
				default:
					return w, errf(line, "expect: unknown key %s (expected a and b)", s)
				}
			}
			w.Expect = x
		default:
			f.Warnings = append(f.Warnings, errf(line, "unknown key waiver.%s", k).Error())
		}
		if err != nil {
			return w, err
		}
	}
	switch {
	case w.ID == "":
		return w, errf(w.Line, "waiver: id is required")
	case strings.EqualFold(w.ID, "file"):
		// /waivers/file is the route that chooses the waiver file.
		return w, errf(w.Line, "waiver: id %q is reserved: choose another one", w.ID)
	case (w.Target == nil) == (w.Query == ""):
		return w, errf(w.Line, "waiver %s: give either target or query", w.ID)
	case w.Target != nil && (w.Target.Kind == "param" || w.Target.Kind == KindOption):
		if w.Param != "" {
			return w, errf(w.Line, "waiver %s: a %s target takes expect but not param", w.ID, w.Target.Kind)
		}
	case w.Expect != nil && w.Param == "":
		return w, errf(w.Line, "waiver %s: expect needs param", w.ID)
	case (w.Param != "" || w.Expect != nil) && (w.Target == nil || w.Target.Kind != KindDevice && w.Target.Kind != "model"):
		return w, errf(w.Line, "waiver %s: param and expect apply to device and model targets only", w.ID)
	}
	if w.Query != "" {
		if _, perr := query.Parse(w.Query); perr != nil {
			return w, errf(w.Line, "waiver %s: query: %s", w.ID, perr.Message)
		}
	}
	return w, nil
}

func decodeTarget(v *toml.Value, line int, errf func(int, string, ...any) error) (*Target, error) {
	if v.Kind != toml.Table {
		return nil, errf(line, "target: expected a table such as { kind = \"device\", a = \"MN12\" }")
	}
	t := &Target{}
	names := func(k string, x *toml.Value) ([]string, error) {
		switch x.Kind {
		case toml.String:
			return []string{x.Str}, nil
		case toml.Array:
			var out []string
			for _, e := range x.Array {
				if e.Kind != toml.String {
					return nil, errf(line, "target.%s: expected names", k)
				}
				out = append(out, e.Str)
			}
			return out, nil
		}
		return nil, errf(line, "target.%s: expected a name or a list of names", k)
	}
	str := func(k string, x *toml.Value) (string, error) {
		switch x.Kind {
		case toml.String:
			return x.Str, nil
		case toml.Integer:
			return strconv.FormatInt(x.Int, 10), nil
		case toml.Float:
			return strconv.FormatFloat(x.Float, 'g', -1, 64), nil
		}
		return "", errf(line, "target.%s: expected a value such as \"1u\"", k)
	}
	for _, k := range v.Table.Keys {
		x := v.Table.Values[k]
		var err error
		switch k {
		case "kind":
			if x.Kind != toml.String {
				return nil, errf(line, "target.kind: expected device, cap, res, net or a library row kind")
			}
			t.Kind = x.Str
		case "a":
			t.A, err = names(k, x)
		case "b":
			t.B, err = names(k, x)
		case "section", "name":
			if x.Kind != toml.String {
				return nil, errf(line, "target.%s: expected a name", k)
			}
			if k == "section" {
				t.Section = x.Str
			} else {
				t.Name = x.Str
			}
		case "range":
			if x.Kind != toml.Table {
				return nil, errf(line, "target.range: expected a table such as { lmin = \"1u\", lmax = \"5u\" }")
			}
			for _, b := range x.Table.Keys {
				val, err := str("range."+b, x.Table.Values[b])
				if err != nil {
					return nil, err
				}
				t.Range = append(t.Range, [2]string{strings.ToLower(b), val})
			}
		case "ordinal":
			if x.Kind != toml.Integer || x.Int < 1 {
				return nil, errf(line, "target.ordinal: expected a positive integer")
			}
			t.Ordinal = int(x.Int)
		default:
			return nil, errf(line, "target: unknown key %s (expected kind, a, b, section, name, range and ordinal)", k)
		}
		if err != nil {
			return nil, err
		}
	}
	if t.IsSettings() {
		switch {
		case t.Section != "" || t.Name != "" || len(t.Range) > 0 || t.Ordinal > 0:
			return nil, errf(line, "target: a %s target of a netlist comparison takes a or b only", t.Kind)
		case len(t.A) == 0 && len(t.B) == 0:
			return nil, errf(line, "target: give a or b")
		case len(t.A) > 1 || len(t.B) > 1:
			return nil, errf(line, "target: a %s target takes one name per side", t.Kind)
		}
		return t, nil
	}
	if libraryKinds[t.Kind] {
		switch {
		case len(t.A) > 0 || len(t.B) > 0:
			return nil, errf(line, "target: a %s target takes name and section, not a and b", t.Kind)
		case t.Name == "" && (t.Kind != "section" || t.Section == ""):
			return nil, errf(line, "target: a %s target needs a name", t.Kind)
		case len(t.Range) > 0 && t.Kind != "model", t.Ordinal > 0 && t.Kind != "model" && t.Kind != "encrypted":
			return nil, errf(line, "target: range and ordinal apply to model targets only (ordinal also to encrypted targets)")
		}
		return t, nil
	}
	if t.Section != "" || t.Name != "" || len(t.Range) > 0 || t.Ordinal > 0 {
		return nil, errf(line, "target: section, name, range and ordinal apply to library targets only")
	}
	max := 1
	switch t.Kind {
	case KindDevice, KindRes:
	case KindCap, KindNet:
		max = 2
	default:
		return nil, errf(line, "target.kind: expected device, cap, res, net, option, param or a library row kind (section, model, family, subckt, encrypted, ahdl)")
	}
	if len(t.A) == 0 && len(t.B) == 0 {
		return nil, errf(line, "target: give a, b or both")
	}
	if len(t.A) > max || len(t.B) > max {
		return nil, errf(line, "target: a %s target takes at most %d name(s) per side", t.Kind, max)
	}
	if t.Kind == KindCap && (len(t.A) == 1 || len(t.B) == 1) {
		return nil, errf(line, "target: a cap target names the two nets of the pair")
	}
	return t, nil
}

// encode writes a waiver as a [[waiver]] block.
func encode(w *Waiver) string {
	var b strings.Builder
	b.WriteString("[[waiver]]\n")
	fmt.Fprintf(&b, "id = %s\n", toml.Quote(w.ID))
	if w.Target != nil {
		names := func(ns []string) string {
			if len(ns) == 1 {
				return toml.Quote(ns[0])
			}
			return toml.StringArray(ns)
		}
		parts := []string{"kind = " + toml.Quote(w.Target.Kind)}
		if len(w.Target.A) > 0 {
			parts = append(parts, "a = "+names(w.Target.A))
		}
		if len(w.Target.B) > 0 {
			parts = append(parts, "b = "+names(w.Target.B))
		}
		if w.Target.Section != "" {
			parts = append(parts, "section = "+toml.Quote(w.Target.Section))
		}
		if w.Target.Name != "" {
			parts = append(parts, "name = "+toml.Quote(w.Target.Name))
		}
		if len(w.Target.Range) > 0 {
			var rs []string
			for _, b := range w.Target.Range {
				rs = append(rs, toml.Key(b[0])+" = "+toml.Quote(b[1]))
			}
			parts = append(parts, "range = { "+strings.Join(rs, ", ")+" }")
		}
		if w.Target.Ordinal > 0 {
			parts = append(parts, "ordinal = "+strconv.Itoa(w.Target.Ordinal))
		}
		fmt.Fprintf(&b, "target = { %s }\n", strings.Join(parts, ", "))
	}
	if w.Query != "" {
		fmt.Fprintf(&b, "query = %s\n", toml.Quote(w.Query))
	}
	if w.Param != "" {
		fmt.Fprintf(&b, "param = %s\n", toml.Quote(w.Param))
	}
	if w.Expect != nil {
		fmt.Fprintf(&b, "expect = { a = %s, b = %s }\n", toml.Quote(w.Expect.A), toml.Quote(w.Expect.B))
	}
	fmt.Fprintf(&b, "reason = %s\n", toml.Quote(w.Reason))
	if w.Created != "" {
		if isDate(w.Created) {
			fmt.Fprintf(&b, "created = %s\n", w.Created)
		} else {
			fmt.Fprintf(&b, "created = %s\n", toml.Quote(w.Created))
		}
	}
	return b.String()
}

func isDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, c := range s {
		if i != 4 && i != 7 && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// Get returns a waiver by id, or nil.
func (f *File) Get(id string) *Waiver {
	for i := range f.Waivers {
		if f.Waivers[i].ID == id {
			return &f.Waivers[i]
		}
	}
	return nil
}

// NextID returns an unused id of the form w-NNNN.
func (f *File) NextID() string {
	n := 0
	for _, w := range f.Waivers {
		if s, ok := strings.CutPrefix(w.ID, "w-"); ok {
			if k, err := strconv.Atoi(s); err == nil && k > n {
				n = k
			}
		}
	}
	for {
		n++
		id := fmt.Sprintf("w-%04d", n)
		if f.Get(id) == nil {
			return id
		}
	}
}

// Add appends waivers to the file (creating it, and its folder, when it
// does not exist) and writes it. Waivers without id get one.
func (f *File) Add(ws ...Waiver) ([]Waiver, error) {
	data := append([]byte{}, f.data...)
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("# nvn waivers: differences marked as expected (specs/comparison/waivers.md).\nversion = 1\n")
	}
	tmp := &File{Path: f.Path, Waivers: append([]Waiver{}, f.Waivers...)}
	var added []Waiver
	for _, w := range ws {
		if w.ID == "" {
			w.ID = tmp.NextID()
		}
		if tmp.Get(w.ID) != nil {
			return nil, fmt.Errorf("waiver id %q is already used", w.ID)
		}
		if len(data) > 0 && data[len(data)-1] != '\n' {
			data = append(data, '\n')
		}
		data = append(data, '\n')
		data = append(data, encode(&w)...)
		tmp.Waivers = append(tmp.Waivers, w)
		added = append(added, w)
	}
	if err := f.write(data); err != nil {
		return nil, err
	}
	for i := range added {
		added[i] = *f.Get(added[i].ID)
	}
	return added, nil
}

// SetReason changes the reason of a waiver and writes the file. Only
// the reason line changes (a comment after it is kept); a waiver without
// reason gets one at the end of its block. A reason written over
// several lines is refused: edit it by hand.
func (f *File) SetReason(id, reason string) error {
	w := f.Get(id)
	if w == nil {
		return ErrNotFound
	}
	line := "reason = " + toml.Quote(reason)
	starts := lineStarts(f.data)
	var data []byte
	switch {
	case w.reasonLine > 0 && !w.reasonOne:
		return fmt.Errorf("the reason of %s spans several lines: edit it by hand", id)
	case w.reasonLine > 0:
		k := w.reasonLine - 1
		old := lineText(f.data, starts, k)
		indent := old[:len(old)-len(strings.TrimLeft(old, " \t"))]
		if c := trailingComment(old); c != "" {
			line += "  " + c
		}
		end := len(f.data)
		if k+1 < len(starts) {
			end = starts[k+1] - 1 // keep the newline
		}
		data = append(append(append([]byte{}, f.data[:starts[k]]...), indent+line...), f.data[end:]...)
	default:
		ins := line + "\n"
		if w.end > 0 && f.data[w.end-1] != '\n' {
			ins = "\n" + line
		}
		data = append(append(append([]byte{}, f.data[:w.end]...), ins...), f.data[w.end:]...)
	}
	return f.write(data)
}

// trailingComment returns the comment that ends a "key = value" line, or
// "" (strings may contain '#').
func trailingComment(line string) string {
	i := strings.IndexByte(line, '=')
	if i < 0 {
		return ""
	}
	inBasic, inLiteral := false, false
	for j := i + 1; j < len(line); j++ {
		c := line[j]
		switch {
		case inBasic && c == '\\':
			j++
		case inBasic && c == '"', !inBasic && !inLiteral && c == '"':
			inBasic = !inBasic
		case inLiteral && c == '\'', !inBasic && !inLiteral && c == '\'':
			inLiteral = !inLiteral
		case !inBasic && !inLiteral && c == '#':
			return strings.TrimSpace(line[j:])
		}
	}
	return ""
}

// Delete removes a waiver (its header to its last key line) and writes
// the file; comments around it and the following waivers are kept.
func (f *File) Delete(id string) error {
	w := f.Get(id)
	if w == nil {
		return ErrNotFound
	}
	data := append(append([]byte{}, f.data[:w.start]...), f.data[w.end:]...)
	return f.write(data)
}

// ErrNotFound is returned for an unknown waiver id.
var ErrNotFound = errors.New("no waiver with this id")

// write checks that data decodes, writes it atomically and reloads the
// waivers from it.
func (f *File) write(data []byte) error {
	nf, err := Decode(f.Path, data)
	if err != nil {
		return fmt.Errorf("internal error: the waiver file would not read back: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		return err
	}
	tmp := f.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, f.Path); err != nil {
		_ = os.Remove(tmp) // best effort: the rename error is the one reported
		return err
	}
	*f = *nf
	f.Exists = true
	return nil
}
