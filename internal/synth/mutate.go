package synth

import (
	"fmt"
	"math/rand"
)

// A Mutation makes one change that a designer or a layout could make. It
// returns a description, or "" when the netlist has no place for it. The
// change may leave the circuit the same (two equal nets swapped): the
// oracle decides.
type Mutation struct {
	Name string
	// Topology is set when the change is one of connections or devices,
	// not of a value.
	Topology bool
	Apply    func(r *rand.Rand, n *Netlist) string
}

// site draws a random element of the reachable cells that ok accepts.
func site(r *rand.Rand, n *Netlist, ok func(c *Cell, d *Dev) bool) (*Cell, *Dev) {
	type at struct {
		c *Cell
		d *Dev
	}
	var all []at
	for _, c := range n.Used() {
		for _, d := range c.Devs {
			if ok(c, d) {
				all = append(all, at{c, d})
			}
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	x := all[r.Intn(len(all))]
	return x.c, x.d
}

func scaled(r *rand.Rand, v Value) Value {
	f := []Value{Num(2, 0), Num(5, -1), Num(11, -1), Num(105, -2), Num(3, 0), Num(9, -1), Num(1000, 0)}[r.Intn(7)]
	if v.Expr != nil {
		return Op('*', v, f)
	}
	return Num(v.Mant*f.Mant, v.Exp+f.Exp)
}

// valueMutation scales one parameter of a device of the given kinds.
func valueMutation(name, param string, kinds ...Kind) Mutation {
	return Mutation{Name: name, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool {
			_, ok := d.Get(param)
			for _, k := range kinds {
				if d.Kind == k && ok {
					return true
				}
			}
			return false
		})
		if d == nil {
			return ""
		}
		v, _ := d.Get(param)
		if param == "nf" {
			v = Op('+', v, Num(1, 0))
		} else {
			v = scaled(r, v)
		}
		d.Set(param, v)
		return fmt.Sprintf("%s of %s.%s", param, c.Path(), d.Name)
	}}
}

func anyDev(*Cell, *Dev) bool { return true }

func otherNet(r *rand.Rand, c *Cell, not string) string {
	nets := c.Nets()
	for i := 0; i < 20; i++ {
		if x := nets[r.Intn(len(nets))]; x != not {
			return x
		}
	}
	return ""
}

// Mutations lists the injected changes.
var Mutations = []Mutation{
	valueMutation("mos-w", "w", NMOS, PMOS),
	valueMutation("mos-l", "l", NMOS, PMOS),
	valueMutation("mos-nf", "nf", NMOS, PMOS),
	valueMutation("res-value", "r", Res),
	valueMutation("cap-value", "c", Cap),
	valueMutation("ind-value", "l", Ind),
	valueMutation("res-width", "w", Res),
	valueMutation("area", "area", Diode, BJT, JFET),
	valueMutation("perimeter", "pj", Diode),
	{Name: "multiplier", Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool { return !d.Kind.fixed() })
		if d == nil {
			return ""
		}
		v, ok := d.Get("m")
		if !ok {
			v = Num(1, 0)
		}
		d.Set("m", Op('+', v, Num(int64(1+r.Intn(3)), 0)))
		return fmt.Sprintf("m of %s.%s", c.Path(), d.Name)
	}},
	{Name: "model", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool { return len(modelsOf(d.Kind)) > 1 })
		if d == nil {
			return ""
		}
		for _, m := range modelsOf(d.Kind) {
			if m != d.Model {
				d.Model = m
				break
			}
		}
		return fmt.Sprintf("model of %s.%s", c.Path(), d.Name)
	}},
	{Name: "polarity", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool { return d.Kind.MOS() })
		if d == nil {
			return ""
		}
		if d.Kind == NMOS {
			d.Kind, d.Model = PMOS, "pch"
		} else {
			d.Kind, d.Model = NMOS, "nch"
		}
		return fmt.Sprintf("polarity of %s.%s", c.Path(), d.Name)
	}},
	{Name: "rewire", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, anyDev)
		if d == nil || len(d.Nets) == 0 {
			return ""
		}
		i := r.Intn(len(d.Nets))
		x := otherNet(r, c, d.Nets[i])
		if x == "" {
			return ""
		}
		s := fmt.Sprintf("pin %d of %s.%s: %s to %s", i+1, c.Path(), d.Name, d.Nets[i], x)
		d.Nets[i] = x
		return s
	}},
	{Name: "swap-pins", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool { return len(d.Nets) > 1 && d.Kind.ValueParam() == "" })
		if d == nil {
			return ""
		}
		i, j := r.Intn(len(d.Nets)), r.Intn(len(d.Nets))
		if d.Nets[i] == d.Nets[j] {
			return ""
		}
		d.Nets[i], d.Nets[j] = d.Nets[j], d.Nets[i]
		return fmt.Sprintf("pins %d and %d of %s.%s swapped", i+1, j+1, c.Path(), d.Name)
	}},
	{Name: "swap-nets", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, anyDev)
		if d == nil {
			return ""
		}
		e := c.Devs[r.Intn(len(c.Devs))]
		if len(d.Nets) == 0 || len(e.Nets) == 0 || e == d {
			return ""
		}
		i, j := r.Intn(len(d.Nets)), r.Intn(len(e.Nets))
		if d.Nets[i] == e.Nets[j] {
			return ""
		}
		d.Nets[i], e.Nets[j] = e.Nets[j], d.Nets[i]
		return fmt.Sprintf("%s: pin %d of %s and pin %d of %s crossed", c.Path(), i+1, d.Name, j+1, e.Name)
	}},
	{Name: "swap-values", Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool { return d.Kind.MOS() || d.Kind.ValueParam() != "" })
		if d == nil {
			return ""
		}
		var same []*Dev
		for _, e := range c.Devs {
			if e != d && e.Kind == d.Kind && e.Model == d.Model {
				same = append(same, e)
			}
		}
		if len(same) == 0 {
			return ""
		}
		e := same[r.Intn(len(same))]
		d.Params, e.Params = e.Params, d.Params
		return fmt.Sprintf("%s: parameters of %s and %s exchanged", c.Path(), d.Name, e.Name)
	}},
	{Name: "delete", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		// The last device of a cell stays: an empty cell is a black box.
		c, d := site(r, n, func(c *Cell, _ *Dev) bool { return len(c.Devs) > 1 })
		if d == nil {
			return ""
		}
		var out []*Dev
		for _, e := range c.Devs {
			if e != d {
				out = append(out, e)
			}
		}
		c.Devs = out
		return fmt.Sprintf("%s.%s deleted", c.Path(), d.Name)
	}},
	{Name: "duplicate", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, anyDev)
		if d == nil {
			return ""
		}
		e := *d
		e.Name = d.Name + "dup"
		e.Nets = append([]string{}, d.Nets...)
		e.Params = append([]Param{}, d.Params...)
		c.Devs = append(c.Devs, &e)
		return fmt.Sprintf("%s.%s duplicated", c.Path(), d.Name)
	}},
	{Name: "add", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, anyDev)
		if d == nil {
			return ""
		}
		x := otherNet(r, c, "")
		y := otherNet(r, c, x)
		if y == "" {
			return ""
		}
		k := []Kind{NMOS, Res, Cap}[r.Intn(3)]
		e := &Dev{Name: prefix(k) + "_added", Kind: k, Nets: []string{x, y}}
		switch k {
		case NMOS:
			e.Nets, e.Model = []string{x, y, y, "0"}, "nch"
			e.Params = []Param{{"w", Num(777, -9)}, {"l", Num(333, -9)}}
		case Res:
			e.Params = []Param{{"r", Num(777, 0)}}
		case Cap:
			e.Params = []Param{{"c", Num(777, -15)}}
		}
		c.Devs = append(c.Devs, e)
		return fmt.Sprintf("%s added to %s between %s and %s", e.Name, c.Path(), x, y)
	}},
	{Name: "short", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, anyDev)
		if d == nil {
			return ""
		}
		x := otherNet(r, c, "")
		y := otherNet(r, c, x)
		if y == "" || contains(c.Ports, y) || contains(n.Globals, y) || y == "0" {
			return ""
		}
		for _, e := range c.Devs {
			for i := range e.Nets {
				if e.Nets[i] == y {
					e.Nets[i] = x
				}
			}
		}
		return fmt.Sprintf("%s: net %s shorted to %s", c.Path(), y, x)
	}},
	{Name: "open", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, anyDev)
		if d == nil || len(d.Nets) == 0 {
			return ""
		}
		i := r.Intn(len(d.Nets))
		s := fmt.Sprintf("pin %d of %s.%s opened from %s", i+1, c.Path(), d.Name, d.Nets[i])
		d.Nets[i] = "nopen"
		return s
	}},
	{Name: "default", Apply: func(r *rand.Rand, n *Netlist) string {
		var cs []*Cell
		for _, c := range n.Used() {
			if len(c.Params) > 0 {
				cs = append(cs, c)
			}
		}
		if len(cs) == 0 {
			return ""
		}
		c := cs[r.Intn(len(cs))]
		p := &c.Params[r.Intn(len(c.Params))]
		p.Val = scaled(r, p.Val)
		return fmt.Sprintf("default %s of %s", p.Name, c.Path())
	}},
	{Name: "global", Apply: func(r *rand.Rand, n *Netlist) string {
		if len(n.Params) == 0 {
			return ""
		}
		p := &n.Params[r.Intn(len(n.Params))]
		p.Val = scaled(r, p.Val)
		return "global parameter " + p.Name
	}},
	{Name: "override", Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool { return d.Kind == Inst && len(d.Sub.Params) > 0 })
		if d == nil {
			return ""
		}
		p := d.Sub.Params[r.Intn(len(d.Sub.Params))]
		v, ok := d.Get(p.Name)
		if !ok {
			v = Num(77, -8)
			if p.Name[:1] == "r" {
				v = Num(7777, 0)
			}
		}
		d.Set(p.Name, scaled(r, v))
		return fmt.Sprintf("%s of instance %s.%s", p.Name, c.Path(), d.Name)
	}},
	{Name: "master", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, func(_ *Cell, d *Dev) bool { return d.Kind == Inst && d.Sub.Parent == nil })
		if d == nil {
			return ""
		}
		for _, s := range n.Cells {
			if s != d.Sub && s != n.Top && len(s.Ports) == len(d.Sub.Ports) && !reaches(s, c) {
				old := d.Sub.Name
				d.Sub, d.Params = s, nil
				return fmt.Sprintf("%s.%s instantiates %s, not %s", c.Path(), d.Name, s.Name, old)
			}
		}
		return ""
	}},
	{Name: "port-order", Topology: true, Apply: func(r *rand.Rand, n *Netlist) string {
		var cs []*Cell
		for _, c := range n.Used() {
			if c != n.Top && len(c.Ports) > 1 {
				cs = append(cs, c)
			}
		}
		if len(cs) == 0 {
			return ""
		}
		c := cs[r.Intn(len(cs))]
		i := r.Intn(len(c.Ports) - 1)
		c.Ports[i], c.Ports[i+1] = c.Ports[i+1], c.Ports[i]
		return fmt.Sprintf("ports %d and %d of %s exchanged in its header", i+1, i+2, c.Path())
	}},
}

// fixed tells the kinds that the package writes without a multiplier.
func (k Kind) fixed() bool { return k == Diode || k == BJT || k == JFET || k == Box }

func contains(s []string, x string) bool {
	for _, y := range s {
		if x == y {
			return true
		}
	}
	return false
}

// reaches reports whether cell a instantiates cell b, at any depth.
func reaches(a, b *Cell) bool {
	if a == b {
		return true
	}
	for _, d := range a.Devs {
		if d.Sub != nil && reaches(d.Sub, b) {
			return true
		}
	}
	return false
}
