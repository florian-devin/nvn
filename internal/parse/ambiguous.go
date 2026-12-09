package parse

import (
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
// active devices of the side and every instance has 3 to 6 nodes.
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
	count              int
	minNodes, maxNodes int
	first              ir.Loc
}

// ambShard is what one shard of elements counts.
type ambShard struct {
	mos, other int
	names      map[string]*ambName // by ir.Key
	order      []string            // keys, in order of first instance
}

// hasBody reports whether a definition has content to classify.
func (a *assembler) hasBody(d *ir.Subckt) bool {
	return d.Body == ir.BodyFull && (len(d.Elements) > 0 || len(d.Subckts) > 0 || len(a.paras[d]) > 0)
}

// ambiguities counts the active devices of the side in parallel over
// fixed shards of elements, then decides every ambiguous name. Decisions
// are added to the diagnostics in a fixed order (REQ-GEN-038).
func (a *assembler) ambiguities(refs []elemRef, families map[string]ir.DeviceKind) *ambiguity {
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
	total.names = map[string]*ambName{}
	for i := range outs {
		c := &outs[i]
		total.mos += c.mos
		total.other += c.other
		for _, k := range c.order {
			n := c.names[k]
			t, ok := total.names[k]
			if !ok {
				total.names[k] = n
				total.order = append(total.order, k)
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
	am := &ambiguity{names: map[string]bool{}}

	// Names without definition, by a vote of the active devices.
	amb := 0
	for _, n := range total.names {
		amb += n.count
	}
	active := total.mos + total.other + amb
	transistorLevel := total.mos > total.other+amb
	for _, k := range total.order {
		n := total.names[k]
		mos := transistorLevel && n.minNodes >= 3 && n.maxNodes <= 6
		am.names[k] = mos
		l := n.first
		why := ""
		switch {
		case mos:
			why = "read as " + string(n.kind) + ": most active devices of the netlist are transistors"
		case transistorLevel:
			why = "read as a cell: its instances do not all have 3 to 6 nodes"
		default:
			why = "read as a cell: transistors are not most of the active devices of the netlist"
		}
		a.diags.Addf("PAR-W-AMBIGUOUS-NAME", &l, "%s looks like a transistor and like a logic cell (%d instances; %d of the %d active devices are certain transistors); %s. Set netlist.not_mos_cells or netlist.%s to decide",
			n.name, n.count, total.mos, active, why, userList(n.kind))
	}
	return am
}

// count adds an element to the counts of active devices: certain
// transistors, other devices (diodes, bipolar and junction transistors,
// cells without definition), and ambiguous names. Passive elements,
// sources and instances of defined cells (whose content is counted) are
// not counted.
func (r *resolver) count(c *ambShard, s *ir.Subckt, e *ir.Element) {
	if e.Spectre {
		if d := r.subcktIn(s, e.Master, true); d != nil {
			r.countCell(c, e, d)
			return
		}
		if m := r.modelIn(s, e.Master, true); m != nil {
			r.countKind(c, m.Kind)
			return
		}
		if k, ok := r.families[ir.Key(e.Master)]; ok {
			r.countKind(c, k)
			return
		}
		if _, ok := spectre.Primitives[e.Master]; ok {
			return
		}
		r.countCell(c, e, nil)
		return
	}
	switch e.Prefix[0] {
	case 'm':
		c.mos++
	case 'd', 'q', 'j':
		c.other++
	case 'x':
		r.countCell(c, e, r.subckt(s, e.Master))
	}
}

func (r *resolver) countKind(c *ambShard, k ir.DeviceKind) {
	switch {
	case classify.IsMOS(k):
		c.mos++
	case k == ir.KindDiode, k == ir.KindBJT, k == ir.KindJFET:
		c.other++
	}
}

// countCell counts an instance of a cell or device by name; d is its
// definition, nil when it has none.
func (r *resolver) countCell(c *ambShard, e *ir.Element, d *ir.Subckt) {
	res := r.ruleKind(e.Master)
	switch {
	case res.OK:
		c.mos++
	case d != nil && r.a.hasBody(d):
		// A defined cell: flattened, its content is counted.
	case res.Ambiguous:
		k := ir.Key(e.Master)
		n, ok := c.names[k]
		if !ok {
			if c.names == nil {
				c.names = map[string]*ambName{}
			}
			n = &ambName{name: e.Master, kind: res.Kind, minNodes: len(e.Nodes), maxNodes: len(e.Nodes), first: e.Loc}
			c.names[k] = n
			c.order = append(c.order, k)
		}
		n.count++
		n.minNodes = min(n.minNodes, len(e.Nodes))
		n.maxNodes = max(n.maxNodes, len(e.Nodes))
	default:
		c.other++ // a cell kept as a black box
	}
}

// userList is the user list that declares a kind (nmos_cells, pmos_cells).
func userList(k ir.DeviceKind) string {
	return string(k) + "_cells"
}
