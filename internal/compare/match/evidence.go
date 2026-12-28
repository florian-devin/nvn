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
	// clueWork limits the clues looked at in a comparison, per edge of the
	// circuit, and clueFree is allowed on top. Only circuits with
	// differences all over reach it.
	clueWork = 32
	clueFree = 1 << 22
)

// evidence holds the clues of the unpaired nets next to paired ones.
type evidence struct {
	// clues are the sorted clues of a net, whole the hash of all of them.
	clues map[int32][]uint64
	whole map[int32]uint64
	// byClue and byWhole list, per side, the nets that have a clue, or
	// exactly the same clues. Nets that lost them are dropped when read.
	byClue, byWhole [2]map[uint64][]int32
	// dirty are the nets whose clues changed, asked those to compare with
	// others; listed marks the first and waiting the second.
	dirty, asked    []int32
	listed, waiting map[int32]bool
	// watch gives the nets to ask again once a net is paired.
	watch map[int32][]int32
	// weights and masses are valid for one pass.
	weights map[uint64]float64
	masses  map[int32]float64
	work    int
}

func newEvidence() *evidence {
	ev := &evidence{
		clues: map[int32][]uint64{}, whole: map[int32]uint64{},
		listed: map[int32]bool{}, waiting: map[int32]bool{}, watch: map[int32][]int32{},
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
			ev.ask(u)
		}
		delete(ev.watch, p)
		delete(ev.clues, p)
		delete(ev.whole, p)
		if !m.telling(p) {
			continue
		}
		for _, e := range m.adj[m.adjStart[p]:m.adjStart[p+1]] {
			for _, f := range m.adj[m.adjStart[e.to]:m.adjStart[e.to+1]] {
				if n := f.to; m.partner[n] < 0 && m.active[n] && m.degree(n) <= localNet && !ev.listed[n] {
					ev.listed[n] = true
					ev.dirty = append(ev.dirty, n)
				}
			}
		}
	}
}

func (ev *evidence) ask(v int32) {
	if !ev.waiting[v] {
		ev.waiting[v] = true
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
	ev := m.ext.ev
	list := ev.dirty
	ev.dirty = nil
	clear(ev.listed)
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
		if len(cs) == 0 {
			continue
		}
		s, old := m.side(v), ev.clues[v]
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
		if ev.whole[v] == all && len(old) == len(cs) {
			continue
		}
		ev.clues[v], ev.whole[v] = cs, all
		ev.byWhole[s][all] = append(ev.byWhole[s][all], v)
		ev.ask(v)
	}
}

// having returns the unpaired nets of a side that have clue h.
func (m *matcher) having(s int, h uint64) []int32 {
	ev := m.ext.ev
	list, ok := ev.byClue[s][h]
	if !ok {
		return nil
	}
	list = slices.DeleteFunc(list, func(v int32) bool {
		_, has := slices.BinarySearch(ev.clues[v], h)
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
		h, ok := ev.whole[v]
		return !ok || h != all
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
		for _, h := range ev.clues[v] {
			t += m.weight(h)
		}
		ev.work += len(ev.clues[v])
		ev.masses[v] = t
	}
	return t
}

// resembling finds the net of the other side that has most clues in common
// with v: the weight of the common ones over that of all. next is the best
// of the others, and tied the number of nets as good as the first.
func (m *matcher) resembling(v int32) (w int32, share float64, next int32, second float64, tied int) {
	ev := m.ext.ev
	w, next = -1, -1
	common := map[int32]float64{}
	var order []int32
	cs := ev.clues[v]
	for i := 0; i < len(cs); {
		h, n := cs[i], 0
		for ; i < len(cs) && cs[i] == h; i++ {
			n++
		}
		list := m.having(1-m.side(v), h)
		if len(list) > localNet {
			continue
		}
		ev.work += len(list)
		for _, x := range list {
			if _, ok := common[x]; !ok {
				order = append(order, x)
			}
			k := 1
			if n > 1 {
				at, _ := slices.BinarySearch(ev.clues[x], h)
				for k = 0; k < n && at+k < len(ev.clues[x]) && ev.clues[x][at+k] == h; {
					k++
				}
			}
			common[x] += float64(k) * m.weight(h)
		}
	}
	slices.Sort(order)
	for _, x := range order {
		if !m.fit(min(v, x), max(v, x)) {
			continue
		}
		s := common[x] / (m.mass(v) + m.mass(x) - common[x])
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
			delete(ev.waiting, v)
			continue
		}
		rest = append(rest, v)
		if len(ev.clues[v]) < 2 {
			continue
		}
		own, other := m.sameClues(m.side(v), ev.whole[v]), m.sameClues(1-m.side(v), ev.whole[v])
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
		delete(ev.waiting, v)
		if ev.work > clueWork*len(m.adj)+clueFree {
			break
		}
		w, share, next, second, tied := m.resembling(v)
		if w < 0 || share < clueShare {
			continue
		}
		// The answer may change when a candidate goes to another net. When
		// too many are as good, only other clues can.
		wait := func(x int32) {
			if x >= 0 && tied <= crowd {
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
			ev.ask(p.v)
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
