package match

import (
	"cmp"
	"math"
	"slices"
)

// Exploration decides between candidates that look alike next to a
// difference: each one is followed step by step on both sides, without
// pairing anything, and the one that goes furthest before the two sides
// contradict each other wins.

const (
	exploreDevices = 512 // device pairs after which a walk stops
	exploreClashes = 4   // contradictions after which a walk stops
	exploreNet     = 64  // pins of the largest net a walk goes through
	clashCost      = 4   // device pairs that one contradiction is worth
	maxOptions     = 16  // candidates tried for one vertex
	maxQuestions   = 32  // undecided vertices tried before some are paired
)

// walk is the scratch state of an exploration: tentative partners, valid
// for the vertices in touched only.
type walk struct {
	partner []int32
	touched []int32
	// open is set when the last walk left something undecided.
	open bool
	// exact is set when it left nothing undecided and found no difference.
	exact bool
	// clean is set when it found no difference, undecided or not.
	clean bool
	// classes: a walk of tie-breaking, where the classes say which vertices
	// may correspond, instead of the profiles of extension.
	classes bool
	queue   [][2]int32
	ga, gb  []end
}

// end is a device around a net, with the key of its label and pin class.
type end struct {
	key uint64
	v   int32
}

func (m *matcher) tentative(v int32) int32 {
	if p := m.partner[v]; p >= 0 {
		return p
	}
	return m.walk.partner[v]
}

// explore follows the pair (v, w) and returns how well the two sides agree
// around it: the device pairs, less the differences of their parameters and
// the contradictions, of which it accepts most. The vertices it went through are in m.walk.touched until
// the next exploration.
func (m *matcher) explore(v, w int32, most int) float64 {
	k := &m.walk
	if k.partner == nil {
		k.partner = make([]int32, len(m.cls))
		for i := range k.partner {
			k.partner[i] = -1
		}
	}
	set := func(a, b int32) {
		k.partner[a], k.partner[b] = b, a
		k.touched = append(k.touched, a, b)
		k.queue = append(k.queue, [2]int32{a, b})
	}
	k.queue, k.touched, k.open = k.queue[:0], k.touched[:0], false
	set(v, w)
	pairs, clashes, dist := 0, 0, 0.0
	for i := 0; i < len(k.queue) && pairs < exploreDevices && clashes < most; i++ {
		a, b := k.queue[i][0], k.queue[i][1]
		if !m.isNet(a) {
			pairs++
			dist += math.Min(1, m.gap(min(a, b), max(a, b)))
			clashes += m.walkDevice(a, b, set)
		} else if m.degree(a) <= exploreNet && m.degree(b) <= exploreNet {
			clashes += m.walkNet(a, b, set)
		}
	}
	for _, t := range k.touched {
		k.partner[t] = -1
	}
	k.exact = clashes == 0 && dist < 1e-6 && !k.open
	k.clean = clashes == 0 && dist <= tieDrift*float64(pairs)
	return float64(pairs-clashCost*clashes) - dist
}

// walkDevice follows the pins of a tentative device pair: a class with one
// net left on each side gives a net pair. It returns the contradictions.
func (m *matcher) walkDevice(a, b int32, set func(a, b int32)) int {
	clashes := 0
	ea := m.adj[m.adjStart[a]:m.adjStart[a+1]]
	for i, e := range ea {
		first := true
		for _, f := range ea[:i] {
			first = first && f.mix != e.mix
		}
		if !first {
			continue
		}
		na, nb, n, open, uneven := m.landing(a, b, e.mix, m.tentative)
		m.walk.open = m.walk.open || open
		if uneven {
			clashes++
		}
		for j := 0; j < n; j++ {
			x, y := na[j], nb[j]
			switch {
			case m.walk.classes && m.cls[x] != m.cls[y]:
				clashes++
			case m.fit(min(x, y), max(x, y)):
				set(x, y)
			}
		}
	}
	return clashes
}

// walkNet follows the devices around a tentative net pair: those that are
// alone of their kind on each side, or that their other nets tell apart,
// are paired. It returns the contradictions.
func (m *matcher) walkNet(a, b int32, set func(a, b int32)) int {
	k := &m.walk
	clashes := 0
	list := func(net, other int32, out []end) []end {
		for _, e := range m.adj[m.adjStart[net]:m.adjStart[net+1]] {
			p := m.tentative(e.to)
			if p < 0 {
				out = append(out, end{m.label[e.to] ^ e.mix, e.to})
				continue
			}
			reached := false
			for _, f := range m.adj[m.adjStart[p]:m.adjStart[p+1]] {
				reached = reached || f.to == other && f.mix == e.mix
			}
			if !reached {
				clashes++
			}
		}
		slices.SortFunc(out, func(p, q end) int { return cmp.Or(cmp.Compare(p.key, q.key), cmp.Compare(p.v, q.v)) })
		return slices.Compact(out)
	}
	k.ga = list(a, b, k.ga[:0])
	k.gb = list(b, a, k.gb[:0])
	ga, gb := k.ga, k.gb
	for len(ga) > 0 || len(gb) > 0 {
		var key uint64
		if len(gb) == 0 || len(ga) > 0 && ga[0].key <= gb[0].key {
			key = ga[0].key
		} else {
			key = gb[0].key
		}
		i, j := 0, 0
		for i < len(ga) && ga[i].key == key {
			i++
		}
		for j < len(gb) && gb[j].key == key {
			j++
		}
		if i > j {
			clashes += i - j
		} else {
			clashes += j - i
		}
		m.walkGroup(ga[:i], gb[:j], set)
		ga, gb = ga[i:], gb[j:]
	}
	return clashes
}

// walkGroup pairs the devices of two groups of the same kind around a net
// pair, when only one device of each side fits the other.
func (m *matcher) walkGroup(ga, gb []end, set func(a, b int32)) {
	if len(ga) > maxOptions || len(gb) > maxOptions {
		return
	}
	best := func(v int32, others []end) int32 {
		at, most, tied := int32(-1), likeness{shared: -1}, false
		for _, o := range others {
			if m.tentative(o.v) >= 0 || m.walk.classes && m.cls[v] != m.cls[o.v] {
				continue
			}
			s, clash := m.linkBy(v, o.v, m.tentative)
			if clash {
				continue
			}
			l := likeness{shared: s, radius: m.agree(v, o.v)}
			switch c := l.compare(most); {
			case c > 0:
				at, most, tied = o.v, l, false
			case c == 0:
				tied = true
			}
		}
		if tied {
			m.walk.open = true
			return -1
		}
		return at
	}
	for _, g := range ga {
		if w := best(g.v, gb); w >= 0 && m.tentative(g.v) < 0 && best(w, ga) == g.v {
			set(g.v, w)
		}
	}
}

// question is a vertex with several candidates.
type question struct {
	v       int32
	options []int32
	score   float64
}

// decide explores the candidates of the questions and pairs the vertices
// whose best candidate goes furthest ahead of the next one. Two choices are
// made together only when their explorations do not meet, since one could
// contradict the other. It returns the number of pairs.
func (m *matcher) decide(qs []question) int {
	type answer struct {
		question
		values        []float64
		margin, value float64
		exact         bool
	}
	var out []answer
	for _, q := range qs {
		an := answer{question: q, value: math.Inf(-1)}
		second := math.Inf(-1)
		for _, w := range q.options {
			s := m.explore(q.v, w, exploreClashes)
			an.values = append(an.values, s)
			if s > an.value {
				an.value, second, an.exact = s, an.value, m.walk.exact
			} else if s > second {
				second = s
			}
		}
		if len(q.options) > 1 {
			an.margin = an.value - second
		}
		out = append(out, an)
	}
	// Exact answers first: a vertex whose counterpart is missing must not
	// take that of another one.
	slices.SortStableFunc(out, func(p, q answer) int {
		if p.exact != q.exact {
			if p.exact {
				return -1
			}
			return 1
		}
		return cmp.Or(-cmp.Compare(p.margin, q.margin), -cmp.Compare(p.value, q.value), cmp.Compare(p.v, q.v))
	})
	n := 0
	blind := false
	seen := map[int32]bool{}
	for _, p := range out {
		if blind {
			break
		}
		at := -1
	options:
		for i, w := range p.options {
			if p.values[i] < p.value || seen[w] || seen[p.v] {
				continue
			}
			m.explore(p.v, w, exploreClashes)
			for _, t := range m.walk.touched {
				if seen[t] {
					continue options
				}
			}
			at = i
			break
		}
		if at < 0 {
			continue
		}
		// A choice that nothing supports is made alone.
		if (m.walk.open || !p.exact) && p.margin == 0 && len(p.options) > 1 {
			if n > 0 {
				continue
			}
			blind = true
		}
		for _, t := range m.walk.touched {
			seen[t] = true
		}
		meth := Partial
		if m.isNet(p.v) {
			meth = Vote
			m.st.Votes++
		} else {
			m.st.Partial++
		}
		m.commitPair(p.v, p.options[at], meth, 0, p.score)
		n++
	}
	return n
}

// Walks of seedExact may go through exactFree vertices, and through every
// vertex of the circuit exactWork times on average; then the next stage
// starts, so that the time stays linear.
const (
	exactFree = 1 << 22
	exactWork = 4
)

// seedStage says what two nets need in common to be paired by seed.
type seedStage int

const (
	// seedExact: the walks from them meet no difference.
	seedExact seedStage = iota
	// seedSized: the devices around them have the same sizes.
	seedSized
	// seedClosest: any sizes, the closest first.
	seedClosest
)

// islands are the unpaired nets of both sides by profile, for the parts of
// the circuit that no pair reaches.
type islands struct {
	stage  seedStage
	level  int // radius of the profiles of the groups, profileRounds at first
	size   []float64
	groups []island
	at     int
	built  bool
	walked int // vertices that the walks of seedExact went through
}

// island is a group of unpaired nets with the same profile: the A nets to
// ask about, the most certain first, and the B nets by size.
type island struct {
	a, b []int32
}

// seed pairs nets of parts of the circuit that no pair reaches, with the
// same neighbourhood, so that extension can go on from there. The stages go
// from the most certain to last, and rare neighbourhoods come first in each.
func (m *matcher) seed(last seedStage) int {
	s := &m.ext.isl
	for s.stage <= last && !m.cancelled() {
		if s.stage == seedExact && m.exactDone() {
			s.stage, s.level, s.built = seedSized, profileRounds, false
		}
		if !s.built {
			if s.level < 2 {
				s.stage++
				s.level = profileRounds
				continue
			}
			m.buildIslands(s)
		}
		for ; s.at < len(s.groups); s.at++ {
			// One net at a time: its choice decides around it what the
			// next one would have to guess.
			g := &s.groups[s.at]
			for len(g.a) > 0 {
				v := g.a[0]
				g.a = g.a[1:]
				if m.partner[v] >= 0 {
					continue
				}
				options := m.sameSize(v, g.b, s)
				if s.stage == seedExact {
					options = m.exactOnly(v, options)
				}
				if len(options) > 0 {
					return m.decide([]question{{v, options, 0}})
				}
			}
		}
		s.level--
		s.built = false
	}
	return 0
}

// exactDone reports whether the walks of seedExact have gone far enough.
func (m *matcher) exactDone() bool {
	return m.ext.isl.walked > exactWork*len(m.cls)+exactFree
}

// exactOnly keeps the first net from which a walk meets no difference.
func (m *matcher) exactOnly(v int32, options []int32) []int32 {
	for i, w := range options {
		if m.exactDone() {
			break
		}
		m.explore(v, w, 1)
		m.ext.isl.walked += len(m.walk.touched)
		if m.walk.exact {
			return options[i : i+1]
		}
	}
	return nil
}

// sameTolerance is the difference of size of two nets that have the same
// devices around them.
const sameTolerance = 1e-4

// sameSize returns the unpaired B nets of a group, which is ordered by size,
// that come closest to A net v; only those of its size before seedClosest.
func (m *matcher) sameSize(v int32, b []int32, s *islands) []int32 {
	hi, _ := slices.BinarySearchFunc(b, s.size[v], func(w int32, x float64) int { return cmp.Compare(s.size[w], x) })
	lo := hi - 1
	gap := func(i int) float64 { return math.Abs(s.size[b[i]] - s.size[v]) }
	var out []int32
	for len(out) < maxOptions && (lo >= 0 || hi < len(b)) {
		i := hi
		if hi == len(b) || lo >= 0 && gap(lo) <= gap(hi) {
			i = lo
			lo--
		} else {
			hi++
		}
		if s.stage != seedClosest && gap(i) > sameTolerance {
			break
		}
		if w := b[i]; m.partner[w] < 0 && m.fit(v, w) {
			out = append(out, w)
		}
	}
	return out
}

func (m *matcher) profileAt(v int32, level int) uint64 {
	return m.ext.profile[int(m.ext.row[v])*profileRounds+level-1]
}

// buildIslands groups the unpaired nets by profile, the rarest first.
func (m *matcher) buildIslands(s *islands) {
	if s.size == nil {
		s.size = m.netSizes()
	}
	s.built, s.at, s.groups = true, 0, nil
	index := map[uint64]int{}
	for v := int32(0); v < int32(len(m.cls)); v++ {
		if !m.isNet(v) || !m.active[v] || m.partner[v] >= 0 {
			continue
		}
		key := m.profileAt(v, s.level)
		i, ok := index[key]
		if !ok {
			i = len(s.groups)
			index[key] = i
			s.groups = append(s.groups, island{})
		}
		if g := &s.groups[i]; m.isA(v) {
			g.a = append(g.a, v)
		} else {
			g.b = append(g.b, v)
		}
	}
	s.groups = slices.DeleteFunc(s.groups, func(g island) bool { return len(g.a) == 0 || len(g.b) == 0 })
	slices.SortStableFunc(s.groups, func(g, h island) int {
		return cmp.Compare(len(g.a)+len(g.b), len(h.a)+len(h.b))
	})
	for _, g := range s.groups {
		slices.SortFunc(g.b, func(v, w int32) int {
			return cmp.Or(cmp.Compare(s.size[v], s.size[w]), cmp.Compare(v, w))
		})
		gap := make(map[int32]float64, len(g.a))
		for _, v := range g.a {
			gap[v] = math.Inf(1)
			i, _ := slices.BinarySearchFunc(g.b, s.size[v], func(w int32, x float64) int { return cmp.Compare(s.size[w], x) })
			for _, j := range []int{i - 1, i} {
				if j >= 0 && j < len(g.b) {
					gap[v] = min(gap[v], math.Round(math.Abs(s.size[g.b[j]]-s.size[v])/sameTolerance))
				}
			}
		}
		slices.SortFunc(g.a, func(v, w int32) int { return cmp.Or(cmp.Compare(gap[v], gap[w]), cmp.Compare(v, w)) })
	}
}
