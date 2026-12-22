package elab

import (
	"sort"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// CellUse is a cell reachable from the top cell, with the number of times
// it is instantiated in the flattened hierarchy (1 for the top cell).
type CellUse struct {
	Cell      *ir.Subckt
	Instances int64
	// Children is the number of instance elements in the cell body.
	Children int
}

// Hierarchy is the cell hierarchy of a side, for the per-subcircuit mode
// (specs/comparison/hierarchy.md#mode-2-per-subcircuit).
type Hierarchy struct {
	Top       string
	TopReason string
	// Used are the cells reachable from the top cell: the top cell first,
	// then depth first in element order. A nested definition comes after
	// the cell it is defined in.
	Used []CellUse
	// Unused are the other definitions that are not black boxes.
	Unused []*ir.Subckt
	Diags  ir.Diags
	Fatal  bool
}

// Flat reports whether the top cell instantiates no cell.
func (h *Hierarchy) Flat() bool { return len(h.Used) <= 1 }

// Cells chooses the top cell like Elaborate and lists the cells below it.
func Cells(nl *ir.Netlist, o Options) *Hierarchy {
	if o.Pool == nil {
		o.Pool = parallel.New(1)
	}
	d := &Design{Side: nl.Side, Netlist: nl}
	e := &elaborator{nl: nl, o: o, d: d}
	e.index()
	h := &Hierarchy{}
	var starts []*ir.Subckt
	if o.AllCells {
		// No top cell: every root, then the definitions no root reaches
		// (cells of a recursion), in name order.
		h.TopReason = "all-cells"
		starts = e.roots()
		for _, s := range e.allSubckts() {
			if !e.hidden(s) {
				starts = append(starts, s)
			}
		}
		if len(starts) == 0 {
			h.Diags.Addf("ELAB-E-NO-TOP", nil, "side %s: no subcircuit to compare", nl.Side)
			h.Fatal = true
			return h
		}
	} else {
		top := e.chooseTop()
		h.Diags.Append(&d.Diags)
		if top == nil {
			h.Fatal = true
			return h
		}
		h.Top, h.TopReason = d.Top, d.TopReason
		starts = []*ir.Subckt{top}
	}
	// Edges with multiplicity, and the depth-first order of first visits.
	edges := map[*ir.Subckt]map[*ir.Subckt]int64{}
	children := map[*ir.Subckt]int{}
	var order []*ir.Subckt
	var post []*ir.Subckt
	state := map[*ir.Subckt]int{} // 1 on the stack, 2 done
	var walk func(s *ir.Subckt, depth int)
	walk = func(s *ir.Subckt, depth int) {
		state[s] = 1
		order = append(order, s)
		for i := range s.Elements {
			el := &s.Elements[i]
			if el.Kind != ir.KindInstance {
				continue
			}
			children[s]++
			c := e.child(s, el)
			if c == nil || state[c] == 1 || depth >= MaxDepth {
				continue
			}
			if edges[s] == nil {
				edges[s] = map[*ir.Subckt]int64{}
			}
			edges[s][c]++
			if state[c] == 0 {
				walk(c, depth+1)
			}
		}
		state[s] = 2
		post = append(post, s)
	}
	count := map[*ir.Subckt]int64{}
	for _, s := range starts {
		if state[s] == 0 {
			walk(s, 0)
			count[s] = 1 // a root counts once
		}
	}
	for i := len(post) - 1; i >= 0; i-- {
		p := post[i]
		for c, k := range edges[p] {
			count[c] += count[p] * k
		}
	}
	for _, s := range order {
		h.Used = append(h.Used, CellUse{Cell: s, Instances: count[s], Children: children[s]})
	}
	for _, s := range e.allSubckts() {
		if state[s] == 0 && !e.hidden(s) {
			h.Unused = append(h.Unused, s)
		}
	}
	return h
}

// hidden reports whether the content of a definition is not compared: it
// is a black box, or it is defined inside one.
func (e *elaborator) hidden(s *ir.Subckt) bool {
	for ; s != nil; s = s.Parent {
		if e.blackbox(s) {
			return true
		}
	}
	return false
}

// Unreached lists the top-level definitions that the top cell of d does
// not reach, in file and line order, for the side-by-side source
// (specs/ui/screens/source.md). top is the design's top cell ("" with
// reason "implicit" for the top level); with no single top cell (every
// cell compared, REQ-CMP-022) it returns nil. Definitions replaced by
// another of the same name are listed too. The elements of a cell are
// scanned in parallel shards on pool.
func Unreached(nl *ir.Netlist, top, reason string, pool *parallel.Pool) []*ir.Subckt {
	if pool == nil {
		pool = parallel.New(1)
	}
	e := &elaborator{nl: nl, d: &Design{Side: nl.Side, Netlist: nl}}
	var start *ir.Subckt
	switch {
	case reason == "implicit":
		start = nl.Top
	case top != "":
		if start = lookupSub(nl.Subckts, top, false); start == nil {
			start = lookupSub(nl.Subckts, top, true)
		}
	}
	if start == nil {
		return nil
	}
	seen := map[*ir.Subckt]bool{start: true}
	stack := []*ir.Subckt{start}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		// Each shard lists the distinct cells its elements instantiate;
		// they are merged in shard order.
		shards := parallel.Shards(len(s.Elements), 1<<14)
		found := make([][]*ir.Subckt, len(shards))
		pool.For(len(shards), func(si int) {
			local := map[*ir.Subckt]bool{}
			for i := shards[si][0]; i < shards[si][1]; i++ {
				el := &s.Elements[i]
				if el.Master == "" {
					continue
				}
				if c := e.child(s, el); c != nil && !local[c] {
					local[c] = true
					found[si] = append(found[si], c)
				}
			}
		})
		for _, cs := range found {
			for _, c := range cs {
				if !seen[c] {
					seen[c] = true
					stack = append(stack, c)
				}
			}
		}
	}
	var out []*ir.Subckt
	folded := func(s *ir.Subckt) bool {
		return s.Parent == nil && !seen[s] && s.Loc.Valid() && s.End.Valid() && s.End.File == s.Loc.File
	}
	for _, s := range nl.Subckts {
		if folded(s) {
			out = append(out, s)
		}
	}
	for _, s := range nl.Superseded {
		if folded(s) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Loc.File != out[j].Loc.File {
			return out[i].Loc.File < out[j].Loc.File
		}
		return out[i].Loc.Line < out[j].Loc.Line
	})
	return out
}
