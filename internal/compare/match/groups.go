package match

import (
	"slices"

	"github.com/florian-devin/nvn/internal/classify"
)

// Interchangeable groups (REQ-CMP-058): the devices or nets of a side that
// nothing tells apart, so that the pairs made among them are one choice
// among equals. They are the classes of a stable partition of each side
// alone, in which what decides a pair without choosing (anchors, unique
// colours, equal names, sizes, separate parts) is taken into account.
//
// The partition that refinement leaves before the first choice is already
// stable: only its classes with several vertices of one side are looked at.

// Group is a set of interchangeable devices, or of interchangeable nets.
type Group struct {
	// A and B are the numbers of its members on each side, paired or not.
	A, B int32
}

// open is a vertex that refinement alone did not tell from another one of
// its side, with its class at that time.
type open struct{ v, class int32 }

// listOpen returns the open vertices, in vertex order. It is called when
// refinement is stable and nothing has been chosen yet.
func (m *matcher) listOpen() []open {
	var out []open
	for v, c := range m.cls {
		if c < 0 || m.frozen[c] {
			continue
		}
		n := m.cntA[c]
		if !m.isA(int32(v)) {
			n = m.end[c] - m.start[c] - n
		}
		if n > 1 {
			out = append(out, open{int32(v), c})
		}
	}
	return out
}

// groups fills the interchangeable groups of r. It takes over the
// partition of m, which matching no longer needs.
func (m *matcher) groups(r *Result, opened []open) {
	if len(opened) == 0 {
		return
	}
	isOpen := make([]bool, len(m.cls))
	for _, o := range opened {
		isOpen[o.v] = true
	}
	m.ties.marks = [2][]uint64{}
	var ends endMarks
	marks := m.makeMarks(fineMark, func(v int32) bool {
		// The ends of a MOS that is not open still tell its nets apart.
		return isOpen[v] || classify.IsMOS(m.device(v).Kind)
	}, &ends)
	m.markEdges(&ends)
	// What is known around an open vertex: refinement only follows the
	// others from now on.
	for _, o := range opened {
		for _, e := range m.adj[m.adjStart[o.v]:m.adjStart[o.v+1]] {
			if !isOpen[e.to] {
				marks[o.v] += splitmix(splitmix(uint64(e.to)) ^ e.mix)
			}
		}
	}
	split := 0 // opened[:split] is side A
	for split < len(opened) && m.isA(opened[split].v) {
		split++
	}
	for i := range m.cls {
		m.cls[i] = 0
	}
	var sides [2]*matcher
	m.pool().For(2, func(s int) {
		vs := opened[:split]
		if s == 1 {
			vs = opened[split:]
		}
		sides[s] = m.oneSide(vs, marks)
	})
	if sides[0].stop || sides[1].stop {
		m.stop = true
		return
	}

	// The classes of the two sides linked by a pair are one group: the
	// choices of both sides add up.
	na := int32(len(sides[0].start))
	uf := newForest(int(na) + len(sides[1].start))
	node := func(v int32) int32 {
		if m.isA(v) {
			return m.cls[v]
		}
		return na + m.cls[v]
	}
	paired := make([]bool, len(uf))
	for _, o := range opened {
		p := m.partner[o.v]
		if p < 0 {
			continue
		}
		if isOpen[p] {
			uf.union(node(o.v), node(p))
		}
		paired[node(o.v)] = true
	}
	count := make([]Group, len(uf))
	some := make([]bool, len(uf))
	add := func(root, v int32) {
		if m.isA(v) {
			count[root].A++
		} else {
			count[root].B++
		}
	}
	for _, o := range opened {
		root := uf.find(node(o.v))
		add(root, o.v)
		some[root] = some[root] || paired[node(o.v)]
		if p := m.partner[o.v]; p >= 0 && !isOpen[p] {
			add(root, p)
		}
	}
	id := make([]int32, len(uf))
	set := func(v, g int32) {
		switch {
		case m.isNet(v) && m.isA(v):
			r.NetGroupA[m.local(v)] = g
		case m.isNet(v):
			r.NetGroupB[m.local(v)] = g
		case m.isA(v):
			r.DevGroupA[v] = g
		default:
			r.DevGroupB[m.local(v)] = g
		}
	}
	for _, o := range opened {
		root := uf.find(node(o.v))
		if !some[root] || max(count[root].A, count[root].B) < 2 {
			continue
		}
		if id[root] == 0 {
			if r.Groups == nil {
				r.DevGroupA, r.DevGroupB = make([]int32, m.nda), make([]int32, m.ndb)
				r.NetGroupA, r.NetGroupB = make([]int32, m.nna), make([]int32, m.nnb)
			}
			r.Groups = append(r.Groups, count[root])
			id[root] = int32(len(r.Groups))
		}
		set(o.v, id[root])
		if p := m.partner[o.v]; p >= 0 && !isOpen[p] {
			set(p, id[root])
		}
	}
}

// markEdges labels the drain and source edges with the parameters of that end
// too (ad, ps, ...), so that refinement sees which net they are on.
func (m *matcher) markEdges(ends *endMarks) {
	if ends.drain == nil {
		return
	}
	// The edges of a net are in the order of the devices and of their pins
	// (see build).
	fill := slices.Clone(m.adjStart[:len(m.cls)])
	for v := range int32(len(m.cls)) {
		if m.isNet(v) {
			continue
		}
		at := m.adjStart[v]
		for _, p := range m.device(v).Pins {
			if p.Net < 0 {
				continue
			}
			e := &m.adj[at]
			at++
			switch p.Role {
			case "d":
				e.mix = splitmix(e.mix^ends.drain[v]) | 1
			case "s":
				e.mix = splitmix(e.mix^ends.source[v]) | 1
			}
			m.adj[fill[e.to]].mix = e.mix
			fill[e.to]++
		}
	}
}

// oneSide refines the open vertices of one side. The matcher it returns
// shares the vertex arrays of m, of which it only writes those of its side.
// Class 0 stands for all the other vertices, which refinement has already
// taken into account.
func (m *matcher) oneSide(vs []open, marks []uint64) *matcher {
	x := &matcher{a: m.a, b: m.b, o: m.o, nda: m.nda, nna: m.nna, ndb: m.ndb, nnb: m.nnb,
		adjStart: m.adjStart, adj: m.adj, active: m.active, partner: m.partner, label: m.label,
		cls: m.cls, pos: m.pos, mark: m.mark, sig: m.sig, epoch: m.epoch}
	x.frozen[x.newClass(0, 0, 0)] = true
	type key struct {
		class int32
		mark  uint64
	}
	ids := map[key]int32{}
	of := make([]int32, len(vs))
	var size []int32
	for i, o := range vs {
		k := key{class: o.class}
		if p := m.partner[o.v]; p >= 0 && m.name(o.v) != "" && m.name(o.v) == m.name(p) {
			// Its name says which one it is.
			k = key{class: -1 - o.v}
		} else if k.mark = marks[o.v]; m.isNet(o.v) {
			if m.net(o.v).Ground {
				k.mark++
			}
		} else {
			k.mark += m.shape(o.v)
			if !m.o.MatchModel {
				k.mark += splitmix(hashString(m.device(o.v).ModelKey))
			}
		}
		c, ok := ids[k]
		if !ok {
			c = int32(len(size))
			ids[k] = c
			size = append(size, 0)
		}
		of[i] = c
		size[c]++
	}
	at := int32(0)
	for _, n := range size {
		c := x.newClass(at, at, 0)
		at += n
		x.enqueue(c)
	}
	x.elems = make([]int32, len(vs))
	for i, o := range vs {
		c := of[i] + 1
		x.elems[x.end[c]], x.pos[o.v], x.cls[o.v] = o.v, x.end[c], c
		x.end[c]++
		if m.isA(o.v) {
			x.cntA[c]++
		}
	}
	x.refine()
	for !x.cancelled() && x.splitParts() {
		x.refine()
	}
	return x
}

// splitParts splits the classes by the part of the circuit that their
// vertices are in, which refinement does not see: two rings of different
// lengths look the same to it. The parts are those that remain connected
// without the classes of at most n vertices, for n = 1, 2, 4, …: larger n
// find the parts joined by a net of their own. It reports whether a class
// was split.
func (m *matcher) splitParts() bool {
	largest := int32(0)
	for c := range m.start {
		largest = max(largest, m.end[c]-m.start[c])
	}
	size := func(v int32) int32 { return m.end[m.cls[v]] - m.start[m.cls[v]] }
	index := func(v int32) int32 { return m.pos[v] }
	for n := int32(1); n < largest && !m.cancelled(); n *= 2 {
		uf := newForest(len(m.elems))
		for _, v := range m.elems {
			if m.isNet(v) || size(v) <= n {
				continue
			}
			for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
				if size(e.to) > n { // 0 for the vertices that are not open
					uf.union(index(v), index(e.to))
				}
			}
		}
		sum := make([]uint64, len(m.elems))
		for _, v := range m.elems {
			if size(v) > n {
				sum[uf.find(index(v))] += splitmix(uint64(m.cls[v]))
			}
		}
		var touched []int32
		for c := range m.start {
			vs := m.elems[m.start[c]:m.end[c]]
			if int32(len(vs)) <= n {
				continue
			}
			differ := false
			for i, v := range vs {
				m.sig[v] = sum[uf.find(m.start[c]+int32(i))]
				differ = differ || m.sig[v] != m.sig[vs[0]]
			}
			if differ {
				touched = append(touched, vs...)
			}
		}
		if len(touched) > 0 {
			m.splitTouched(touched)
			return true
		}
	}
	return false
}

// forest is a union-find structure.
type forest []int32

func newForest(n int) forest {
	f := make(forest, n)
	for i := range f {
		f[i] = int32(i)
	}
	return f
}

func (f forest) find(x int32) int32 {
	for f[x] != x {
		f[x] = f[f[x]]
		x = f[x]
	}
	return x
}

// union keeps the smallest index as the root.
func (f forest) union(x, y int32) {
	x, y = f.find(x), f.find(y)
	if x < y {
		f[y] = x
	} else {
		f[x] = y
	}
}

// at returns the group of a device or net, 0 for none.
func at(groups []int32, i int32) int32 {
	if i < 0 || int(i) >= len(groups) {
		return 0
	}
	return groups[i]
}

// DevGroup returns the interchangeable group of a device pair, or of a
// one-sided device (the other index is -1): its number, from 1, or 0.
func (r *Result) DevGroup(ia, ib int32) int32 {
	return max(at(r.DevGroupA, ia), at(r.DevGroupB, ib))
}

// NetGroup returns the interchangeable group of a net pair, as DevGroup.
func (r *Result) NetGroup(ia, ib int32) int32 {
	return max(at(r.NetGroupA, ia), at(r.NetGroupB, ib))
}

// Others is the number of other members of group g, on the side that has
// the most.
func (r *Result) Others(g int32) int32 {
	return max(r.Groups[g-1].A, r.Groups[g-1].B) - 1
}

// AppendGroups adds the groups of the comparison of another cell, whose
// devices and nets come after the first da and db devices and na and nb nets.
func (r *Result) AppendGroups(o *Result, da, db, na, nb int) {
	if len(o.Groups) == 0 {
		return
	}
	first := int32(len(r.Groups))
	add := func(to []int32, off int, from []int32) []int32 {
		to = append(to, make([]int32, off-len(to))...)
		for _, g := range from {
			if g > 0 {
				g += first
			}
			to = append(to, g)
		}
		return to
	}
	r.DevGroupA, r.DevGroupB = add(r.DevGroupA, da, o.DevGroupA), add(r.DevGroupB, db, o.DevGroupB)
	r.NetGroupA, r.NetGroupB = add(r.NetGroupA, na, o.NetGroupA), add(r.NetGroupB, nb, o.NetGroupB)
	r.Groups = append(r.Groups, o.Groups...)
}
