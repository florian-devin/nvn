package synth

import (
	"fmt"
	"math/rand"
	"slices"
)

// AddParasitics puts parasitic capacitors in the cells of a netlist, and
// repeats some instances on the same nets, so that several instances of
// one cell, and the cells above them, add to the same net pair.
func AddParasitics(r *rand.Rand, n *Netlist) {
	k := 0
	for _, c := range n.Used() {
		var out []*Dev
		for _, d := range c.Devs {
			out = append(out, d)
			if d.Kind == Inst && Avoid("instance-mult-parasitic") {
				d.Params = slices.DeleteFunc(d.Params, func(p Param) bool { return p.Name == "m" })
			}
			if d.Kind == Inst && r.Intn(2) == 0 {
				e := *d
				e.Name = d.Name + "p"
				e.Nets = append([]string{}, d.Nets...)
				e.Params = append([]Param{}, d.Params...)
				out = append(out, &e)
			}
		}
		c.Devs = out
		// Only nets of devices: a net that parasitics alone use has
		// nothing to match it by.
		used := (&Cell{Devs: withoutInstances(c.Devs)}).Nets()
		if len(used) < 2 {
			continue
		}
		mult := ""
		if !Avoid("parasitic-cap-args") && r.Intn(2) == 0 {
			mult = "mm"
			c.Params = append(c.Params, Param{mult, Num(int64(1+r.Intn(4)), 0)})
		}
		for i, m := 0, 1+r.Intn(5); i < m; i++ {
			x, y := used[r.Intn(len(used))], used[r.Intn(len(used))]
			if x == y {
				continue
			}
			k++
			d := &Dev{Name: fmt.Sprintf("c_par%d", k), Kind: Par, Nets: []string{x, y}}
			d.Set("c", Num(int64(1+r.Intn(900)), -17))
			if !Avoid("min-cap-per-element") && r.Intn(4) == 0 {
				d.Set("c", Num(int64(1+r.Intn(9)), -18))
			}
			switch {
			case mult != "":
				d.Set("m", Ref(mult))
			case r.Intn(4) == 0:
				d.Set("m", Num(int64(2+r.Intn(3)), 0))
			}
			c.Devs = append(c.Devs, d)
		}
	}
}

func withoutInstances(ds []*Dev) []*Dev {
	var out []*Dev
	for _, d := range ds {
		if d.Kind != Inst && d.Kind != Box {
			out = append(out, d)
		}
	}
	return out
}

// PairCaps adds up the capacitance of every net pair of the flattened
// circuit, designed and parasitic.
func (n *Netlist) PairCaps() map[Pair]float64 {
	out := map[Pair]float64{}
	for _, d := range n.Flatten() {
		addCap(out, d.Kind, d.Nets, d.Params)
	}
	return out
}

func addCap(out map[Pair]float64, k Kind, nets []string, vals map[string]float64) {
	if k != Cap && k != Par || nets[0] == nets[1] {
		return
	}
	m, ok := vals["m"]
	if !ok {
		m = 1
	}
	out[MakePair(nets[0], nets[1])] += m * vals["c"]
}

// CellCaps is PairCaps for the capacitors of one cell, its parameters
// and those around it at their defaults.
func (n *Netlist) CellCaps(c *Cell) map[Pair]float64 {
	var in func(c *Cell) *scope
	in = func(c *Cell) *scope {
		if c == nil {
			s := newScope(nil)
			s.define(n.Params, nil)
			return s
		}
		s := newScope(in(c.Parent))
		s.define(c.Params, nil)
		return s
	}
	s, out := in(c), map[Pair]float64{}
	for _, d := range c.Devs {
		if d.Kind != Cap && d.Kind != Par {
			continue
		}
		vals := map[string]float64{}
		for _, p := range d.Params {
			vals[p.Name] = s.eval(p.Val)
		}
		addCap(out, d.Kind, d.Nets, vals)
	}
	return out
}

// ParasiticMutations change one parasitic capacitor.
var ParasiticMutations = []Mutation{
	{Name: "value", Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, isPar)
		if d == nil {
			return ""
		}
		v, _ := d.Get("c")
		d.Set("c", Op('*', v, Num([]int64{2, 5, 40}[r.Intn(3)], 0)))
		return fmt.Sprintf("c of %s.%s", c.Path(), d.Name)
	}},
	{Name: "deleted", Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, isPar)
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
	{Name: "moved", Apply: func(r *rand.Rand, n *Netlist) string {
		c, d := site(r, n, isPar)
		if d == nil {
			return ""
		}
		used := (&Cell{Devs: withoutInstances(c.Devs)}).Nets()
		x := used[r.Intn(len(used))]
		if x == d.Nets[0] || x == d.Nets[1] {
			return ""
		}
		d.Nets[1] = x
		return fmt.Sprintf("%s.%s moved to %s", c.Path(), d.Name, x)
	}},
}

func isPar(_ *Cell, d *Dev) bool { return d.Kind == Par }
