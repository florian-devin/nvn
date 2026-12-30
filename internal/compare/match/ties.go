package match

import (
	"cmp"
	"math"
	"slices"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/compare/reduce"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

// Ties are decided from what tells the vertices of a class apart, before
// one is chosen: marks (the pins that a device has on one net, the sizes of
// a device, the drain and source parameters around a net) split a class on
// both sides at once, and a walk from two vertices shows whether the
// circuits around them are the same.

const (
	// coarseMark and fineMark are the relative steps between two values of
	// a parameter that start another mark: the first hides the rounding of
	// a printed number, the second only that of a calculation.
	coarseMark = 1e-3
	fineMark   = 1e-6

	// tieAsked is the number of A vertices of a class from which walks
	// start, tieOptions the number of B vertices tried for each. tieFree and
	// tieWork limit all walks together: that many vertices, and the whole
	// circuit that many times.
	tieAsked   = 4
	tieOptions = 64
	tieFree    = 1 << 20
	tieWork    = 4
	// tieDrift is the parameter distance of a walk without difference, per
	// device.
	tieDrift = 1e-3
)

// ties is the state of tie-breaking.
type ties struct {
	// marks are the size marks of devices, and the drain and source marks
	// of nets, for the coarse and the fine step.
	marks [2][]uint64
	// tried is the size of a class when a phase could not split it. A class
	// loses a pair with each tie-break: it is looked at again when it is
	// half as large.
	tried  [tiePhases]map[int32]int32
	walked int // vertices that the walks went through
}

// splitTie splits a tied class by the marks of its vertices. Only the marks
// that as many vertices of each side have are set apart: the others are
// next to a difference and prove nothing. It returns 1 when it split.
func (m *matcher) splitTie(c int32, phase int) int {
	size := m.end[c] - m.start[c]
	if was, ok := m.ties.tried[phase][c]; ok && 2*size > was {
		return 0
	}
	vs := m.elems[m.start[c]:m.end[c]]
	mark := m.shape
	switch phase {
	case tieCoarse, tieFine:
		of := m.sizeMarks(phase - tieCoarse)
		mark = func(v int32) uint64 { return of[v] }
	default:
		if m.isNet(vs[0]) {
			return 0
		}
	}
	first, same := mark(vs[0]), true
	for _, v := range vs[1:] {
		if mark(v) != first {
			same = false
			break
		}
	}
	if !same {
		balance := map[uint64]int32{}
		for _, v := range vs {
			if m.isA(v) {
				balance[mark(v)]++
			} else {
				balance[mark(v)]--
			}
		}
		var apart []int32
		for _, v := range vs {
			if h := mark(v); balance[h] == 0 {
				m.sig[v] = h
				apart = append(apart, v)
			}
		}
		// When most sizes differ, the few that are equal are chance: they
		// were all rounded or scaled.
		if len(apart) > 0 && (phase == tieShapes || 2*len(apart) >= len(vs)) {
			m.splitTouched(apart)
			m.refine()
			return 1
		}
	}
	if m.ties.tried[phase] == nil {
		m.ties.tried[phase] = map[int32]int32{}
	}
	m.ties.tried[phase][c] = size
	return 0
}

// shape marks a device by its pins that are on the same net: refinement
// does not see the difference between a device whose gate is on its drain
// and one of two devices whose gates are on the drain of the other.
func (m *matcher) shape(v int32) uint64 {
	h := uint64(0)
	es := m.adj[m.adjStart[v]:m.adjStart[v+1]]
	for i, e := range es {
		for _, f := range es[:i] {
			if e.to == f.to {
				h += splitmix(e.mix + f.mix)
			}
		}
	}
	return h
}

// sizeMarks returns the marks of a level, 0 for coarse and 1 for fine. They
// are made for the vertices that are unpaired when they are first needed.
func (m *matcher) sizeMarks(level int) []uint64 {
	if m.ties.marks[level] == nil {
		m.ties.marks[level] = m.makeMarks([]float64{coarseMark, fineMark}[level], func(v int32) bool {
			// The ends of a paired MOS still tell its nets apart.
			return m.partner[v] < 0 || classify.IsMOS(m.device(v).Kind)
		}, nil)
	}
	return m.ties.marks[level]
}

// valueKey is a parameter value for marks: a number and the factor that
// could not be evaluated, or a text.
type valueKey struct {
	num  float64
	text string
}

func keyOf(v *ir.Value) valueKey {
	if v.IsNum {
		return valueKey{num: v.Num}
	}
	if n, f, ok := reduce.Term(*v); ok {
		return valueKey{n, f}
	}
	return valueKey{text: "\x00" + reduce.Text(*v)}
}

// endMarks are the marks of the drain and of the source of each MOS device;
// nil when no device has such parameters.
type endMarks struct{ drain, source []uint64 }

// makeMarks makes the size marks of the devices that keep selects, and of
// the nets on their drains and sources. The marks are for comparing
// the two sides, and what only one of them has is left out, unless ends is
// set: they then tell the vertices of each side apart, whatever the other side
// has. The marks of the drains and sources then go to ends, not to the nets.
func (m *matcher) makeMarks(step float64, keep func(v int32) bool, ends *endMarks) []uint64 {
	marks := make([]uint64, len(m.cls))
	groups := map[uint64][]int32{}
	var order []uint64
	for v := int32(0); v < int32(len(m.cls)); v++ {
		if m.isNet(v) || !keep(v) {
			continue
		}
		l := m.label[v]
		if _, ok := groups[l]; !ok {
			order = append(order, l)
		}
		groups[l] = append(groups[l], v)
	}
	for _, l := range order {
		m.markGroup(groups[l], step, ends, marks)
	}
	return marks
}

// markGroup adds the marks of the devices of one label, and of the nets on
// their drains and sources.
func (m *matcher) markGroup(vs []int32, step float64, ends *endMarks, marks []uint64) {
	at, _ := slices.BinarySearchFunc(vs, m.nda, func(v, first int32) int { return cmp.Compare(v, first) })
	if ends == nil && (at == 0 || at == len(vs)) {
		return
	}
	modelA, modelB := m.device(vs[0]).Model, m.device(vs[min(at, len(vs)-1)]).Model
	kind := m.device(vs[0]).Kind
	// The compared parameters, with the sides that have them and the values.
	// Those of the drain and of the source share theirs: which is which
	// depends on how the device is drawn.
	type param struct {
		sides  int
		values map[valueKey]uint64
	}
	params := map[string]*param{}
	for _, v := range vs {
		side := 2
		if m.isA(v) {
			side = 1
		}
		for i := range m.device(v).Params {
			p := &m.device(v).Params[i]
			n := min(p.Name, normalize.SwapEnds(p.Name))
			q, ok := params[n]
			if !ok {
				if !m.skipped(p.Name, modelA, modelB) {
					q = &param{values: map[valueKey]uint64{}}
				}
				params[n] = q
			}
			if q != nil {
				q.sides |= side
				q.values[keyOf(&p.Value)] = 0
			}
		}
	}
	var names []string
	missing := map[string]uint64{}
	for n, p := range params {
		if p == nil {
			continue
		}
		def, ok := 0.0, false
		if m.o.Default != nil {
			def, ok = m.o.Default(kind, n)
		}
		if p.sides != 3 && !ok && ends == nil {
			continue // a parameter that one side does not write
		}
		if ok {
			p.values[valueKey{num: def}] = 0
		}
		markValues(p.values, step)
		missing[n] = 1
		if ok {
			missing[n] = p.values[valueKey{num: def}]
		}
		names = append(names, n)
	}
	slices.Sort(names)
	// value is the mark of parameter n of d, whose values are those of
	// shared.
	value := func(d *elab.Device, n, shared string) uint64 {
		for i := range d.Params {
			if d.Params[i].Name == n {
				return params[shared].values[keyOf(&d.Params[i].Value)]
			}
		}
		return missing[shared]
	}
	var own, sided []string
	for _, n := range names {
		if normalize.SwapEnds(n) == n {
			own = append(own, n)
		} else {
			sided = append(sided, n)
		}
	}
	for _, v := range vs {
		d := m.device(v)
		h := splitmix(m.label[v])
		for _, n := range own {
			h = splitmix(h ^ value(d, n, n))
		}
		if len(sided) > 0 {
			var drain, source uint64
			for _, n := range sided { // ad, nrd, pd: before as, nrs, ps
				drain = splitmix(drain ^ value(d, n, n))
				source = splitmix(source ^ value(d, normalize.SwapEnds(n), n))
			}
			h += splitmix(drain) + splitmix(source)
			if ends != nil {
				if ends.drain == nil {
					ends.drain, ends.source = make([]uint64, len(marks)), make([]uint64, len(marks))
				}
				ends.drain[v], ends.source[v] = drain, source
				marks[v] = h
				continue
			}
			nd, ns := m.ends(v)
			if nd >= 0 {
				marks[nd] += splitmix(m.label[v] ^ drain)
			}
			if ns >= 0 {
				marks[ns] += splitmix(m.label[v] ^ source)
			}
		}
		marks[v] = h
	}
}

// markValues gives the same mark to the values that follow each other
// within the relative step.
func markValues(values map[valueKey]uint64, step float64) {
	list := make([]valueKey, 0, len(values))
	for k := range values {
		list = append(list, k)
	}
	slices.SortFunc(list, func(x, y valueKey) int { return cmp.Or(cmp.Compare(x.text, y.text), cmp.Compare(x.num, y.num)) })
	mark := uint64(0)
	for i, k := range list {
		if i == 0 || k.text != list[i-1].text ||
			k.num-list[i-1].num > step*math.Max(math.Abs(k.num), math.Abs(list[i-1].num)) {
			mark = splitmix(uint64(i) + 2)
		}
		values[k] = mark
	}
}

// settle chooses a pair of a tied class, of the vertices as and, for each,
// its options on side B: the first pair from which a walk meets no
// difference, else the one that goes furthest, else the first.
func (m *matcher) settle(as []int32, options func(v int32) []int32) (va, vb int32, ok bool) {
	best := math.Inf(-1)
	// The A vertices are taken all over the class: those that follow each
	// other in the source are often parts of one block.
	step := max(1, len(as)/tieAsked)
	for i := 0; i < len(as); i += step {
		v := as[i]
		ws := options(v)
		for _, w := range ws[:min(len(ws), tieOptions)] {
			if m.ties.walked > tieWork*len(m.cls)+tieFree {
				if !ok {
					va, vb, ok = v, w, true
				}
				return va, vb, ok
			}
			m.walk.classes = true
			s := m.explore(v, w, exploreClashes)
			m.walk.classes = false
			m.ties.walked += len(m.walk.touched)
			if m.walk.clean {
				return v, w, true
			}
			if s > best {
				best, va, vb, ok = s, v, w, true
			}
		}
	}
	return va, vb, ok
}
