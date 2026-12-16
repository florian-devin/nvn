package parse

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/discover"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
)

// spefFile is the assembly state of a SPEF file: its design cell and the
// instances named by its *I records (specs/parsing/dialects/spef.md).
type spefFile struct {
	design *ir.Subckt
	delim  string
	insts  map[string]*spefInst
	order  []*spefInst
	warned map[string]bool
}

type spefInst struct {
	name  string
	cell  string
	pins  map[string]string // pin key → node
	names []string          // pin names, first spelling, in order
	loc   ir.Loc
}

// pin records an *I record of the file.
func (s *spefFile) pin(inst, pin, node, cell string, loc ir.Loc) {
	k := ir.Key(inst)
	in := s.insts[k]
	if in == nil {
		in = &spefInst{name: inst, pins: map[string]string{}, loc: loc}
		s.insts[k] = in
		s.order = append(s.order, in)
	}
	if in.cell == "" {
		in.cell = cell
	}
	pk := ir.Key(pin)
	if _, ok := in.pins[pk]; !ok {
		in.pins[pk] = node
		in.names = append(in.names, pin)
	}
}

// spefOpen opens the design cell of a SPEF file (REQ-DIA-012).
func (a *assembler) spefOpen(r *fileResult, f *frame) {
	name := r.spef.Design
	if name == "" {
		name = filepath.Base(r.path)
		name = strings.TrimSuffix(name, ".gz")
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	s := &ir.Subckt{Name: name, Ports: []string{}, Body: ir.BodyFull, Loc: ir.Loc{File: f.id, Line: 1, Col: 1, EndLine: 1},
		Elements: []ir.Element{}, Parent: a.scope()}
	if len(a.scopes) == 1 {
		s.Parent = nil
	}
	a.scopes = append(a.scopes, s)
	f.spef = &spefFile{design: s, delim: string(r.spef.Delim), insts: map[string]*spefInst{}, warned: map[string]bool{}}
}

// spefClose builds the black-box instances of the file's *I records and
// closes its design cell (REQ-DIA-015).
func (a *assembler) spefClose(r *fileResult, f *frame) {
	sf := f.spef
	if sf == nil || a.scope() != sf.design {
		return
	}
	s := sf.design
	// Ports of each master: the pins of all its instances.
	type cell struct {
		name  string
		ports []string
		seen  map[string]bool
		loc   ir.Loc
	}
	cells := map[string]*cell{}
	var order []*cell
	master := func(in *spefInst) string {
		if in.cell != "" {
			return in.cell
		}
		return "spef_cell"
	}
	for _, in := range sf.order {
		m := master(in)
		c := cells[ir.Key(m)]
		if c == nil {
			c = &cell{name: m, seen: map[string]bool{}, loc: in.loc}
			cells[ir.Key(m)] = c
			order = append(order, c)
		}
		for _, p := range in.names {
			if pk := ir.Key(p); !c.seen[pk] {
				c.seen[pk] = true
				c.ports = append(c.ports, p)
			}
		}
	}
	for _, c := range order {
		c.ports = sortPins(c.ports)
		d := &ir.Subckt{Name: c.name, Ports: c.ports, Body: ir.BodyFull, Loc: c.loc, End: c.loc,
			Elements: []ir.Element{}, Parent: s}
		if s.Subckts == nil {
			s.Subckts = map[string]*ir.Subckt{}
		}
		s.Subckts[ir.Key(c.name)] = d
	}
	if len(sf.order) > 0 {
		els := make([]ir.Element, 0, len(sf.order))
		for _, in := range sf.order {
			c := cells[ir.Key(master(in))]
			nodes := make([]string, len(c.ports))
			for i, p := range c.ports {
				n, ok := in.pins[ir.Key(p)]
				if !ok {
					n = in.name + sf.delim + p // a pin of its own
				}
				nodes[i] = n
			}
			els = append(els, ir.Element{Name: in.name, Prefix: "x", Nodes: nodes, Master: c.name, Loc: in.loc})
		}
		a.runs[s] = append(a.runs[s], els)
	}
	s.End = ir.Loc{File: f.id, Line: int32(r.lines), Col: 1, EndLine: int32(r.lines)}
	f.dspfNet = -1
	a.endSubckt(f)
	f.spef = nil
}

// sortPins orders the ports of a SPEF cell: MOS terminals (pins named d,
// g, s and b only) as d g s [b], the missing ones added, so that a
// device type rule gives the roles by position; natural order otherwise.
func sortPins(ps []string) []string {
	rank := map[string]int{"d": 0, "g": 1, "s": 2, "b": 3}
	mos := true
	spell := [4]string{"D", "G", "S", "B"}
	bulk := false
	for _, p := range ps {
		r, ok := rank[ir.Key(p)]
		if !ok {
			mos = false
			break
		}
		spell[r] = p
		bulk = bulk || r == 3
	}
	if mos && len(ps) > 0 {
		if bulk {
			return spell[:]
		}
		return spell[:3]
	}
	sort.SliceStable(ps, func(i, j int) bool { return discover.NaturalLess(ps[i], ps[j]) })
	return ps
}

// spefItem handles the SPEF items that are not DSPF records.
func (a *assembler) spefItem(it *item.Item, f *frame) {
	l := it.Loc
	switch it.Kind {
	case item.SPEFPort:
		sf := f.spef
		if sf == nil || a.scope() != sf.design {
			return
		}
		s := sf.design
		for i := 0; i+1 < len(it.Names); i += 2 {
			s.Ports = append(s.Ports, it.Names[i])
			s.PortDirs = append(s.PortDirs, ir.PinDir(it.Names[i+1]))
		}
	case item.Unsupported:
		var msg string
		switch it.Name {
		case "spef-rnet":
			msg = "reduced SPEF nets (*R_NET, *R_PNET) are not supported; skipped"
		case "spef-define":
			msg = "hierarchical SPEF (*DEFINE, *PDEFINE) is not supported; ignored"
		default:
			return
		}
		if f.spef != nil {
			if f.spef.warned[it.Name] {
				return
			}
			f.spef.warned[it.Name] = true
		}
		a.diags.Addf("PAR-W-UNSUPPORTED", &l, "%s", msg)
	}
}
