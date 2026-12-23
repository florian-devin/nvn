// Package synth generates random but valid netlists, rewrites them
// without changing the circuit, injects known changes, and says, without
// using the comparison engine, whether two of them describe the same
// circuit (specs/quality/synthetic-tests.md). It is the generator and the
// oracle of the synthetic tests; nothing of nvn itself imports it.
package synth

import (
	"fmt"
	"math"
	"strings"
)

// Kind is the kind of a device.
type Kind string

// Device kinds.
const (
	NMOS  Kind = "nmos"
	PMOS  Kind = "pmos"
	Res   Kind = "res"
	Cap   Kind = "cap"
	Ind   Kind = "ind"
	Diode Kind = "diode"
	BJT   Kind = "bjt"
	JFET  Kind = "jfet"
	// Inst is an instance of a cell of the netlist.
	Inst Kind = "instance"
	// Par is a parasitic capacitor: nvn knows it by its name, c_par….
	Par Kind = "parasitic"
	// Box is an instance of an empty or undefined cell.
	Box Kind = "blackbox"
)

// Value is an exact decimal (Mant × 10^Exp) or an expression.
type Value struct {
	Mant int64
	Exp  int
	Expr *Expr
}

// Expr is an expression of numbers and parameters.
type Expr struct {
	Op   byte // 'n' number, 'p' parameter, '+', '-', '*', '/'
	Num  Value
	Name string
	A, B *Expr
}

// Num returns the decimal m × 10^e.
func Num(m int64, e int) Value { return Value{Mant: m, Exp: e} }

// Ref returns a reference to a parameter.
func Ref(name string) Value { return Value{Expr: &Expr{Op: 'p', Name: name}} }

// Op returns the expression a op b.
func Op(op byte, a, b Value) Value {
	return Value{Expr: &Expr{Op: op, A: a.node(), B: b.node()}}
}

func (v Value) node() *Expr {
	if v.Expr != nil {
		return v.Expr
	}
	return &Expr{Op: 'n', Num: v}
}

// Float is the value of a number (0 for an expression).
func (v Value) Float() float64 {
	if v.Exp < 0 {
		return float64(v.Mant) / math.Pow10(-v.Exp)
	}
	return float64(v.Mant) * math.Pow10(v.Exp)
}

// Param is a parameter and its value.
type Param struct {
	Name string
	Val  Value
}

// Dev is an element of a cell. Nets are in the pin order of SPICE: d g s
// b, p n, a k, c b e; the ports of Sub for an instance.
type Dev struct {
	Name   string
	Kind   Kind
	Nets   []string
	Model  string // "" for a plain R, C or L; the cell of a Box
	Sub    *Cell  // Inst only
	Params []Param
}

// ValueParam is the name of the parameter that SPICE writes as a
// positional value ("" for kinds without one).
func (k Kind) ValueParam() string {
	switch k {
	case Res:
		return "r"
	case Cap, Par:
		return "c"
	case Ind:
		return "l"
	}
	return ""
}

// MOS reports whether k is a MOS transistor.
func (k Kind) MOS() bool { return k == NMOS || k == PMOS }

// Get returns a parameter of the device.
func (d *Dev) Get(name string) (Value, bool) {
	for _, p := range d.Params {
		if p.Name == name {
			return p.Val, true
		}
	}
	return Value{}, false
}

// Set sets a parameter of the device.
func (d *Dev) Set(name string, v Value) {
	for i := range d.Params {
		if d.Params[i].Name == name {
			d.Params[i].Val = v
			return
		}
	}
	d.Params = append(d.Params, Param{name, v})
}

// Cell is a subcircuit definition.
type Cell struct {
	Name   string
	Ports  []string
	Params []Param // defaults
	Devs   []*Dev
	Cells  []*Cell // nested definitions
	Parent *Cell
}

// Netlist is one side: definitions, a top cell and global parameters.
type Netlist struct {
	Cells   []*Cell // top-level definitions, Top included
	Top     *Cell
	Params  []Param
	Globals []string // global nets, "0" excluded
}

// Walk calls f for every definition, nested ones after their parent.
func (n *Netlist) Walk(f func(*Cell)) {
	var walk func([]*Cell)
	walk = func(cs []*Cell) {
		for _, c := range cs {
			f(c)
			walk(c.Cells)
		}
	}
	walk(n.Cells)
}

// Used lists the definitions reachable from the top cell, in the order
// of Walk.
func (n *Netlist) Used() []*Cell {
	seen := map[*Cell]bool{}
	var mark func(*Cell)
	mark = func(c *Cell) {
		if seen[c] {
			return
		}
		seen[c] = true
		for _, d := range c.Devs {
			if d.Sub != nil {
				mark(d.Sub)
			}
		}
	}
	mark(n.Top)
	var out []*Cell
	n.Walk(func(c *Cell) {
		if seen[c] {
			out = append(out, c)
		}
	})
	return out
}

// Prune removes the definitions that the top cell does not reach.
func (n *Netlist) Prune() {
	used := map[*Cell]bool{}
	for _, c := range n.Used() {
		for ; c != nil; c = c.Parent {
			used[c] = true
		}
	}
	var prune func([]*Cell) []*Cell
	prune = func(cs []*Cell) []*Cell {
		var out []*Cell
		for _, c := range cs {
			if used[c] {
				c.Cells = prune(c.Cells)
				out = append(out, c)
			}
		}
		return out
	}
	n.Cells = prune(n.Cells)
}

// Clone returns a deep copy.
func (n *Netlist) Clone() *Netlist {
	m := map[*Cell]*Cell{}
	var clone func(c, parent *Cell) *Cell
	clone = func(c, parent *Cell) *Cell {
		k := &Cell{Name: c.Name, Parent: parent,
			Ports: append([]string{}, c.Ports...), Params: append([]Param{}, c.Params...)}
		m[c] = k
		for _, s := range c.Cells {
			k.Cells = append(k.Cells, clone(s, k))
		}
		return k
	}
	out := &Netlist{Params: append([]Param{}, n.Params...), Globals: append([]string{}, n.Globals...)}
	for _, c := range n.Cells {
		out.Cells = append(out.Cells, clone(c, nil))
	}
	n.Walk(func(c *Cell) {
		for _, d := range c.Devs {
			e := *d
			e.Nets = append([]string{}, d.Nets...)
			e.Params = append([]Param{}, d.Params...)
			if d.Sub != nil {
				e.Sub = m[d.Sub]
			}
			m[c].Devs = append(m[c].Devs, &e)
		}
	})
	out.Top = m[n.Top]
	return out
}

// Nets lists the nets of a cell, ports first, in order of use.
func (c *Cell) Nets() []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, p := range c.Ports {
		add(p)
	}
	for _, d := range c.Devs {
		for _, n := range d.Nets {
			add(n)
		}
	}
	return out
}

// Path is the name of a definition with those that enclose it.
func (c *Cell) Path() string {
	if c.Parent == nil {
		return c.Name
	}
	return c.Parent.Path() + "." + c.Name
}

// FlatDev is a device of the flattened circuit, its parameters evaluated.
type FlatDev struct {
	Path   string
	Kind   Kind
	Model  string
	Nets   []string
	Params map[string]float64
}

// scope evaluates parameters: the innermost definition wins, and a
// default is evaluated where it is written.
type scope struct {
	vals  map[string]float64
	outer *scope
}

func (s *scope) get(name string) float64 {
	for ; s != nil; s = s.outer {
		if v, ok := s.vals[name]; ok {
			return v
		}
	}
	panic("synth: undefined parameter " + name)
}

func (s *scope) eval(v Value) float64 {
	if v.Expr == nil {
		return v.Float()
	}
	return s.node(v.Expr)
}

func (s *scope) node(e *Expr) float64 {
	switch e.Op {
	case 'n':
		return e.Num.Float()
	case 'p':
		return s.get(e.Name)
	case '+':
		return s.node(e.A) + s.node(e.B)
	case '-':
		return s.node(e.A) - s.node(e.B)
	case '*':
		return s.node(e.A) * s.node(e.B)
	case '/':
		return s.node(e.A) / s.node(e.B)
	}
	panic(fmt.Sprintf("synth: operator %q", e.Op))
}

// define adds the parameters ps, each seeing the earlier ones.
func (s *scope) define(ps []Param, given map[string]float64) {
	for _, p := range ps {
		if v, ok := given[p.Name]; ok {
			s.vals[p.Name] = v
			continue
		}
		s.vals[p.Name] = s.eval(p.Val)
	}
}

func newScope(outer *scope) *scope { return &scope{vals: map[string]float64{}, outer: outer} }

// Flatten expands the hierarchy below the top cell, independently of the
// elaboration of nvn.
func (n *Netlist) Flatten() []FlatDev {
	global := newScope(nil)
	global.define(n.Params, nil)
	isGlobal := map[string]bool{"0": true}
	for _, g := range n.Globals {
		isGlobal[g] = true
	}
	var out []FlatDev
	scopes := map[*Cell]*scope{nil: global} // of the cells being expanded
	var expand func(c *Cell, prefix string, s *scope, ports map[string]string, mult float64)
	expand = func(c *Cell, prefix string, s *scope, ports map[string]string, mult float64) {
		saved := scopes[c]
		scopes[c] = s
		defer func() { scopes[c] = saved }()
		net := func(x string) string {
			if p, ok := ports[x]; ok {
				return p
			}
			if isGlobal[x] {
				return x
			}
			return prefix + x
		}
		for _, d := range c.Devs {
			nets := make([]string, len(d.Nets))
			for i, x := range d.Nets {
				nets[i] = net(x)
			}
			vals := map[string]float64{}
			for _, p := range d.Params {
				vals[p.Name] = s.eval(p.Val)
			}
			if d.Kind == Inst {
				m := mult
				if v, ok := vals["m"]; ok {
					m *= v
				}
				in := newScope(scopes[d.Sub.Parent])
				in.define(d.Sub.Params, vals)
				ps := map[string]string{}
				for i, p := range d.Sub.Ports {
					ps[p] = nets[i]
				}
				expand(d.Sub, prefix+d.Name+".", in, ps, m)
				continue
			}
			if mult != 1 {
				m, ok := vals["m"]
				if !ok {
					m = 1
				}
				vals["m"] = m * mult
			}
			out = append(out, FlatDev{Path: prefix + d.Name, Kind: d.Kind, Model: d.Model, Nets: nets, Params: vals})
		}
	}
	top := newScope(global)
	top.define(n.Top.Params, nil)
	expand(n.Top, "", top, nil, 1)
	return out
}

// String describes a flat device for messages.
func (d FlatDev) String() string {
	return fmt.Sprintf("%s %s(%s) %s %v", d.Path, d.Kind, strings.Join(d.Nets, " "), d.Model, d.Params)
}
