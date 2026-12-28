package match

import (
	"cmp"
	"math"
	"slices"

	"github.com/florian-devin/nvn/internal/parallel"
)

// Evidence pairs nets by what the paired nets around them say together. A
// word line driver is not told by any of its address bits alone, but by all
// of them: each device between the net and paired nets is a clue, and two
// nets with the same clues, or by far the most in common, are a pair.
// Unpaired neighbours give no clue, so that a difference next to a net does
// not hide the rest (specs/comparison/matching.md, extension, rule 2).

const (
	// clueShare is the share of the clues of two nets that must be common.
	clueShare = 0.5
	// clueStep is how much less than the best pair of a pass another one may
	// have in common to be made in the same pass.
	clueStep = 0.05
	// clueTies is the difference of shares below which candidates tie.
	clueTies = 1e-9
	// clueKinds is the number of clues of a net, the rarest, that choose
	// its candidates. The best crowd of them are compared by all clues.
	clueKinds = 32
	// clueWork limits the clues looked at in a comparison, per edge of the
	// circuit, and clueFree is allowed on top. Only circuits with
	// differences all over reach it.
	clueWork = 32
	clueFree = 1 << 22
)

// evidence holds the clues of the unpaired nets next to paired ones. The
// slices per net are indexed by extension.row.
type evidence struct {
	// clues are the sorted clues of a net, whole the hash of all of them.
	clues [][]uint64
	whole []uint64
	// byClue and byWhole list, per side, the nets that have a clue, or
	// exactly the same clues. Nets that lost them are dropped when read.
	byClue, byWhole [2]map[uint64][]int32
	// dirty are the nets whose clues changed, asked those to compare with
	// others; listed marks the first and waiting the second.
	dirty, asked    []int32
	listed, waiting []bool
	// watch gives the nets to ask again once a net is paired.
	watch map[int32][]int32
	// weights and masses are valid for one pass; byClue is up to date for
	// the clues in weights.
	weights map[uint64]float64
	masses  map[int32]float64
	// common is scratch space of resembling, zero between calls.
	common []float64
	work   int
}

func newEvidence(rows int) *evidence {
	ev := &evidence{
		clues: make([][]uint64, rows), whole: make([]uint64, rows),
		listed: make([]bool, rows), waiting: make([]bool, rows), common: make([]float64, rows),
		watch: map[int32][]int32{},
	}
	for s := range ev.byClue {
		ev.byClue[s], ev.byWhole[s] = map[uint64][]int32{}, map[uint64][]int32{}
	}
	return ev
}

func (m *matcher) side(v int32) int {
	if m.isA(v) {
		return 0
	}
	return 1
}

// telling reports whether a paired net is small enough on both sides to say
// where a device is.
func (m *matcher) telling(v int32) bool {
	return m.degree(v) <= localNet && m.degree(m.partner[v]) <= localNet
}

// noteClues lists what the pair of v may change: the clues of the nets that
// share a device with it, and the answers of those that had it as a
// candidate.
func (m *matcher) noteClues(v int32) {
	ev := m.ext.ev
	for _, p := range [2]int32{v, m.partner[v]} {
		if !m.isNet(p) {
			return
		}
		for _, u := range ev.watch[p] {
			m.ask(u)
		}
		delete(ev.watch, p)
		if r := m.ext.row[p]; r >= 0 {
			ev.clues[r] = nil
		}
		if !m.telling(p) {
			continue
		}
		for _, e := range m.adj[m.adjStart[p]:m.adjStart[p+1]] {
			for _, f := range m.adj[m.adjStart[e.to]:m.adjStart[e.to+1]] {
				if n := f.to; m.partner[n] < 0 && m.active[n] && m.degree(n) <= localNet && !ev.listed[m.ext.row[n]] {
					ev.listed[m.ext.row[n]] = true
					ev.dirty = append(ev.dirty, n)
				}
			}
		}
	}
}

// ask lists net v to be compared with others.
func (m *matcher) ask(v int32) {
	ev, r := m.ext.ev, m.ext.row[v]
	if !ev.waiting[r] {
		ev.waiting[r] = true
		ev.asked = append(ev.asked, v)
	}
}

// cluesOf computes the clues of net v: for each device on it that is also
// on telling paired nets, its label, its pin and those nets.
func (m *matcher) cluesOf(v int32) []uint64 {
	var out []uint64
	for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
		h, known := splitmix(m.label[e.to]^e.mix), false
		for _, f := range m.adj[m.adjStart[e.to]:m.adjStart[e.to+1]] {
			if p := m.partner[f.to]; p >= 0 && m.telling(f.to) {
				h += splitmix(f.mix ^ splitmix(uint64(min(f.to, p))+1))
				known = true
			}
		}
		if known {
			out = append(out, h)
		}
	}
	slices.Sort(out)
	return out
}

// updateClues brings the clues of the listed nets up to date.
func (m *matcher) updateClues() {
	ev, row := m.ext.ev, m.ext.row
	list := ev.dirty
	ev.dirty = nil
	fresh := make([][]uint64, len(list))
	shards := parallel.Shards(len(list), buildShard/8)
	m.pool().For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			if m.partner[list[i]] < 0 {
				fresh[i] = m.cluesOf(list[i])
			}
		}
	})
	for i, v := range list {
		cs := fresh[i]
		ev.listed[row[v]] = false
		if len(cs) == 0 {
			continue
		}
		s, old := m.side(v), ev.clues[row[v]]
		all := uint64(0)
		for j, h := range cs {
			all += splitmix(h)
			if j > 0 && cs[j-1] == h {
				continue
			}
			if _, had := slices.BinarySearch(old, h); !had {
				ev.byClue[s][h] = append(ev.byClue[s][h], v)
			}
		}
		ev.work += int(m.degree(v))
		if ev.whole[row[v]] == all && len(old) == len(cs) {
			continue
		}
		ev.clues[row[v]], ev.whole[row[v]] = cs, all
		ev.byWhole[s][all] = append(ev.byWhole[s][all], v)
		m.ask(v)
	}
}

// having returns the unpaired nets of a side that have clue h.
func (m *matcher) having(s int, h uint64) []int32 {
	ev := m.ext.ev
	if _, ok := ev.weights[h]; ok {
		return ev.byClue[s][h]
	}
	list, ok := ev.byClue[s][h]
	if !ok {
		return nil
	}
	list = slices.DeleteFunc(list, func(v int32) bool {
		_, has := slices.BinarySearch(ev.clues[m.ext.row[v]], h)
		return !has
	})
	ev.byClue[s][h] = list
	return list
}

// sameClues returns the unpaired nets of a side that have exactly the clues
// whose hash is given.
func (m *matcher) sameClues(s int, all uint64) []int32 {
	ev := m.ext.ev
	list := slices.DeleteFunc(ev.byWhole[s][all], func(v int32) bool {
		r := m.ext.row[v]
		return len(ev.clues[r]) == 0 || ev.whole[r] != all
	})
	ev.byWhole[s][all] = list
	return list
}

// weight is what a clue is worth: the fewer nets have it, the more it says.
func (m *matcher) weight(h uint64) float64 {
	ev := m.ext.ev
	w, ok := ev.weights[h]
	if !ok {
		n := len(m.having(0, h)) + len(m.having(1, h))
		ev.work += n
		w = math.Log(1 + float64(m.nna+m.nnb)/float64(max(1, n)))
		ev.weights[h] = w
	}
	return w
}

// mass is the weight of all the clues of a net.
func (m *matcher) mass(v int32) float64 {
	ev := m.ext.ev
	t, ok := ev.masses[v]
	if !ok {
		cs := ev.clues[m.ext.row[v]]
		for _, h := range cs {
			t += m.weight(h)
		}
		ev.work += len(cs)
		ev.masses[v] = t
	}
	return t
}

// resemblance is the weight of the clues that two nets have in common over
// that of all their clues.
func (m *matcher) resemblance(v, w int32) float64 {
	ev := m.ext.ev
	a, b, common := ev.clues[m.ext.row[v]], ev.clues[m.ext.row[w]], 0.0
	ev.work += len(a) + len(b)
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] < b[j]:
			i++
		case a[i] > b[j]:
			j++
		default:
			common += m.weight(a[i])
			i++
			j++
		}
	}
	return common / (m.mass(v) + m.mass(w) - common)
}

// candidatesByClues lists the nets of the other side that share the rarest
// clues of v, at most crowd of them; nothing when more are as good.
func (m *matcher) candidatesByClues(v int32) []int32 {
	ev, row := m.ext.ev, m.ext.row
	kinds := slices.Compact(slices.Clone(ev.clues[row[v]]))
	other := 1 - m.side(v)
	count := make(map[uint64]int, len(kinds))
	for _, h := range kinds {
		m.weight(h)
		count[h] = len(ev.byClue[other][h])
	}
	kinds = slices.DeleteFunc(kinds, func(h uint64) bool { return count[h] == 0 || count[h] > localNet })
	slices.SortFunc(kinds, func(g, h uint64) int { return cmp.Or(cmp.Compare(count[g], count[h]), cmp.Compare(g, h)) })
	if len(kinds) == 0 || len(kinds) == 1 && count[kinds[0]] > crowd {
		return nil
	}
	var out []int32
	for _, h := range kinds[:min(len(kinds), clueKinds)] {
		ev.work += count[h]
		for _, w := range ev.byClue[other][h] {
			if ev.common[row[w]] == 0 {
				out = append(out, w)
			}
			ev.common[row[w]] += m.weight(h)
		}
	}
	slices.SortFunc(out, func(x, y int32) int {
		return cmp.Or(-cmp.Compare(ev.common[row[x]], ev.common[row[y]]), cmp.Compare(x, y))
	})
	crowded := len(out) > crowd && ev.common[row[out[crowd]]] >= ev.common[row[out[0]]]-clueTies
	for _, w := range out {
		ev.common[row[w]] = 0
	}
	if crowded {
		return nil
	}
	return out[:min(len(out), crowd)]
}

// resembling finds the net of the other side that has most clues in common
// with v, and its share of them. next is the best of the others, and tied
// the number of nets as good as the first.
func (m *matcher) resembling(v int32) (w int32, share float64, next int32, second float64, tied int) {
	w, next = -1, -1
	for _, x := range m.candidatesByClues(v) {
		if !m.fit(min(v, x), max(v, x)) {
			continue
		}
		s := m.resemblance(v, x)
		switch {
		case w < 0 || s > share+clueTies:
			next, second = w, share
			w, share, tied = x, s, 1
		case s >= share-clueTies:
			next, second = x, s
			tied++
		case next < 0 || s > second:
			next, second = x, s
		}
	}
	return w, share, next, second, tied
}

// pairByClues pairs nets by their clues: those that alone have the same
// ones, else those that have most in common. It returns the number of
// pairs.
func (m *matcher) pairByClues() int {
	m.absorb()
	ev := m.ext.ev
	if ev.work > clueWork*len(m.adj)+clueFree {
		return 0
	}
	m.updateClues()
	ev.weights, ev.masses = nil, nil
	n := 0
	make1 := func(v, w int32, share float64) {
		m.commitPair(min(v, w), max(v, w), Vote, 0, share)
		m.st.Votes++
		n++
	}
	list := ev.asked
	ev.asked = nil
	slices.Sort(list)
	type found struct {
		v, w        int32
		share, lead float64
	}
	var rest []int32
	for _, v := range list {
		if m.partner[v] >= 0 {
			ev.waiting[m.ext.row[v]] = false
			continue
		}
		rest = append(rest, v)
		r := m.ext.row[v]
		if len(ev.clues[r]) < 2 {
			continue
		}
		own, other := m.sameClues(m.side(v), ev.whole[r]), m.sameClues(1-m.side(v), ev.whole[r])
		if len(own) == 1 && len(other) == 1 && m.partner[other[0]] < 0 && m.fit(min(v, other[0]), max(v, other[0])) {
			make1(v, other[0], 1)
		}
	}
	if n > 0 {
		ev.asked = rest
		return n
	}
	ev.weights, ev.masses = map[uint64]float64{}, map[int32]float64{}
	var out []found
	for i, v := range rest {
		if i&255 == 255 && m.cancelled() {
			return 0
		}
		ev.waiting[m.ext.row[v]] = false
		if ev.work > clueWork*len(m.adj)+clueFree {
			break
		}
		w, share, next, second, tied := m.resembling(v)
		if w < 0 || share < clueShare {
			continue
		}
		// The answer may change when a candidate goes to another net.
		wait := func(x int32) {
			if x >= 0 {
				ev.watch[x] = append(ev.watch[x], v)
			}
		}
		if tied > 1 {
			wait(w)
			wait(next)
			continue
		}
		back, _, _, other, ties := m.resembling(w)
		if back != v || ties > 1 {
			wait(w)
			if back != v {
				wait(back)
			}
			continue
		}
		if !m.isA(v) {
			v, w = w, v
		}
		out = append(out, found{v, w, share, share - max(second, other)})
	}
	slices.SortFunc(out, func(p, q found) int {
		return cmp.Or(-cmp.Compare(p.share, q.share), -cmp.Compare(p.lead, q.lead), cmp.Compare(p.v, q.v))
	})
	for _, p := range out {
		switch {
		case m.partner[p.v] >= 0: // found from both sides
		case p.share < out[0].share-clueStep:
			m.ask(p.v)
		default:
			make1(p.v, p.w, p.share)
		}
	}
	return n
}

// lopsided reports whether one of two nets has several times the pins of
// the other, as a word line and the inside of the buffer that drives it.
func (m *matcher) lopsided(v, w int32) bool {
	a, b := m.degree(v), m.degree(w)
	return max(a, b) > 3*min(a, b)+2
}

// uneven reports whether pairing two devices would leave lopsided nets
// opposite each other.
func (m *matcher) uneven(v, w int32) bool {
	for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
		na, nb, n, _, _ := m.landing(v, w, e.mix, m.paired)
		for j := 0; j < n; j++ {
			if m.lopsided(na[j], nb[j]) {
				return true
			}
		}
	}
	return false
}
