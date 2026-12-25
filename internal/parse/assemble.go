package parse

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/discover"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/parse/spice"
	"github.com/florian-devin/nvn/internal/source"
	"github.com/florian-devin/nvn/internal/units"
)

// assembler applies the context to file results in file and chunk order
// (REQ-PAR-051). Its cost is proportional to the number of structural
// statements; element runs are appended as a whole.
type assembler struct {
	o        *Options
	files    *files
	nl       *ir.Netlist
	diags    ir.Diags
	ids      map[string]ir.FileID
	stack    []string        // paths being read, for cycle detection
	seen     map[string]bool // path + section already included
	scopes   []*ir.Subckt    // scope stack; scopes[0] is the top level
	global   *expr.Scope
	defined  map[string]bool // -D names
	search   []string        // .option search directories
	entryDir string
	// used counts how many times each file result was assembled.
	used map[*fileResult]int
	// runs collects the element runs of each scope; they are copied once
	// into Subckt.Elements when the scope is complete.
	runs map[*ir.Subckt][][]ir.Element
	// paras collects the parasitic aggregates of each scope's runs, in
	// order; they are folded once the side is read.
	paras map[*ir.Subckt][]*para.Run
	// conds are the open conditional branches whose choice is left to
	// elaboration, and condParas the parasitic aggregates of such branches.
	conds     []openBranch
	condParas map[*ir.CondBranch][]*para.Run
	// decided are the global parameters that decided a condition of a cell
	// while reading, by key.
	decided map[*ir.Subckt]map[string]bool
	// fileInfo describes each file for parasitic folding: its SPICE and
	// its Spectre parts.
	fileInfo map[ir.FileID][2]*para.File
	dspf     dspfState

	// Library mode (library.go). discover is set in the first pass over a
	// section, which only finds the files it reaches: locations are not
	// fixed up and nothing is resolved. shared is set in the second pass:
	// file IDs are those of the whole side, and uses records how this
	// section reached each file.
	discover bool
	shared   *sharedFiles
	uses     map[ir.FileID]*fileUse
	useOrder []ir.FileID
	// libMode is set in library mode: encrypted blocks are recorded,
	// Verilog-A includes resolved and files get their library path
	// (REQ-CMP-088).
	libMode bool
}

// dspfState is what the DSPF sections of a side declare, for folding.
type dspfState struct {
	pins  map[string]string // node key → net key (REQ-DIA-001)
	nets  map[string]string // net key → name
	insts map[*ir.Subckt][]dspfInst
}

type dspfInst struct {
	inst string
	loc  ir.Loc
}

// copyElements deep-copies what the resolution pass changes in place:
// parameters, the value and the pending R/C/L tokens.
func copyElements(in []ir.Element) []ir.Element {
	out := make([]ir.Element, len(in))
	for i, e := range in {
		e.Params = append([]ir.Param(nil), e.Params...)
		e.Pending = append([]string(nil), e.Pending...)
		if e.Value != nil {
			v := *e.Value
			e.Value = &v
		}
		out[i] = e
	}
	return out
}

// materialize moves the collected runs of a scope into its elements.
func (a *assembler) materialize(s *ir.Subckt) {
	rs := a.runs[s]
	delete(a.runs, s)
	switch len(rs) {
	case 0:
		return
	case 1:
		if len(s.Elements) == 0 {
			s.Elements = rs[0]
			return
		}
	}
	n := len(s.Elements)
	for _, r := range rs {
		n += len(r)
	}
	els := make([]ir.Element, 0, n)
	els = append(els, s.Elements...)
	for _, r := range rs {
		els = append(els, r...)
	}
	s.Elements = els
}

type ifState struct {
	parent bool // enclosing branches active
	active bool // this branch active
	taken  bool // a branch of this .if was taken
	// block is set when the branch depends on the parameters of the cell:
	// every branch is then read, and elaboration chooses (conditions.go).
	block *ir.CondBlock
	// before holds, per key of a parameter that a branch of the block sets,
	// what stands for it in the conditions of the block: the value it has
	// before the block.
	before map[string]*expr.Node
}

// frame is the state of one file being assembled.
type frame struct {
	id      ir.FileID
	path    string
	dialect ir.Dialect
	mode    ir.ReadMode
	section string // selected library section; "" = whole file
	found   bool   // the selected section was seen
	inDef   bool   // inside a .lib definition
	inSel   bool   // inside the selected section
	dspfNet int    // index of the DSPF net section in effect, or -1
	region  string // skipped region (control, protect, data)
	prot    int    // index in Netlist.Encrypted of the open block, or -1
	ifs     []ifState
	ended   bool
	// once stops reading at the end of the selected section, given by
	// its statement (a library section read from an entry file, chosen
	// by enumerate in library.go).
	once  bool
	stmt  *item.Item
	block int // depth of skipped Spectre { … } blocks
	// lib is set in a model library file (REQ-INC-007): a file matched by
	// model_library_globs or reached through a library section, and the
	// files it includes; libSection is the section that reached it.
	lib        bool
	libSection string
	// copyRuns is set when the file result was already assembled
	// (include_once = false): its elements are copied, because the
	// resolution pass updates elements in place.
	copyRuns bool
	depth    int
	baseDeep int // scope depth when the file started
	// spef is the state of a SPEF file.
	spef *spefFile
	// res and at are the file being read and the chunk and item reached;
	// ahead caches what the rest of the file defines (conditions.go).
	res   *fileResult
	at    [2]int
	ahead map[*ir.Subckt]map[string]bool
}

// Load parses the netlist of one side.
func Load(o Options) *ir.Netlist {
	o.fill()
	a := newAssembler(&o, &files{o: &o, cache: map[fileKey]*future{}})
	entries, all := a.collectEntries()
	a.precheck(all)
	a.readPrelude()
	for _, p := range entries {
		a.entry(p)
	}
	return a.finish()
}

// newAssembler starts the assembly of one side, or of one library section
// of it, over a file cache that may be shared.
func newAssembler(o *Options, fs *files) *assembler {
	top := &ir.Subckt{Loc: ir.NoLoc, Body: ir.BodyFull, Elements: []ir.Element{}, Ports: []string{}}
	a := &assembler{
		o:       o,
		files:   fs,
		nl:      &ir.Netlist{Side: o.Side, Top: top, Subckts: map[string]*ir.Subckt{}, Models: map[string]*ir.Model{}, Files: []*ir.File{}},
		ids:     map[string]ir.FileID{},
		seen:    map[string]bool{},
		scopes:  []*ir.Subckt{top},
		global:  expr.NewScope(nil, true),
		defined: map[string]bool{},
		runs:    map[*ir.Subckt][][]ir.Element{},
		used:    map[*fileResult]int{},
		paras:   map[*ir.Subckt][]*para.Run{},

		condParas: map[*ir.CondBranch][]*para.Run{},
		decided:   map[*ir.Subckt]map[string]bool{},

		fileInfo: map[ir.FileID][2]*para.File{},
		dspf:     dspfState{pins: map[string]string{}, nets: map[string]string{}, insts: map[*ir.Subckt][]dspfInst{}},
	}
	for _, d := range o.Defines {
		v, ok := spice.MakeValue(d.Value, units.SPICE)
		if a.nl.Options == nil {
			a.nl.Options = map[string]ir.Value{}
		}
		a.nl.Options["define."+strings.ToLower(d.Name)] = v
		a.nl.Defines = append(a.nl.Defines, ir.ParamDef{Name: d.Name, Default: v, Loc: ir.NoLoc, Origin: "define"})
		switch {
		case ok && v.IsNum:
			a.global.DefineValue(d.Name, v.Num)
		case ok && v.Expr != nil:
			a.global.Define(d.Name, v.Expr)
		default:
			a.diags.Addf("EXPR-E-DEFINE", nil, "-D %s=%s is not a valid value", d.Name, d.Value)
		}
		a.defined[ir.Key(d.Name)] = true
	}
	if o.Scale > 0 {
		v := ir.Value{Raw: strconv.FormatFloat(o.Scale, 'g', -1, 64), Num: o.Scale, IsNum: true}
		a.setOption("scale", v)
		a.nl.OptionDefs = append(a.nl.OptionDefs, ir.OptionDef{Name: "scale", Value: v, Origin: "config", Loc: ir.NoLoc})
	}
	return a
}

// collectEntries returns the entry files of the side: the files given,
// and the entry files of folders (REQ-IN-004); all lists every file to
// read, for the memory pre-check. It sets the entry directory.
func (a *assembler) collectEntries() (entries, all []string) {
	o := a.o
	for i, e := range o.Entries {
		abs, err := filepath.Abs(e)
		if err != nil {
			abs = e
		}
		if st, err := os.Stat(abs); err == nil && st.IsDir() {
			res := discover.Folder(abs, discover.Options{Recursive: o.Recursive, Expander: o.Expander,
				IncludePaths: o.IncludePaths, Cwd: o.Cwd, Pool: o.Pool, Seen: o.Seen})
			a.nl.Folders = append(a.nl.Folders, res.Folder)
			a.diags.Append(&res.Diags)
			entries = append(entries, res.Entries...)
			for _, f := range res.Folder.Files {
				if f.Role != "ignored" {
					all = append(all, f.Path)
				}
			}
			if i == 0 {
				a.entryDir = abs
			}
			continue
		}
		if i == 0 {
			a.entryDir = filepath.Dir(abs)
		}
		entries = append(entries, abs)
		all = append(all, abs)
	}
	return entries, all
}

// readPrelude reads the text given before the netlist (the Load screen's
// *Parameters*), as if written at the start of the entry files.
func (a *assembler) readPrelude() {
	for _, p := range a.o.Prelude {
		a.entryAs(p, ir.ResolutionPrelude, "")
	}
}

// finish resolves what was assembled and returns the netlist.
func (a *assembler) finish() *ir.Netlist {
	a.materialize(a.nl.Top)
	a.resolve()
	if !a.discover {
		a.nl.OverriddenDiags(&a.diags)
	}
	a.nl.Diags = a.diags.List
	for i := range a.nl.Diags {
		a.nl.Diags[i].Side = a.o.Side
	}
	if a.nl.Diags == nil {
		a.nl.Diags = []ir.Diagnostic{}
	}
	a.nl.DiagOverflow = a.diags.Overflow
	return a.nl
}

func (a *assembler) setOption(name string, v ir.Value) {
	if a.nl.Options == nil {
		a.nl.Options = map[string]ir.Value{}
	}
	a.nl.Options[name] = v
}

// entry reads one entry file.
func (a *assembler) entry(path string) { a.entryAs(path, "entry", "") }

// entryAs reads a top-level file: an entry file, or a prelude.
func (a *assembler) entryAs(path, rule, section string) { a.entrySection(path, rule, section, nil) }

// entrySection reads a top-level file; with stmt, only the library section
// that statement defines is read, as a simulator reads .lib 'path' section
// (library mode, REQ-CMP-081).
func (a *assembler) entrySection(path, rule, section string, stmt *item.Item) {
	r := a.files.get(fileKey{path: path, dialect: a.o.Dialect, forced: a.o.Dialect != "", entry: true})
	if r.err != nil {
		code := "IN-E-NOT-FOUND"
		if errors.Is(r.err, source.ErrBinary) {
			code = "IN-E-BINARY"
		}
		a.diags.Addf(code, nil, "%s: cannot read: %v", path, unwrap(r.err))
		return
	}
	mode := ir.ReadFull
	if matchGlobs(a.o.ModelLibraryGlobs, path) {
		mode = a.o.ModelLibraries
	}
	id := a.register(r, nil, rule, mode, section)
	if mode == ir.ReadSkipped {
		a.diags.Addf("INC-I-SKIPPED", nil, "%s: model library skipped by configuration", path)
		return
	}
	if a.libMode && rule != ir.ResolutionPrelude {
		a.setLibPath(id, a.libPath(include.Result{Path: path, Rule: include.RuleEntry}))
	}
	f := &frame{id: id, path: path, dialect: r.dialect, mode: mode, dspfNet: -1, section: section, once: stmt != nil, stmt: stmt, prot: -1}
	a.assemble(r, f)
	// Each entry file closes its own subcircuits.
	for len(a.scopes) > 1 {
		s := a.scopes[len(a.scopes)-1]
		l := s.Loc
		a.diags.Addf("PAR-E-SYNTAX", &l, "subcircuit %s has no .ends", s.Name)
		a.endSubckt(f)
	}
}

func unwrap(err error) error {
	var pe interface{ Unwrap() error }
	if errors.As(err, &pe) {
		if u := pe.Unwrap(); u != nil {
			return u
		}
	}
	return err
}

// register returns the file ID of a path, adding it to the netlist.
func (a *assembler) register(r *fileResult, at *ir.Loc, rule string, mode ir.ReadMode, section string) ir.FileID {
	if a.shared != nil {
		return a.registerShared(r, at, rule, mode, section)
	}
	id, ok := a.ids[r.path]
	if !ok {
		id = ir.FileID(len(a.nl.Files))
		a.ids[r.path] = id
		f := &ir.File{ID: id, Path: r.path, Dialect: r.dialect, Confidence: r.confidence, Size: r.size,
			ModTime: r.modTime, Resolution: rule, Mode: mode, Gzip: r.gzip}
		if at != nil {
			l := *at
			f.IncludedAt = &l
		}
		for _, sc := range r.scores {
			f.Scores = append(f.Scores, ir.DialectScore{Dialect: sc.Dialect, Score: sc.Score})
		}
		a.nl.Files = append(a.nl.Files, f)
	}
	f := a.nl.Files[id]
	if r.err == nil && !a.discover {
		// Every parse of the path is fixed up, also a second parse under
		// another key (an included file that is also an entry file).
		r.fixup(a.o.Pool, id)
		if !ok {
			f.Lines, f.Checkpoints = r.lines, r.checkpoints
			if r.para != nil {
				a.fileInfo[id] = [2]*para.File{r.para, r.spectrePara}
			}
		}
	}
	if section != "" && !hasSection(f.Sections, section, f.Dialect) {
		f.Sections = append(f.Sections, section)
	}
	return id
}

func (a *assembler) scope() *ir.Subckt { return a.scopes[len(a.scopes)-1] }

func (f *frame) ifActive() bool {
	return len(f.ifs) == 0 || f.ifs[len(f.ifs)-1].active
}

func (a *assembler) assemble(r *fileResult, f *frame) {
	a.stack = append(a.stack, r.path+"\x00"+strings.ToLower(f.section))
	defer func() { a.stack = a.stack[:len(a.stack)-1] }()
	f.baseDeep = len(a.scopes)
	openConds := len(a.conds)
	defer func() { a.closeBranches(openConds) }()
	// Sections share file results: elements are always copied in the
	// second pass of library mode, since resolution updates them in place.
	f.copyRuns = a.used[r] > 0 || a.shared != nil
	a.used[r]++
	a.prefetch(r, f)
	if r.spef != nil && f.mode == ir.ReadFull && !a.discover {
		a.spefOpen(r, f)
		defer a.spefClose(r, f)
	}
	f.res = r
	for ci := range r.chunks {
		for ii := range r.chunks[ci].items {
			f.at = [2]int{ci, ii}
			a.item(r.chunks[ci].items[ii], f)
			if f.ended {
				break
			}
		}
		if f.ended {
			break
		}
	}
	if len(f.ifs) > 0 {
		a.diags.Addf("PAR-E-SYNTAX", nil, "%s: conditional block without an end (.if without .endif)", r.path)
	}
	if f.block > 0 {
		a.diags.Addf("PAR-E-SYNTAX", nil, "%s: block '{' without '}'", r.path)
	}
	if f.section != "" && !f.found {
		// Reported by the include statement.
		return
	}
}

// selects reports whether a section definition is the selected section.
func (f *frame) selects(name string) bool { return sameSection(f.dialect, name, f.section) }

// sameSection compares section names under the name-case rule
// (REQ-INC-002): case-sensitive in Spectre files, ignoring case in the
// SPICE family.
func sameSection(d ir.Dialect, a, b string) bool {
	if d == ir.Spectre {
		return a == b
	}
	return strings.EqualFold(a, b)
}

// hasSection reports whether a list of section names of a file in dialect
// d holds name.
func hasSection(list []string, name string, d ir.Dialect) bool {
	for _, s := range list {
		if sameSection(d, s, name) {
			return true
		}
	}
	return false
}

// readable reports whether items are read under the section rules.
func (f *frame) readable() bool {
	if f.section == "" {
		return !f.inDef
	}
	return f.inSel
}

func (a *assembler) item(it *item.Item, f *frame) {
	// Skipped regions end only with their own end statement.
	if f.region != "" {
		if it.Kind == item.SkipEnd && it.Name == f.region {
			if f.region == "protect" && f.prot >= 0 {
				a.nl.Encrypted[f.prot].End = it.Loc
				f.prot = -1
			}
			f.region = ""
		}
		return
	}
	switch it.Kind {
	case item.LibDef:
		if f.inDef {
			l := it.Loc
			a.diags.Addf("PAR-E-SYNTAX", &l, "nested .lib %s inside a library section", it.Name)
		}
		f.inDef = true
		if f.depth == 0 && f.section == "" && f.stmt == nil && a.shared == nil {
			a.nl.LibSections++
		}
		if f.stmt != nil {
			if it == f.stmt {
				f.inSel, f.found = true, true
			}
		} else if f.section != "" && f.selects(it.Name) && f.ifActive() {
			f.inSel, f.found = true, true
		}
		return
	case item.Endl:
		if f.once && f.inSel {
			f.ended = true
		}
		f.inDef, f.inSel = false, false
		return
	}
	if !f.readable() {
		return
	}
	// Conditionals.
	switch it.Kind {
	case item.If:
		parent := f.ifActive()
		st := ifState{parent: parent}
		if parent {
			a.branch(&st, it, f)
		}
		f.ifs = append(f.ifs, st)
		return
	case item.ElseIf, item.Else, item.EndIf:
		if len(f.ifs) == 0 {
			l := it.Loc
			a.diags.Addf("PAR-E-SYNTAX", &l, "conditional statement without .if")
			return
		}
		st := &f.ifs[len(f.ifs)-1]
		a.endBranch(st)
		switch it.Kind {
		case item.EndIf:
			f.ifs = f.ifs[:len(f.ifs)-1]
		default:
			st.active = false
			if st.parent && !st.taken {
				a.branch(st, it, f)
			}
		}
		return
	}
	if !f.ifActive() {
		return
	}
	// Other Spectre blocks (statistics, sweeps) are skipped as a whole.
	switch it.Kind {
	case item.BlockOpen:
		f.block++
		return
	case item.BlockClose:
		if f.block == 0 {
			l := it.Loc
			a.diags.Addf("PAR-E-SYNTAX", &l, "'}' without '{'")
			return
		}
		f.block--
		return
	}
	if f.block > 0 {
		return
	}
	if it.Kind == item.SkipStart {
		f.region = it.Name
		if it.Name == "protect" {
			l := it.Loc
			a.diags.Addf("INC-W-ENCRYPTED", &l, "encrypted block skipped")
			if a.libMode {
				f.prot = len(a.nl.Encrypted)
				a.nl.Encrypted = append(a.nl.Encrypted, ir.Encrypted{Loc: l, End: ir.NoLoc})
			}
		}
		return
	}
	if it.Kind == item.SkipEnd {
		return
	}

	decl := f.mode == ir.ReadDeclarations
	inBody := len(a.scopes) > 1
	a.nl.Stats.Statements += it.Statements()
	switch it.Kind {
	case item.Run:
		if decl {
			return // bodies and top-level elements of model libraries
		}
		a.diags.Append(&it.Diags)
		s := a.scope()
		if len(it.Elements) > 0 {
			els := it.Elements
			if f.copyRuns {
				els = copyElements(els)
			}
			a.runs[s] = append(a.runs[s], els)
		}
		if br := a.openBranch(); br != nil && !it.Para.Empty() {
			a.condParas[br] = append(a.condParas[br], it.Para)
		} else if !it.Para.Empty() {
			a.paras[s] = append(a.paras[s], it.Para)
		}
		return
	case item.Subckt, item.Ends:
	default:
		if decl && inBody {
			return
		}
	}
	a.diags.Append(&it.Diags)
	switch it.Kind {
	case item.Title:
	case item.End:
		f.ended = true
	case item.Alter:
		l := it.Loc
		a.diags.Addf("LEX-I-ALTER", &l, "reading stopped at .alter; later variants are ignored")
		f.ended = true
	case item.DSPFHeader, item.DSPFNet, item.DSPFNode, item.DSPFSubNode, item.InstanceSection:
		a.dspfItem(it, f)
	case item.Subckt:
		a.inBranch(it, "subcircuit "+it.Name)
		f.dspfNet = -1
		body := ir.BodyFull
		if decl {
			body = ir.BodyDeclarations
		}
		s := &ir.Subckt{Name: it.Name, Ports: it.Names, Params: it.Params, Body: body, Loc: it.Loc,
			Elements: []ir.Element{}, Parent: a.scope(), Spectre: it.Spectre, Inline: it.Inline}
		if s.Ports == nil {
			s.Ports = []string{}
		}
		if len(a.scopes) == 1 {
			s.Parent = nil
		}
		a.scopes = append(a.scopes, s)
	case item.Ends:
		if len(a.scopes) == 1 {
			l := it.Loc
			a.diags.Addf("PAR-E-SYNTAX", &l, ".ends without .subckt")
			return
		}
		f.dspfNet = -1
		a.scope().End = it.Loc
		a.endSubckt(f)
	case item.Model:
		a.inBranch(it, "model "+it.Model.Name)
		m := *it.Model
		m.Kind = modelKind(&m)
		s := a.scope()
		if len(a.scopes) == 1 {
			a.nl.Models[ir.KeyIn(m.Name, m.Spectre)] = &m
		} else {
			if s.Models == nil {
				s.Models = map[string]*ir.Model{}
			}
			s.Models[ir.KeyIn(m.Name, m.Spectre)] = &m
		}
	case item.Param:
		if len(a.scopes) == 1 {
			for _, p := range it.Params {
				if f.lib {
					p.Library, p.Section = true, f.libSection
				}
				a.nl.Params = append(a.nl.Params, p)
				if a.defined[ir.Key(p.Name)] {
					continue // -D replaces the value
				}
				switch {
				case p.Default.IsNum:
					a.global.DefineValue(p.Name, p.Default.Num)
				case p.Default.Expr != nil:
					a.global.Define(p.Name, p.Default.Expr)
				}
			}
		} else {
			s := a.scope()
			for _, p := range it.Params {
				a.lateParam(s, p)
				s.Params = append(s.Params, a.guard(s, p))
			}
		}
	case item.Func:
		a.inBranch(it, "function "+it.Func.Name)
		if inBody {
			s := a.scope()
			s.Funcs = append(s.Funcs, *it.Func)
			return
		}
		a.nl.Funcs = append(a.nl.Funcs, *it.Func)
		a.global.DefineFunc(it.Func.Func)
	case item.Global:
		a.inBranch(it, "global net "+strings.Join(it.Names, " "))
		for _, n := range it.Names {
			a.addGlobal(n)
		}
	case item.Connect:
		a.inBranch(it, "connection of "+it.Names[0]+" and "+it.Names[1])
		a.nl.Shorts = append(a.nl.Shorts, [2]string{it.Names[0], it.Names[1]})
	case item.Include:
		a.include(it, f)
	case item.Option:
		dialect := f.dialect
		switch {
		case it.Spectre:
			dialect = ir.Spectre
		case dialect == ir.Spectre:
			dialect = ir.Spice // a simulator lang=spice part of a Spectre file
		}
		subckt := ""
		if inBody {
			subckt = a.scope().Name
		}
		for _, o := range it.Options {
			o.Dialect, o.Subckt = dialect, subckt
			a.nl.OptionDefs = append(a.nl.OptionDefs, o)
		}
		for _, o := range it.Options {
			p := ir.ParamDef{Name: o.Name, Default: o.Value, Loc: o.Loc}
			if o.Flag {
				continue
			}
			if it.Spectre && p.Name != "scale" {
				continue // Spectre options: only scale is applied
			}
			switch strings.ToLower(p.Name) {
			case "scale":
				a.inBranch(it, "option scale")
				a.setOption("scale", p.Default)
			case "scalm":
				l := p.Loc
				if a.shared != nil {
					// Library mode applies scalm to the bin range bounds
					// (REQ-CMP-083).
					a.setOption("scalm", p.Default)
					a.diags.Addf("LIB-W-SCALM", &l, "option scalm (model scaling) is applied to the L and W bin range bounds only; other model parameters are compared as written")
					continue
				}
				a.diags.Addf("VAL-I-SCALM", &l, "option scalm (model scaling) is ignored")
			case "search":
				d := include.Unquote(p.Default.Raw)
				if d, err := a.o.Expander.Expand(d); err == nil {
					if !filepath.IsAbs(d) {
						d = filepath.Join(filepath.Dir(f.path), d)
					}
					a.search = append(a.search, d)
				}
			}
		}
	case item.PinInfo:
		s := a.scope()
		if len(a.scopes) == 1 {
			l := it.Loc
			a.diags.Addf("PAR-E-SYNTAX", &l, "*.PININFO outside a subcircuit")
			return
		}
		dirs := map[string]ir.PinDir{}
		for _, n := range it.Names {
			if i := strings.LastIndexByte(n, ':'); i > 0 {
				dirs[ir.Key(n[:i])] = ir.PinDir(strings.ToUpper(n[i+1:]))
			}
		}
		s.PortDirs = make([]ir.PinDir, len(s.Ports))
		for i, p := range s.Ports {
			s.PortDirs[i] = dirs[ir.Key(p)]
		}
	case item.Record:
		a.setOption("cdl."+it.Name, ir.Value{Raw: it.Text, Str: it.Text})
	case item.Ignored:
		if a.nl.Stats.Ignored == nil {
			a.nl.Stats.Ignored = map[string]int{}
		}
		if it.Spectre {
			a.nl.Stats.Ignored[it.Name]++
		} else {
			a.nl.Stats.Ignored["."+it.Name]++
		}
	case item.Unsupported, item.SPEFPort:
		a.spefItem(it, f)
	}
}

func (a *assembler) addGlobal(n string) {
	for _, g := range a.nl.Globals {
		if ir.Key(g) == ir.Key(n) {
			return
		}
	}
	a.nl.Globals = append(a.nl.Globals, n)
}

// dspfItem records a DSPF header or net section record
// (specs/parsing/dialects/dspf.md).
func (a *assembler) dspfItem(it *item.Item, f *frame) {
	d := a.nl.DSPF
	if d == nil {
		d = &ir.DSPFInfo{Header: map[string]string{}, Divider: "/", Delimiter: ":", Nets: []ir.DSPFNet{}}
		a.nl.DSPF = d
	}
	l := it.Loc
	switch it.Kind {
	case item.DSPFHeader:
		if _, ok := d.Header[it.Name]; ok {
			return // the first DSPF file of the side gives the header
		}
		d.Header[it.Name] = it.Text
		switch it.Name {
		case "DIVIDER":
			d.Divider = it.Text
		case "DELIMITER":
			d.Delimiter = it.Text
		case "BUSBIT", "BUS_DELIMITER":
			d.BusBit = it.Text
		case "GROUND_NET":
			d.GroundNet = it.Text
		}
	case item.DSPFNet:
		v, _ := spice.MakeValue(it.Text, units.SPICE)
		d.Nets = append(d.Nets, ir.DSPFNet{Name: it.Name, TotalCap: v, Nodes: []ir.DSPFNode{}, Loc: it.Loc})
		f.dspfNet = len(d.Nets) - 1
		a.dspf.nets[ir.Key(it.Name)] = it.Name
	case item.DSPFNode, item.DSPFSubNode:
		if f.dspfNet < 0 {
			a.diags.Addf("PAR-E-SYNTAX", &l, "DSPF node record outside a *|NET section; ignored")
			return
		}
		n := &d.Nets[f.dspfNet]
		netKey := ir.Key(n.Name)
		if it.Kind == item.DSPFSubNode {
			// Sub-nodes named net<delim>index belong to their net by name;
			// a sub-node named after another net is resolved by its name.
			n.SubNodes += it.Count
			for _, node := range it.Names {
				a.dspf.pins[ir.Key(node)] = netKey
			}
			return
		}
		const nf = item.NodeFields
		for i := 0; i+nf-1 < len(it.Names); i += nf {
			node, kind, inst, pin, cell := it.Names[i], it.Names[i+1], it.Names[i+2], it.Names[i+3], it.Names[i+4]
			loc := it.Locs[i/nf]
			n.Nodes = append(n.Nodes, ir.DSPFNode{Node: node, Kind: kind, Inst: inst, Pin: pin, Loc: loc})
			if key := ir.Key(node); key != netKey {
				a.dspf.pins[key] = netKey
			}
			if kind == "I" {
				s := a.scope()
				if f.spef != nil {
					f.spef.pin(inst, pin, node, cell, loc)
					continue
				}
				a.dspf.insts[s] = append(a.dspf.insts[s], dspfInst{inst: inst, loc: loc})
			}
		}
	case item.InstanceSection:
		f.dspfNet = -1
	}
}

// condition evaluates a .if/.elseif condition with the parameters known so
// far. When it cannot be evaluated the branch is taken (LEX-W-CONDITION).
func (a *assembler) condition(it *item.Item) bool {
	ok, err := a.evalCondition(it)
	if err != nil {
		l := it.Loc
		a.diags.Addf("LEX-W-CONDITION", &l, "condition %q could not be evaluated (%v); branch used", it.Text, err)
	}
	return ok
}

// evalCondition evaluates a condition with the parameters known so far;
// one that cannot be evaluated is true, with the error.
func (a *assembler) evalCondition(it *item.Item) (bool, error) {
	n, err := conditionExpr(it)
	var v float64
	if err == nil {
		v, err = expr.Eval(n, a.global)
	}
	if err != nil {
		return true, err
	}
	return v != 0, nil
}

func modelKind(m *ir.Model) ir.DeviceKind {
	tp := ""
	for _, p := range m.Params {
		if strings.EqualFold(p.Name, "type") {
			tp = p.Value.Raw
		}
	}
	return classify.ModelKind(m.Type, tp)
}

// endSubckt closes the innermost subcircuit and registers it.
func (a *assembler) endSubckt(f *frame) {
	s := a.scope()
	for i, c := range a.conds {
		if c.scope == s { // .ends inside a conditional block
			a.closeBranches(i)
			break
		}
	}
	a.scopes = a.scopes[:len(a.scopes)-1]
	a.materialize(s)
	if s.Body == ir.BodyFull && len(s.Elements) == 0 && len(s.Subckts) == 0 && !a.hasParas(s) {
		l := s.Loc
		a.diags.Addf("PAR-I-EMPTY-SUBCKT", &l, "empty subcircuit %s treated as a black box", s.Name)
	}
	reg := a.nl.Subckts
	if len(a.scopes) > 1 {
		p := a.scope()
		if p.Subckts == nil {
			p.Subckts = map[string]*ir.Subckt{}
		}
		reg = p.Subckts
	}
	key := ir.KeyIn(s.Name, s.Spectre)
	old, dup := reg[key]
	if !dup {
		reg[key] = s
		return
	}
	// The definition that is not kept is listed, so that the side-by-side
	// source can fold it.
	drop := func(x *ir.Subckt) {
		if len(a.scopes) == 1 {
			a.nl.Superseded = append(a.nl.Superseded, x)
		}
	}
	switch {
	case old.Body == ir.BodyDeclarations && s.Body == ir.BodyFull:
		reg[key] = s // a definition replaces a declaration
		drop(old)
		return
	case s.Body == ir.BodyDeclarations:
		drop(s)
		return // a declaration never replaces a definition
	case sameContent(old, s):
		drop(s)
		return // identical: kept once silently
	}
	l := s.Loc
	d := a.diags.Addf("PAR-W-DUP-SUBCKT", &l, "subcircuit %s is defined several times with different content; %s definition used", s.Name, map[string]string{"last": "last", "first": "first", "error": "first"}[a.o.DuplicateSubckt])
	if d != nil {
		d.Related = []ir.Loc{old.Loc}
	}
	switch a.o.DuplicateSubckt {
	case "first":
		drop(s)
	case "error":
		a.diags.Addf("PAR-E-SYNTAX", &l, "duplicate subcircuit %s (duplicate_subckt = error)", s.Name)
		drop(s)
	default:
		reg[key] = s
		drop(old)
	}
}

// sameContent compares two definitions, ignoring source locations.
func sameContent(a, b *ir.Subckt) bool {
	return reflect.DeepEqual(stripLocs(a), stripLocs(b))
}

func stripLocs(s *ir.Subckt) any {
	type elem struct {
		Name, Master string
		Nodes        []string
		Value        string
		Params       []string
	}
	var es []elem
	for _, e := range s.Elements {
		x := elem{Name: ir.Key(e.Name), Master: ir.Key(e.Master), Nodes: e.Nodes}
		if e.Value != nil {
			x.Value = e.Value.Raw
		}
		x.Params = append(x.Params, e.Pending...)
		for _, p := range e.Params {
			x.Params = append(x.Params, ir.Key(p.Name)+"="+p.Value.Raw)
		}
		es = append(es, x)
	}
	var ps []string
	for _, p := range s.Params {
		ps = append(ps, ir.Key(p.Name)+"="+p.Default.Raw)
	}
	var ports []string
	for _, p := range s.Ports {
		ports = append(ports, ir.Key(p))
	}
	var conds []string
	s.EachBranch(func(br *ir.CondBranch) { conds = append(conds, br.Text, fmt.Sprint(br.Elements)) })
	var funcs []string
	for _, f := range s.Funcs {
		funcs = append(funcs, fmt.Sprint(f.Name, f.Args, f.Body))
	}
	return []any{ports, ps, es, len(s.Subckts), len(s.Models), conds, funcs}
}

// include handles an include statement (specs/input/includes-and-libraries.md).
func (a *assembler) include(it *item.Item, f *frame) {
	// The record is added now so that the list is in statement order; it
	// is completed when the include is done.
	slot := len(a.nl.Includes)
	a.nl.Includes = append(a.nl.Includes, ir.Include{At: it.Loc, Path: it.Path, Section: it.Section, File: ir.NoFile})
	l := it.Loc
	rec := ir.Include{File: ir.NoFile}
	done := func(st ir.IncludeStatus) {
		a.nl.Includes[slot].Status = st
		a.nl.Includes[slot].File = rec.File
	}
	if it.AHDL {
		a.diags.Addf("INC-I-AHDL", &l, "Verilog-A file %s recorded, not parsed", it.Path)
		if a.libMode {
			// Resolved for its digest (REQ-CMP-088); never parsed.
			inc := &a.nl.Includes[slot]
			inc.LibPath = filepath.ToSlash(filepath.Clean(it.Path))
			if res, err := a.resolvePath(it.Path, f); err == nil {
				inc.Target, inc.LibPath = res.Path, a.libPath(res)
			} else {
				// The cause may be a variable that is not set ($PDK), not
				// a missing file: the error says which.
				a.diags.Addf("LIB-W-AHDL-NOT-FOUND", &l, "Verilog-A file %s: %v; it is compared as missing", it.Path, err)
			}
		}
		done(ir.IncAHDL)
		return
	}
	res, err := a.resolvePath(it.Path, f)
	if err != nil {
		var ue *include.UndefinedEnvError
		var nr *include.NotRegularError
		switch {
		case errors.As(err, &ue):
			a.diags.Addf("INC-E-UNDEFINED-ENV", &l, "include %s: %v", it.Path, err)
			done(ir.IncEnv)
		case errors.Is(err, include.ErrURL):
			a.diags.Addf("INC-E-NOT-A-FILE", &l, "include %s: URLs are never fetched", it.Path)
			done(ir.IncNotAFile)
		case errors.As(err, &nr):
			a.diags.Addf("INC-E-NOT-A-FILE", &l, "include %s: %s is not a regular file", it.Path, nr.Path)
			done(ir.IncNotAFile)
		default:
			a.diags.Addf("INC-E-NOT-FOUND", &l, "include file %s not found", it.Path)
			done(ir.IncNotFound)
		}
		return
	}
	if len(res.Others) > 0 {
		var others []string
		for _, o := range res.Others {
			others = append(others, fmt.Sprintf("%s (%s)", o.Path, o.Rule))
		}
		a.diags.Addf("INC-W-AMBIGUOUS", &l, "include %s resolves to different files; using %s (%s), also found %s",
			it.Path, res.Path, res.Rule, strings.Join(others, ", "))
	}
	key := res.Path + "\x00" + strings.ToLower(it.Section)
	for _, p := range a.stack {
		if p == key {
			a.diags.Addf("INC-E-CYCLE", &l, "include cycle: %s is already being read; skipped", res.Path)
			done(ir.IncCycle)
			return
		}
	}
	if f.depth+1 > a.o.MaxIncludeDepth {
		a.diags.Addf("INC-E-DEPTH", &l, "include depth limit (%d) reached at %s; skipped", a.o.MaxIncludeDepth, res.Path)
		done(ir.IncDepth)
		return
	}
	if a.o.IncludeOnce && a.seen[key] {
		a.diags.Addf("INC-I-DUPLICATE", &l, "%s already included; not read again", describe(res.Path, it.Section))
		if id, ok := a.ids[res.Path]; ok {
			rec.File = id
		}
		done(ir.IncDuplicate)
		return
	}
	a.seen[key] = true
	mode := f.mode
	lib, libSection := f.lib, f.libSection
	if it.Section != "" || matchGlobs(a.o.ModelLibraryGlobs, res.Path) {
		if mode == ir.ReadFull {
			mode = a.o.ModelLibraries
		}
		lib = true
		if it.Section != "" {
			libSection = it.Section
		}
	}
	r := a.files.get(fileKey{path: res.Path, dialect: includeDialect(it, f)})
	if r.err != nil {
		code := "INC-E-NOT-FOUND"
		if errors.Is(r.err, source.ErrBinary) {
			code = "IN-E-BINARY"
		}
		a.diags.Addf(code, &l, "include %s: cannot read %s: %v", it.Path, res.Path, unwrap(r.err))
		done(ir.IncNotFound)
		return
	}
	id := a.register(r, &it.Loc, res.Rule, mode, "")
	rec.File = id
	if a.libMode {
		a.setLibPath(id, a.libPath(res))
	}
	if mode == ir.ReadSkipped {
		a.diags.Addf("INC-I-SKIPPED", &l, "model library %s skipped by configuration", res.Path)
		done(ir.IncSkipped)
		return
	}
	sub := &frame{id: id, path: res.Path, dialect: r.dialect, mode: mode, section: it.Section, depth: f.depth + 1, dspfNet: -1, prot: -1,
		lib: lib, libSection: libSection}
	a.assemble(r, sub)
	if it.Section != "" && sub.found {
		a.register(r, &it.Loc, res.Rule, mode, it.Section)
	}
	if it.Section != "" && !sub.found {
		a.diags.Addf("INC-E-NO-SECTION", &l, "library section %s not found in %s", it.Section, res.Path)
		done(ir.IncNoSection)
		return
	}
	done(ir.IncOK)
}

// includeDialect is the language in effect at an include statement: the
// starting dialect of the included file unless its content decides
// (REQ-PAR-011, REQ-IN-011).
func includeDialect(it *item.Item, f *frame) ir.Dialect {
	if it.Dialect != "" {
		return it.Dialect
	}
	return f.dialect
}

func describe(path, section string) string {
	if section == "" {
		return path
	}
	return fmt.Sprintf("section %s of %s", section, path)
}

func (a *assembler) context(f *frame) include.Context {
	return include.Context{
		IncludingDir: filepath.Dir(f.path),
		EntryDir:     a.entryDir,
		Cwd:          a.o.Cwd,
		NetlistPaths: a.search,
		UserPaths:    a.o.IncludePaths,
		Seen:         a.o.Seen,
	}
}

func (a *assembler) resolvePath(p string, f *frame) (include.Result, error) {
	x, err := a.o.Expander.Expand(p)
	if err != nil {
		return include.Result{}, err
	}
	return a.context(f).Resolve(x)
}

// prefetch starts parsing the files a file includes, outside sections it
// does not read and skipped regions, so that they are parsed in parallel
// with their parent. Results are only cached: the assembly resolves every
// include again, so prefetching never changes the result.
func (a *assembler) prefetch(r *fileResult, f *frame) {
	if a.o.Pool.Sequential() {
		return
	}
	inDef, inSel, region, ifDepth := false, false, "", 0
	for ci := range r.chunks {
		for ii := range r.chunks[ci].items {
			it := r.chunks[ci].items[ii]
			switch it.Kind {
			case item.SkipStart:
				region = it.Name
			case item.SkipEnd:
				if region == it.Name {
					region = ""
				}
			case item.LibDef:
				inDef = true
				inSel = f.section != "" && f.selects(it.Name)
				if f.stmt != nil {
					inSel = it == f.stmt
				}
			case item.Endl:
				inDef, inSel = false, false
			case item.If:
				ifDepth++
			case item.EndIf:
				ifDepth = max(0, ifDepth-1)
			case item.Include:
				// Includes in conditional blocks are parsed when reached:
				// the branch taken is only known during the merge.
				readable := (f.section == "" && !inDef) || (f.section != "" && inSel)
				if region != "" || !readable || it.AHDL || ifDepth > 0 {
					continue
				}
				if res, err := a.resolvePath(it.Path, f); err == nil {
					a.files.prefetch(fileKey{path: res.Path, dialect: includeDialect(it, f)})
				}
			}
		}
	}
}
