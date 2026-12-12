package parse

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/source"
)

// ImplicitSection names the section formed by the entry files of a side
// that define no library section (REQ-CMP-081).
const ImplicitSection = "(file)"

// Section is one library section of a side, read as a simulator reads
// .lib 'entry' name (specs/comparison/model-libraries.md#reading-a-library-side).
type Section struct {
	// Name is the section name as written; ImplicitSection for the
	// entry files without sections.
	Name     string
	Implicit bool
	// Loc is the section statement (.lib name, Spectre section); nil for
	// the implicit section.
	Loc *ir.Loc
	// Netlist is what reading the section defines. Its Files are the
	// files of the whole side (Library.Files).
	Netlist *ir.Netlist
	// Files are the files the section reached, in reading order.
	Files []ir.FileID
}

// Library is one side read in library mode: its sections, each over
// files parsed once per side.
type Library struct {
	Side ir.Side
	// Files are the files reached by any section, with side-wide IDs.
	Files    []*ir.File
	Folders  []ir.Folder
	Sections []*Section
	// Elements counts the element statements of the entry files outside
	// section definitions; TopElements those also outside subcircuit
	// definitions (library detection, REQ-CMP-080).
	Elements, TopElements int
	// Diags are the diagnostics of the side itself (entry files, folders,
	// duplicate sections); each section has its own.
	Diags        []ir.Diagnostic
	DiagOverflow map[string]int
}

// sharedFiles holds the side-wide file IDs of the second pass of library
// mode. They are known before the pass starts, so the map is only read.
type sharedFiles struct {
	mu    sync.Mutex
	ids   map[string]ir.FileID
	files []*ir.File
}

// fileUse is how one section first reached a file.
type fileUse struct {
	r        *fileResult
	rule     string
	at       *ir.Loc
	mode     ir.ReadMode
	sections []string
	libPath  string
}

// registerShared is register in the second pass of library mode: the file
// keeps its side-wide ID, and how the section reached it is recorded in
// the section's own state.
func (a *assembler) registerShared(r *fileResult, at *ir.Loc, rule string, mode ir.ReadMode, section string) ir.FileID {
	sh := a.shared
	sh.mu.Lock()
	id, ok := sh.ids[r.path]
	if !ok {
		// Both passes read the same statements, so the first pass found
		// every file; if that ever fails, the file is added (its ID may
		// then depend on scheduling) rather than indexed out of range.
		id = ir.FileID(len(sh.files))
		sh.ids[r.path] = id
		sh.files = append(sh.files, newFile(r, id))
	}
	// The list may have grown (here or in another section): this
	// section's netlist indexes it by file ID.
	a.nl.Files = sh.files
	sh.mu.Unlock()
	u := a.uses[id]
	if u == nil {
		u = &fileUse{r: r, rule: rule, mode: mode}
		if at != nil {
			l := *at
			u.at = &l
		}
		a.uses[id] = u
		a.useOrder = append(a.useOrder, id)
		if r.err == nil && r.para != nil {
			a.fileInfo[id] = [2]*para.File{r.para, r.spectrePara}
		}
	}
	if r.err == nil {
		r.fixup(a.o.Pool, id)
	}
	if section != "" && !hasSection(u.sections, section, r.dialect) {
		u.sections = append(u.sections, section)
	}
	return id
}

// newFile describes a file result, without what depends on how it was
// reached.
func newFile(r *fileResult, id ir.FileID) *ir.File {
	f := &ir.File{ID: id, Path: r.path, Dialect: r.dialect, Confidence: r.confidence, Size: r.size,
		ModTime: r.modTime, Gzip: r.gzip}
	for _, sc := range r.scores {
		f.Scores = append(f.Scores, ir.DialectScore{Dialect: sc.Dialect, Score: sc.Score})
	}
	return f
}

// sectionDef is a section found in an entry file.
type sectionDef struct {
	name     string
	implicit bool
	entry    string      // entry file defining it (named sections)
	files    []string    // entry files read whole (implicit section)
	stmt     *item.Item  // its statement; located once the file is fixed up
	r        *fileResult // the entry file
}

// laterDiag is a side diagnostic on a statement of an entry file, added
// once the file is fixed up (after the second pass).
type laterDiag struct {
	path    string
	r       *fileResult
	stmt    *item.Item
	code    string
	msg     string
	related *item.Item
}

// LoadLibrary reads one side in library mode
// (specs/comparison/model-libraries.md#reading-a-library-side): every
// section of its entry files, each read like .lib 'entry' name with every
// file it reaches read in full (REQ-CMP-081). Each file is parsed once
// and shared by the sections that reach it. Sections are read in two
// passes, both in parallel: the first finds the files each section
// reaches, which fixes side-wide file IDs whatever the number of workers;
// the second reads the sections with those IDs.
func LoadLibrary(o Options) *Library {
	o.fill()
	o.ModelLibraries = ir.ReadFull
	o.ModelLibraryGlobs = nil
	fs := &files{o: &o, cache: map[fileKey]*future{}}
	lib := &Library{Side: o.Side, Files: []*ir.File{}, Sections: []*Section{}}

	newAssembler := func(o *Options, fs *files) *assembler {
		a := newAssembler(o, fs)
		a.libMode = true
		return a
	}
	base := newAssembler(&o, fs)
	entries, all := base.collectEntries()
	lib.Folders = base.nl.Folders
	base.precheck(all)
	var diags ir.Diags
	diags.Append(&base.diags)

	// Prelude files (the Parameters boxes) are read by every section; one
	// that cannot be read is reported once, for the side.
	var prelude []string
	for _, p := range o.Prelude {
		if r := fs.get(fileKey{path: p, dialect: o.Dialect, forced: o.Dialect != "", entry: true}); r.err != nil {
			diags.Addf(readCode(r.err), nil, "%s: cannot read: %v", p, unwrap(r.err))
			continue
		}
		prelude = append(prelude, p)
	}
	o.Prelude = prelude
	// Conditions around section definitions see what a section sees
	// before its own statements: the overrides and the prelude.
	scope := newAssembler(&o, fs)
	scope.discover = true
	scope.readPrelude()

	defs, later := lib.enumerate(&o, fs, entries, scope, &diags)

	// First pass: the files each section reaches, in reading order.
	reached := make([][]*ir.File, len(defs))
	eachSection(o.Pool, len(defs), func(i int) {
		a := newAssembler(&o, fs)
		a.discover = true
		a.entryDir = base.entryDir
		readSection(a, defs[i])
		reached[i] = a.nl.Files
	})
	sh := &sharedFiles{ids: map[string]ir.FileID{}}
	for _, fl := range reached {
		for _, f := range fl {
			if _, ok := sh.ids[f.Path]; ok {
				continue
			}
			id := ir.FileID(len(sh.files))
			sh.ids[f.Path] = id
			c := *f
			c.ID, c.Resolution, c.IncludedAt, c.Mode, c.Sections = id, "", nil, "", nil
			sh.files = append(sh.files, &c)
		}
	}

	// Second pass: the sections, with side-wide file IDs.
	out := make([]*assembler, len(defs))
	eachSection(o.Pool, len(defs), func(i int) {
		a := newAssembler(&o, fs)
		a.shared, a.uses = sh, map[ir.FileID]*fileUse{}
		a.entryDir = base.entryDir
		a.nl.Files = sh.files
		readSection(a, defs[i])
		out[i] = a
	})

	// How each file was reached: from the first section that reaches it.
	lib.Files = sh.files
	for _, a := range out {
		for id, u := range a.uses {
			f := lib.Files[id]
			if f.Resolution == "" {
				f.Resolution, f.Mode, f.IncludedAt, f.LibPath = u.rule, u.mode, u.at, u.libPath
				if u.r.err == nil {
					f.Lines, f.Checkpoints = u.r.lines, u.r.checkpoints
				}
			}
		}
	}
	for _, a := range out {
		for id := range lib.Files {
			if u := a.uses[ir.FileID(id)]; u != nil {
				for _, s := range u.sections {
					if !hasSection(lib.Files[id].Sections, s, lib.Files[id].Dialect) {
						lib.Files[id].Sections = append(lib.Files[id].Sections, s)
					}
				}
			}
		}
	}
	for _, d := range later {
		// Located now: the statements are fixed up by the second pass. An
		// entry file no section read is added to the files of the side.
		id, ok := sh.ids[d.path]
		if !ok {
			id = ir.FileID(len(sh.files))
			sh.ids[d.path] = id
			f := newFile(d.r, id)
			f.Resolution, f.Mode = "entry", ir.ReadFull
			f.LibPath = base.libPath(include.Result{Path: d.path, Rule: include.RuleEntry})
			d.r.fixup(o.Pool, id)
			f.Lines, f.Checkpoints = d.r.lines, d.r.checkpoints
			sh.files = append(sh.files, f)
			lib.Files = sh.files
		}
		d.r.fixup(o.Pool, id) // a no-op when a section read it
		l := d.stmt.Loc
		msg := d.msg
		if d.related != nil {
			msg = strings.Replace(msg, "{first}", fmt.Sprintf("%s:%d", lib.Files[d.related.Loc.File].Path, d.related.Loc.Line), 1)
		}
		if dg := diags.Addf(d.code, &l, "%s", msg); dg != nil && d.related != nil {
			dg.Related = []ir.Loc{d.related.Loc}
		}
	}
	for i, d := range defs {
		s := &Section{Name: d.name, Implicit: d.implicit, Netlist: out[i].nl, Files: out[i].useOrder}
		s.Netlist.Files = lib.Files
		if d.stmt != nil {
			l := d.stmt.Loc
			s.Loc = &l
		}
		lib.Sections = append(lib.Sections, s)
	}
	digest(&o, lib, out)
	lib.Diags = diags.List
	for i := range lib.Diags {
		lib.Diags[i].Side = o.Side
	}
	if lib.Diags == nil {
		lib.Diags = []ir.Diagnostic{}
	}
	lib.DiagOverflow = diags.Overflow
	return lib
}

// eachSection runs fn for every section: in-line with one worker, else
// on at most as many goroutines as workers. Sections are not pool tasks:
// reading one runs parallel loops on the pool itself.
func eachSection(p interface {
	Sequential() bool
	Workers() int
}, n int, fn func(i int)) {
	if p.Sequential() || n <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	sem := make(chan struct{}, p.Workers())
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			fn(i)
		}()
	}
	wg.Wait()
}

// readSection reads one section with a fresh assembler and resolves it,
// except in the first pass.
func readSection(a *assembler, d *sectionDef) {
	a.readPrelude()
	if d.implicit {
		for _, p := range d.files {
			a.entry(p)
		}
	} else {
		a.entrySection(d.entry, "entry", d.name, d.stmt)
	}
	if a.discover {
		return
	}
	a.finish()
}

// enumerate lists the sections of the entry files in file order. Entry
// files without sections form the implicit section, placed where the
// first of them is. Conditionals around section definitions are
// evaluated with scope; a definition in a branch not taken is ignored. A
// name defined again in branches taken (under the name-case rule of
// REQ-CMP-082) is not read and raises LIB-E-DUPLICATE-SECTION. It also
// counts the elements outside sections, in branches taken.
func (lib *Library) enumerate(o *Options, fs *files, entries []string, scope *assembler, diags *ir.Diags) (defs []*sectionDef, later []laterDiag) {
	var implicit *sectionDef
	byName := map[string]*sectionDef{}
	for _, p := range entries {
		r := fs.get(fileKey{path: p, dialect: o.Dialect, forced: o.Dialect != "", entry: true})
		if r.err != nil {
			diags.Addf(readCode(r.err), nil, "%s: cannot read: %v", p, unwrap(r.err))
			continue
		}
		found := false
		inDef, region, depth := false, "", 0
		var ifs []ifState
		active := func() bool { return len(ifs) == 0 || ifs[len(ifs)-1].active }
		cond := func(it *item.Item) bool {
			ok, err := scope.evalCondition(it)
			if err != nil {
				later = append(later, laterDiag{path: p, r: r, stmt: it, code: "LEX-W-CONDITION",
					msg: fmt.Sprintf("condition %q around library sections could not be evaluated (%v); branch used", it.Text, err)})
			}
			return ok
		}
		for ci := range r.chunks {
			for _, it := range r.chunks[ci].items {
				if region != "" {
					if it.Kind == item.SkipEnd && it.Name == region {
						region = ""
					}
					continue
				}
				if inDef && it.Kind != item.Endl {
					continue // read with the section
				}
				switch it.Kind {
				case item.If:
					st := ifState{parent: active()}
					if st.parent {
						st.active = cond(it)
						st.taken = st.active
					}
					ifs = append(ifs, st)
				case item.ElseIf, item.Else:
					if len(ifs) > 0 {
						st := &ifs[len(ifs)-1]
						if it.Kind == item.ElseIf {
							st.active = st.parent && !st.taken && cond(it)
						} else {
							st.active = st.parent && !st.taken
						}
						st.taken = st.taken || st.active
					}
				case item.EndIf:
					if len(ifs) > 0 {
						ifs = ifs[:len(ifs)-1]
					}
				case item.SkipStart:
					if active() {
						region = it.Name
					}
				case item.LibDef:
					found = true
					inDef = true
					if !active() {
						continue
					}
					d := &sectionDef{name: it.Name, entry: p, stmt: it, r: r}
					k := strings.ToLower(it.Name)
					if r.dialect == ir.Spectre {
						k = it.Name
					}
					if first, ok := byName[k]; ok {
						later = append(later, laterDiag{path: p, r: r, stmt: it, related: first.stmt, code: "LIB-E-DUPLICATE-SECTION",
							msg: "library section " + it.Name + " is defined more than once; the first definition ({first}) is used"})
						continue
					}
					byName[k] = d
					defs = append(defs, d)
				case item.Endl:
					inDef = false
				case item.Subckt:
					if active() {
						depth++
					}
				case item.Ends:
					if active() {
						depth = max(0, depth-1)
					}
				case item.Run:
					if active() {
						lib.Elements += len(it.Elements)
						if depth == 0 {
							lib.TopElements += len(it.Elements)
						}
					}
				}
			}
		}
		if !found {
			if implicit == nil {
				implicit = &sectionDef{name: ImplicitSection, implicit: true}
				defs = append(defs, implicit)
			}
			implicit.files = append(implicit.files, p)
		}
	}
	return defs, later
}

func readCode(err error) string {
	if errors.Is(err, source.ErrBinary) {
		return "IN-E-BINARY"
	}
	return "IN-E-NOT-FOUND"
}

// Prescreen applies library detection to a side read in netlist mode,
// without reading it again in library mode: it returns a Detection that
// is not a library when the netlist already shows the side cannot be one
// (no section definition, and no model or a cell that is no macro-model
// wrapper), and ok = false when library detection must decide. Ordinary
// netlists are thus read once (REQ-CMP-080).
func Prescreen(nl *ir.Netlist) (d Detection, ok bool) {
	if nl.LibSections > 0 {
		return Detection{}, false
	}
	for _, f := range nl.Files {
		if f.Mode != "" && f.Mode != ir.ReadFull {
			// Model libraries not read in full: their cards are unknown.
			return Detection{}, false
		}
	}
	if top := len(nl.Top.Elements); top > 0 {
		return Detection{false, fmt.Sprintf("it has %s outside subcircuit definitions", plural(top, "element"))}, true
	}
	models, cells := countModels(nl), 0
	for _, c := range nl.Subckts {
		if isCell(c) {
			cells++
		}
	}
	switch {
	case models > 0 && cells == 0:
		return Detection{}, false
	case models > 0:
		return Detection{false, cellsReason(models, cells)}, true
	case len(nl.Subckts) > 0:
		return Detection{false, cellLibraryReason}, true
	}
	return Detection{false, noLibraryReason}, true
}

const (
	cellLibraryReason = "it defines only subcircuits and no model (a cell library)"
	noLibraryReason   = "it defines no library section, model or element"
)

func cellsReason(models, cells int) string {
	return fmt.Sprintf("it defines %s but also %s without parameters or model card of their own (cells, not macro-model wrappers); use --libraries to compare it as a library",
		plural(models, "model"), plural(cells, "subcircuit"))
}

// isCell reports whether a top-level subcircuit is a cell: no parameters
// and no model card of its own.
func isCell(c *ir.Subckt) bool {
	return len(c.Params) == 0 && countModels(&ir.Netlist{Subckts: map[string]*ir.Subckt{c.Name: c}}) == 0
}

// Detection is the outcome of library detection for one side.
type Detection struct {
	Library bool
	Reason  string
}

// Detect says whether the side is a library (REQ-CMP-080): its entry
// files define at least one section and no element outside section
// definitions, or it defines at least one model, no element outside
// subcircuit definitions and only macro-model wrappers: subcircuits that
// take parameters (the device geometry) or define a model card in their
// body. A subcircuit with neither is a cell, as in a netlist whose top
// cell is not instantiated.
func (lib *Library) Detect() Detection {
	named := 0
	for _, s := range lib.Sections {
		if !s.Implicit {
			named++
		}
	}
	if named > 0 && lib.Elements == 0 {
		return Detection{true, fmt.Sprintf("the entry files define %s and no element outside them", plural(named, "library section"))}
	}
	models, subckts, top, cells := 0, 0, lib.TopElements, 0
	for _, s := range lib.Sections {
		models += countModels(s.Netlist)
		subckts += len(s.Netlist.Subckts)
		top += len(s.Netlist.Top.Elements)
		for _, c := range s.Netlist.Subckts {
			if isCell(c) {
				cells++
			}
		}
	}
	switch {
	case models > 0 && top == 0 && cells == 0:
		return Detection{true, fmt.Sprintf("it defines %s and no element outside subcircuit definitions", plural(models, "model"))}
	case models > 0 && top == 0:
		return Detection{false, cellsReason(models, cells)}
	case named > 0:
		return Detection{false, fmt.Sprintf("the entry files define library sections but also %s outside them", plural(lib.Elements, "element"))}
	case top > 0:
		return Detection{false, fmt.Sprintf("it has %s outside subcircuit definitions", plural(top, "element"))}
	case subckts > 0:
		return Detection{false, cellLibraryReason}
	}
	return Detection{false, noLibraryReason}
}

// countModels counts the models of a netlist, in subcircuits too.
func countModels(nl *ir.Netlist) int {
	n := len(nl.Models)
	var walk func(m map[string]*ir.Subckt)
	walk = func(m map[string]*ir.Subckt) {
		for _, s := range m {
			n += len(s.Models)
			walk(s.Subckts)
		}
	}
	walk(nl.Subckts)
	return n
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
