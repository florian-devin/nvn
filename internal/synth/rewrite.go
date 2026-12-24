package synth

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
)

// A Rewrite changes a netlist without changing its circuit.
type Rewrite struct {
	Name string
	// Names is set when device names or net names change.
	Names bool
	// Order is set when devices or pins come in another order.
	Order bool
	// Structure is set when the devices themselves change (merges are
	// needed to see the same circuit).
	Structure bool
	Apply     func(r *rand.Rand, n *Netlist)
}

// Rewrites lists the equivalences.
var Rewrites = []Rewrite{
	{Name: "shuffle", Order: true, Apply: Shuffle},
	{Name: "swap-pins", Order: true, Apply: SwapPins},
	{Name: "parameters", Apply: MoveParams},
	{Name: "defaults", Apply: WriteDefaults},
	{Name: "rename", Names: true, Apply: func(r *rand.Rand, n *Netlist) { Rename(r, n, true) }},
	{Name: "rename-cells", Apply: RenameCells},
	{Name: "flatten", Order: true, Names: true, Apply: Unroll},
	{Name: "wrap", Order: true, Names: true, Apply: Wrap},
	{Name: "fingers", Names: true, Order: true, Structure: true, Apply: Fingers},
	{Name: "split-caps", Names: true, Order: true, Structure: true, Apply: SplitCaps},
}

// Shuffle orders definitions and elements at random.
func Shuffle(r *rand.Rand, n *Netlist) {
	mix := func(c []*Cell) { r.Shuffle(len(c), func(i, j int) { c[i], c[j] = c[j], c[i] }) }
	mix(n.Cells)
	n.Walk(func(c *Cell) {
		mix(c.Cells)
		r.Shuffle(len(c.Devs), func(i, j int) { c.Devs[i], c.Devs[j] = c.Devs[j], c.Devs[i] })
	})
}

// SwapPins swaps permutable pins: d and s with their areas and
// perimeters, p and n.
func SwapPins(r *rand.Rand, n *Netlist) {
	n.Walk(func(c *Cell) {
		for _, d := range c.Devs {
			if r.Intn(2) == 0 {
				continue
			}
			switch {
			case d.Kind.MOS():
				// An instance may tie two nets from outside the cell together:
				// then nothing tells the ends of the transistor apart, and
				// nvn compares ad with ad.
				_, layout := d.Get("ad")
				if layout && c != n.Top && outside(n, c, d.Nets[0]) && outside(n, c, d.Nets[2]) || d.Nets[0] == d.Nets[2] {
					continue
				}
				d.Nets[0], d.Nets[2] = d.Nets[2], d.Nets[0]
				other := map[string]string{"ad": "as", "as": "ad", "pd": "ps", "ps": "pd"}
				for i := range d.Params {
					if o, ok := other[d.Params[i].Name]; ok {
						d.Params[i].Name = o
					}
				}
			case d.Kind.ValueParam() != "":
				d.Nets[0], d.Nets[1] = d.Nets[1], d.Nets[0]
			}
		}
	})
}

// outside reports whether a net of c may be a net of its parent.
func outside(n *Netlist, c *Cell, net string) bool {
	return net == "0" || slices.Contains(c.Ports, net) || slices.Contains(n.Globals, net)
}

// MoveParams rewrites numbers as parameters: a new global parameter, a
// new default of the cell, or an expression of numbers.
func MoveParams(r *rand.Rand, n *Netlist) {
	taken := map[string]bool{}
	for _, p := range n.Params {
		taken[p.Name] = true
	}
	n.Walk(func(c *Cell) {
		for _, p := range c.Params {
			taken[p.Name] = true
		}
	})
	name := func() string {
		for k := 1; ; k++ {
			if s := fmt.Sprintf("zp%d", k); !taken[s] {
				taken[s] = true
				return s
			}
		}
	}
	n.Walk(func(c *Cell) {
		for _, d := range c.Devs {
			for i := range d.Params {
				p := &d.Params[i]
				if p.Val.Expr != nil || r.Intn(3) > 0 {
					continue
				}
				switch r.Intn(3) {
				case 0:
					x := name()
					n.Params = append(n.Params, Param{x, p.Val})
					p.Val = Ref(x)
				case 1:
					x := name()
					c.Params = append(c.Params, Param{x, p.Val})
					p.Val = Ref(x)
				case 2:
					p.Val = Op('/', Op('*', p.Val, Num(4, 0)), Num(4, 0))
				}
			}
		}
	})
}

// WriteDefaults writes m = 1 and nf = 1 where they are left out, and
// repeats defaults on instances.
func WriteDefaults(r *rand.Rand, n *Netlist) {
	n.Walk(func(c *Cell) {
		for _, d := range c.Devs {
			if r.Intn(2) == 0 {
				continue
			}
			if _, ok := d.Get("m"); !ok && !d.Kind.fixed() {
				d.Set("m", Num(1, 0))
			}
			if _, ok := d.Get("nf"); !ok && d.Kind.MOS() {
				d.Set("nf", Num(1, 0))
			}
			if d.Kind == Inst {
				for _, p := range d.Sub.Params {
					if _, ok := d.Get(p.Name); !ok && p.Val.Expr == nil {
						d.Set(p.Name, p.Val)
					}
				}
			}
		}
	})
}

// prefix keeps the letter that gives an element its kind in SPICE.
func prefix(k Kind) string {
	return map[Kind]string{NMOS: "m", PMOS: "m", Res: "r", Cap: "c", Ind: "l", Diode: "d", BJT: "q", JFET: "j", Inst: "x", Box: "x", Par: "c_par"}[k]
}

// Rename gives every element and every net a new random name. The ports
// of the top cell, globals and ground keep theirs when keepPorts is set.
func Rename(r *rand.Rand, n *Netlist, keepPorts bool) {
	keep := map[string]bool{"0": true}
	for _, g := range n.Globals {
		keep[g] = true
	}
	n.Walk(func(c *Cell) {
		names := map[string]string{}
		if c == n.Top && keepPorts {
			for _, p := range c.Ports {
				names[p] = p
			}
		}
		perm := r.Perm(len(c.Nets()))
		re := func(s string) string {
			if keep[s] {
				return s
			}
			t, ok := names[s]
			if !ok {
				t = fmt.Sprintf("w%dq%d", perm[len(names)%len(perm)]+1000*len(names), r.Intn(1000))
				names[s] = t
			}
			return t
		}
		for i := range c.Ports {
			c.Ports[i] = re(c.Ports[i])
		}
		ids := r.Perm(len(c.Devs))
		for i, d := range c.Devs {
			d.Name = fmt.Sprintf("%sz%dq%d", prefix(d.Kind), ids[i], r.Intn(1000))
			for j := range d.Nets {
				d.Nets[j] = re(d.Nets[j])
			}
		}
	})
}

// RenameCells renames every definition but the top cell.
func RenameCells(r *rand.Rand, n *Netlist) {
	k := 0
	n.Walk(func(c *Cell) {
		if c != n.Top {
			k++
			c.Name = fmt.Sprintf("cell%d_%d", k, r.Intn(1000))
		}
	})
}

// Unroll flattens some or all of the instances: the devices of the cell
// take the place of the instance. Nets are named as nvn names flattened
// nets, and devices too but for the first letter that SPICE needs.
func Unroll(r *rand.Rand, n *Netlist) {
	all := r.Intn(2) == 0
	if !all {
		// One level of one cell.
		n.unrollCell(n.Top, func() bool { return r.Intn(2) == 0 })
		n.Prune()
		return
	}
	for {
		has := false
		for _, d := range n.Top.Devs {
			has = has || d.Kind == Inst && canUnroll(d)
		}
		if !has {
			break
		}
		n.unrollCell(n.Top, func() bool { return true })
	}
	n.Prune()
}

func (n *Netlist) unrollCell(c *Cell, choose func() bool) {
	global := map[string]bool{"0": true}
	for _, g := range n.Globals {
		global[g] = true
	}
	var out []*Dev
	for _, d := range c.Devs {
		// A cell with nested definitions, or nested itself, stays.
		if d.Kind != Inst || !canUnroll(d) || !choose() {
			out = append(out, d)
			continue
		}
		vals := hidden(c, n)
		for _, p := range d.Sub.Params {
			if v, ok := d.Get(p.Name); ok {
				vals[p.Name] = v
			} else {
				vals[p.Name] = subst(p.Val, vals)
			}
		}
		nets := map[string]string{}
		for i, p := range d.Sub.Ports {
			nets[p] = d.Nets[i]
		}
		m, hasM := d.Get("m")
		for _, e := range d.Sub.Devs {
			k := *e
			k.Name = d.Name + "." + e.Name
			if d.Name[:1] != prefix(e.Kind) {
				// SPICE needs the letter of the kind first.
				k.Name = prefix(e.Kind) + k.Name
			}
			k.Nets = nil
			for _, x := range e.Nets {
				switch {
				case nets[x] != "":
					x = nets[x]
				case !global[x]:
					x = d.Name + "." + x
				}
				k.Nets = append(k.Nets, x)
			}
			k.Params = nil
			for _, p := range e.Params {
				k.Params = append(k.Params, Param{p.Name, subst(p.Val, vals)})
			}
			if hasM {
				if v, ok := k.Get("m"); ok {
					k.Set("m", Op('*', v, m))
				} else {
					k.Set("m", m)
				}
			}
			out = append(out, &k)
		}
	}
	c.Devs = out
}

func canUnroll(d *Dev) bool { return len(d.Sub.Cells) == 0 && d.Sub.Parent == nil }

// hidden gives the value of the global parameters whose name c uses for
// its own: a cell that takes its place in c still means the global ones.
func hidden(c *Cell, n *Netlist) map[string]Value {
	all, out := map[string]Value{}, map[string]Value{}
	for _, g := range n.Params {
		all[g.Name] = subst(g.Val, all)
		if slices.ContainsFunc(c.Params, func(p Param) bool { return p.Name == g.Name }) {
			out[g.Name] = all[g.Name]
		}
	}
	return out
}

// shadows reports whether a parameter of c has the name of a global one.
func shadows(c *Cell, n *Netlist) bool {
	return slices.ContainsFunc(c.Params, func(p Param) bool {
		return slices.ContainsFunc(n.Params, func(g Param) bool { return g.Name == p.Name })
	})
}

// subst replaces the parameters of an expression.
func subst(v Value, vals map[string]Value) Value {
	if v.Expr == nil {
		return v
	}
	var walk func(e *Expr) *Expr
	walk = func(e *Expr) *Expr {
		switch e.Op {
		case 'n':
			return e
		case 'p':
			if x, ok := vals[e.Name]; ok {
				return x.node()
			}
			return e
		}
		return &Expr{Op: e.Op, A: walk(e.A), B: walk(e.B)}
	}
	return Value{Expr: walk(v.Expr)}
}

// Wrap moves random elements of a cell into a new cell used once.
func Wrap(r *rand.Rand, n *Netlist) {
	c := n.Top
	if len(c.Devs) < 2 {
		return
	}
	global := map[string]bool{"0": true}
	for _, g := range n.Globals {
		global[g] = true
	}
	var in, out []*Dev
	for _, d := range c.Devs {
		if r.Intn(2) == 0 && (d.Sub == nil || d.Sub.Parent == nil) {
			in = append(in, d)
		} else {
			out = append(out, d)
		}
	}
	if len(in) == 0 {
		return
	}
	id := len(n.Cells)
	for slices.ContainsFunc(n.Cells, func(c *Cell) bool { return c.Name == fmt.Sprintf("wrapped%d", id) }) {
		id++
	}
	w := &Cell{Name: fmt.Sprintf("wrapped%d", id), Devs: in, Params: append([]Param{}, c.Params...)}
	outside := map[string]bool{}
	for _, p := range c.Ports {
		outside[p] = true
	}
	for _, d := range out {
		for _, x := range d.Nets {
			outside[x] = true
		}
	}
	inst := &Dev{Name: fmt.Sprintf("xwrapped%d", id), Kind: Inst, Sub: w}
	for _, x := range (&Cell{Devs: in}).Nets() {
		if outside[x] && !global[x] {
			w.Ports = append(w.Ports, x)
			inst.Nets = append(inst.Nets, x)
		}
	}
	if len(w.Ports) == 0 {
		return
	}
	c.Devs = append(out, inst)
	for i, x := range n.Cells {
		if x == c {
			n.Cells = append(n.Cells[:i:i], append([]*Cell{w}, n.Cells[i:]...)...)
			break
		}
	}
}

// Fingers splits transistors into parallel ones of the same total width,
// or folds m into parallel devices.
func Fingers(r *rand.Rand, n *Netlist) {
	n.Walk(func(c *Cell) {
		var out []*Dev
		for _, d := range c.Devs {
			w, _ := d.Get("w")
			_, layout := d.Get("ad")
			if !d.Kind.MOS() || layout || r.Intn(3) > 0 {
				out = append(out, d)
				continue
			}
			k := int64(2 + r.Intn(3))
			nf := Num(1, 0)
			if v, ok := d.Get("nf"); ok {
				nf = v
			}
			// nf adds up over merged devices: only a device whose nf is a
			// multiple of k is split without changing it.
			if nf.Expr != nil || nf.Mant%k != 0 {
				if m, ok := d.Get("m"); ok && m.Expr == nil && m.Mant > 1 {
					for i := int64(0); i < m.Mant; i++ {
						e := *d
						e.Name = fmt.Sprintf("%s_f%d", d.Name, i)
						e.Nets = append([]string{}, d.Nets...)
						e.Params = append([]Param{}, d.Params...)
						e.Set("m", Num(1, 0))
						out = append(out, &e)
					}
					continue
				}
				out = append(out, d)
				continue
			}
			for i := int64(0); i < k; i++ {
				e := *d
				e.Name = fmt.Sprintf("%s_f%d", d.Name, i)
				e.Nets = append([]string{}, d.Nets...)
				if r.Intn(2) == 0 {
					e.Nets[0], e.Nets[2] = e.Nets[2], e.Nets[0]
				}
				e.Params = append([]Param{}, d.Params...)
				e.Set("w", Op('/', w, Num(k, 0)))
				e.Set("nf", Num(nf.Mant/k, 0))
				out = append(out, &e)
			}
		}
		c.Devs = out
	})
}

// SplitCaps splits designed capacitors into two in parallel.
func SplitCaps(r *rand.Rand, n *Netlist) {
	n.Walk(func(c *Cell) {
		var out []*Dev
		for _, d := range c.Devs {
			out = append(out, d)
			v, _ := d.Get("c")
			if d.Kind != Cap || r.Intn(2) == 0 {
				continue
			}
			e := *d
			e.Name = d.Name + "b"
			e.Nets = []string{d.Nets[1], d.Nets[0]}
			e.Params = append([]Param{}, d.Params...)
			e.Set("c", Op('*', v, Num(25, -2)))
			d.Set("c", Op('*', v, Num(75, -2)))
			out = append(out, &e)
		}
		c.Devs = out
	})
}

// Separator writes the flattened names of the top cell with another
// hierarchy separator.
func Separator(n *Netlist, sep string) {
	re := func(s string) string { return strings.ReplaceAll(s, ".", sep) }
	for _, d := range n.Top.Devs {
		d.Name = re(d.Name)
		for i := range d.Nets {
			d.Nets[i] = re(d.Nets[i])
		}
	}
}

// ShortedDev reports whether every pin of d is on one net.
func ShortedDev(d *Dev) bool {
	for _, n := range d.Nets {
		if n != d.Nets[0] {
			return false
		}
	}
	return true
}

// Multiplied reports whether a device of kind k has a multiplier, its own
// or that of an instance above.
func Multiplied(n *Netlist, k Kind) bool {
	for _, d := range n.Flatten() {
		if m, ok := d.Params["m"]; ok && m != 1 && d.Kind == k {
			return true
		}
	}
	return false
}

// SplitResistor replaces one resistor by two, in series or in parallel.
// It returns false when no resistor fits.
func SplitResistor(r *rand.Rand, n *Netlist, series bool) bool {
	c, d := site(r, n, func(_ *Cell, d *Dev) bool {
		return d.Kind == Res && !ShortedDev(d)
	})
	if d == nil {
		return false
	}
	v, _ := d.Get("r")
	e := *d
	e.Name = d.Name + "b"
	e.Nets = append([]string{}, d.Nets...)
	e.Params = append([]Param{}, d.Params...)
	if series {
		e.Set("r", Op('*', v, Num(25, -2)))
		d.Set("r", Op('*', v, Num(75, -2)))
		d.Nets[1], e.Nets[0] = "midr", "midr"
	} else {
		e.Set("r", Op('*', v, Num(4, 0)))
		d.Set("r", Op('/', Op('*', v, Num(4, 0)), Num(3, 0)))
	}
	c.Devs = append(c.Devs, &e)
	return true
}
