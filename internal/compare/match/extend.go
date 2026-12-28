package match

import (
	"cmp"
	"math"
	"slices"

	"github.com/florian-devin/nvn/internal/parallel"
)

// Extension pairs what refinement could not, near a structural difference,
// step by step from the pairs already made (specs/comparison/matching.md,
// step 6): a device is only compared with the unpaired devices of the nets
// it shares with its counterpart, and a net with the nets that the paired
// devices around it reach. An error then stays next to the difference
// instead of shifting a whole regular structure.

const (
	// profileRounds is the radius of the neighbourhood profiles.
	profileRounds = 6
	// localNet is the number of pins up to which a net says where a device
	// is; larger nets (supplies, clocks) connect devices that have nothing
	// else in common.
	localNet = 1024
	// crowd is the number of equal candidates from which a device waits for
	// another of its nets to be paired.
	crowd = 16
	// guessShare is the share of the undecided nets (one in guessShare, at
	// least one) that a majority may pair before the others are looked at
	// again.
	guessShare = 64
)

// extension is the state of the extension stage. It is created when
// refinement and tie-breaking are first stuck.
type extension struct {
	// profile holds profileRounds colours for each vertex that was unpaired
	// when extension started: its neighbourhood of radius 1, 2, … at that
	// time. row gives the place of a vertex in it, -1 for the others.
	profile []uint64
	row     []int32
	// log lists the pairs made since they were last looked at (A
	// vertices).
	log []int32
	// devs are the unpaired A devices to look at, nets the unpaired A
	// nets; queued marks the vertices in them.
	devs, nets []int32
	queued     []bool
	// stalled are the devices with several candidates that were not looked
	// at more closely yet, asked those that stayed undecided.
	stalled, asked []int32
	// open are the nets on which the devices around them do not all agree,
	// before a majority is looked for, split those without one.
	open, split []int32
	// heard counts, for the unpaired nets with more than localNet pins, how
	// often a device on them was paired.
	heard map[int32]int
	isl   islands
	ev    *evidence
	// odd are the devices and nets whose only candidate leaves lopsided
	// nets opposite each other. They wait until nothing else is left to do;
	// lenient is set while they are looked at.
	odd     []int32
	lenient bool
}

// startExtension computes the profiles and queues what touches a pair.
func (m *matcher) startExtension() {
	n := len(m.cls)
	x := &extension{queued: make([]bool, n), heard: map[int32]int{}}
	m.profiles(x)
	x.ev = newEvidence(len(x.profile) / profileRounds)
	x.isl.level = profileRounds
	m.ext = x
	for v := int32(0); v < m.nda+m.nna; v++ {
		if m.partner[v] >= 0 {
			x.log = append(x.log, v)
		}
	}
}

// profiles computes the colours of the unpaired vertices by neighbourhood
// radius. Paired vertices have the colour of their pair.
func (m *matcher) profiles(x *extension) {
	n := int32(len(m.cls))
	x.row = make([]int32, n)
	rows := int32(0)
	cur, next := make([]uint64, n), make([]uint64, n)
	for v := int32(0); v < n; v++ {
		x.row[v] = -1
		if p := m.partner[v]; p >= 0 {
			cur[v] = splitmix(uint64(min(v, p)) + 1<<40)
			next[v] = cur[v]
			continue
		}
		x.row[v] = rows
		rows++
		cur[v] = 1
		if !m.isNet(v) {
			cur[v] = m.label[v]
		}
	}
	x.profile = make([]uint64, int(rows)*profileRounds)
	shards := parallel.Shards(int(n), buildShard)
	for r := 0; r < profileRounds; r++ {
		m.pool().For(len(shards), func(si int) {
			for v := int32(shards[si][0]); v < int32(shards[si][1]); v++ {
				if x.row[v] < 0 {
					continue
				}
				h := splitmix(cur[v])
				for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
					h += splitmix(cur[e.to] ^ e.mix)
				}
				next[v] = h
				x.profile[int(x.row[v])*profileRounds+r] = h
			}
		})
		cur, next = next, cur
	}
}

// leftover reports whether both sides have unpaired devices.
func (m *matcher) leftover() bool {
	left := func(from, to int32) bool {
		for v := from; v < to; v++ {
			if m.partner[v] < 0 {
				return true
			}
		}
		return false
	}
	return left(0, m.nda) && left(m.nda+m.nna, m.nda+m.nna+m.ndb)
}

// agree is the radius up to which the neighbourhoods of two vertices are
// the same; for the walks of tie-breaking, whether they are in one class.
func (m *matcher) agree(v, w int32) int {
	if m.walk.classes {
		if m.cls[v] == m.cls[w] {
			return 1
		}
		return 0
	}
	a := m.ext.profile[int(m.ext.row[v])*profileRounds:][:profileRounds]
	b := m.ext.profile[int(m.ext.row[w])*profileRounds:][:profileRounds]
	r := 0
	for r < profileRounds && a[r] == b[r] {
		r++
	}
	return r
}

func (m *matcher) degree(v int32) int32 { return m.adjStart[v+1] - m.adjStart[v] }

// queue adds an unpaired A vertex to a work list.
func (x *extension) queue(list *[]int32, v int32) {
	if !x.queued[v] {
		x.queued[v] = true
		*list = append(*list, v)
	}
}

// absorb queues what the last pairs may decide: the unpaired devices of a
// paired net, the unpaired nets of a paired device or next to a paired
// net, and the devices that had a paired device as another candidate.
func (m *matcher) absorb() {
	x := m.ext
	nets := func(d int32) {
		for _, e := range m.adj[m.adjStart[d]:m.adjStart[d+1]] {
			if m.partner[e.to] >= 0 || !m.active[e.to] {
				continue
			}
			if m.degree(e.to) > localNet {
				// Counting the votes of a large net after every pair
				// would be quadratic: it is done after 1, 2, 4… pairs.
				x.heard[e.to]++
				if n := x.heard[e.to]; n&(n-1) != 0 {
					continue
				}
			}
			x.queue(&x.nets, e.to)
		}
	}
	for _, v := range x.log {
		if m.isNet(v) {
			m.noteClues(v)
			for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
				if m.partner[e.to] < 0 {
					x.queue(&x.devs, e.to)
				} else {
					nets(e.to)
				}
			}
			continue
		}
		nets(v)
		for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
			if m.partner[e.to] < 0 || m.degree(e.to) > crowd {
				continue
			}
			for _, f := range m.adj[m.adjStart[e.to]:m.adjStart[e.to+1]] {
				if m.partner[f.to] < 0 {
					x.queue(&x.devs, f.to)
				}
			}
		}
	}
	x.log = x.log[:0]
}

// link compares the pins of two devices of equal labels: how many are on
// nets paired with each other, and whether a pin is on a paired net that
// the other device does not reach in the same class (a contradiction: the
// two devices differ whatever the other nets become).
func (m *matcher) link(v, w int32) (shared int, clash bool) {
	return m.linkBy(v, w, m.paired)
}

func (m *matcher) linkBy(v, w int32, partner func(int32) int32) (shared int, clash bool) {
	ea := m.adj[m.adjStart[v]:m.adjStart[v+1]]
	eb := m.adj[m.adjStart[w]:m.adjStart[w+1]]
	var small [16]bool
	used := small[:]
	if len(eb) > len(small) {
		used = make([]bool, len(eb))
	}
next:
	for _, e := range ea {
		p := partner(e.to)
		if p < 0 {
			continue
		}
		for j, f := range eb {
			if !used[j] && f.to == p && f.mix == e.mix {
				used[j] = true
				shared++
				continue next
			}
		}
		clash = true
	}
	for j, f := range eb {
		if !used[j] && partner(f.to) >= 0 {
			clash = true
		}
	}
	return shared, clash
}

// around lists the unpaired devices of the other side that have the label
// of v and share its least connected paired net.
func (m *matcher) around(v int32, out []int32) []int32 {
	best, deg := int32(-1), int32(localNet+1)
	for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
		if p := m.partner[e.to]; p >= 0 {
			if d := max(m.degree(p), m.degree(e.to)); d < deg {
				best, deg = p, d
			}
		}
	}
	if best < 0 {
		return out
	}
	last := int32(-1)
	for _, e := range m.adj[m.adjStart[best]:m.adjStart[best+1]] {
		// The devices of a net are in order: equal ones follow each other.
		if w := e.to; w != last && m.partner[w] < 0 && m.label[w] == m.label[v] {
			out = append(out, w)
			last = w
		}
	}
	return out
}

// likeness orders the candidates of a device: pins on nets paired with
// each other, equal names, radius of the common neighbourhood, parameter
// distance.
type likeness struct {
	shared, radius int
	same           bool
	dist           float64
}

func (x likeness) compare(y likeness) int {
	if c := cmp.Compare(x.shared, y.shared); c != 0 {
		return c
	}
	if x.same != y.same {
		if x.same {
			return 1
		}
		return -1
	}
	if c := cmp.Compare(x.radius, y.radius); c != 0 {
		return c
	}
	return -cmp.Compare(x.dist, y.dist)
}

// choice is the best candidate of a device.
type choice struct {
	w    int32
	like likeness
	// ties is the number of candidates with as many shared pins; equal
	// that of candidates that nothing tells apart.
	ties, equal int
}

// choose finds the best candidate of device v among the unpaired devices
// that share its least connected paired net; buf is reused.
func (m *matcher) choose(v int32, buf []int32) (choice, []int32) {
	buf = m.fitting(v, buf)
	c := choice{w: -1, ties: len(buf)}
	if len(buf) == 0 || len(buf) > crowd {
		return c, buf
	}
	shared, _ := m.link(v, buf[0])
	for _, w := range buf {
		va, vb := v, w
		if !m.isA(v) {
			va, vb = w, v
		}
		l := likeness{shared: shared, radius: m.agree(v, w), same: m.sameName(va, vb), dist: m.gap(va, vb)}
		switch k := l.compare(c.like); {
		case c.w < 0 || k > 0:
			c.w, c.like, c.equal = w, l, 1
		case k == 0:
			c.equal++
		}
	}
	return c, buf
}

// fitting lists the candidates of device v that share the most nets with
// it, and at least the share partial_match_threshold of its pins.
func (m *matcher) fitting(v int32, buf []int32) []int32 {
	all := m.around(v, buf[:0])
	most, n := 1, 0
	for _, w := range all {
		s, clash := m.link(v, w)
		if clash || s < most || float64(s) < m.o.PartialThreshold*float64(m.degree(v)) {
			continue
		}
		if s > most {
			most, n = s, 0
		}
		all[n] = w
		n++
	}
	return all[:n]
}

// extend pairs devices and nets step by step from the pairs already made.
// It returns the number of pairs.
func (m *matcher) extend() int {
	if !m.leftover() {
		return 0
	}
	if m.ext == nil {
		m.startExtension()
	}
	total := 0
	for !m.cancelled() {
		n := m.extendDevices(false)
		n += m.extendNets(false)
		if n == 0 {
			n = m.pairByClues()
		}
		if n == 0 {
			// Weaker evidence, only once nothing else is left to do.
			if n = m.extendNets(true); n == 0 {
				if n = m.extendDevices(true); n == 0 {
					if n = m.decide(m.questions()); n == 0 {
						if n = m.seed(seedSized); n == 0 {
							n = m.extendOdd()
						}
					}
				}
			}
		}
		if n == 0 {
			break
		}
		total += n
		m.refine()
	}
	return total
}

// extendOdd looks at the devices and nets that waited because their only
// candidate leaves lopsided nets opposite each other.
func (m *matcher) extendOdd() int {
	x := m.ext
	for _, v := range x.odd {
		if m.isNet(v) {
			x.open = append(x.open, v)
		} else {
			x.stalled = append(x.stalled, v)
		}
	}
	x.odd, x.lenient = nil, true
	n := m.extendNets(true)
	if n == 0 {
		n = m.extendDevices(true)
	}
	x.lenient = false
	return n
}

// extendDevices pairs the queued devices with their only candidate. With
// stalled, it looks at the devices left over, and pairs those that names,
// profiles or parameters tell apart.
func (m *matcher) extendDevices(stalled bool) int {
	x := m.ext
	m.absorb()
	list := x.devs
	x.devs = nil
	if stalled {
		slices.Sort(x.stalled)
		list, x.stalled = slices.Compact(x.stalled), nil
	}
	var buf []int32
	var sure []pick
	for _, v := range list {
		if !stalled {
			x.queued[v] = false
		}
		if m.partner[v] >= 0 {
			continue
		}
		var c, d choice
		// A device without candidate, or with too many, is queued again
		// when another of its nets is paired.
		if c, buf = m.choose(v, buf); c.w < 0 {
			continue
		}
		if d, buf = m.choose(c.w, buf); d.w < 0 {
			continue
		}
		mutual := d.like.compare(c.like) == 0
		if !x.lenient && m.uneven(v, c.w) {
			x.odd = append(x.odd, v)
			continue
		}
		switch {
		case mutual && c.ties == 1 && d.ties == 1:
			sure = append(sure, pick{v, c.w, c.like})
		case !stalled:
			x.stalled = append(x.stalled, v)
		default:
			if mutual && c.equal == 1 && d.equal == 1 && c.like.radius > 1 {
				sure = append(sure, pick{v, c.w, c.like})
			}
			x.asked = append(x.asked, v)
		}
	}
	slices.SortStableFunc(sure, func(p, q pick) int {
		return cmp.Or(-p.like.compare(q.like), cmp.Compare(p.a, q.a))
	})
	n := 0
	for _, c := range sure {
		if m.partner[c.a] >= 0 || m.partner[c.b] >= 0 {
			continue
		}
		score := float64(c.like.shared) / float64(max(m.degree(c.a), m.degree(c.b)))
		m.commitPair(c.a, c.b, Partial, 0, score)
		m.st.Partial++
		n++
	}
	return n
}

type pick struct {
	a, b int32
	like likeness
}

// landing gives, for pin class mix of the devices a and b, the pairs of
// nets that their pins are left on once the pins on nets with a partner are
// set aside. One net on each side is a pair; two on each side are paired
// when their neighbourhoods tell which is which (n is then 2, and na, nb
// are the nets in that order). open reports nets that cannot be told apart,
// uneven that the sides have different numbers of them.
func (m *matcher) landing(a, b int32, mix uint64, partner func(int32) int32) (na, nb [2]int32, n int, open, uneven bool) {
	left := func(d int32) (out [2]int32, n int) {
		for _, e := range m.adj[m.adjStart[d]:m.adjStart[d+1]] {
			if e.mix != mix || partner(e.to) >= 0 || n > 0 && e.to == out[0] || n > 1 && e.to == out[1] {
				continue
			}
			if n < 2 {
				out[n] = e.to
			}
			n++
		}
		return out, n
	}
	na, ka := left(a)
	nb, kb := left(b)
	switch {
	case ka != kb:
		return na, nb, 0, false, true
	case ka <= 1:
		return na, nb, ka, false, false
	case ka == 2:
		straight := m.agree(na[0], nb[0]) + m.agree(na[1], nb[1])
		crossed := m.agree(na[0], nb[1]) + m.agree(na[1], nb[0])
		if crossed > straight {
			nb[0], nb[1] = nb[1], nb[0]
		}
		if crossed != straight {
			return na, nb, 2, false, false
		}
	}
	return na, nb, 0, true, false
}

// opposite returns the unpaired net that the pin of paired device v on net
// net lands on, on the partner of v. ok is false when several are possible;
// the net is -1 when there is none.
func (m *matcher) opposite(v, net int32, mix uint64) (int32, bool) {
	na, nb, n, open, _ := m.landing(v, m.partner[v], mix, m.paired)
	for i := 0; i < n; i++ {
		if na[i] == net {
			return nb[i], true
		}
	}
	return -1, !open
}

// paired returns the partner of a vertex, -1 without one.
func (m *matcher) paired(v int32) int32 { return m.partner[v] }

// ballot counts where the pins of the paired devices around net v land:
// the net with the most votes, its votes, those of the next one and the
// number of pins that voted.
func (m *matcher) ballot(v int32) (best int32, votes, second, total int) {
	var small [8]struct {
		w int32
		n int
	}
	tally := small[:0]
	for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
		if m.partner[e.to] < 0 {
			continue
		}
		w, ok := m.opposite(e.to, v, e.mix)
		if !ok {
			continue
		}
		total++
		if w < 0 {
			continue
		}
		i := 0
		for i < len(tally) && tally[i].w != w {
			i++
		}
		if i == len(tally) {
			tally = append(tally, struct {
				w int32
				n int
			}{w, 0})
		}
		tally[i].n++
	}
	best = -1
	for _, t := range tally {
		if t.n > votes || t.n == votes && t.w < best {
			best, votes, second = t.w, t.n, votes
		} else if t.n > second {
			second = t.n
		}
	}
	return best, votes, second, total
}

// extendNets pairs the queued nets on which the paired devices around them
// agree. A single pin decides only between nets whose devices look the
// same; weak lifts that and accepts a majority.
func (m *matcher) extendNets(weak bool) int {
	x := m.ext
	m.absorb()
	list := x.nets
	x.nets = nil
	if weak {
		slices.Sort(x.open)
		list, x.open = slices.Compact(x.open), nil
	}
	type pair struct {
		a, b          int32
		votes, radius int
		share         float64
	}
	var out []pair
	for _, v := range list {
		if !weak {
			x.queued[v] = false
		}
		if m.partner[v] >= 0 {
			continue
		}
		if weak {
			x.split = append(x.split, v)
		} else {
			x.open = append(x.open, v)
		}
		w, votes, second, total := m.ballot(v)
		if w < 0 || !m.fit(v, w) || !m.active[w] {
			continue
		}
		if !x.lenient && m.lopsided(v, w) {
			if weak {
				x.odd = append(x.odd, v)
			}
			continue
		}
		back, bv, bs, bt := m.ballot(w)
		if back != v {
			continue
		}
		r := m.agree(v, w)
		if !weak && (votes < total || bv < bt || votes < 2 && r == 0) {
			continue
		}
		if weak && (votes <= second || bv <= bs || 2*votes < total) {
			continue
		}
		out = append(out, pair{v, w, votes, r, float64(votes) / math.Max(1, float64(total))})
	}
	slices.SortStableFunc(out, func(p, q pair) int {
		return cmp.Or(-cmp.Compare(p.share, q.share), -cmp.Compare(p.votes, q.votes), -cmp.Compare(p.radius, q.radius), cmp.Compare(p.a, q.a))
	})
	limit := len(out)
	if weak {
		limit = 1 + len(out)/guessShare
	}
	n := 0
	for _, p := range out {
		if n == limit {
			x.open = append(x.open, p.a)
			continue
		}
		if m.partner[p.a] >= 0 || m.partner[p.b] >= 0 {
			continue
		}
		m.commitPair(p.a, p.b, Vote, 0, p.share)
		m.st.Votes++
		n++
	}
	return n
}

// questions lists nets that the devices around them send to different
// nets, else devices with several candidates.
func (m *matcher) questions() []question {
	x := m.ext
	var out []question
	slices.Sort(x.split)
	nets := slices.Compact(x.split)
	x.split = nil
	for i, v := range nets {
		if len(out) == maxQuestions {
			x.split = append(x.split, nets[i:]...)
			break
		}
		if m.partner[v] >= 0 || m.degree(v) > localNet {
			continue
		}
		var options []int32
		total := 0
		for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
			if m.partner[e.to] < 0 {
				continue
			}
			w, _ := m.opposite(e.to, v, e.mix)
			if w >= 0 && m.fit(v, w) && !m.lopsided(v, w) {
				total++
				if len(options) < maxOptions && !slices.Contains(options, w) {
					options = append(options, w)
				}
			}
		}
		if len(options) > 0 {
			out = append(out, question{v, options, 1 / float64(total)})
			x.split = append(x.split, v)
		}
	}
	if len(out) > 0 {
		return out
	}
	slices.Sort(x.asked)
	list := slices.Compact(x.asked)
	x.asked = nil
	for i, v := range list {
		if len(out) == maxQuestions {
			x.asked = append(x.asked, list[i:]...)
			break
		}
		if m.partner[v] >= 0 {
			continue
		}
		if options := m.fitting(v, nil); len(options) > 0 && len(options) <= crowd {
			shared, _ := m.link(v, options[0])
			out = append(out, question{v, options, float64(shared) / float64(m.degree(v))})
			x.asked = append(x.asked, v)
		}
	}
	return out
}
