package compare

import (
	"cmp"
	"math"
	"slices"
	"sort"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/parallel"
)

// capOnly pairs the nets that only capacitors reach, such as floating fill
// shapes: matching, which follows devices, leaves them out (REQ-CMP-067).
// Their capacitance is what tells them apart, so nets are paired by the
// capacitance they have to nets that are paired already, first when it is
// equal, then by similarity.
type capOnly struct {
	c    *Compare
	pool *parallel.Pool
	side [2]capSideNets
}

// capSideNets is one side of capOnly.
type capSideNets struct {
	d       *elab.Design
	partner []elab.NetID // on the other side, -1 when unpaired
	free    []bool       // a net that only capacitors reach, not paired yet
	nets    []elab.NetID // those nets, in order
	start   []int32      // the neighbours of net n are adj[start[n]:start[n+1]]
	adj     []capEdge
	color   []uint64
}

// capEdge is the capacitance of a net to a neighbour. The values of the
// pairs with a factor are multiples of it.
type capEdge struct {
	net    elab.NetID
	factor uint64 // 0 for farads
	val    float64
}

// Limits of the similarity pairing.
const (
	capColorRounds = 4  // how far apart a difference is seen by colours
	capNearRounds  = 24 // passes of similarity pairing
	capClearRatio  = 2  // how much farther the second candidate of a clear choice is
	capClearGap    = 1e-3
	capNearSmall   = 20000 // nets looked at again, whatever their number
	capNearWork    = 2     // and passes over all of them, then
	capNearWindow  = 8     // candidates taken on each side of a position
	capMaxDistance = .5    // nets that differ by more are not the same net
	capStrongest   = 2     // neighbours used to look for candidates
	capUnknown     = -2    // neighbour that stands for any unpaired net
)

// capOnlyNets extends the net pairs of the matching with those of the nets
// that only capacitors reach.
func (c *Compare) capOnlyNets(ca, cb *capPairs, pool *parallel.Pool) [2][]elab.NetID {
	m := c.Match
	x := &capOnly{c: c, pool: pool}
	x.side[0] = capSideNets{d: c.A.Design, partner: m.NetA}
	x.side[1] = capSideNets{d: c.B.Design, partner: m.NetB}
	pool.For(2, func(i int) {
		s := &x.side[i]
		active, pairs := m.ActiveA, ca
		if i == 1 {
			active, pairs = m.ActiveB, cb
		}
		s.free = make([]bool, len(s.d.Nets))
		mark := func(n elab.NetID) {
			nt := &s.d.Nets[n]
			s.free[n] = s.partner[n] < 0 && !active[n] && !nt.Ground && !nt.Global
		}
		for j := range pairs.num {
			mark(pairs.num[j].Nets[0])
			mark(pairs.num[j].Nets[1])
		}
		for j := range pairs.fac {
			mark(pairs.fac[j].Nets[0])
			mark(pairs.fac[j].Nets[1])
		}
		for n := range s.free {
			if s.free[n] {
				s.nets = append(s.nets, elab.NetID(n))
			}
		}
	})
	if len(x.side[0].nets) == 0 || len(x.side[1].nets) == 0 {
		return [2][]elab.NetID{m.NetA, m.NetB}
	}
	pool.For(2, func(i int) {
		s := &x.side[i]
		s.partner = slices.Clone(s.partner)
		s.link([]*capPairs{ca, cb}[i])
	})
	x.equal()
	// Many passes for few nets, few for many: the work stays linear.
	work, limit := 0, capNearSmall+capNearWork*len(x.side[0].nets)
	for round := 0; round < capNearRounds; round++ {
		n, left := x.near(work >= limit)
		if n == 0 || work >= limit {
			break
		}
		work += left
	}
	return [2][]elab.NetID{x.side[0].partner, x.side[1].partner}
}

// link lists the neighbours of the free nets.
func (s *capSideNets) link(pairs *capPairs) {
	each := func(f func(from elab.NetID, e capEdge)) {
		add := func(p *elab.CapPair, factor uint64) {
			v := p.Sum.Float64()
			for k := 0; k < 2; k++ {
				if s.free[p.Nets[k]] {
					f(p.Nets[k], capEdge{p.Nets[1-k], factor, v})
				}
			}
		}
		for i := range pairs.num {
			add(&pairs.num[i], 0)
		}
		for i := range pairs.fac {
			add(&pairs.fac[i].CapPair, hashText(pairs.fac[i].factor)|1)
		}
	}
	s.start = make([]int32, len(s.free)+1)
	each(func(n elab.NetID, _ capEdge) { s.start[n+1]++ })
	for i := range s.free {
		s.start[i+1] += s.start[i]
	}
	s.adj = make([]capEdge, s.start[len(s.free)])
	at := slices.Clone(s.start)
	each(func(n elab.NetID, e capEdge) {
		s.adj[at[n]] = e
		at[n]++
	})
}

func (s *capSideNets) edges(n elab.NetID) []capEdge { return s.adj[s.start[n]:s.start[n+1]] }

func hashText(t string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(t); i++ {
		h = (h ^ uint64(t[i])) * 1099511628211
	}
	return h
}

func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// cell returns the compared cell pair of a net: nets of different cells
// are never paired.
func (x *capOnly) cell(side int, n elab.NetID) int {
	cs := x.c.cellNets
	return sort.Search(len(cs), func(i int) bool { return cs[i][side][1] > int(n) })
}

// known is a neighbour as both sides name it: the net of side B that a
// paired neighbour stands for. ok is false for an unpaired one.
func (x *capOnly) known(side int, n elab.NetID) (id elab.NetID, ok bool) {
	if p := x.side[side].partner[n]; p < 0 {
		return 0, false
	} else if side == 0 {
		return p, true
	}
	return n, true
}

func (x *capOnly) port(side int, n elab.NetID) bool { return x.side[side].d.Nets[n].Port }

// colors gives the free nets a colour that depends on their capacitance
// to paired nets and on the colours of their unpaired neighbours: equal
// colours have the same capacitance all around.
func (x *capOnly) colors(side int) {
	s := &x.side[side]
	s.color = make([]uint64, len(s.free))
	next := make([]uint64, len(s.free))
	shards := parallel.Shards(len(s.nets), rowShard)
	for round := 0; round <= capColorRounds; round++ {
		x.pool.For(len(shards), func(si int) {
			for _, n := range s.nets[shards[si][0]:shards[si][1]] {
				h := mix(uint64(x.cell(side, n))<<1 | b2u(x.port(side, n)))
				if round > 0 {
					h = mix(s.color[n])
					for _, e := range s.edges(n) {
						h += mix(x.edgeColor(side, e))
					}
				}
				next[n] = h
			}
		})
		s.color, next = next, s.color
	}
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// edgeColor identifies a neighbour and the capacitance to it.
func (x *capOnly) edgeColor(side int, e capEdge) uint64 {
	h := mix(math.Float64bits(e.val)) + mix(e.factor)*3
	if id, ok := x.known(side, e.net); ok {
		return h + mix(uint64(id)*2+1)*5
	}
	if x.side[side].free[e.net] {
		return h + mix(x.side[side].color[e.net]*2)*5
	}
	return h // a net with devices that has no counterpart
}

func (x *capOnly) pair(a, b elab.NetID) {
	x.side[0].partner[a], x.side[1].partner[b] = b, a
	x.side[0].free[a], x.side[1].free[b] = false, false
}

// equal pairs the nets of equal colours, those of the same name first,
// and follows each pair to the neighbours that go with it.
func (x *capOnly) equal() {
	x.colors(0)
	x.colors(1)
	groups := map[uint64][]elab.NetID{}
	b := &x.side[1]
	for _, n := range b.nets {
		groups[b.color[n]] = append(groups[b.color[n]], n)
	}
	names := x.names()
	a := &x.side[0]
	for _, n := range a.nets {
		if w, ok := names[n]; ok && a.free[n] && b.free[w] && a.color[n] == b.color[w] {
			x.follow(n, w)
		}
	}
	for _, n := range a.nets {
		if !a.free[n] {
			continue
		}
		g := groups[a.color[n]]
		for len(g) > 0 && !b.free[g[0]] {
			g = g[1:]
		}
		groups[a.color[n]] = g
		if len(g) > 0 {
			x.follow(n, g[0])
		}
	}
}

// names maps the free nets of A to the free net of B of the same name, in
// the same cell.
func (x *capOnly) names() map[elab.NetID]elab.NetID {
	type key struct {
		cell int
		name string
	}
	byName := map[key]elab.NetID{}
	b := &x.side[1]
	for _, n := range b.nets {
		if nm := b.d.Nets[n].Norm; nm != "" {
			byName[key{x.cell(1, n), nm}] = n
		}
	}
	out := map[elab.NetID]elab.NetID{}
	a := &x.side[0]
	for _, n := range a.nets {
		if w, ok := byName[key{x.cell(0, n), a.d.Nets[n].Norm}]; ok {
			out[n] = w
		}
	}
	return out
}

// follow pairs two nets, then their free neighbours of equal colours and
// capacitance, from net to net.
func (x *capOnly) follow(n, w elab.NetID) {
	a, b := &x.side[0], &x.side[1]
	x.pair(n, w)
	todo := [][2]elab.NetID{{n, w}}
	type key struct {
		color, factor uint64
		val           float64
	}
	for len(todo) > 0 {
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		var near map[key][]elab.NetID
		for _, e := range b.edges(p[1]) {
			if b.free[e.net] {
				if near == nil {
					near = map[key][]elab.NetID{}
				}
				k := key{b.color[e.net], e.factor, e.val}
				near[k] = append(near[k], e.net)
			}
		}
		if near == nil {
			continue
		}
		for _, e := range a.edges(p[0]) {
			if !a.free[e.net] {
				continue
			}
			k := key{a.color[e.net], e.factor, e.val}
			g := near[k]
			for len(g) > 0 && !b.free[g[0]] {
				g = g[1:]
			}
			near[k] = g
			if len(g) > 0 {
				x.pair(e.net, g[0])
				todo = append(todo, [2]elab.NetID{e.net, g[0]})
			}
		}
	}
}

// capKey is a neighbour in a signature: a net of side B, or
// capUnknown.
type capKey struct {
	net    elab.NetID
	factor uint64
}

type capTerm struct {
	capKey
	val float64
}

// signature sums the capacitance of a net per known neighbour, in key
// order; each unknown neighbour has a term, in order of value.
func (x *capOnly) signature(side int, n elab.NetID) []capTerm {
	var out []capTerm
	for _, e := range x.side[side].edges(n) {
		k := capKey{capUnknown, e.factor}
		if id, ok := x.known(side, e.net); ok {
			k.net = id
		}
		out = append(out, capTerm{k, e.val})
	}
	slices.SortFunc(out, func(a, b capTerm) int {
		return cmp.Or(cmp.Compare(a.net, b.net), cmp.Compare(a.factor, b.factor), cmp.Compare(a.val, b.val))
	})
	k := 0
	for i := range out {
		if k > 0 && out[i].net != capUnknown && out[k-1].capKey == out[i].capKey {
			out[k-1].val += out[i].val
			continue
		}
		out[k] = out[i]
		k++
	}
	return out[:k]
}

// capDistance is the share of the capacitance of two nets that differs:
// 0 for equal signatures, 1 for nets without a common neighbour.
func capDistance(a, b []capTerm) float64 {
	diff, sum := 0.0, 0.0
	for len(a) > 0 || len(b) > 0 {
		o := 0
		switch {
		case len(a) == 0:
			o = 1
		case len(b) == 0:
			o = -1
		default:
			o = cmp.Or(cmp.Compare(a[0].net, b[0].net), cmp.Compare(a[0].factor, b[0].factor))
		}
		va, vb := 0.0, 0.0
		if o <= 0 {
			va, a = a[0].val, a[1:]
		}
		if o >= 0 {
			vb, b = b[0].val, b[1:]
		}
		diff += math.Abs(va - vb)
		sum += math.Abs(va) + math.Abs(vb)
	}
	if sum == 0 {
		return 0
	}
	return diff / sum
}

// near pairs the free nets by similarity, the closest first, and returns
// the number of pairs and of nets of A looked at. The last pass takes
// every choice, clear or not. Each net is compared with a bounded number of
// candidates: those with the nearest capacitance to one of its main
// neighbours.
func (x *capOnly) near(last bool) (pairs, nets int) {
	var free [2][]elab.NetID
	var sigs [2][][]capTerm
	type entry struct {
		val float64
		i   int32
	}
	type listKey struct {
		cell int
		capKey
	}
	var lists [2]map[listKey][]entry
	for side := range lists {
		s := &x.side[side]
		for _, n := range s.nets {
			if s.free[n] {
				free[side] = append(free[side], n)
			}
		}
		sigs[side] = make([][]capTerm, len(free[side]))
		shards := parallel.Shards(len(free[side]), rowShard)
		x.pool.For(len(shards), func(si int) {
			for i := shards[si][0]; i < shards[si][1]; i++ {
				sigs[side][i] = x.signature(side, free[side][i])
			}
		})
		lists[side] = map[listKey][]entry{}
		for i, sig := range sigs[side] {
			cell := x.cell(side, free[side][i])
			for _, t := range sig {
				k := listKey{cell, t.capKey}
				lists[side][k] = append(lists[side][k], entry{t.val, int32(i)})
			}
		}
		for _, l := range lists[side] {
			slices.SortFunc(l, func(a, b entry) int { return cmp.Or(cmp.Compare(a.val, b.val), cmp.Compare(a.i, b.i)) })
		}
	}
	if len(free[0]) == 0 || len(free[1]) == 0 {
		return 0, 0
	}
	names := x.names()
	at := make(map[elab.NetID]int32, len(free[1]))
	for i, n := range free[1] {
		at[n] = int32(i)
	}
	type cand struct {
		dist float64
		same bool
		a, b int32
	}
	shards := parallel.Shards(len(free[0]), rowShard)
	found := make([][]cand, len(shards))
	x.pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			n, sig := free[0][i], sigs[0][i]
			cell := x.cell(0, n)
			seen := map[int32]bool{}
			named, hasNamed := names[n]
			try := func(j int32) {
				if seen[j] || x.port(0, n) != x.port(1, free[1][j]) {
					return
				}
				seen[j] = true
				if d := capDistance(sig, sigs[1][j]); d < capMaxDistance {
					found[si] = append(found[si], cand{d, hasNamed && named == free[1][j], int32(i), j})
				}
			}
			if j, ok := at[named]; hasNamed && ok {
				try(j)
			}
			main := slices.Clone(sig)
			slices.SortStableFunc(main, func(a, b capTerm) int { return cmp.Compare(math.Abs(b.val), math.Abs(a.val)) })
			for _, t := range main[:min(len(main), capStrongest)] {
				k := listKey{cell, t.capKey}
				lb := lists[1][k]
				window := func(p int) {
					for q := max(0, p-capNearWindow); q < min(len(lb), p+capNearWindow); q++ {
						try(lb[q].i)
					}
				}
				p, _ := slices.BinarySearchFunc(lb, t.val, func(e entry, v float64) int { return cmp.Compare(e.val, v) })
				window(p)
				// Many nets of one value: also those of the same rank.
				la := lists[0][k]
				r, _ := slices.BinarySearchFunc(la, entry{t.val, int32(i)}, func(e, v entry) int {
					return cmp.Or(cmp.Compare(e.val, v.val), cmp.Compare(e.i, v.i))
				})
				window(r)
			}
		}
	})
	all := slices.Concat(found...)
	slices.SortFunc(all, func(p, q cand) int {
		return cmp.Or(cmp.Compare(p.dist, q.dist), -cmp.Compare(b2u(p.same), b2u(q.same)), cmp.Compare(p.a, q.a), cmp.Compare(p.b, q.b))
	})
	// The clear choices first: a pair whose two nets have no other
	// candidate nearly as close. They tell the nets around them apart in
	// the next pass. When no choice is clear, the closest candidates are
	// taken as they come, a few at a time.
	type best struct {
		n      int
		second float64
	}
	var bests [2][]best
	bests[0], bests[1] = make([]best, len(free[0])), make([]best, len(free[1]))
	for _, p := range all {
		for _, q := range []*best{&bests[0][p.a], &bests[1][p.b]} {
			if q.n++; q.n == 2 {
				q.second = p.dist
			}
		}
	}
	n := 0
	for _, clear := range []bool{true, false} {
		for i, p := range all {
			if !clear && !last && n > 0 && i > len(all)/8 {
				break // the next pass knows better
			}
			a, b := free[0][p.a], free[1][p.b]
			if !x.side[0].free[a] || !x.side[1].free[b] {
				continue
			}
			if clear {
				ambiguous := false
				for _, q := range []best{bests[0][p.a], bests[1][p.b]} {
					ambiguous = ambiguous || q.n > 1 && q.second < capClearRatio*p.dist+capClearGap
				}
				if ambiguous {
					continue
				}
			}
			x.pair(a, b)
			n++
		}
		if n > 0 && !last {
			break
		}
	}
	return n, len(free[0])
}
