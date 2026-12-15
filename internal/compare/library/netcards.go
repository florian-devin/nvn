package library

import (
	"math"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

// Model cards in netlist comparisons
// (specs/comparison/model-libraries.md#model-cards-in-netlist-comparisons):
// the cards a netlist side loads are evaluated in its global scope, each
// device selects the card of its model (for a binned family, the bin
// whose range contains its geometry), and the cards of paired devices
// are compared under the rules of REQ-CMP-084 (REQ-CMP-090).

// Cards are the model cards a netlist side loads, evaluated in its global
// scope. Card numbers are 1-based indexes in models.
type Cards struct {
	models []*model
	// dims are the dimensions of the family of each card, nil for a card
	// that is not a bin.
	dims [][]dim
	// byKey and fams give the card number of a model and the cards of a
	// family by their parse key (ir.KeyIn).
	byKey map[string]int32
	fams  map[string]*netFamily
}

// netFamily is a binned family of a netlist side: its bins, the
// dimensions they bound and their ranges.
type netFamily struct {
	bins  []int32
	dims  []dim
	boxes []box
}

// loadedCard reports whether the card of a model is loaded: written in a
// file read in full (model_libraries = full, or a netlist file), not in a
// model library read for declarations only.
func loadedCard(nl *ir.Netlist, m *ir.Model) bool {
	f := m.Loc.File
	if f < 0 || int(f) >= len(nl.Files) {
		return false
	}
	mode := nl.Files[f].Mode
	return mode != ir.ReadDeclarations && mode != ir.ReadSkipped
}

// NetlistCards evaluates the loaded global model cards of a netlist side
// in its global scope (section parameters being the netlist's global
// parameters and the overrides). fold is the name-case rule of the
// comparison; binRange is bin_range_params. It returns nil when the side
// loads no card.
func NetlistCards(nl *ir.Netlist, fold bool, binRange []string) *Cards {
	keys := make([]string, 0, len(nl.Models))
	for k, m := range nl.Models {
		if loadedCard(nl, m) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)
	ds, err := Dims(binRange)
	if err != nil {
		ds, _ = Dims(DefaultBinRangeParams)
	}
	spice := len(nl.Files) == 0
	for _, f := range nl.Files {
		spice = spice || f.Dialect.SpiceFamily()
	}
	sc := newScope(nl, spice)
	var scalm float64
	if v, ok := nl.Options["scalm"]; ok {
		if e := eval(v, sc); e.IsNum && e.Num > 0 {
			scalm = e.Num
		}
	}
	cs := &cards{m: map[*ir.Param]*card{}}
	out := &Cards{byKey: map[string]int32{}, fams: map[string]*netFamily{}}
	for _, k := range keys {
		m := nl.Models[k]
		md := &model{m: m, name: m.Name, key: nameKey(m.Name, fold), src: srcText(nl, m.Loc)}
		c := cs.get(m, fold)
		md.card = c
		md.typ, md.level, md.version = c.typ, c.level, c.version
		if c.depStructural {
			for _, f := range []**ir.Value{&md.typ, &md.level, &md.version} {
				if *f != nil {
					x := eval(**f, sc)
					*f = &x
				}
			}
		}
		if len(c.dep) > 0 {
			md.vals = make([]float64, len(c.dep))
			for k, i := range c.dep {
				md.vals[k] = math.NaN()
				if e := eval(c.params[i].V, sc); e.IsNum {
					md.vals[k] = e.Num
				}
			}
		}
		out.models = append(out.models, md)
		out.dims = append(out.dims, nil)
		n := int32(len(out.models))
		out.byKey[k] = n
		if m.BinOf != "" {
			md.familyName = m.BinOf
			fk := ir.KeyIn(m.BinOf, m.Spectre)
			f := out.fams[fk]
			if f == nil {
				f = &netFamily{}
				out.fams[fk] = f
			}
			f.bins = append(f.bins, n)
		}
	}
	fks := make([]string, 0, len(out.fams))
	for k := range out.fams {
		fks = append(fks, k)
	}
	sort.Strings(fks)
	for _, k := range fks {
		f := out.fams[k]
		// The dimensions of the family: those a bin bounds.
		for _, d := range ds {
			for _, b := range f.bins {
				m := out.models[b-1]
				_, okMin := m.param(d.min)
				_, okMax := m.param(d.max)
				if okMin || okMax {
					f.dims = append(f.dims, d)
					break
				}
			}
		}
		for _, b := range f.bins {
			bx, _, _ := binBox(out.models[b-1], f.dims, scalm)
			f.boxes = append(f.boxes, bx)
			out.dims[b-1] = f.dims
		}
	}
	return out
}

// lookup returns the card number of a model, or the family it names.
func (cs *Cards) lookup(name string, spectre bool) (int32, *netFamily) {
	for _, k := range []string{ir.KeyIn(name, spectre), ir.Key(name)} {
		if n, ok := cs.byKey[k]; ok {
			return n, nil
		}
		if f, ok := cs.fams[k]; ok {
			return 0, f
		}
	}
	return elab.CardNone, nil
}

// Select returns the card of a device whose model is name: the card of
// that name, or for a binned family the bin whose range contains the
// device's geometry in every dimension the family bounds. geom returns
// the value of an instance geometry parameter (l, w, nfin, nf, …; w is
// the total width) and false when it cannot be evaluated. The result is
// a card number, elab.CardNone when no card is loaded for the model, or
// the reason no card is selected (elab.CardNoGeometry, elab.CardNoBin,
// elab.CardOverlap).
func (cs *Cards) Select(name string, spectre bool, geom func(param string) (float64, bool)) int32 {
	if cs == nil {
		return elab.CardNone
	}
	n, f := cs.lookup(name, spectre)
	if f == nil {
		return n
	}
	x := make([]float64, len(f.dims))
	for i, d := range f.dims {
		v, ok := geom(strings.TrimSuffix(d.min, "min"))
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			return elab.CardNoGeometry
		}
		x[i] = v
	}
	found := elab.CardNoBin
	for k, b := range f.boxes {
		if !contains(b, x) {
			continue
		}
		if found > 0 {
			return elab.CardOverlap
		}
		found = f.bins[k]
	}
	return found
}

// contains reports whether a geometry is in a range: lo ≤ x < hi in every
// dimension, bounds equal within the bin-pairing tolerance.
func contains(b box, x []float64) bool {
	for i, v := range x {
		lo, hi := b.lo[i], b.hi[i]
		if v < lo && !near(v, lo) {
			return false
		}
		if !math.IsInf(hi, 1) && (v >= hi || near(v, hi)) {
			return false
		}
	}
	return true
}

// CardReason is the text of a reason the cards of a device are not
// compared.
func CardReason(n int32) string {
	switch n {
	case elab.CardNoGeometry:
		return "geometry not evaluated"
	case elab.CardNoBin:
		return "no bin"
	case elab.CardOverlap:
		return "bins overlap"
	case elab.CardMixed:
		return "merged devices use different cards"
	case elab.CardLocal:
		return "local model card"
	case elab.CardNone:
		return "card not loaded"
	}
	return ""
}

// CardDiff is the comparison of the cards of a device pair.
type CardDiff struct {
	// CardA and CardB are the names of the compared cards.
	CardA, CardB string
	// Changed lists the differing fields and parameters, structural
	// fields first; Summary describes the first ones
	// (vth0 0.42 → 0.43).
	Changed []string
	Summary string
}

// CompareCards compares card ia of side A with card ib of side B
// (card numbers > 0) under the rules of REQ-CMP-084: structural fields,
// then the card parameters, the range parameters of bins aside.
func CompareCards(a *Cards, ia int32, b *Cards, ib int32, o Classification) CardDiff {
	ma, mb := a.models[ia-1], b.models[ib-1]
	var ds []dim
	seen := map[string]bool{}
	for _, list := range [][]dim{a.dims[ia-1], b.dims[ib-1]} {
		for _, d := range list {
			if !seen[d.min] {
				seen[d.min] = true
				ds = append(ds, d)
			}
		}
	}
	names := []string{ma.name, mb.name, ma.familyName, mb.familyName}
	row := Row{Kind: KindModel}
	var n int
	row.Params, n = compareCards(true, ma, mb, cardParams(ma, ds), cardParams(mb, ds), names, o)
	fill(&row, n)
	return CardDiff{CardA: ma.name, CardB: mb.name, Changed: row.Changed, Summary: row.Summary}
}
