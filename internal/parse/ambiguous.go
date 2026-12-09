package parse

import (
	"math"
	"math/bits"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse/spectre"
)

// ambiguity holds the decisions on ambiguous names: names that look like
// a transistor and contain a logic-gate word (classify.Lookup), such as
// inv_nlvt_buf. They are taken once per side, before the elements are
// classified (specs/parsing/device-classification.md#ambiguous-names).
// A defined cell with a body is always a cell: it is flattened, and its
// content tells what it is. A name without definition (or with an empty
// one) is a transistor when certain transistors are more than half of the
// active devices of the design, counted per instance from its top, and
// every instance of the name has 3 to 6 nodes.
type ambiguity struct {
	names map[string]bool // by ir.Key; true: a transistor
}

// name reports whether an ambiguous name without definition is read as
// a transistor.
func (am *ambiguity) name(n string) bool {
	return am != nil && am.names[ir.Key(n)]
}

// ambName gathers the instances of an ambiguous name without definition.
type ambName struct {
	name               string // as first written
	kind               ir.DeviceKind
	count              int // instances written
	minNodes, maxNodes int
	first              ir.Loc
}

// tally counts active devices: certain transistors, other devices, and
// instances of ambiguous names. Counts saturate instead of overflowing.
type tally struct{ mos, other, amb uint64 }

func (t *tally) add(u tally, n uint64) {
	t.mos = satAdd(t.mos, satMul(u.mos, n))
	t.other = satAdd(t.other, satMul(u.other, n))
	t.amb = satAdd(t.amb, satMul(u.amb, n))
}

func (t tally) total() uint64 { return satAdd(satAdd(t.mos, t.other), t.amb) }

func satAdd(a, b uint64) uint64 {
	if s := a + b; s >= a {
		return s
	}
	return math.MaxUint64
}

func satMul(a, n uint64) uint64 {
	hi, lo := bits.Mul64(a, n)
	if hi != 0 {
		return math.MaxUint64
	}
	return lo
}

// scopeCount is what the elements written in one scope (the top level or
// a subcircuit body) count: their own devices, and the instances of
// defined cells, whose devices count once per instance.
type scopeCount struct {
	own      tally
	children []childCount // in order of first instance
	index    map[*ir.Subckt]int
}

type childCount struct {
	d *ir.Subckt
	n uint64
}

func (c *scopeCount) child(d *ir.Subckt, n uint64) {
	if i, ok := c.index[d]; ok {
		c.children[i].n = satAdd(c.children[i].n, n)
		return
	}
	if c.index == nil {
		c.index = map[*ir.Subckt]int{}
	}
	c.index[d] = len(c.children)
	c.children = append(c.children, childCount{d, n})
}

// ambShard is what one shard of elements counts.
type ambShard struct {
	scopes map[*ir.Subckt]*scopeCount
	order  []*ir.Subckt        // scopes, in order of first element
	names  map[string]*ambName // by ir.Key
	keys   []string            // names, in order of first instance
}

func (c *ambShard) scope(s *ir.Subckt) *scopeCount {
	sc, ok := c.scopes[s]
	if !ok {
		if c.scopes == nil {
			c.scopes = map[*ir.Subckt]*scopeCount{}
		}
		sc = &scopeCount{}
		c.scopes[s] = sc
		c.order = append(c.order, s)
	}
	return sc
}

// hasBody reports whether a definition has content to classify.
func (a *assembler) hasBody(d *ir.Subckt) bool {
	return d.Body == ir.BodyFull && (len(d.Elements) > 0 || len(d.Subckts) > 0 || len(a.paras[d]) > 0)
}

// ambiguities counts the elements of every scope in parallel over fixed
// shards, then decides every ambiguous name from the devices of the
// design: the top level when it has elements, else the subcircuit that
// no other instantiates and that holds the most active devices, each
// cell counted once per instance. Definitions that the design does not
// use (an included cell library) do not count. Decisions are added to the
// diagnostics and to the netlist in a fixed order (REQ-GEN-038).
func (a *assembler) ambiguities(scopes []*ir.Subckt, refs []elemRef, families map[string]ir.DeviceKind) *ambiguity {
	shards := parallel.Shards(len(refs), shardSize)
	outs := make([]ambShard, len(shards))
	a.o.Pool.For(len(shards), func(si int) {
		r := resolver{a: a, diags: &ir.Diags{}, families: families}
		c := &outs[si]
		for _, ref := range refs[shards[si][0]:shards[si][1]] {
			r.count(c, ref.s, &ref.s.Elements[ref.i])
		}
	})
	var total ambShard
	for i := range outs {
		c := &outs[i]
		for _, k := range c.keys {
			n := c.names[k]
			t, ok := total.names[k]
			if !ok {
				if total.names == nil {
					total.names = map[string]*ambName{}
				}
				total.names[k] = n
				total.keys = append(total.keys, k)
				continue
			}
			t.count += n.count
			t.minNodes = min(t.minNodes, n.minNodes)
			t.maxNodes = max(t.maxNodes, n.maxNodes)
		}
	}
	if len(total.names) == 0 {
		return nil
	}
	for i := range outs {
		c := &outs[i]
		for _, s := range c.order {
			sc, t := c.scopes[s], total.scope(s)
			t.own.add(sc.own, 1)
			for _, ch := range sc.children {
				t.child(ch.d, ch.n)
			}
		}
	}

	// Devices of each scope with its cells flattened, memoised; a cell
	// that instantiates itself counts nothing more (ELAB-E-RECURSION).
	flat := map[*ir.Subckt]tally{}
	visiting := map[*ir.Subckt]bool{}
	var flatten func(s *ir.Subckt) tally
	flatten = func(s *ir.Subckt) tally {
		if t, ok := flat[s]; ok {
			return t
		}
		if visiting[s] {
			return tally{}
		}
		visiting[s] = true
		var t tally
		if sc := total.scopes[s]; sc != nil {
			t = sc.own
			for _, ch := range sc.children {
				t.add(flatten(ch.d), ch.n)
			}
		}
		visiting[s] = false
		flat[s] = t
		return t
	}
	root := a.nl.Top
	if len(root.Elements) == 0 {
		used := map[*ir.Subckt]bool{}
		for _, sc := range total.scopes {
			for _, ch := range sc.children {
				used[ch.d] = true
			}
		}
		var best tally
		for _, s := range scopes {
			if s == a.nl.Top || used[s] {
				continue
			}
			if t := flatten(s); t.total() > best.total() {
				root, best = s, t
			}
		}
	}
	design := flatten(root)
	transistorLevel := design.mos > satAdd(design.other, design.amb)

	am := &ambiguity{names: map[string]bool{}}
	if a.nl.AmbiguousNames == nil {
		a.nl.AmbiguousNames = map[string]ir.AmbiguousName{}
	}
	for _, k := range total.keys {
		n := total.names[k]
		mos := transistorLevel && n.minNodes >= 3 && n.maxNodes <= 6
		am.names[k] = mos
		a.nl.AmbiguousNames[k] = ir.AmbiguousName{Name: n.name, Kind: n.kind, MOS: mos}
		l := n.first
		why := ""
		switch {
		case mos:
			why = "read as " + string(n.kind) + ": most active devices of the design are transistors"
		case transistorLevel:
			why = "read as a cell: its instances do not all have 3 to 6 nodes"
		default:
			why = "read as a cell: transistors are not most of the active devices of the design"
		}
		a.diags.Addf("PAR-W-AMBIGUOUS-NAME", &l, "%s looks like a transistor and like a logic cell (%d instances written; %d of the %d active devices of the design, counted per instance, are certain transistors); %s. Set netlist.not_mos_cells or netlist.%s to decide",
			n.name, n.count, design.mos, design.total(), why, userList(n.kind))
	}
	return am
}

// count adds an element to the counts of active devices: certain
// transistors, other devices (diodes, bipolar and junction transistors,
// cells without definition), and ambiguous names. Passive elements,
// sources and instances of defined cells (whose content is counted) are
// not counted.
func (r *resolver) count(c *ambShard, s *ir.Subckt, e *ir.Element) {
	sc := c.scope(s)
	if e.Spectre {
		if d := r.subcktIn(s, e.Master, true); d != nil {
			r.countCell(c, sc, e, d)
			return
		}
		if m := r.modelIn(s, e.Master, true); m != nil {
			countKind(sc, m.Kind)
			return
		}
		if k, ok := r.families[ir.Key(e.Master)]; ok {
			countKind(sc, k)
			return
		}
		if _, ok := spectre.Primitives[e.Master]; ok {
			return
		}
		r.countCell(c, sc, e, nil)
		return
	}
	switch e.Prefix[0] {
	case 'm':
		sc.own.mos++
	case 'd', 'q', 'j':
		sc.own.other++
	case 'x':
		r.countCell(c, sc, e, r.subckt(s, e.Master))
	}
}

func countKind(sc *scopeCount, k ir.DeviceKind) {
	switch {
	case classify.IsMOS(k):
		sc.own.mos++
	case k == ir.KindDiode, k == ir.KindBJT, k == ir.KindJFET:
		sc.own.other++
	}
}

// countCell counts an instance of a cell or device by name; d is its
// definition, nil when it has none.
func (r *resolver) countCell(c *ambShard, sc *scopeCount, e *ir.Element, d *ir.Subckt) {
	res := r.ruleKind(e.Master)
	switch {
	case res.OK:
		sc.own.mos++
	case d != nil && r.a.hasBody(d):
		sc.child(d, 1) // flattened: its content counts once per instance
	case res.Ambiguous:
		sc.own.amb++
		k := ir.Key(e.Master)
		n, ok := c.names[k]
		if !ok {
			if c.names == nil {
				c.names = map[string]*ambName{}
			}
			n = &ambName{name: e.Master, kind: res.Kind, minNodes: len(e.Nodes), maxNodes: len(e.Nodes), first: e.Loc}
			c.names[k] = n
			c.keys = append(c.keys, k)
		}
		n.count++
		n.minNodes = min(n.minNodes, len(e.Nodes))
		n.maxNodes = max(n.maxNodes, len(e.Nodes))
	default:
		sc.own.other++ // a cell kept as a black box
	}
}

// userList is the user list that declares a kind (nmos_cells, pmos_cells).
func userList(k ir.DeviceKind) string {
	return string(k) + "_cells"
}
