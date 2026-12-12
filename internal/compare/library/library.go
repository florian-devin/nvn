// Package library compares two SPICE model libraries section by section
// (specs/comparison/model-libraries.md): sections paired by name and
// section_map, section parameters and model cards evaluated in their
// section and compared by value, bins paired by range and the coverage
// of every bin family compared as an area.
//
// Run reads and pairs; Classify compares the stored pairs with the
// classification options and can run again when they change, without
// re-reading or re-pairing (REQ-CMP-002).
package library

import (
	"fmt"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// Row kinds, in row order within a section pair.
const (
	KindSection = "section"
	KindParam   = "param"
	KindModel   = "model"
	KindFamily  = "family"
)

var kindOrder = map[string]int{KindSection: 0, KindParam: 1, KindModel: 2, KindFamily: 3}

// ModelDefaults are the default values of card parameters for the models
// or families matching a glob (model_param_defaults).
type ModelDefaults struct {
	Model  string             `json:"model"`
	Params map[string]float64 `json:"params"`
}

// Options are the options of a library comparison.
type Options struct {
	// Fold ignores case in names (name_case).
	Fold bool
	// Sections limits the comparison to these A sections (empty = all).
	Sections []string
	// SectionMap pairs A section names with B section names.
	SectionMap map[string]string
	// ModelMap pairs A model or family names with B names.
	ModelMap       map[string]string
	BinRangeParams []string
	// SectionParams compares the global parameters of section pairs
	// (compare_section_params).
	SectionParams bool
	ModelDefaults []ModelDefaults
	Pool          *parallel.Pool
}

// Compare is a library comparison: both sides read, sections and items
// paired.
type Compare struct {
	A, B  *parse.Library
	Diags ir.Diags
	pairs []*pair
	fold  bool
	pool  *parallel.Pool
}

// pair is a section pair, or a section of one side.
type pair struct {
	a, b     *section
	params   [][2]*value
	models   []*modelPair
	families []*familyPair
}

// modelPair is a pair of models, or a model of one side; bins carry
// their family pair, range and ordinal.
type modelPair struct {
	a, b *model
	fam  *familyPair
	// box is the canonical range; rangeA and rangeB each side's own.
	box            box
	rangeA, rangeB string
	ordinal        int
	showOrdinal    bool
	paramsA        []value
	paramsB        []value
}

// familyPair is a pair of bin families, or a family of one side.
type familyPair struct {
	name     string
	dims     []dim
	a, b     []*model
	reBinned bool
	cov      Coverage
	same     bool
}

// Coverage compares the areas the bins of a family pair cover.
type Coverage struct {
	Dims  []string `json:"dims"`
	BinsA int      `json:"bins_a"`
	BinsB int      `json:"bins_b"`
	// OnlyA and OnlyB are the areas covered by one side only.
	OnlyA []string `json:"only_a,omitempty"`
	OnlyB []string `json:"only_b,omitempty"`
	// ReBinned is set when both sides have the family and its bins
	// differ.
	ReBinned bool `json:"rebinned,omitempty"`
	// NotComputed is set when the family has too many distinct bounds.
	NotComputed bool `json:"not_computed,omitempty"`
}

// Run reads the sections of both sides in their scopes and pairs
// sections, section parameters, models, bins and families.
func Run(a, b *parse.Library, o Options) *Compare {
	pool := o.Pool
	if pool == nil {
		pool = parallel.New(1)
	}
	c := &Compare{A: a, B: b, fold: o.Fold, pool: pool}
	ds, err := Dims(o.BinRangeParams)
	if err != nil {
		ds, _ = Dims(DefaultBinRangeParams)
	}
	var secs [2][]*section
	for i, lib := range []*parse.Library{a, b} {
		secs[i] = make([]*section, len(lib.Sections))
		pool.For(len(lib.Sections), func(k int) {
			secs[i][k] = readSection(lib, lib.Sections[k], k, o.Fold)
		})
	}
	c.pairs = c.pairSections(secs[0], secs[1], o)
	diags := make([]ir.Diags, len(c.pairs))
	pool.For(len(c.pairs), func(k int) {
		c.pairItems(c.pairs[k], o, ds, &diags[k])
	})
	// Diagnostics of the sections, then of the bins, each once: a file
	// read by several sections gives the same diagnostic in each.
	seen := map[string]bool{}
	add := func(side ir.Side, d ir.Diagnostic) {
		if d.Side == ir.SideNone {
			d.Side = side
		}
		k := fmt.Sprintf("%d|%s|%v|%s", d.Side, d.Code, d.Loc, d.Message)
		if d.Loc != nil {
			k = fmt.Sprintf("%d|%s|%s|%s", d.Side, d.Code, d.Loc.String(), d.Message)
		}
		if seen[k] {
			return
		}
		seen[k] = true
		c.Diags.Add(d)
	}
	for i, lib := range []*parse.Library{a, b} {
		side := ir.SideA + ir.Side(i)
		for _, d := range lib.Diags {
			add(side, d)
		}
		for _, s := range lib.Sections {
			for _, d := range s.Netlist.Diags {
				add(side, d)
			}
		}
	}
	for k := range diags {
		for _, d := range diags[k].List {
			add(d.Side, d)
		}
	}
	return c
}

// DefaultBinRangeParams is the default of bin_range_params.
var DefaultBinRangeParams = []string{"lmin", "lmax", "wmin", "wmax", "nfinmin", "nfinmax", "nfmin", "nfmax"}

// pairSections pairs the sections of both sides: through section_map,
// then by name; the implicit sections pair with each other by name too
// (REQ-CMP-082). Pairs are in A section order, B-only sections after.
func (c *Compare) pairSections(as, bs []*section, o Options) []*pair {
	key := func(s string) string { return nameKey(s, o.Fold) }
	byA, byB := map[string]*section{}, map[string]*section{}
	for _, s := range as {
		byA[s.key] = s
	}
	for _, s := range bs {
		byB[s.key] = s
	}
	partner := map[*section]*section{}
	taken := map[*section]bool{}
	mapped := map[*section]bool{}
	mapKeys := make([]string, 0, len(o.SectionMap))
	for k := range o.SectionMap {
		mapKeys = append(mapKeys, k)
	}
	sort.Strings(mapKeys)
	for _, k := range mapKeys {
		v := o.SectionMap[k]
		sa, sb := byA[key(k)], byB[key(v)]
		if sa == nil {
			c.Diags.Addf("LIB-W-SECTION-MAP", nil, "section_map: A defines no section %s (%s = %s)", k, k, v)
		}
		if sb == nil {
			c.Diags.Addf("LIB-W-SECTION-MAP", nil, "section_map: B defines no section %s (%s = %s)", v, k, v)
		}
		if sa != nil {
			mapped[sa] = true
		}
		if sb != nil {
			mapped[sb] = true
		}
		if sa == nil || sb == nil || partner[sa] != nil || taken[sb] {
			continue
		}
		partner[sa], taken[sb] = sb, true
	}
	for _, sa := range as {
		if partner[sa] != nil || mapped[sa] {
			continue
		}
		if sb := byB[sa.key]; sb != nil && !taken[sb] && !mapped[sb] {
			partner[sa], taken[sb] = sb, true
		}
	}
	keep := func(*section) bool { return true }
	if len(o.Sections) > 0 {
		want := map[string]bool{}
		for _, n := range o.Sections {
			want[key(n)] = true
			if byA[key(n)] == nil {
				c.Diags.Addf("LIB-W-SECTION", nil, "sections: A defines no section %s", n)
			}
		}
		keep = func(s *section) bool { return want[s.key] }
	}
	var out []*pair
	for _, sa := range as {
		if keep(sa) {
			out = append(out, &pair{a: sa, b: partner[sa]})
		}
	}
	if len(o.Sections) == 0 {
		for _, sb := range bs {
			if !taken[sb] {
				out = append(out, &pair{b: sb})
			}
		}
	}
	return out
}

// pairItems pairs the section parameters, models, bins and families of
// a section pair.
func (c *Compare) pairItems(p *pair, o Options, ds []dim, diags *ir.Diags) {
	if p.a == nil || p.b == nil {
		return
	}
	if o.SectionParams {
		keys := map[string]bool{}
		for k := range p.a.params {
			keys[k] = true
		}
		for k := range p.b.params {
			keys[k] = true
		}
		list := sortedKeys(keys)
		for _, k := range list {
			var x [2]*value
			if v, ok := p.a.params[k]; ok {
				x[0] = &v
			}
			if v, ok := p.b.params[k]; ok {
				x[1] = &v
			}
			p.params = append(p.params, x)
		}
	}
	mm := map[string]string{}
	for k, v := range o.ModelMap {
		mm[nameKey(k, o.Fold)] = nameKey(v, o.Fold)
	}
	target := func(k string) string {
		if v, ok := mm[k]; ok {
			return v
		}
		return k
	}
	// Models that are not bins, by name and model_map.
	var aKeys []string
	for k, m := range p.a.models {
		if m.family == "" {
			aKeys = append(aKeys, k)
		}
	}
	sort.Strings(aKeys)
	takenB := map[string]bool{}
	for _, k := range aKeys {
		mp := &modelPair{a: p.a.models[k]}
		if m := p.b.models[target(k)]; m != nil && m.family == "" && !takenB[m.key] {
			mp.b = m
			takenB[m.key] = true
		}
		p.models = append(p.models, mp)
	}
	var bKeys []string
	for k, m := range p.b.models {
		if m.family == "" && !takenB[k] {
			bKeys = append(bKeys, k)
		}
	}
	sort.Strings(bKeys)
	for _, k := range bKeys {
		p.models = append(p.models, &modelPair{b: p.b.models[k]})
	}
	// Families, by name and model_map, then their bins by range.
	famA := sortedKeys(keysOf(p.a.families))
	takenF := map[string]bool{}
	for _, k := range famA {
		fb := target(k)
		var bins []*model
		if bs, ok := p.b.families[fb]; ok && !takenF[fb] {
			bins = bs
			takenF[fb] = true
		}
		c.pairBins(p, p.a.families[k], bins, ds, diags)
	}
	for _, k := range sortedKeys(keysOf(p.b.families)) {
		if !takenF[k] {
			c.pairBins(p, nil, p.b.families[k], ds, diags)
		}
	}
	sort.SliceStable(p.models, func(i, j int) bool { return p.models[i].less(p.models[j], o.Fold) })
}

func keysOf[T any](m map[string]T) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// name is the row name of a model pair: the model name, or the family
// name of a bin.
func (mp *modelPair) name() string {
	m := mp.a
	if m == nil {
		m = mp.b
	}
	if mp.fam != nil {
		return mp.fam.name
	}
	return m.name
}

func (mp *modelPair) less(o *modelPair, fold bool) bool {
	x, y := nameKey(mp.name(), fold), nameKey(o.name(), fold)
	if x != y {
		return x < y
	}
	if (mp.fam == nil) != (o.fam == nil) {
		return mp.fam == nil
	}
	if mp.fam != nil {
		if mp.box.less(o.box) {
			return true
		}
		if o.box.less(mp.box) {
			return false
		}
		return mp.ordinal < o.ordinal
	}
	return false
}

// pairBins pairs the bins of a family pair by range and computes the
// coverage of each side (REQ-CMP-085).
func (c *Compare) pairBins(p *pair, as, bs []*model, all []dim, diags *ir.Diags) {
	fp := &familyPair{a: as, b: bs}
	if len(as) > 0 {
		fp.name = as[0].familyName
	} else {
		fp.name = bs[0].familyName
	}
	// The dimensions of the pair: those any bin, on either side, bounds.
	for _, d := range all {
		used := false
		for _, m := range append(append([]*model{}, as...), bs...) {
			_, lo := m.param(d.min)
			_, hi := m.param(d.max)
			used = used || lo || hi
		}
		if used {
			fp.dims = append(fp.dims, d)
		}
	}
	for _, d := range fp.dims {
		fp.cov.Dims = append(fp.cov.Dims, d.label)
	}
	fp.cov.BinsA, fp.cov.BinsB = len(as), len(bs)
	sides := [2][]*model{as, bs}
	secs := [2]*section{p.a, p.b}
	var boxes [2][]box
	var raw [2][]string
	for i, ms := range sides {
		side := ir.SideA + ir.Side(i)
		sc := secs[i].scalm
		for _, m := range ms {
			b, missing, bad := binBox(m, fp.dims, sc)
			raw[i] = append(raw[i], b.text(fp.dims))
			boxes[i] = append(boxes[i], b)
			l := m.m.Loc
			for _, name := range bad {
				d := diags.Addf("LIB-W-BIN-NO-RANGE", &l, "bin %s: %s cannot be evaluated; the simulator default is used", m.name, name)
				if d != nil {
					d.Side = side
				}
			}
			for _, name := range missing {
				// Only a bound that other bins of the family write.
				others := false
				for _, o := range ms {
					if _, ok := o.param(name); ok && o != m {
						others = true
					}
				}
				if others {
					def := "0"
					if strings.HasSuffix(name, "max") {
						def = "unbounded"
					}
					if d := diags.Addf("LIB-W-BIN-NO-RANGE", &l, "bin %s does not write %s, which other bins of family %s write; the simulator default (%s) is used",
						m.name, name, m.familyName, def); d != nil {
						d.Side = side
					}
				}
			}
		}
	}
	canon(boxes[:], len(fp.dims))
	// Pair bins with equal ranges, in bin number order.
	type entry struct {
		m   *model
		b   box
		raw string
	}
	groups := map[string]*[2][]entry{}
	var order []string
	for i := range sides {
		for k, m := range sides[i] {
			key := boxes[i][k].key(fp.dims)
			g := groups[key]
			if g == nil {
				g = &[2][]entry{}
				groups[key] = g
				order = append(order, key)
			}
			g[i] = append(g[i], entry{m, boxes[i][k], raw[i][k]})
		}
	}
	sort.Strings(order)
	paired := 0
	for _, key := range order {
		g := groups[key]
		for i := range g {
			sort.SliceStable(g[i], func(x, y int) bool {
				if g[i][x].m.bin != g[i][y].m.bin {
					return g[i][x].m.bin < g[i][y].m.bin
				}
				return g[i][x].m.name < g[i][y].m.name
			})
		}
		n := max(len(g[0]), len(g[1]))
		for k := 0; k < n; k++ {
			mp := &modelPair{fam: fp, ordinal: k + 1, showOrdinal: n > 1}
			if k < len(g[0]) {
				e := g[0][k]
				mp.a, mp.box, mp.rangeA = e.m, e.b, e.raw
				mp.paramsA = cardParams(e.m, fp.dims)
			}
			if k < len(g[1]) {
				e := g[1][k]
				mp.b, mp.box, mp.rangeB = e.m, e.b, e.raw
				mp.paramsB = cardParams(e.m, fp.dims)
			}
			if mp.a != nil && mp.b != nil {
				paired++
			}
			p.models = append(p.models, mp)
		}
	}
	fp.reBinned = paired != len(as) || paired != len(bs)
	fp.cov.ReBinned = fp.reBinned && len(as) > 0 && len(bs) > 0
	// Overlaps and gaps on each side, and the coverage of both.
	g := newGrid(boxes[:], len(fp.dims))
	if g.cells > maxCells {
		fp.cov.NotComputed = true
		fp.same = true
		p.families = append(p.families, fp)
		return
	}
	var cov [2][]bool
	for i, ms := range sides {
		side := ir.SideA + ir.Side(i)
		for x := range ms {
			for y := x + 1; y < len(ms); y++ {
				if boxes[i][x].overlaps(boxes[i][y]) {
					l := ms[x].m.Loc
					if d := diags.Addf("LIB-W-BIN-OVERLAP", &l, "bins %s and %s of family %s overlap", ms[x].name, ms[y].name, fp.name); d != nil {
						d.Side = side
						d.Related = []ir.Loc{ms[y].m.Loc}
					}
				}
			}
		}
		cov[i] = g.cover(boxes[i])
		if len(ms) == 0 {
			continue
		}
		if holes := g.holes(boxes[i], cov[i]); len(holes) > 0 {
			l := ms[0].m.Loc
			more := ""
			if len(holes) > 1 {
				more = fmt.Sprintf(" and %d more", len(holes)-1)
			}
			if d := diags.Addf("LIB-W-BIN-GAP", &l, "the bins of family %s leave a hole: %s%s", fp.name, g.cellBox(holes[0]).text(fp.dims), more); d != nil {
				d.Side = side
			}
		}
	}
	onlyA, onlyB := make([]bool, g.cells), make([]bool, g.cells)
	fp.same = true
	for k := 0; k < g.cells; k++ {
		onlyA[k] = cov[0][k] && !cov[1][k]
		onlyB[k] = cov[1][k] && !cov[0][k]
		if onlyA[k] || onlyB[k] {
			fp.same = false
		}
	}
	if len(as) > 0 && len(bs) > 0 && !fp.same {
		fp.cov.OnlyA = g.areas(onlyA, fp.dims, 20)
		fp.cov.OnlyB = g.areas(onlyB, fp.dims, 20)
	}
	p.families = append(p.families, fp)
}

// sectionName is the name of a section, "" for nil.
func sectionName(s *section) string {
	if s == nil {
		return ""
	}
	return s.name
}

// Workers is the pool of the comparison.
func (c *Compare) Workers() *parallel.Pool { return c.pool }

// statusRank orders statuses from worst to best for grouping.
var statusRank = map[string]int{diff.Mismatch: 0, diff.AOnly: 1, diff.BOnly: 2, diff.Waived: 3, diff.Identical: 4}
