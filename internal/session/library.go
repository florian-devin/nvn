package session

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/export"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/units"
	"github.com/florian-devin/nvn/internal/waiver"
)

// Library comparisons in a session (specs/comparison/model-libraries.md,
// specs/ui/screens/models.md): side sections, library runs and the
// Models and Sections views over their rows.

// libraryOptions applies the library options of an API request.
func libraryOptions(a api.CompareOptions, o *compare.Options) error {
	switch a.CompareMode {
	case "":
	case compare.ModeAuto, compare.ModeNetlists, compare.ModeLibraries:
		o.CompareMode = a.CompareMode
	default:
		return errorf(400, "CFG-E-OPTION", "compare_mode: expected auto, netlists or libraries")
	}
	if a.Sections != nil {
		o.Sections = []string{}
		for _, s := range a.Sections {
			if s = strings.TrimSpace(s); s != "" {
				o.Sections = append(o.Sections, s)
			}
		}
	}
	trimMap := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			if k, v = strings.TrimSpace(k), strings.TrimSpace(v); k != "" && v != "" {
				out[k] = v
			}
		}
		return out
	}
	if a.SectionMap != nil {
		o.SectionMap = trimMap(a.SectionMap)
	}
	if a.ModelMap != nil {
		o.ModelMap = trimMap(a.ModelMap)
	}
	if len(a.BinRangeParams) > 0 {
		ps := normaliseParams(a.BinRangeParams)
		if _, err := library.Dims(ps); err != nil {
			return errorf(400, "CFG-E-OPTION", "bin_range_params: %v", err)
		}
		o.BinRangeParams = ps
	}
	if a.CompareSectionParams != nil {
		o.CompareSectionParams = *a.CompareSectionParams
	}
	return nil
}

// sideLibrary is a side read in library mode, for the epoch of the side
// it was read at.
type sideLibrary struct {
	epoch int
	key   string
	lib   *parse.Library
}

// libraryOf returns the side read in library mode, reading it when the
// cached one is out of date. s.mu is not held.
func (s *Session) libraryOf(i int, po parse.Options) (*parse.Library, error) {
	s.mu.Lock()
	sd := s.sides[i]
	key := libKey(&po)
	if c := sd.lib; c != nil && c.lib != nil && c.epoch == sd.epoch && c.key == key && !changedOnDisk(sd) {
		s.mu.Unlock()
		return c.lib, nil
	}
	epoch := sd.epoch
	s.mu.Unlock()
	lib := parse.LoadLibrary(po)
	for _, d := range lib.Diags {
		if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
			return nil, errorf(400, d.Code, "%s", d.Message)
		}
	}
	s.mu.Lock()
	if sd.epoch == epoch {
		sd.lib = &sideLibrary{epoch: epoch, key: key, lib: lib}
	}
	s.mu.Unlock()
	return lib, nil
}

// libKey identifies the reading options a library was read with.
func libKey(po *parse.Options) string {
	return fmt.Sprintf("%q|%q|%q|%s|%v", po.Entries, po.IncludePaths, po.Prelude, po.Dialect, po.Recursive)
}

// Sections lists the library sections of a side (GET /sides/{a|b}/sections).
// A side with elements outside subcircuit definitions is not a library
// and is not read again.
func (s *Session) Sections(letter string) (api.SideSections, error) {
	i, err := sideIndex(letter)
	if err != nil {
		return api.SideSections{}, err
	}
	s.mu.Lock()
	sd := s.sides[i]
	if sd.st.State != api.SideLoaded || sd.nl == nil {
		s.mu.Unlock()
		return api.SideSections{}, errorf(409, "API-E-CONFLICT", "side %s is not loaded", strings.ToUpper(letter))
	}
	nl := sd.nl
	co := s.parseOptions()
	po, err := s.readOptions(sd, &co)
	s.mu.Unlock()
	if err != nil {
		return api.SideSections{}, err
	}
	out := api.SideSections{Sections: []api.SideSection{}}
	if n := len(nl.Top.Elements); n > 0 {
		out.Reason = fmt.Sprintf("%d elements outside subcircuit definitions", n)
		return out, nil
	}
	if d, ok := parse.Prescreen(nl); ok && !d.Library {
		out.Reason = d.Reason
		return out, nil
	}
	lib, err := s.libraryOf(i, po)
	if err != nil {
		return api.SideSections{}, err
	}
	d := lib.Detect()
	out.Library, out.Reason, out.Files = d.Library, d.Reason, len(lib.Files)
	for _, sec := range lib.Sections {
		c := sec.Counts()
		x := api.SideSection{Name: sec.Name, Implicit: sec.Implicit, Params: c.Params, Models: c.Models, Bins: c.Bins,
			Families: c.Families, Subckts: c.Subckts, Encrypted: c.Encrypted, AHDL: c.AHDL}
		if sec.Loc != nil {
			x.Defined = sec.Netlist.FormatLoc(*sec.Loc)
		}
		out.Models, out.Params, out.Subckts = max(out.Models, c.Models), max(out.Params, c.Params), max(out.Subckts, c.Subckts)
		out.Sections = append(out.Sections, x)
	}
	return out, nil
}

// libraryMode decides whether a run compares libraries: forced, or auto
// when both sides are libraries (REQ-CMP-080). It returns the libraries
// to compare (nil for netlists) and the reason of an automatic choice.
func (s *Session) libraryMode(co compare.Options, nls [2]*ir.Netlist, po [2]parse.Options) ([2]*parse.Library, string, error) {
	var libs [2]*parse.Library
	switch co.CompareMode {
	case compare.ModeNetlists:
		return libs, "", nil
	case compare.ModeAuto, "":
		if reason := compare.TopElements(nls[0], nls[1]); reason != "" {
			return libs, reason, nil
		}
	}
	for i := range libs {
		lib, err := s.libraryOf(i, po[i])
		if err != nil {
			return [2]*parse.Library{}, "", err
		}
		libs[i] = lib
	}
	if co.CompareMode == compare.ModeLibraries {
		return libs, "", nil
	}
	m := compare.ChooseMode(libs[0], libs[1])
	if !m.Libraries {
		return [2]*parse.Library{}, m.Reason, nil
	}
	return libs, m.Reason, nil
}

// runLibraries compares two libraries in a run's job and stores the
// result (r.mu is not held).
func (s *Session) runLibraries(j *job, r *run, libs [2]*parse.Library, po [2]parse.Options, co compare.Options, reason string) error {
	j.stage("comparing")
	lc := compare.RunLibrariesEnv(libs[0], libs[1], co, compare.Env{Pool: s.cfg.Pool, ParseA: &po[0], ParseB: &po[1]})
	if j.ctx.Err() != nil {
		return errCancelled
	}
	if reason != "" {
		lc.Diags.Addf("LIB-I-MODE", nil, "%s", reason)
	}
	j.stage("diffing")
	res := lc.Classify(s.cfg.Version)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lib, r.res = lc, res
	r.cmpOptions.CompareMode = compare.ModeLibraries
	for i, lib := range libs {
		r.nls[i] = &ir.Netlist{Side: lib.Side, Files: lib.Files, Folders: lib.Folders}
	}
	s.applyWaivers(r)
	r.st = s.buildStore(r)
	r.vw = &views{}
	return nil
}

// libraryStore is the Devices store of the macro-model devices of a
// library result; a device path starts with its cell.
func libraryStore(res *compare.Result, pool *parallel.Pool) *store {
	cells := map[string]bool{}
	for i := range res.Library.Rows {
		if x := &res.Library.Rows[i]; x.Kind == library.KindSubckt {
			cells[x.NameA], cells[x.NameB] = true, true
		}
	}
	cell := func(_ int, path string) string {
		c, _ := cutCell(path, cells)
		return c
	}
	return newStore(res.Devices, pool, res.Options.NameCase == "sensitive", cell, func(int, string) (string, int) { return "", 0 })
}

// libraryRunSummary fills the library part of a run summary (r.mu held).
func (s *Session) libraryRunSummary(r *run, out *api.RunSummary) {
	lib := r.res.Library
	sum := lib.Summary
	counts := func(c library.Counts) api.LibraryCounts {
		return api.LibraryCounts{Identical: c.Identical, Mismatch: c.Mismatch, AOnly: c.AOnly, BOnly: c.BOnly, Waived: c.Waived}
	}
	lv := s.libViewOf(r)
	ls := &api.LibrarySummary{SectionsA: append([]string{}, lib.SectionsA...), SectionsB: append([]string{}, lib.SectionsB...),
		Columns: lv.columns, Sections: counts(sum.Sections), Params: counts(sum.Params), Models: counts(sum.Models),
		Families: counts(sum.Families), Subckts: counts(sum.Subckts), Encrypted: counts(sum.Encrypted), AHDL: counts(sum.AHDL),
		Structural: sum.Structural, ReBinned: sum.ReBinned, Coverage: sum.Coverage, Differences: sum.Differences,
		ParamNames: append([]string{}, lv.params...), Kinds: map[string]int{}}
	for _, g := range lv.groups {
		if g.Status != diff.Identical && g.Status != diff.Waived {
			ls.Items++
		}
	}
	for _, c := range lv.columns {
		if c.Differences > 0 {
			ls.SectionsDiffering++
		}
	}
	for k := range lib.Rows {
		ls.Kinds[lib.Rows[k].Kind]++
	}
	out.Mode, out.Library = compare.ModeLibraries, ls
	for i, l := range []*parse.Library{r.lib.Lib.A, r.lib.Lib.B} {
		in := &out.A
		if i == 1 {
			in = &out.B
		}
		in.Files = []api.RunFile{}
		for _, f := range l.Files {
			if f.Resolution == ir.ResolutionPrelude {
				continue
			}
			in.Files = append(in.Files, api.RunFile{Path: f.Path, Name: filepath.Base(f.Path), Dialect: string(f.Dialect),
				Lines: f.Lines, Entry: f.IsEntry(), Unused: []api.LineRange{}})
			if in.Entry == "" && f.IsEntry() {
				in.Entry, in.EntryName, in.Dialect = f.Path, filepath.Base(f.Path), string(f.Dialect)
			}
		}
	}
}

// ---- Models and Sections views ----

// libView is the Models view of a library result: per-section rows and
// items grouped across sections, each a filterable list.
type libView struct {
	res     *library.Result
	groups  []library.GroupRow
	groupOf []int // per-section row → group (-1 for section rows)
	columns []api.LibraryColumn
	colOf   map[int]int // section pair → column
	params  []string
	fold    bool
	pool    *parallel.Pool
	flat    *libList
	grouped *libList
}

// libList is one list of the Models view: its items are per-section rows
// (flat) or groups.
type libList struct {
	v       *libView
	n       int
	grouped bool
	schema  *query.Schema
}

func (s *Session) libViewOf(r *run) *libView {
	r.vw.mu.Lock()
	defer r.vw.mu.Unlock()
	if r.vw.lib == nil {
		r.vw.lib = newLibView(r.res, s.cfg.Pool)
	}
	return r.vw.lib
}

func newLibView(res *compare.Result, pool *parallel.Pool) *libView {
	lib := res.Library
	fold, known := lib.Fold()
	if !known {
		fold = res.Options.NameCase != "sensitive"
	}
	v := &libView{res: lib, groups: lib.Group(), pool: pool, fold: fold, colOf: map[int]int{}, columns: []api.LibraryColumn{}}
	v.groupOf = make([]int, len(lib.Rows))
	for k := range v.groupOf {
		v.groupOf[k] = -1
	}
	for g := range v.groups {
		for _, k := range v.groups[g].Rows {
			v.groupOf[k] = g
		}
	}
	names := map[string]bool{}
	for k := range lib.Rows {
		row := &lib.Rows[k]
		if row.Kind == library.KindSection {
			c := api.LibraryColumn{Row: k, SectionA: row.SectionA, SectionB: row.SectionB, Label: export.SectionLabel(row.SectionA, row.SectionB),
				Status: row.Status}
			if row.Counts != nil {
				c.Differences, c.ParamsChanged = row.Counts.Differences, row.Counts.ParamsChanged
			}
			v.colOf[row.Pair()] = len(v.columns)
			v.columns = append(v.columns, c)
		}
		for _, p := range row.Params {
			names[strings.ToLower(p.Name)] = true
		}
	}
	for k := range names {
		v.params = append(v.params, k)
	}
	sort.Strings(v.params)
	schema := query.ModelSchema(names)
	v.flat = &libList{v: v, n: len(lib.Rows), schema: schema}
	v.grouped = &libList{v: v, n: len(v.groups), grouped: true, schema: schema}
	return v
}

// rows returns the per-section rows of item i.
func (l *libList) rows(i int) []int {
	if l.grouped {
		return l.v.groups[i].Rows
	}
	return []int{i}
}

func (l *libList) row(k int) *library.Row { return &l.v.res.Rows[k] }

func (l *libList) status(i int) string {
	if l.grouped {
		return l.v.groups[i].Status
	}
	return l.v.res.Rows[i].Status
}

// each calls y on the values of the item's rows selected by side; get
// returns the value of row k on side 0 (A) or 1 (B).
func (l *libList) each(i int, side query.Side, get func(row *library.Row, k int, y func(string) bool) bool, y func(string) bool) bool {
	for _, k := range l.rows(i) {
		row := l.row(k)
		lo, hi := 0, 2
		switch side {
		case query.SideA:
			hi = 1
		case query.SideB:
			lo = 1
		}
		for x := lo; x < hi; x++ {
			if get(row, x, y) {
				return true
			}
		}
	}
	return false
}

func pick(row *library.Row, k int, a, b string) string {
	if k == 0 {
		return a
	}
	return b
}

func (l *libList) Text(ref query.Ref) func(int, func(string) bool) bool {
	yieldS := func(s string, y func(string) bool) bool { return s != "" && y(s) }
	var get func(row *library.Row, k int, y func(string) bool) bool
	switch ref.Field.Name {
	case "status":
		return func(i int, y func(string) bool) bool { return y(l.status(i)) }
	case "kind":
		return func(i int, y func(string) bool) bool { return y(l.row(l.rows(i)[0]).Kind) }
	case "section":
		if l.grouped {
			return func(i int, y func(string) bool) bool {
				for _, s := range l.v.groups[i].Sections {
					if y(s) {
						return true
					}
				}
				return false
			}
		}
		get = func(row *library.Row, k int, y func(string) bool) bool {
			return yieldS(pick(row, k, row.SectionA, row.SectionB), y)
		}
	case "name":
		// A sided name (name_a:, name_b:) is the name on that side only;
		// an unsided one also matches the row name (a bin's family, an A
		// model mapped to another B name).
		sided := ref.Side != query.Either
		get = func(row *library.Row, k int, y func(string) bool) bool {
			if n := pick(row, k, row.NameA, row.NameB); n != "" {
				return y(n) || !sided && yieldS(row.Name, y)
			}
			// Rows without per-side names (section and section
			// parameter, digests) carry Name on each side they exist on.
			if k == 0 && row.UnderlyingStatus == diff.BOnly || k == 1 && row.UnderlyingStatus == diff.AOnly {
				return false
			}
			if sided && (row.Kind == library.KindModel || row.Kind == library.KindFamily || row.Kind == library.KindSubckt) {
				return false
			}
			return yieldS(row.Name, y)
		}
	case "family":
		get = func(row *library.Row, k int, y func(string) bool) bool {
			if row.Kind != library.KindModel && row.Kind != library.KindFamily {
				return false
			}
			if row.Family != "" {
				return y(row.Family)
			}
			return y(row.Name)
		}
	case "type":
		get = func(row *library.Row, k int, y func(string) bool) bool {
			d := pick(row, k, string(row.DevA), string(row.DevB))
			if d == "" {
				return false
			}
			return y(query.DeviceType(d))
		}
	case "mtype":
		get = func(row *library.Row, k int, y func(string) bool) bool {
			return yieldS(pick(row, k, row.TypeA, row.TypeB), y)
		}
	case "changed":
		get = func(row *library.Row, k int, y func(string) bool) bool {
			if k == 1 {
				return false
			}
			for _, c := range row.Changed {
				if y(c) {
					return true
				}
			}
			return false
		}
	case "has":
		get = func(row *library.Row, k int, y func(string) bool) bool {
			for _, p := range row.Params {
				v := p.A
				if k == 1 {
					v = p.B
				}
				if v != nil && y(strings.ToLower(p.Name)) {
					return true
				}
			}
			return false
		}
	case "file":
		get = func(row *library.Row, k int, y func(string) bool) bool {
			f, _ := splitSource(pick(row, k, row.SourceA, row.SourceB))
			return f != "" && (y(f) || y(filepath.Base(f)))
		}
	default:
		return func(int, func(string) bool) bool { return false }
	}
	side := ref.Side
	return func(i int, y func(string) bool) bool { return l.each(i, side, get, y) }
}

// splitSource splits path:line.
func splitSource(s string) (string, int) {
	k := strings.LastIndexByte(s, ':')
	if k < 0 {
		return s, 0
	}
	n, err := strconv.Atoi(s[k+1:])
	if err != nil {
		return s, 0
	}
	return s[:k], n
}

func (l *libList) Number(ref query.Ref) func(int, func(float64) bool) bool {
	side := ref.Side
	sides := func(row *library.Row, y func(k int) bool) bool {
		lo, hi := 0, 2
		switch side {
		case query.SideA:
			hi = 1
		case query.SideB:
			lo = 1
		}
		for k := lo; k < hi; k++ {
			if y(k) {
				return true
			}
		}
		return false
	}
	var get func(row *library.Row, y func(float64) bool) bool
	switch {
	case ref.Field.Name == "sections":
		return func(i int, y func(float64) bool) bool {
			if l.grouped {
				return y(float64(len(l.v.groups[i].Sections)))
			}
			if l.status(i) != diff.Identical {
				return y(1)
			}
			return y(0)
		}
	case ref.Field.Name == "delta" && ref.Arg == "":
		get = func(row *library.Row, y func(float64) bool) bool { return y(math.Abs(row.DeltaMax)) }
	case ref.Field.Name == "delta" || ref.Field.Name == "absdelta":
		abs := ref.Field.Name == "absdelta"
		get = func(row *library.Row, y func(float64) bool) bool {
			for _, p := range row.Params {
				if !strings.EqualFold(p.Name, ref.Arg) {
					continue
				}
				a, okA := p.A.(float64)
				b, okB := p.B.(float64)
				switch {
				case abs && okA && okB:
					return y(math.Abs(b - a))
				case !abs && p.Delta != nil:
					return y(math.Abs(*p.Delta))
				}
			}
			return false
		}
	case ref.Field.Name == "line":
		get = func(row *library.Row, y func(float64) bool) bool {
			return sides(row, func(k int) bool {
				_, n := splitSource(pick(row, k, row.SourceA, row.SourceB))
				return n > 0 && y(float64(n))
			})
		}
	case ref.Field.Name == query.ParamField:
		get = func(row *library.Row, y func(float64) bool) bool {
			for _, p := range row.Params {
				if !strings.EqualFold(p.Name, ref.Arg) {
					continue
				}
				return sides(row, func(k int) bool {
					v := p.A
					if k == 1 {
						v = p.B
					}
					x, ok := v.(float64)
					return ok && y(x)
				})
			}
			return false
		}
	default:
		return func(int, func(float64) bool) bool { return false }
	}
	return func(i int, y func(float64) bool) bool {
		for _, k := range l.rows(i) {
			if get(l.row(k), y) {
				return true
			}
		}
		return false
	}
}

func (l *libList) Bool(ref query.Ref) func(int) bool {
	var get func(row *library.Row) bool
	switch ref.Field.Name {
	case "structural":
		get = func(row *library.Row) bool { return row.Structural }
	case "exprchanged":
		get = func(row *library.Row) bool { return row.ExprChanged }
	case "waived":
		get = func(row *library.Row) bool { return row.Waived }
	default:
		return func(int) bool { return false }
	}
	return func(i int) bool {
		for _, k := range l.rows(i) {
			if get(l.row(k)) {
				return true
			}
		}
		return false
	}
}

func (l *libList) FreeText() func(int, func(string) bool) bool {
	return func(i int, y func(string) bool) bool {
		for _, k := range l.rows(i) {
			row := l.row(k)
			for _, s := range []string{row.Name, row.NameA, row.NameB, row.Family, row.Range, row.Summary, row.SectionA, row.SectionB} {
				if s != "" && y(s) {
					return true
				}
			}
		}
		return false
	}
}

// libDefault is the default status rule: only unwaived differences.
func libDefault(status string) bool {
	return status == diff.Mismatch || status == diff.AOnly || status == diff.BOnly
}

// compile compiles a parsed query (nil for none) over the list; withDefault
// applies the default status rule when the query has no status clause.
func (l *libList) compile(n query.Node, withDefault bool) (query.Predicate, error) {
	var p query.Predicate = func(int) bool { return true }
	if n != nil {
		q, err := query.Compile(n, l.schema, l, query.Options{CaseSensitive: !l.v.fold})
		if err != nil {
			return nil, err
		}
		p = q
	}
	if withDefault && (n == nil || !query.HasField(n, func(f string) bool { return f == "status" })) {
		q := p
		p = func(i int) bool { return libDefault(l.status(i)) && q(i) }
	}
	return p, nil
}

// filter returns the items matching p, in parallel over fixed shards.
func (l *libList) filter(p query.Predicate, keep func(i int) bool) []int {
	shards := parallel.Shards(l.n, shard)
	hits := make([][]int, len(shards))
	l.v.pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			if (keep == nil || keep(i)) && p(i) {
				hits[si] = append(hits[si], i)
			}
		}
	})
	var out []int
	for _, h := range hits {
		out = append(out, h...)
	}
	return out
}

// sharded runs fn over fixed shards of [0, n) on the pool and returns
// the shard results in order: the work split and the result do not
// depend on the number of workers.
func sharded[T any](pool *parallel.Pool, n int, fn func(lo, hi int) T) []T {
	shards := parallel.Shards(n, shard)
	out := make([]T, len(shards))
	pool.For(len(shards), func(si int) { out[si] = fn(shards[si][0], shards[si][1]) })
	return out
}

// LibraryQuery is a listing of library rows (GET /runs/{run}/library/rows).
type LibraryQuery struct {
	Q string
	// Group is item (default) or none; Parent lists the per-section rows
	// of a grouped item.
	Group  string
	Parent int
	Sort   string
	Desc   bool
	Offset int
	Limit  int
	Facets []string
}

// libStatusRank orders statuses for the default sort.
var libStatusRank = map[string]int{diff.Mismatch: 0, diff.AOnly: 1, diff.BOnly: 2, diff.Waived: 3, diff.Identical: 4}

// LibraryRows lists library rows with facets.
func (s *Session) LibraryRows(id string, lq LibraryQuery) (api.LibraryPage, error) {
	r, err := s.libraryRun(id)
	if err != nil {
		return api.LibraryPage{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return libraryPage(s.libViewOf(r), r.version, lq)
}

// libraryPage lists the rows of a library view.
func libraryPage(v *libView, version int, lq LibraryQuery) (api.LibraryPage, error) {
	start := time.Now()
	out := api.LibraryPage{Version: version, Rows: []api.LibraryRow{}, Facets: map[string][]api.FacetValue{}}
	l := v.grouped
	if lq.Group == "none" || lq.Parent >= 0 {
		l = v.flat
	}
	n, qerr := parseQuery(lq.Q, l.schema)
	out.Error = qerr
	var keep func(int) bool
	switch {
	case lq.Parent >= 0:
		if lq.Parent >= len(v.groups) {
			return out, errorf(404, "API-E-NOT-FOUND", "no library item %d", lq.Parent)
		}
		in := map[int]bool{}
		for _, k := range v.groups[lq.Parent].Rows {
			in[k] = true
		}
		keep = func(i int) bool { return in[i] && v.res.Rows[i].Status != diff.Identical }
	case !l.grouped:
		// Section rows have the Sections tab.
		keep = func(i int) bool { return v.res.Rows[i].Kind != library.KindSection || n != nil && hasKind(n) }
	}
	withDefault := lq.Parent < 0
	pred, err := l.compile(n, withDefault)
	if err != nil {
		return out, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	out.DefaultStatus = withDefault && (n == nil || !query.HasField(n, func(f string) bool { return f == "status" }))
	hits := l.filter(pred, keep)
	sortLib(l, hits, lq.Sort, lq.Desc)
	out.Total = len(hits)
	offset, limit := pageLimits(lq.Offset, lq.Limit)
	out.Offset = offset
	secs := map[string]bool{}
	for _, part := range sharded(v.pool, len(hits), func(lo, hi int) map[string]bool {
		set := map[string]bool{}
		for _, i := range hits[lo:hi] {
			for _, k := range l.rows(i) {
				if row := &v.res.Rows[k]; row.Status != diff.Identical {
					set[row.SectionA+"\x00"+row.SectionB] = true
				}
			}
		}
		return set
	}) {
		for k := range part {
			secs[k] = true
		}
	}
	out.Sections = len(secs)
	for k := offset; k < len(hits) && len(out.Rows) < limit; k++ {
		out.Rows = append(out.Rows, v.apiRow(l, hits[k]))
	}
	for _, name := range lq.Facets {
		field, ok := libFacetFields[name]
		if !ok {
			continue
		}
		p, err := l.compile(query.Without(n, func(f string) bool { return strings.EqualFold(f, field) }), withDefault && field != "status")
		if err != nil {
			return out, errorf(400, "FLT-E-QUERY", "%v", err)
		}
		out.Facets[name] = v.countFacet(l, name, l.filter(p, keep))
	}
	out.ElapsedMicros = time.Since(start).Microseconds()
	return out, nil
}

// hasKind reports whether a query has a kind clause.
func hasKind(n query.Node) bool { return query.HasField(n, func(f string) bool { return f == "kind" }) }

// libFacetFields maps the facets of the Models view to their field.
var libFacetFields = map[string]string{"status": "status", "kind": "kind", "section": "section", "type": "type", "changed": "changed"}

func (v *libView) countFacet(l *libList, name string, hits []int) []api.FacetValue {
	counts := map[string]int{}
	for _, part := range sharded(v.pool, len(hits), func(lo, hi int) map[string]int {
		return v.countFacetRange(l, name, hits[lo:hi])
	}) {
		for k, c := range part {
			counts[k] += c
		}
	}
	out := make([]api.FacetValue, 0, len(counts))
	for k, c := range counts {
		out = append(out, api.FacetValue{Value: k, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Value < out[j].Value
	})
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// countFacetRange counts the facet values of some items.
func (v *libView) countFacetRange(l *libList, name string, hits []int) map[string]int {
	counts := map[string]int{}
	for _, i := range hits {
		seen := map[string]bool{}
		add := func(s string) {
			if s != "" && !seen[s] {
				seen[s] = true
				counts[s]++
			}
		}
		switch name {
		case "status":
			add(l.status(i))
		case "section":
			if l.grouped {
				for _, s := range v.groups[i].Sections {
					add(s)
				}
				continue
			}
			row := l.row(i)
			add(orSection(row))
		default:
			for _, k := range l.rows(i) {
				row := l.row(k)
				switch name {
				case "kind":
					add(row.Kind)
				case "type":
					for _, d := range []ir.DeviceKind{row.DevA, row.DevB} {
						if d != "" {
							add(query.DeviceType(string(d)))
						}
					}
				case "changed":
					for _, c := range row.Changed {
						add(c)
					}
				}
			}
		}
	}
	return counts
}

func orSection(row *library.Row) string {
	if row.SectionA != "" {
		return row.SectionA
	}
	return row.SectionB
}

// sortLib sorts items: by status then Δ max descending (default), or by
// kind, name, section or delta; ties keep row order.
func sortLib(l *libList, hits []int, key string, desc bool) {
	delta := func(i int) float64 { return math.Abs(l.row(l.detail(i)).DeltaMax) }
	var less func(a, b int) bool
	switch key {
	case "kind":
		less = func(a, b int) bool { return l.row(l.rows(a)[0]).Kind < l.row(l.rows(b)[0]).Kind }
	case "name":
		less = func(a, b int) bool { return l.label(a) < l.label(b) }
	case "section":
		less = func(a, b int) bool { return orSection(l.row(l.rows(a)[0])) < orSection(l.row(l.rows(b)[0])) }
	case "delta":
		less = func(a, b int) bool { return delta(a) < delta(b) }
	case "row":
		return
	default:
		less = func(a, b int) bool {
			ra, rb := libStatusRank[l.status(a)], libStatusRank[l.status(b)]
			if ra != rb {
				return ra < rb
			}
			return delta(a) > delta(b)
		}
	}
	if desc {
		asc := less
		less = func(a, b int) bool { return asc(b, a) }
	}
	xs := make([]int32, len(hits))
	for x, i := range hits {
		xs[x] = int32(i)
	}
	parallel.SortStable(l.v.pool, xs, func(a, b int32) bool { return less(int(a), int(b)) })
	for x, i := range xs {
		hits[x] = int(i)
	}
}

// detail is the per-section row the detail panel opens for an item: the
// first row with the worst status and the largest Δ.
func (l *libList) detail(i int) int {
	rows := l.rows(i)
	best := rows[0]
	for _, k := range rows[1:] {
		a, b := l.row(k), l.row(best)
		ra, rb := libStatusRank[a.Status], libStatusRank[b.Status]
		if ra < rb || ra == rb && math.Abs(a.DeltaMax) > math.Abs(b.DeltaMax) {
			best = k
		}
	}
	return best
}

func (l *libList) label(i int) string {
	row := l.row(l.rows(i)[0])
	return export.ItemName(row.Kind, row.Name, row.Range)
}

// apiRow converts an item of a list.
func (v *libView) apiRow(l *libList, i int) api.LibraryRow {
	d := l.detail(i)
	row := &v.res.Rows[d]
	out := api.LibraryRow{Index: -1, Group: -1, ID: row.ID, Kind: row.Kind, Name: row.Name, Label: export.ItemName(row.Kind, row.Name, row.Range),
		Family: row.Family, Range: row.Range, SectionA: row.SectionA, SectionB: row.SectionB, Sections: []string{}, Rows: 1,
		Status: row.Status, UnderlyingStatus: row.UnderlyingStatus, Summary: row.Summary, Changed: append([]string{}, row.Changed...),
		DeltaMax: row.DeltaMax, Structural: row.Structural, ExprChanged: row.ExprChanged, Waived: row.Waived, Detail: d}
	for _, dk := range []ir.DeviceKind{row.DevA, row.DevB} {
		if dk != "" && out.Type == "" {
			out.Type = query.DeviceType(string(dk))
		}
	}
	out.MType = typeText(row.TypeA, row.TypeB)
	if l.grouped {
		g := &v.groups[i]
		out.Group, out.Status, out.Rows = i, g.Status, len(g.Rows)
		out.Sections = append(out.Sections, g.Sections...)
		out.ID = groupID(row)
		for _, k := range g.Rows {
			x := &v.res.Rows[k]
			out.Structural = out.Structural || x.Structural && x.Status != diff.Identical
			out.ExprChanged = out.ExprChanged || x.ExprChanged
		}
		out.Waived = g.Status == diff.Waived
	} else {
		out.Index = i
		if row.Kind != library.KindSection {
			out.Group = v.groupOf[i]
		}
		if row.Status != diff.Identical {
			out.Sections = append(out.Sections, orSection(row))
		}
	}
	return out
}

// groupID is the ID of an item across sections: its kind and key
// without the section.
func groupID(row *library.Row) string {
	k := row.ID[strings.IndexByte(row.ID, ':')+1:]
	return row.Kind + ":" + k[strings.IndexByte(k, ':')+1:]
}

func typeText(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "" || strings.EqualFold(a, b):
		return a
	}
	return a + " → " + b
}

// libraryRun returns a finished library run.
func (s *Session) libraryRun(id string) (*run, error) {
	r, err := s.doneRun(id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	lib := r.lib
	r.mu.RUnlock()
	if lib == nil {
		return nil, errorf(409, "API-E-CONFLICT", "run %s is a netlist comparison", id)
	}
	return r, nil
}

// netlistRun returns a finished netlist run.
func (s *Session) netlistRun(id string) (*run, error) {
	r, err := s.doneRun(id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	lib := r.lib
	r.mu.RUnlock()
	if lib != nil {
		return nil, errorf(409, "API-E-CONFLICT", "run %s is a library comparison: use the library views", id)
	}
	return r, nil
}

// apiValue converts a library value for display.
func apiValue(v any) (string, *float64) {
	switch x := v.(type) {
	case float64:
		f := x
		return units.Format(x), &f
	case string:
		return x, nil
	}
	return "", nil
}

func structuralName(name string) bool { return name == "type" || name == "level" || name == "version" }

// LibraryDetail returns the detail of a per-section library row
// (GET /runs/{run}/library/rows/{row}).
func (s *Session) LibraryDetail(id string, k int) (api.LibraryDetail, error) {
	r, err := s.libraryRun(id)
	if err != nil {
		return api.LibraryDetail{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	v := s.libViewOf(r)
	if k < 0 || k >= len(v.res.Rows) {
		return api.LibraryDetail{}, errorf(404, "API-E-NOT-FOUND", "no library row %d", k)
	}
	row := &v.res.Rows[k]
	out := api.LibraryDetail{Row: v.apiRow(v.flat, k), NameA: row.NameA, NameB: row.NameB, RangeA: row.RangeA, RangeB: row.RangeB,
		Params: []api.LibraryParam{}, Items: []api.LibraryRowRef{}, Moves: []api.LibraryMove{}, SHA256A: row.SHA256A, SHA256B: row.SHA256B,
		SourceA: row.SourceA, SourceB: row.SourceB, WaivedBy: append([]string{}, row.WaivedBy...)}
	structural := row.Kind == library.KindModel && row.NameA != "" && row.NameB != ""
	for i, p := range row.Params {
		x := api.LibraryParam{Name: p.Name, ExprA: p.ExprA, ExprB: p.ExprB, Equal: p.Equal, Ignored: p.Ignored, Default: p.Default,
			ExprChanged: p.ExprChanged, Delta: p.Delta, New: p.New}
		x.A, x.ANum = apiValue(p.A)
		x.B, x.BNum = apiValue(p.B)
		// The structural fields come first in a model pair's parameters.
		if structural && structuralName(p.Name) && i < 3 {
			x.Structural = true
		} else {
			structural = false
		}
		out.Params = append(out.Params, x)
	}
	if g := v.groupOf[k]; g >= 0 {
		for _, x := range v.groups[g].Rows {
			xr := &v.res.Rows[x]
			out.Items = append(out.Items, api.LibraryRowRef{Row: x, Section: export.SectionLabel(xr.SectionA, xr.SectionB), Status: xr.Status,
				DeltaMax: xr.DeltaMax})
		}
	}
	switch row.Kind {
	case library.KindFamily:
		out.Coverage = v.coverage(k)
	case library.KindParam:
		out.Moves = v.moves(k)
	case library.KindSubckt:
		if c := row.Cell; c != nil {
			out.Cell = &api.LibraryCell{PortsA: orEmpty(c.PortsA), PortsB: orEmpty(c.PortsB), DevicesA: c.DevicesA, DevicesB: c.DevicesB,
				Differences: c.Differences, Topology: c.Topology}
		}
	}
	return out, nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return append([]string{}, s...)
}

// coverage describes the bins of a family row and the areas only one
// side covers, in the plane of the family's first two dimensions.
func (v *libView) coverage(k int) *api.LibraryCoverage {
	row := &v.res.Rows[k]
	c := row.Coverage
	out := &api.LibraryCoverage{Bins: []api.LibraryBin{}, OnlyA: []string{}, OnlyB: []string{}, OnlyABoxes: []api.LibraryBox{},
		OnlyBBoxes: []api.LibraryBox{}, Dims: []string{}}
	if c == nil {
		return out
	}
	out.Dims = append(out.Dims, c.Dims...)
	out.BinsA, out.BinsB, out.ReBinned, out.NotComputed = c.BinsA, c.BinsB, c.ReBinned, c.NotComputed
	out.OnlyA = append(out.OnlyA, c.OnlyA...)
	out.OnlyB = append(out.OnlyB, c.OnlyB...)
	// The bin rows of the family in the same section pair, and the names
	// of the range parameters of its dimensions.
	type bin struct {
		lo, hi [2]float64
		a, b   bool
	}
	var bins []bin
	var dims [][2]string
	var binRows []int
	for _, part := range sharded(v.pool, len(v.res.Rows), func(lo, hi int) []int {
		var xs []int
		for x := lo; x < hi; x++ {
			br := &v.res.Rows[x]
			if br.Kind == library.KindModel && br.Pair() == row.Pair() && br.Family != "" && strings.EqualFold(br.Family, row.Family) {
				xs = append(xs, x)
			}
		}
		return xs
	}) {
		binRows = append(binRows, part...)
	}
	for _, x := range binRows {
		br := &v.res.Rows[x]
		bounds := br.Bounds()
		if dims == nil {
			dims = rangeDims(bounds)
		}
		var b bin
		for d := 0; d < 2; d++ {
			b.lo[d], b.hi[d] = 0, math.Inf(1)
			if d < len(dims) {
				b.lo[d], b.hi[d] = bounds[dims[d][0]], bounds[dims[d][1]]
			}
		}
		b.a, b.b = br.NameA != "", br.NameB != ""
		bins = append(bins, b)
		out.Bins = append(out.Bins, api.LibraryBin{Box: box2(b.lo, b.hi), NameA: br.NameA, NameB: br.NameB, Status: br.Status, Row: x})
	}
	if c.NotComputed || len(bins) == 0 {
		return out
	}
	// Grid of the bound values; a cell is covered by a side when a bin of
	// that side contains it.
	var axes [2][]float64
	for d := 0; d < 2; d++ {
		set := map[float64]bool{}
		for _, b := range bins {
			set[b.lo[d]], set[b.hi[d]] = true, true
		}
		for x := range set {
			axes[d] = append(axes[d], x)
		}
		sort.Float64s(axes[d])
	}
	if len(axes[0])*len(axes[1]) > 40000 {
		return out
	}
	for i := 0; i+1 < len(axes[0]); i++ {
		for j := 0; j+1 < len(axes[1]); j++ {
			lo := [2]float64{axes[0][i], axes[1][j]}
			hi := [2]float64{axes[0][i+1], axes[1][j+1]}
			var in [2]bool
			for _, b := range bins {
				if b.lo[0] <= lo[0] && hi[0] <= b.hi[0] && b.lo[1] <= lo[1] && hi[1] <= b.hi[1] {
					in[0] = in[0] || b.a
					in[1] = in[1] || b.b
				}
			}
			switch {
			case in[0] && !in[1] && c.BinsB > 0:
				out.OnlyABoxes = append(out.OnlyABoxes, box2(lo, hi))
			case in[1] && !in[0] && c.BinsA > 0:
				out.OnlyBBoxes = append(out.OnlyBBoxes, box2(lo, hi))
			}
		}
	}
	return out
}

// rangeDims returns the min/max parameter pairs of a bin's bounds, L
// first, in the order of the default bin_range_params.
func rangeDims(bounds map[string]float64) [][2]string {
	var out [][2]string
	seen := map[string]bool{}
	for _, p := range library.DefaultBinRangeParams {
		if strings.HasSuffix(p, "min") {
			hi := strings.TrimSuffix(p, "min") + "max"
			if _, ok := bounds[p]; ok {
				out = append(out, [2]string{p, hi})
				seen[p] = true
			}
		}
	}
	var rest []string
	for p := range bounds {
		if strings.HasSuffix(p, "min") && !seen[p] {
			rest = append(rest, p)
		}
	}
	sort.Strings(rest)
	for _, p := range rest {
		out = append(out, [2]string{p, strings.TrimSuffix(p, "min") + "max"})
	}
	return out
}

func box2(lo, hi [2]float64) api.LibraryBox {
	b := api.LibraryBox{Lo: []float64{lo[0], lo[1]}, Hi: []float64{0, 0}, HiOpen: []bool{false, false}}
	for d := 0; d < 2; d++ {
		if math.IsInf(hi[d], 1) {
			b.HiOpen[d] = true
		} else {
			b.Hi[d] = hi[d]
		}
	}
	return b
}

// moves lists the model parameters of the section pair whose expression
// uses a section parameter and whose value differs.
func (v *libView) moves(k int) []api.LibraryMove {
	row := &v.res.Rows[k]
	out := []api.LibraryMove{}
	flags := "(?i)"
	if !v.fold {
		flags = ""
	}
	re, err := regexp.Compile(flags + `(^|[^A-Za-z0-9_.])` + regexp.QuoteMeta(row.Name) + `($|[^A-Za-z0-9_])`)
	if err != nil {
		return out
	}
	// Each shard keeps its first 200 moves: the first 200 in row order
	// are among them.
	for _, part := range sharded(v.pool, len(v.res.Rows), func(lo, hi int) []api.LibraryMove {
		var ms []api.LibraryMove
		for x := lo; x < hi && len(ms) < 200; x++ {
			mr := &v.res.Rows[x]
			if mr.Pair() != row.Pair() || mr.Kind != library.KindModel {
				continue
			}
			for _, p := range mr.Params {
				if p.Equal || !re.MatchString(p.ExprA) && !re.MatchString(p.ExprB) {
					continue
				}
				a, _ := apiValue(p.A)
				b, _ := apiValue(p.B)
				ms = append(ms, api.LibraryMove{Row: x, Model: export.ItemName(mr.Kind, mr.Name, mr.Range), Name: cmp.Or(mr.NameA, mr.NameB, mr.Name),
					Param: p.Name, A: a, B: b})
			}
		}
		return ms
	}) {
		out = append(out, part...)
	}
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// LibraryMatrix returns the Sections matrix: the items that differ in at
// least one section × the section pairs (GET /runs/{run}/library/matrix).
func (s *Session) LibraryMatrix(id string, q string, offset, limit int) (api.LibraryMatrix, error) {
	r, err := s.libraryRun(id)
	if err != nil {
		return api.LibraryMatrix{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	v := s.libViewOf(r)
	out := api.LibraryMatrix{Version: r.version, Columns: v.columns, Rows: []api.LibraryMatrixRow{}, Params: []api.LibraryParamChange{}}
	l := v.grouped
	n, qerr := parseQuery(q, l.schema)
	out.Error = qerr
	pred, err := l.compile(n, false)
	if err != nil {
		return out, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	hits := l.filter(pred, func(i int) bool { return len(v.groups[i].Sections) > 0 })
	out.Total = len(hits)
	offset, limit = pageLimits(offset, limit)
	out.Offset = offset
	for x := offset; x < len(hits) && len(out.Rows) < limit; x++ {
		g := &v.groups[hits[x]]
		mr := api.LibraryMatrixRow{Group: hits[x], Kind: g.Kind, Label: export.ItemName(g.Kind, g.Name, g.Range), Status: g.Status,
			Cells: make([]api.LibraryMatrixCell, len(v.columns))}
		for c := range mr.Cells {
			mr.Cells[c].Row = -1
		}
		for _, k := range g.Rows {
			row := &v.res.Rows[k]
			if c, ok := v.colOf[row.Pair()]; ok {
				mr.Cells[c] = api.LibraryMatrixCell{Row: k, Status: row.Status, DeltaMax: row.DeltaMax}
			}
		}
		out.Rows = append(out.Rows, mr)
	}
	for _, part := range sharded(v.pool, len(v.res.Rows), func(lo, hi int) []api.LibraryParamChange {
		var pcs []api.LibraryParamChange
		for k := lo; k < hi; k++ {
			row := &v.res.Rows[k]
			if row.Kind != library.KindParam || row.Status == diff.Identical {
				continue
			}
			pc := api.LibraryParamChange{Row: k, Section: export.SectionLabel(row.SectionA, row.SectionB), Name: row.Name, Status: row.Status}
			if len(row.Params) > 0 {
				pc.A, _ = apiValue(row.Params[0].A)
				pc.B, _ = apiValue(row.Params[0].B)
			}
			pcs = append(pcs, pc)
		}
		return pcs
	}) {
		out.Params = append(out.Params, part...)
	}
	return out, nil
}

// LibraryMatcher compiles a query of the Models view over the per-section
// rows of a library result, as the Models view applies it (without a
// status clause only unwaived differences match): nvn compare --view and
// the exports use it.
func LibraryMatcher(res *compare.Result, pool *parallel.Pool) func(q string) (func(int) bool, error) {
	return func(q string) (func(int) bool, error) {
		v := newLibView(res, pool)
		n, perr := query.Parse(q)
		if perr != nil {
			return nil, perr
		}
		if errs := query.Check(n, v.flat.schema); len(errs) > 0 {
			return nil, &errs[0]
		}
		p, err := v.flat.compile(n, true)
		if err != nil {
			return nil, err
		}
		return func(i int) bool { return p(i) }, nil
	}
}

// values lists the distinct values of a text field of the Models view
// (completion), sorted, at most 2,000.
func (v *libView) values(field string) []string {
	set := map[string]bool{}
	for k := range v.res.Rows {
		row := &v.res.Rows[k]
		switch field {
		case "has", "changed":
			for _, p := range row.Params {
				set[strings.ToLower(p.Name)] = true
			}
		case "section":
			set[row.SectionA], set[row.SectionB] = true, true
		case "name":
			set[row.Name] = true
		case "family":
			set[row.Family] = true
		case "mtype":
			set[row.TypeA], set[row.TypeB] = true, true
		}
	}
	delete(set, "")
	out := make([]string, 0, len(set))
	for x := range set {
		out = append(out, x)
	}
	sort.Strings(out)
	if len(out) > 2000 {
		out = out[:2000]
	}
	return out
}

// markLibrary creates waivers for a library row (Mark as expected,
// specs/comparison/waivers.md#library-targets): in the row's section, a
// value-locked waiver per differing card parameter of a model (or for
// req.Param only), a value-locked waiver for a section parameter, else
// one waiver for the row.
func (s *Session) markLibrary(r *run, req api.MarkExpectedRequest) (api.WaiverList, error) {
	r.mu.RLock()
	if r.lib == nil {
		r.mu.RUnlock()
		return api.WaiverList{}, errorf(409, "API-E-CONFLICT", "run %s is a netlist comparison", r.id)
	}
	rows := r.res.Library.Rows
	if req.Row < 0 || req.Row >= len(rows) {
		r.mu.RUnlock()
		return api.WaiverList{}, errorf(404, "API-E-NOT-FOUND", "no library row %d", req.Row)
	}
	row := rows[req.Row]
	path := r.waivers.path
	r.mu.RUnlock()
	// Card parameters are waived one by one on a model pair that differs
	// by its parameters only; other rows are waived whole.
	perParam := row.Kind == library.KindModel && row.UnderlyingStatus == diff.Mismatch && !row.Structural && len(row.Changed) > 0
	switch {
	case path == "":
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVER-FILE", "no waiver file: choose one in the waivers panel")
	case row.Waived:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "this row is already marked as expected")
	case row.UnderlyingStatus == diff.Identical:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "this row is identical: there is nothing to mark")
	case req.Param != "" && !perParam:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED",
			"a parameter is marked as expected only on a model whose card parameters differ: mark the whole row instead")
	case req.Param != "" && !containsFold(row.Changed, req.Param):
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "parameter %s does not differ in this row", req.Param)
	}
	t := &waiver.Target{Kind: row.Kind, Section: orSection(&row), Name: row.Name}
	if row.Kind == library.KindSection {
		t.Name = ""
	}
	if row.Kind == library.KindModel && row.Family != "" {
		for _, d := range rangeDims(row.Bounds()) {
			for _, k := range d {
				x := row.Bounds()[k]
				if strings.HasSuffix(k, "min") && x == 0 || math.IsInf(x, 1) {
					continue
				}
				t.Range = append(t.Range, [2]string{k, strconv.FormatFloat(x, 'g', -1, 64)})
			}
		}
		if strings.Contains(row.Range, " #") {
			t.Ordinal = row.Ordinal
		}
	}
	if row.Kind == library.KindEncrypted {
		t.Ordinal = row.Ordinal
	}
	created := s.cfg.Now().Format("2006-01-02")
	reason := strings.TrimSpace(req.Reason)
	expect := func(name string) *waiver.Expect {
		for _, p := range row.Params {
			if strings.EqualFold(p.Name, name) {
				return &waiver.Expect{A: waiver.ExpectText(p.A), B: waiver.ExpectText(p.B)}
			}
		}
		return &waiver.Expect{}
	}
	s.waiverMu.Lock()
	defer s.waiverMu.Unlock()
	f, err := waiver.Load(path)
	if err != nil {
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVER-FILE", "%v", err)
	}
	// The parameters already covered by a waiver applied to the row, so
	// that marking again adds no duplicate.
	var waived []string
	for _, id := range row.WaivedBy {
		if w := f.Get(id); w != nil && w.Param != "" {
			waived = append(waived, w.Param)
		}
	}
	var ws []waiver.Waiver
	switch {
	case row.Kind == library.KindParam && len(row.Params) > 0:
		ws = append(ws, waiver.Waiver{Target: t, Expect: expect(row.Params[0].Name), Reason: reason, Created: created})
	case perParam:
		params := []string{}
		for _, p := range row.Changed {
			if (req.Param == "" || strings.EqualFold(p, req.Param)) && !containsFold(waived, p) {
				params = append(params, p)
			}
		}
		if len(params) == 0 {
			return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "already marked as expected")
		}
		for _, p := range params {
			ws = append(ws, waiver.Waiver{Target: t, Param: p, Expect: expect(p), Reason: reason, Created: created})
		}
	default:
		ws = append(ws, waiver.Waiver{Target: t, Reason: reason, Created: created})
	}
	if _, err := f.Add(ws...); err != nil {
		return api.WaiverList{}, errorf(500, "CMP-E-WAIVER-FILE", "cannot write %s: %v", path, err)
	}
	s.rewaive(path)
	return s.Waivers(r.id)
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// SideSettings lists the simulator options and global parameters of a loaded
// side (GET /sides/{a|b}/settings), as nvn parse --settings --json does
// (REQ-CLI-031).
func (s *Session) SideSettings(letter string, q ir.SettingsQuery) (*ir.SettingsDoc, error) {
	i, err := sideIndex(letter)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	sd := s.sides[i]
	nl := sd.nl
	loaded := sd.st.State == api.SideLoaded && nl != nil
	s.mu.Unlock()
	if !loaded {
		return nil, errorf(409, "API-E-CONFLICT", "side %s is not loaded", strings.ToUpper(letter))
	}
	return nl.Settings(q), nil
}
