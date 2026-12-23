package match

import (
	"cmp"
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
	open   bool
	queue  [][2]int32
	ga, gb []end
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
	return m.ext.walk.partner[v]
}

// explore follows the pair (v, w) and returns how well the two sides agree
// around it. The vertices it went through are in m.ext.walk.touched until
// the next exploration.
func (m *matcher) explore(v, w int32) int {
	k := &m.ext.walk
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
	pairs, clashes := 0, 0
	for i := 0; i < len(k.queue) && pairs < exploreDevices && clashes < exploreClashes; i++ {
		a, b := k.queue[i][0], k.queue[i][1]
		if !m.isNet(a) {
			pairs++
			clashes += m.walkDevice(a, b, set)
		} else if m.degree(a) <= exploreNet && m.degree(b) <= exploreNet {
			clashes += m.walkNet(a, b, set)
		}
	}
	for _, t := range k.touched {
		k.partner[t] = -1
	}
	return pairs - clashCost*clashes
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
		m.ext.walk.open = m.ext.walk.open || open
		if uneven {
			clashes++
		}
		for j := 0; j < n; j++ {
			if x, y := na[j], nb[j]; m.fit(min(x, y), max(x, y)) {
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
	k := &m.ext.walk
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
			if m.tentative(o.v) >= 0 {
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
			m.ext.walk.open = true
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
		values        []int
		margin, value int
	}
	var out []answer
	for _, q := range qs {
		an := answer{question: q}
		second := 0
		for i, w := range q.options {
			s := m.explore(q.v, w)
			an.values = append(an.values, s)
			if i == 0 || s > an.value {
				an.value, second = s, an.value
			} else if i == 1 || s > second {
				second = s
			}
		}
		if len(q.options) > 1 {
			an.margin = an.value - second
		}
		out = append(out, an)
	}
	slices.SortStableFunc(out, func(p, q answer) int {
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
			m.explore(p.v, w)
			for _, t := range m.ext.walk.touched {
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
		if m.ext.walk.open && p.margin == 0 && len(p.options) > 1 {
			if n > 0 {
				continue
			}
			blind = true
		}
		for _, t := range m.ext.walk.touched {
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

// islands are the unpaired nets of both sides by profile, for the parts of
// the circuit that no pair reaches.
type islands struct {
	level int // radius of the profiles of list, profileRounds at first
	list  []int32
	at    int
	built bool
}

// seed pairs two nets of a part of the circuit that no pair reaches, with
// the same neighbourhood, so that extension can go on from there. Nets
// with rare neighbourhoods come first.
func (m *matcher) seed() int {
	s := &m.ext.isl
	for !m.cancelled() {
		if !s.built {
			if s.level < 2 {
				return 0
			}
			m.buildIslands(s)
		}
		for s.at < len(s.list) {
			// One group of nets with the same profile.
			key := m.profileAt(s.list[s.at], s.level)
			i := s.at
			var v int32 = -1
			var options []int32
			for ; i < len(s.list) && m.profileAt(s.list[i], s.level) == key; i++ {
				w := s.list[i]
				if m.partner[w] >= 0 {
					continue
				}
				if m.isA(w) {
					if v < 0 {
						v = w
					}
				} else if v < 0 {
					break
				} else if len(options) < maxOptions && m.fit(v, w) {
					options = append(options, w)
				}
			}
			if v >= 0 && len(options) > 0 {
				if n := m.decide([]question{{v, options, 0}}); n > 0 {
					return n
				}
			}
			for i < len(s.list) && m.profileAt(s.list[i], s.level) == key {
				i++
			}
			s.at = i
		}
		s.level--
		s.built = false
	}
	return 0
}

func (m *matcher) profileAt(v int32, level int) uint64 {
	return m.ext.profile[int(m.ext.row[v])*profileRounds+level-1]
}

// buildIslands lists the unpaired nets by profile, the rarest first, A
// nets before B nets.
func (m *matcher) buildIslands(s *islands) {
	s.built, s.at, s.list = true, 0, s.list[:0]
	size := map[uint64]int{}
	for v := int32(0); v < int32(len(m.cls)); v++ {
		if m.isNet(v) && m.active[v] && m.partner[v] < 0 {
			s.list = append(s.list, v)
			size[m.profileAt(v, s.level)]++
		}
	}
	slices.SortFunc(s.list, func(v, w int32) int {
		p, q := m.profileAt(v, s.level), m.profileAt(w, s.level)
		return cmp.Or(cmp.Compare(size[p], size[q]), cmp.Compare(p, q), cmp.Compare(v, w))
	})
}
