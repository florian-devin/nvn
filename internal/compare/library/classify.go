package library

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/reduce"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/units"
)

// Param is the comparison of one parameter of a library row: its values
// (diff.Param), the expressions they were written with, and whether the
// expression changed while the value did not.
type Param struct {
	diff.Param
	ExprA       string `json:"expr_a,omitempty"`
	ExprB       string `json:"expr_b,omitempty"`
	ExprChanged bool   `json:"expr_changed,omitempty"`
}

// SectionCounts are the counts of a section row.
type SectionCounts struct {
	ModelsA       int `json:"models_a"`
	ModelsB       int `json:"models_b"`
	ParamsA       int `json:"params_a"`
	ParamsB       int `json:"params_b"`
	ParamsChanged int `json:"params_changed"`
	SubcktsA      int `json:"subckts_a"`
	SubcktsB      int `json:"subckts_b"`
	// Differences counts the items of the pair that differ, waived
	// items aside.
	Differences int `json:"differences"`
}

// Row is a row of a library result
// (specs/comparison/model-libraries.md#rows-statuses-and-summary).
type Row struct {
	// ID is derived from the kind and key: stable between runs.
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	SectionA string `json:"section_a,omitempty"`
	SectionB string `json:"section_b,omitempty"`
	// Name is the section, parameter, model or family name; for a bin,
	// its family.
	Name  string `json:"name"`
	NameA string `json:"name_a,omitempty"`
	NameB string `json:"name_b,omitempty"`
	// Family, Range and Ordinal key a bin; RangeA and RangeB are the
	// ranges each side writes.
	Family  string `json:"family,omitempty"`
	Range   string `json:"range,omitempty"`
	RangeA  string `json:"range_a,omitempty"`
	RangeB  string `json:"range_b,omitempty"`
	Ordinal int    `json:"ordinal,omitempty"`

	Status           string `json:"status"`
	UnderlyingStatus string `json:"underlying_status"`
	// TypeA and TypeB are the raw model types, DevA and DevB the device
	// kinds.
	TypeA       string         `json:"type_a,omitempty"`
	TypeB       string         `json:"type_b,omitempty"`
	DevA        ir.DeviceKind  `json:"device_a,omitempty"`
	DevB        ir.DeviceKind  `json:"device_b,omitempty"`
	Structural  bool           `json:"structural,omitempty"`
	ExprChanged bool           `json:"expr_changed,omitempty"`
	Changed     []string       `json:"changed,omitempty"`
	DeltaMax    float64        `json:"delta_max"`
	Summary     string         `json:"summary"`
	Params      []Param        `json:"params,omitempty"`
	Coverage    *Coverage      `json:"coverage,omitempty"`
	Counts      *SectionCounts `json:"counts,omitempty"`
	// Cell details a subckt row; SHA256A and SHA256B are the digests of
	// an encrypted or ahdl row.
	Cell     *CellCounts `json:"cell,omitempty"`
	SHA256A  string      `json:"sha256_a,omitempty"`
	SHA256B  string      `json:"sha256_b,omitempty"`
	SourceA  string      `json:"source_a,omitempty"`
	SourceB  string      `json:"source_b,omitempty"`
	Waived   bool        `json:"waived,omitempty"`
	WaivedBy []string    `json:"waived_by,omitempty"`

	// pair is the index of the row's section pair; bounds the canonical
	// range of a bin, by range parameter name (waiver targets).
	pair   int
	bounds map[string]float64
	// scalm is the scalm of the section of each side (0: none).
	scalm [2]float64
}

// Pair is the index of the row's section pair.
func (r *Row) Pair() int { return r.pair }

// Bounds returns the canonical range of a bin row by range parameter
// name (lmin, lmax, …): its family's dimensions only.
func (r *Row) Bounds() map[string]float64 { return r.bounds }

// MatchesRange reports whether bounds written as on a card (a waiver
// range) name the range of a bin row. They are taken as binBox takes card
// bounds: a missing bound is its default (0, or unbounded), L and W bounds
// are scaled by the scalm of either side's section (or taken as written)
// and an L or W upper bound of 1 m or more is unbounded; then every bound
// must be equal under the bin-pairing rule of REQ-CMP-085.
func (r *Row) MatchesRange(bounds map[string]float64) bool {
	if r.bounds == nil {
		return false
	}
	for _, s := range []float64{1, r.scalm[0], r.scalm[1]} {
		if s > 0 && r.matchesRange(bounds, s) {
			return true
		}
	}
	return false
}

func (r *Row) matchesRange(bounds map[string]float64, scalm float64) bool {
	get := func(m map[string]float64, k string, written bool) float64 {
		x, ok := m[k]
		if !ok {
			if strings.HasSuffix(k, "max") {
				return math.Inf(1)
			}
			return 0
		}
		if written && lwBound(k) {
			x *= scalm
			if strings.HasSuffix(k, "max") && x >= 1 {
				return math.Inf(1)
			}
		}
		return x
	}
	for k := range bounds {
		if _, ok := r.bounds[k]; !ok && bounds[k] != get(nil, k, false) {
			return false
		}
	}
	for k := range r.bounds {
		x, y := r.bounds[k], get(bounds, k, true)
		if x == 0 || y == 0 || math.IsInf(x, 0) || math.IsInf(y, 0) {
			if x != y {
				return false
			}
		} else if !near(x, y) {
			return false
		}
	}
	return true
}

// lwBound reports whether a range parameter bounds L or W.
func lwBound(name string) bool {
	return name == "lmin" || name == "lmax" || name == "wmin" || name == "wmax"
}

// Counts counts rows by status.
type Counts struct {
	Identical int `json:"identical"`
	Mismatch  int `json:"mismatch"`
	AOnly     int `json:"a_only"`
	BOnly     int `json:"b_only"`
	Waived    int `json:"waived"`
}

func (c *Counts) add(status string) {
	switch status {
	case diff.Identical:
		c.Identical++
	case diff.Mismatch:
		c.Mismatch++
	case diff.AOnly:
		c.AOnly++
	case diff.BOnly:
		c.BOnly++
	case diff.Waived:
		c.Waived++
	}
}

// Summary is the summary of a library result.
type Summary struct {
	Sections  Counts `json:"sections"`
	Params    Counts `json:"params"`
	Models    Counts `json:"models"`
	Families  Counts `json:"families"`
	Subckts   Counts `json:"subckts"`
	Encrypted Counts `json:"encrypted"`
	AHDL      Counts `json:"ahdl"`
	// Structural counts the model pairs whose type, level or version
	// differs; ReBinned the family pairs whose bins differ and Coverage
	// those whose coverage differs (waived rows aside).
	Structural int `json:"structural"`
	ReBinned   int `json:"rebinned"`
	Coverage   int `json:"coverage"`
	// Differences counts the item rows (sections aside) that differ,
	// waived rows aside; Topology counts those that --fail-on topology
	// selects: one-sided rows, structural and coverage changes, and
	// subcircuit pairs whose topology differs.
	Differences int `json:"differences"`
	Topology    int `json:"topology"`
}

// Result is the library part of a comparison result.
type Result struct {
	SectionsA []string `json:"sections_a"`
	SectionsB []string `json:"sections_b"`
	Summary   Summary  `json:"summary"`
	Rows      []Row    `json:"rows"`
	// fold is the name-case rule the comparison used; foldSet says it is
	// known (not for a result read back from JSON).
	fold, foldSet bool
}

// Fold returns the name-case rule of the comparison (true: case ignored)
// and whether it is known.
func (r *Result) Fold() (fold, known bool) { return r.fold, r.foldSet }

// Classification are the options that classify the stored pairs.
type Classification struct {
	Diff          *diff.Options
	ModelDefaults []ModelDefaults
	// Cells are the compared cell pairs of each section pair, in
	// SectionPairs order (REQ-CMP-087); nil gives no subckt rows.
	Cells [][]Cell
}

// rowShard is the number of items per classification task, fixed so that
// results do not depend on the number of workers (REQ-CMP-089).
const rowShard = 256

type job struct {
	pair    int
	section bool
	param   [2]*value
	model   *modelPair
	fam     *familyPair
	cell    *Cell
	enc     *encPair
	ahdl    *ahdlPair
}

// Classify compares the stored pairs and builds the rows, in row order:
// by section pair, then kind, then key.
func (c *Compare) Classify(o Classification) *Result {
	r := &Result{SectionsA: []string{}, SectionsB: []string{}, Rows: []Row{}, fold: c.fold, foldSet: true}
	for _, s := range c.A.Sections {
		r.SectionsA = append(r.SectionsA, s.Name)
	}
	for _, s := range c.B.Sections {
		r.SectionsB = append(r.SectionsB, s.Name)
	}
	var jobs []job
	starts := make([]int, len(c.pairs))
	for i, p := range c.pairs {
		starts[i] = len(jobs)
		jobs = append(jobs, job{pair: i, section: true})
		for _, x := range p.params {
			jobs = append(jobs, job{pair: i, param: x})
		}
		for _, m := range p.models {
			jobs = append(jobs, job{pair: i, model: m})
		}
		for _, f := range p.families {
			jobs = append(jobs, job{pair: i, fam: f})
		}
		if p.a != nil && p.b != nil && i < len(o.Cells) {
			cells := o.Cells[i]
			sort.SliceStable(cells, func(x, y int) bool { return c.cellKey(&cells[x]) < c.cellKey(&cells[y]) })
			for k := range cells {
				jobs = append(jobs, job{pair: i, cell: &cells[k]})
			}
		}
		for k := range p.enc {
			jobs = append(jobs, job{pair: i, enc: &p.enc[k]})
		}
		for k := range p.ahdl {
			jobs = append(jobs, job{pair: i, ahdl: &p.ahdl[k]})
		}
	}
	rows := make([]Row, len(jobs))
	pool := c.pool
	if pool == nil {
		pool = parallel.New(1)
	}
	shards := parallel.Shards(len(jobs), rowShard)
	pool.For(len(shards), func(si int) {
		for k := shards[si][0]; k < shards[si][1]; k++ {
			j := jobs[k]
			p := c.pairs[j.pair]
			var row Row
			switch {
			case j.section:
				row = c.sectionRow(p)
			case j.param[0] != nil || j.param[1] != nil:
				row = c.paramRow(p, j.param, o)
			case j.model != nil:
				row = c.modelRow(p, j.model, o)
			case j.fam != nil:
				row = c.familyRow(p, j.fam)
			case j.cell != nil:
				row = c.subcktRow(p, j.cell)
			case j.enc != nil:
				row = c.encryptedRow(p, *j.enc)
			default:
				row = c.ahdlRow(p, *j.ahdl)
			}
			row.pair = j.pair
			row.SectionA, row.SectionB = sectionName(p.a), sectionName(p.b)
			row.UnderlyingStatus = row.Status
			rows[k] = row
		}
	})
	r.Rows = rows
	r.Recount()
	return r
}

// sectionKey is the key of a section pair: the A section, else the B one.
func (c *Compare) sectionKey(p *pair) string {
	if p.a != nil {
		return p.a.key
	}
	return p.b.key
}

func (c *Compare) id(p *pair, kind, key string) string {
	if kind == KindSection {
		return kind + ":" + c.sectionKey(p)
	}
	return kind + ":" + c.sectionKey(p) + ":" + key
}

// cellKey is the key of a cell pair: its A name, else its B name.
func (c *Compare) cellKey(x *Cell) string {
	if x.A != "" {
		return nameKey(x.A, c.fold)
	}
	return nameKey(x.B, c.fold)
}

func (c *Compare) sectionRow(p *pair) Row {
	row := Row{Kind: KindSection, ID: c.id(p, KindSection, ""), Counts: &SectionCounts{}}
	if p.a != nil {
		row.Name = p.a.name
		row.NameA = p.a.name
		row.Counts.ModelsA, row.Counts.ParamsA = len(p.a.models), len(p.a.params)
		row.Counts.SubcktsA = len(p.a.s.Netlist.Subckts)
		if p.a.s.Loc != nil {
			row.SourceA = srcText(p.a.s.Netlist, *p.a.s.Loc)
		}
	}
	if p.b != nil {
		if row.Name == "" {
			row.Name = p.b.name
		}
		row.NameB = p.b.name
		row.Counts.ModelsB, row.Counts.ParamsB = len(p.b.models), len(p.b.params)
		row.Counts.SubcktsB = len(p.b.s.Netlist.Subckts)
		if p.b.s.Loc != nil {
			row.SourceB = srcText(p.b.s.Netlist, *p.b.s.Loc)
		}
	}
	switch {
	case p.b == nil:
		row.Status = diff.AOnly
		row.Summary = fmt.Sprintf("Not found in B (%s, %s)", plural(row.Counts.ModelsA, "model"), plural(row.Counts.ParamsA, "parameter"))
	case p.a == nil:
		row.Status = diff.BOnly
		row.Summary = fmt.Sprintf("Not found in A (%s, %s)", plural(row.Counts.ModelsB, "model"), plural(row.Counts.ParamsB, "parameter"))
	default:
		row.Status = diff.Identical // set from the items by Recount
	}
	return row
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// exprText is the normalised expression of a value, "" for a number.
func exprText(v ir.Value) string {
	if v.Expr == nil {
		return ""
	}
	return v.Expr.Text()
}

// compareParam compares one parameter.
func compareParam(o *diff.Options, name string, a, b *value, ignored bool, def *float64) Param {
	p := Param{Param: diff.Param{Name: name, Ignored: ignored}}
	var va, vb ir.Value
	if a != nil {
		va = a.V
		p.A, p.ExprA = diff.Value(va), exprText(va)
	}
	if b != nil {
		vb = b.V
		p.B, p.ExprB = diff.Value(vb), exprText(vb)
	}
	if a == nil && b == nil {
		return p
	}
	oka, okb := a != nil, b != nil
	if (!oka || !okb) && def != nil {
		p.Default = true
		if !oka {
			va, oka = ir.Value{Num: *def, IsNum: true}, true
		} else {
			vb, okb = ir.Value{Num: *def, IsNum: true}, true
		}
	}
	o.CompareValues(&p.Param, va, vb, oka, okb)
	if p.Equal && a != nil && b != nil && (va.Expr != nil || vb.Expr != nil) && reduce.Text(va) != reduce.Text(vb) {
		p.ExprChanged = true
	}
	return p
}

// fill sets the derived fields of a compared row from its parameters:
// changed (structural fields first), delta_max, expr_changed, summary
// and status.
func fill(row *Row, nStructural int) {
	type ch struct {
		name string
		d    float64
		i    int
	}
	var chs []ch
	for i, p := range row.Params {
		if p.Ignored {
			continue
		}
		if p.Delta != nil && !p.New && i >= nStructural {
			row.DeltaMax = math.Max(row.DeltaMax, math.Abs(*p.Delta))
		}
		if p.ExprChanged {
			row.ExprChanged = true
		}
		if !p.Equal {
			row.Changed = append(row.Changed, p.Name)
			// Structural fields first, then by decreasing |Δ|.
			d := math.Inf(1)
			if i >= nStructural {
				d = math.MaxFloat64
				if p.Delta != nil && !p.New {
					d = math.Abs(*p.Delta)
				}
			}
			chs = append(chs, ch{p.Name, d, i})
			if i < nStructural {
				row.Structural = true
			}
		}
	}
	if len(row.Changed) == 0 {
		row.Status = diff.Identical
		return
	}
	row.Status = diff.Mismatch
	sort.SliceStable(chs, func(i, j int) bool { return chs[i].d > chs[j].d })
	var parts []string
	for i, x := range chs {
		if i == 2 {
			parts = append(parts, fmt.Sprintf("+%d more", len(chs)-2))
			break
		}
		p := row.Params[x.i]
		parts = append(parts, fmt.Sprintf("%s %s → %s", p.Name, show(p.A), show(p.B)))
	}
	row.Summary = strings.Join(parts, ", ")
}

// show writes a value for a summary.
func show(v any) string {
	switch x := v.(type) {
	case float64:
		a := math.Abs(x)
		if a != 0 && (a < 1e-3 || a >= 1e4) {
			return units.Format(x)
		}
		return strconv.FormatFloat(x, 'g', 6, 64)
	case string:
		return x
	}
	return "—"
}

func (c *Compare) paramRow(p *pair, x [2]*value, o Classification) Row {
	v := x[0]
	if v == nil {
		v = x[1]
	}
	row := Row{Kind: KindParam, Name: v.Name, ID: c.id(p, KindParam, nameKey(v.Name, c.fold))}
	if x[0] != nil {
		row.NameA, row.SourceA = x[0].Name, srcText(p.a.s.Netlist, x[0].Loc)
	}
	if x[1] != nil {
		row.NameB, row.SourceB = x[1].Name, srcText(p.b.s.Netlist, x[1].Loc)
	}
	row.Params = []Param{compareParam(o.Diff, strings.ToLower(v.Name), x[0], x[1], false, nil)}
	switch {
	case x[1] == nil:
		row.Status, row.Summary = diff.AOnly, "Not found in B"
	case x[0] == nil:
		row.Status, row.Summary = diff.BOnly, "Not found in A"
	default:
		fill(&row, 0)
	}
	return row
}

// levelEngines are the HSPICE level numbers of MOS model families, so
// that nmos level=54 compares with Spectre bsim4.
var levelEngines = map[int]string{49: "bsim3v3", 53: "bsim3v3", 54: "bsim4", 72: "bsimcmg"}

// engine returns the model family of a card and whether its level was
// used to find it.
func engine(m *model) (string, bool) {
	t := strings.ToLower(m.m.Type)
	if m.m.Spectre {
		if t == "bsim3" {
			return "bsim3v3", false
		}
		return t, false
	}
	if (t == "nmos" || t == "pmos") && m.level != nil && m.level.IsNum {
		if e, ok := levelEngines[int(m.level.Num)]; ok && float64(int(m.level.Num)) == m.level.Num {
			return e, true
		}
	}
	return "", false
}

// structuralParams compares the structural fields of a model pair: type
// (device kind and model family), level and version.
func structuralParams(a, b *model) []Param {
	var out []Param
	ea, ca := engine(a)
	eb, cb := engine(b)
	ta, tb := a.m.Type, b.m.Type
	same := a.m.Kind == b.m.Kind && (strings.EqualFold(ta, tb) || ea != "" && ea == eb)
	if strings.EqualFold(ta, tb) && a.m.Kind != b.m.Kind {
		ta += " (" + string(a.m.Kind) + ")"
		tb += " (" + string(b.m.Kind) + ")"
	}
	out = append(out, Param{Param: diff.Param{Name: "type", A: ta, B: tb, Equal: same}})
	cmp := func(name string, x, y *ir.Value, skipX, skipY bool) {
		if x == nil && y == nil || x == nil && skipY || y == nil && skipX {
			return
		}
		p := Param{Param: diff.Param{Name: name}}
		if x != nil {
			p.A = diff.Value(*x)
		}
		if y != nil {
			p.B = diff.Value(*y)
		}
		switch {
		case x == nil || y == nil:
		case x.IsNum && y.IsNum:
			p.Equal = x.Num == y.Num
		default:
			p.Equal = reduce.Text(*x) == reduce.Text(*y)
		}
		out = append(out, p)
	}
	cmp("level", a.level, b.level, ca, cb)
	cmp("version", a.version, b.version, false, false)
	return out
}

// modelDefault returns the model_param_defaults value of a parameter for
// a model or its family.
func modelDefault(defs []ModelDefaults, name string, models ...string) *float64 {
	for _, d := range defs {
		for _, m := range models {
			if m == "" {
				continue
			}
			if ok, _ := path.Match(strings.ToLower(d.Model), strings.ToLower(m)); !ok {
				continue
			}
			for k, v := range d.Params {
				if strings.EqualFold(k, name) {
					x := v
					return &x
				}
			}
		}
	}
	return nil
}

func (c *Compare) modelRow(p *pair, mp *modelPair, o Classification) Row {
	row := Row{Kind: KindModel, Name: mp.name()}
	key := nameKey(row.Name, c.fold)
	if mp.fam != nil {
		row.Family = mp.fam.name
		row.Range = mp.box.text(mp.fam.dims)
		row.RangeA, row.RangeB = mp.rangeA, mp.rangeB
		row.Ordinal = mp.ordinal
		key += "@" + mp.box.key(mp.fam.dims) + "#" + strconv.Itoa(mp.ordinal)
		row.bounds = map[string]float64{}
		if p.a != nil {
			row.scalm[0] = p.a.scalm
		}
		if p.b != nil {
			row.scalm[1] = p.b.scalm
		}
		for i, d := range mp.fam.dims {
			row.bounds[d.min], row.bounds[d.max] = mp.box.lo[i], mp.box.hi[i]
		}
	}
	row.ID = c.id(p, KindModel, key)
	var paramsA, paramsB []value
	names := []string{row.Name, row.Family}
	if mp.a != nil {
		row.NameA, row.TypeA, row.DevA, row.SourceA = mp.a.name, mp.a.m.Type, mp.a.m.Kind, mp.a.src
		names = append(names, mp.a.name)
		paramsA = mp.a.values()
		if mp.fam != nil {
			paramsA = cardParams(mp.a, mp.fam.dims)
		}
	}
	if mp.b != nil {
		row.NameB, row.TypeB, row.DevB, row.SourceB = mp.b.name, mp.b.m.Type, mp.b.m.Kind, mp.b.src
		names = append(names, mp.b.name)
		paramsB = mp.b.values()
		if mp.fam != nil {
			paramsB = cardParams(mp.b, mp.fam.dims)
		}
	}
	var nStructural int
	row.Params, nStructural = compareCards(mp.a != nil && mp.b != nil, mp.a, mp.b, paramsA, paramsB, names, o)
	switch {
	case mp.b == nil:
		row.Status, row.Summary = diff.AOnly, "Not found in B"
	case mp.a == nil:
		row.Status, row.Summary = diff.BOnly, "Not found in A"
	default:
		fill(&row, nStructural)
	}
	if mp.fam != nil && mp.showOrdinal {
		row.Range += fmt.Sprintf(" #%d", mp.ordinal)
	}
	return row
}

func (c *Compare) familyRow(p *pair, fp *familyPair) Row {
	row := Row{Kind: KindFamily, Name: fp.name, Family: fp.name, ID: c.id(p, KindFamily, nameKey(fp.name, c.fold))}
	cov := fp.cov
	row.Coverage = &cov
	if len(fp.a) > 0 {
		row.NameA, row.SourceA = fp.a[0].familyName, fp.a[0].src
	}
	if len(fp.b) > 0 {
		row.NameB, row.SourceB = fp.b[0].familyName, fp.b[0].src
	}
	switch {
	case len(fp.b) == 0:
		row.Status, row.Summary = diff.AOnly, fmt.Sprintf("Not found in B (%s)", plural(len(fp.a), "bin"))
	case len(fp.a) == 0:
		row.Status, row.Summary = diff.BOnly, fmt.Sprintf("Not found in A (%s)", plural(len(fp.b), "bin"))
	case !fp.same:
		row.Status, row.Changed = diff.Mismatch, []string{"coverage"}
		row.Summary = fmt.Sprintf("coverage differs: %s only in A, %s only in B", plural(areaCount(cov.OnlyA), "area"), plural(areaCount(cov.OnlyB), "area"))
	case fp.reBinned:
		row.Status = diff.Identical
		row.Summary = fmt.Sprintf("re-binned: %d → %d bins", len(fp.a), len(fp.b))
	default:
		row.Status = diff.Identical
	}
	return row
}

// areaCount counts the areas of a list, its "… N more" line included.
func areaCount(list []string) int {
	n := len(list)
	if n > 0 {
		var extra int
		if _, err := fmt.Sscanf(list[n-1], "… %d more", &extra); err == nil {
			return n - 1 + extra
		}
	}
	return n
}

// Recount sets the status of every section pair row from its items and
// recomputes the summary, after classification or waivers. A section
// pair differs when any of its items differs; when every differing item
// is waived it is waived.
func (r *Result) Recount() {
	var s Summary
	type acc struct{ diffs, waived, params int }
	per := map[int]*acc{}
	for i := range r.Rows {
		row := &r.Rows[i]
		if row.Kind == KindSection {
			continue
		}
		a := per[row.pair]
		if a == nil {
			a = &acc{}
			per[row.pair] = a
		}
		switch row.Status {
		case diff.Identical:
		case diff.Waived:
			a.waived++
		default:
			a.diffs++
			if row.Kind == KindParam {
				a.params++
			}
		}
	}
	for i := range r.Rows {
		row := &r.Rows[i]
		if row.Kind != KindSection {
			continue
		}
		a := per[row.pair]
		if a == nil {
			a = &acc{}
		}
		row.Counts.Differences, row.Counts.ParamsChanged = a.diffs, a.params
		if row.UnderlyingStatus == diff.AOnly || row.UnderlyingStatus == diff.BOnly {
			continue
		}
		if row.Waived {
			// Waived as a whole by a section waiver.
			row.UnderlyingStatus = diff.Mismatch
			if a.diffs+a.waived == 0 {
				row.UnderlyingStatus = diff.Identical
			}
			continue
		}
		switch {
		case a.diffs > 0:
			row.Status, row.UnderlyingStatus = diff.Mismatch, diff.Mismatch
			row.Summary = plural(a.diffs, "difference")
		case a.waived > 0:
			row.Status, row.UnderlyingStatus = diff.Waived, diff.Mismatch
			row.Summary = plural(a.waived, "waived difference")
		default:
			row.Status, row.UnderlyingStatus, row.Summary = diff.Identical, diff.Identical, ""
		}
	}
	for i := range r.Rows {
		row := &r.Rows[i]
		live := row.Status != diff.Identical && row.Status != diff.Waived
		switch row.Kind {
		case KindSection:
			s.Sections.add(row.Status)
		case KindParam:
			s.Params.add(row.Status)
		case KindModel:
			s.Models.add(row.Status)
			if live && row.Structural {
				s.Structural++
			}
		case KindFamily:
			s.Families.add(row.Status)
			if row.Coverage != nil && row.Coverage.BinsA > 0 && row.Coverage.BinsB > 0 {
				if row.Coverage.ReBinned && !row.Waived {
					s.ReBinned++
				}
				if live {
					s.Coverage++
				}
			}
		case KindSubckt:
			s.Subckts.add(row.Status)
		case KindEncrypted:
			s.Encrypted.add(row.Status)
		case KindAHDL:
			s.AHDL.add(row.Status)
		}
		if !live {
			continue
		}
		if row.Kind != KindSection {
			s.Differences++
		}
		if row.Status == diff.AOnly || row.Status == diff.BOnly || row.Kind == KindModel && row.Structural || row.Kind == KindFamily ||
			row.Kind == KindSubckt && row.Cell != nil && row.Cell.Topology {
			s.Topology++
		}
	}
	r.Summary = s
}

// GroupRow is an item across sections: kind and key without the section
// (specs/comparison/model-libraries.md#rows-statuses-and-summary).
type GroupRow struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Range  string `json:"range,omitempty"`
	Status string `json:"status"`
	// Sections are the sections where the item's row is not identical
	// (waived rows included).
	Sections []string `json:"sections"`
	// Rows are the indexes of the per-section rows.
	Rows []int `json:"rows"`
}

// Group groups the item rows across sections: one row per item, with
// the worst status of its rows (mismatch, a-only, b-only, waived,
// identical; a-only in some sections and b-only in others is mismatch).
// Section rows are not grouped. Groups are in the order of their first
// row.
func (r *Result) Group() []GroupRow {
	var out []GroupRow
	at := map[string]int{}
	for i := range r.Rows {
		row := &r.Rows[i]
		if row.Kind == KindSection {
			continue
		}
		k := row.ID[strings.IndexByte(row.ID, ':')+1:]
		k = row.Kind + ":" + k[strings.IndexByte(k, ':')+1:]
		g, ok := at[k]
		if !ok {
			g = len(out)
			at[k] = g
			out = append(out, GroupRow{Kind: row.Kind, Name: row.Name, Range: row.Range, Status: row.Status, Sections: []string{}})
		}
		gr := &out[g]
		gr.Rows = append(gr.Rows, i)
		st := row.Status
		if gr.Status == diff.AOnly && st == diff.BOnly || gr.Status == diff.BOnly && st == diff.AOnly {
			gr.Status = diff.Mismatch
		} else if statusRank[st] < statusRank[gr.Status] {
			gr.Status = st
		}
		if st != diff.Identical {
			sec := row.SectionA
			if sec == "" {
				sec = row.SectionB
			}
			gr.Sections = append(gr.Sections, sec)
		}
	}
	return out
}

// compareCards compares two cards: the structural fields when both are
// given (pair), then the union of the card parameters paramsA and
// paramsB (in name order), in name order. It returns the parameters and
// the number of structural ones, which come first.
func compareCards(pair bool, a, b *model, paramsA, paramsB []value, names []string, o Classification) ([]Param, int) {
	var out []Param
	if pair {
		out = structuralParams(a, b)
	}
	nStructural := len(out)
	i, j := 0, 0
	for i < len(paramsA) || j < len(paramsB) {
		var x, y *value
		switch {
		case j >= len(paramsB) || i < len(paramsA) && paramsA[i].Name < paramsB[j].Name:
			x = &paramsA[i]
			i++
		case i >= len(paramsA) || paramsB[j].Name < paramsA[i].Name:
			y = &paramsB[j]
			j++
		default:
			x, y = &paramsA[i], &paramsB[j]
			i++
			j++
		}
		name := x
		if name == nil {
			name = y
		}
		var def *float64
		if pair && (x == nil || y == nil) {
			def = modelDefault(o.ModelDefaults, name.Name, names...)
		}
		out = append(out, compareParam(o.Diff, name.Name, x, y, o.Diff.Ignored(name.Name, names...), def))
	}
	return out, nStructural
}
