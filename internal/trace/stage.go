package trace

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

// Driver kinds (specs/cli/trace.md).
const (
	KindGate     = "gate"
	KindReleased = "released"
	KindRatioed  = "ratioed"
	KindOneSided = "one-sided"
	KindLarge    = "large"
	KindUnknown  = "unknown"
	KindPort     = "port"
	KindDevice   = "device"
	KindBlackBox = "blackbox"
)

// Device is a source device of a driver.
type Device struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Model string `json:"model,omitempty"`
	Loc   string `json:"loc,omitempty"`
}

// Condition is when a net is connected to a supply.
type Condition struct {
	Supply string `json:"supply"`
	// When is "always", an expression, or "" when it is too long.
	When string `json:"when,omitempty"`
}

// Driver is something that can set the level of a net.
type Driver struct {
	Kind     string      `json:"kind"`
	Name     string      `json:"name,omitempty"`     // NAND2, AOI21…
	Equation string      `json:"equation,omitempty"` // of a gate
	Up       []Condition `json:"up,omitempty"`
	Down     []Condition `json:"down,omitempty"`
	Released string      `json:"released_when,omitempty"`
	Conflict string      `json:"both_when,omitempty"`
	Assuming []string    `json:"assuming,omitempty"`
	Inputs   []string    `json:"inputs,omitempty"`
	// Rails are the switched rails the net is connected to.
	Rails []string `json:"switched_rails,omitempty"`
	// Nets are the other nets of a device, a black box or a transistor of
	// unknown polarity.
	Nets []string `json:"nets,omitempty"`
	// Pin and Direction describe the pin of a black box; Direction is ""
	// when it is not known.
	Pin       string   `json:"pin,omitempty"`
	Direction string   `json:"direction,omitempty"`
	Devices   []Device `json:"devices,omitempty"`

	inputs, rails []elab.NetID
}

// Control is a gate net and the level that closes its transistor.
type Control struct {
	Net   string `json:"net"`
	Level int    `json:"level"`
	Type  string `json:"type"` // nmos or pmos
}

// Pass is a pass path to another net (REQ-CLI-036).
type Pass struct {
	Net string `json:"net"`
	// Transmission is set for an NMOS and a PMOS between the same two
	// nets: either one conducts. Otherwise every control is needed; none
	// means always on.
	Transmission bool      `json:"transmission_gate,omitempty"`
	Controls     []Control `json:"controls"`
	Devices      []Device  `json:"devices,omitempty"`

	net   elab.NetID
	gates []elab.NetID
}

// Coupling is the sum of the designed capacitors to another net.
type Coupling struct {
	Net   string  `json:"net"`
	C     float64 `json:"c,omitempty"`
	Count int     `json:"count"`
}

// Stage explains one net.
type Stage struct {
	Net string `json:"net"`
	// Supply is "high" or "low" for a supply, which nothing explains.
	Supply  string     `json:"supply,omitempty"`
	Drivers []Driver   `json:"drivers"`
	Passes  []Pass     `json:"pass_paths,omitempty"`
	Loads   []Pass     `json:"loads,omitempty"`
	Coupled []Coupling `json:"coupled,omitempty"`
	// Off counts the transistors that never conduct.
	Off int `json:"always_off,omitempty"`
	// Large is set when some paths were not followed.
	Large bool     `json:"incomplete,omitempty"`
	Loops []string `json:"loops,omitempty"`
	See   []string `json:"see,omitempty"`
}

// explain finds the drivers of a net.
func (t *tracer) explain(n elab.NetID) *Stage {
	g := t.g
	s := &Stage{Net: g.name(n), Drivers: []Driver{}}
	switch g.side(n) {
	case high:
		s.Supply = "high"
		return s
	case low:
		s.Supply = "low"
		return s
	}
	w := g.walkFrom(n)
	s.Off, s.Large = w.off, w.large
	s.Drivers = append(s.Drivers, t.logic(w)...)
	if len(w.unknown) > 0 {
		dr := Driver{Kind: KindUnknown}
		seen, nets := map[elab.NetID]bool{}, map[elab.NetID]bool{}
		for _, e := range w.unknown {
			if !seen[e.gate] {
				seen[e.gate] = true
				dr.inputs = append(dr.inputs, e.gate)
			}
			if !nets[e.to] {
				nets[e.to] = true
				dr.Nets = append(dr.Nets, g.name(e.to))
			}
			dr.Devices = append(dr.Devices, t.devices(e.devs)...)
		}
		sort.Strings(dr.Nets)
		s.Drivers = append(s.Drivers, t.done(dr))
	}
	if g.d.Nets[n].Port {
		s.Drivers = append(s.Drivers, Driver{Kind: KindPort})
	}
	s.Drivers = append(s.Drivers, t.others(n)...)
	for _, p := range t.passes(w) {
		if t.load(n, p.net) {
			s.Loads = append(s.Loads, p)
		} else {
			s.Passes = append(s.Passes, p)
		}
	}
	s.Coupled = t.coupled(n)
	return s
}

// done sorts and names the inputs of a driver.
func (t *tracer) done(d Driver) Driver {
	sort.Slice(d.inputs, func(i, j int) bool { return t.g.name(d.inputs[i]) < t.g.name(d.inputs[j]) })
	for _, x := range d.inputs {
		d.Inputs = append(d.Inputs, t.g.name(x))
	}
	for _, x := range d.rails {
		d.Rails = append(d.Rails, t.g.name(x))
	}
	sort.Strings(d.Rails)
	return d
}

// logic gives the drivers made of the paths to the supplies: one stage,
// or its independent parts when it is not a gate (REQ-CLI-037, 038).
func (t *tracer) logic(w *walk) []Driver {
	if w.large {
		d := Driver{Kind: KindLarge}
		for x := range w.gates {
			d.inputs = append(d.inputs, x)
		}
		return []Driver{t.done(d)}
	}
	if len(w.supply) == 0 {
		return nil
	}
	whole := t.function(w.supply)
	if whole.Kind == KindGate {
		return []Driver{whole}
	}
	var out []Driver
	var rest []path
	groups := t.split(w.supply)
	for _, ps := range groups {
		up, down := false, false
		for i := range ps {
			up, down = up || ps[i].side == high, down || ps[i].side == low
		}
		if up && down {
			out = append(out, t.function(ps))
		} else {
			rest = append(rest, ps...)
		}
	}
	if len(out) == 0 || len(out) == 1 && len(rest) == 0 {
		return []Driver{whole}
	}
	if len(rest) > 0 {
		out = append(out, t.function(rest))
	}
	order := map[string]int{KindGate: 0, KindReleased: 1, KindRatioed: 2, KindOneSided: 3, KindLarge: 4}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := order[out[i].Kind], order[out[j].Kind]; a != b {
			return a < b
		}
		return fmt.Sprint(out[i].Inputs) < fmt.Sprint(out[j].Inputs)
	})
	return out
}

// split groups the paths that share a stack net or an input.
func (t *tracer) split(ps []path) [][]path {
	parent := make([]int, len(ps))
	var find func(i int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	owner := map[elab.NetID]int{}
	nets := map[elab.NetID]bool{}
	for i := range ps {
		parent[i] = i
		for _, l := range ps[i].lits {
			nets[l.net] = true
		}
	}
	comp, _ := t.complements(nets)
	join := func(x elab.NetID, i int) {
		if c, ok := comp[x]; ok {
			x = c
		}
		if j, ok := owner[x]; ok {
			parent[find(i)] = find(j)
		} else {
			owner[x] = i
		}
	}
	for i := range ps {
		for _, x := range ps[i].via {
			join(x, i)
		}
		for _, l := range ps[i].lits {
			join(l.net, i)
		}
	}
	at := map[int]int{}
	var out [][]path
	for i := range ps {
		r := find(i)
		j, ok := at[r]
		if !ok {
			j = len(out)
			at[r] = j
			out = append(out, nil)
		}
		out[j] = append(out[j], ps[i])
	}
	return out
}

// complements finds, among the inputs of a stage, those driven only by an
// inverter of another one.
func (t *tracer) complements(nets map[elab.NetID]bool) (map[elab.NetID]elab.NetID, []string) {
	var l []elab.NetID
	for x := range nets {
		l = append(l, x)
	}
	sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
	comp, base := map[elab.NetID]elab.NetID{}, map[elab.NetID]bool{}
	var names []string
	for _, x := range l {
		a, ok := t.inverterOf(x)
		if !ok || !nets[a] || base[x] {
			continue
		}
		if _, ok := comp[a]; ok {
			continue
		}
		comp[x], base[a] = a, true
		names = append(names, t.g.name(x)+" = !"+t.g.name(a))
	}
	sort.Strings(names)
	return comp, names
}

// inverterOf returns the input of the inverter that is the sole driver of
// a net.
func (t *tracer) inverterOf(n elab.NetID) (elab.NetID, bool) {
	g := t.g
	if g.d.Nets[n].Port || g.side(n) != signal {
		return 0, false
	}
	w := g.walkFrom(n)
	if w.large || len(w.supply) != 2 || len(w.unknown) > 0 || w.supply[0].side == w.supply[1].side {
		return 0, false
	}
	up, down := w.supply[0], w.supply[1]
	if up.side == low {
		up, down = down, up
	}
	if len(up.lits) != 1 || len(down.lits) != 1 || up.lits[0].on || !down.lits[0].on || up.lits[0].net != down.lits[0].net {
		return 0, false
	}
	if len(t.others(n)) > 0 {
		return 0, false
	}
	for _, p := range w.pass {
		if !t.load(n, p.end) {
			return 0, false
		}
	}
	return up.lits[0].net, true
}

// function computes when the paths connect a net to the supplies.
func (t *tracer) function(ps []path) Driver {
	d := t.functionOf(ps, nil)
	if d.Kind == KindGate || d.Kind == KindLarge || d.Kind == KindOneSided {
		return d
	}
	nets := map[elab.NetID]bool{}
	for _, x := range d.inputs {
		nets[x] = true
	}
	if comp, names := t.complements(nets); len(comp) > 0 {
		d = t.functionOf(ps, comp)
		d.Assuming = names
	}
	return d
}

// functionOf is function with some inputs replaced by the complement of
// another one.
func (t *tracer) functionOf(ps []path, comp map[elab.NetID]elab.NetID) Driver {
	g := t.g
	type supply struct {
		net  elab.NetID
		side side
	}
	by := map[supply][][]lit{}
	var up, down [][]lit
	seen := map[elab.NetID]bool{}
	vars := map[elab.NetID]int{}
	var d Driver
	var nets []elab.NetID
	devs := map[int32]bool{}
next:
	for i := range ps {
		for _, e := range ps[i].edges {
			for _, x := range e.devs {
				devs[x] = true
			}
		}
		var p []lit
		for _, l := range ps[i].lits {
			if !seen[l.net] {
				seen[l.net] = true
				d.inputs = append(d.inputs, l.net)
			}
			if c, ok := comp[l.net]; ok {
				l = lit{c, !l.on}
			}
			for _, q := range p {
				if q.net == l.net && q.on != l.on {
					continue next // never conducts
				}
			}
			p = addLit(p, l)
		}
		for _, l := range p {
			if _, ok := vars[l.net]; !ok {
				vars[l.net] = len(nets)
				nets = append(nets, l.net)
			}
		}
		k := supply{ps[i].end, ps[i].side}
		if g.side(k.net) == signal && !slices.Contains(d.rails, k.net) {
			d.rails = append(d.rails, k.net)
		}
		by[k] = append(by[k], p)
		if k.side == high {
			up = append(up, p)
		} else {
			down = append(down, p)
		}
	}
	if t.o.Devices {
		var l []int32
		for x := range devs {
			l = append(l, x)
		}
		sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
		d.Devices = t.devices(l)
	}
	d = t.done(d)
	up, down = absorb(up), absorb(down)
	oneSided := len(up) == 0 || len(down) == 0
	if len(nets) > maxInputs && !oneSided {
		d.Kind = KindLarge
		return d
	}
	var conflict, released, tu table
	if !oneSided {
		tu = tableOf(up, vars)
		td := tableOf(down, vars)
		conflict, released = both(tu, td), neither(tu, td, len(nets))
	}
	switch {
	case oneSided:
		d.Kind = KindOneSided
	case !conflict.empty():
		d.Kind = KindRatioed
	case !released.empty():
		d.Kind = KindReleased
	default:
		d.Kind = KindGate
		d.Equation, d.Name = g.equation(up, down, tu, len(nets))
	}
	var keys []supply
	for k := range by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return g.name(keys[i].net) < g.name(keys[j].net) })
	for _, k := range keys {
		c := Condition{Supply: g.name(k.net), When: g.sum(absorb(by[k]))}
		if k.side == high {
			d.Up = append(d.Up, c)
		} else {
			d.Down = append(d.Down, c)
		}
	}
	if len(nets) <= 6 && d.Kind != KindOneSided {
		if !conflict.empty() {
			d.Conflict = g.sum(minimize(conflict, nets))
		}
		if !released.empty() {
			d.Released = g.sum(minimize(released, nets))
		}
	}
	return d
}

// passes lists the pass paths, an NMOS and a PMOS between the same nets
// as one transmission gate, by the name of their other net.
func (t *tracer) passes(w *walk) []Pass {
	g := t.g
	single := map[elab.NetID][]int{}
	for i := range w.pass {
		if len(w.pass[i].edges) == 1 {
			single[w.pass[i].end] = append(single[w.pass[i].end], i)
		}
	}
	used := make([]bool, len(w.pass))
	var out []Pass
	seen := map[lit]bool{}
	for i := range w.pass {
		if used[i] {
			continue
		}
		clear(seen)
		p := &w.pass[i]
		es := p.edges
		o := Pass{Net: g.name(p.end), net: p.end, Controls: []Control{}}
		if l := single[p.end]; len(es) == 1 && len(l) == 2 && es[0].kind != w.pass[l[1]].edges[0].kind {
			o.Transmission = true
			es = append([]edge{}, es[0], w.pass[l[1]].edges[0])
			if es[0].kind == ir.KindPMOS {
				es[0], es[1] = es[1], es[0]
			}
			used[l[1]] = true
			if es[0].state > 0 || es[1].state > 0 {
				es[0].state, es[1].state = 1, 1 // one is always on
			}
		}
		for _, e := range es {
			if l := (lit{e.gate, e.kind == ir.KindNMOS}); e.state == 0 && !seen[l] {
				seen[l] = true
				c := Control{Net: g.name(e.gate), Type: string(e.kind)}
				if l.on {
					c.Level = 1
				}
				o.Controls = append(o.Controls, c)
				o.gates = append(o.gates, e.gate)
			}
			if t.o.Devices {
				o.Devices = append(o.Devices, t.devices(e.devs)...)
			}
		}
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Net < out[j].Net })
	return out
}

// load reports whether the net o, at the other end of a pass path of n,
// is certainly driven through it: it has no other driver.
func (t *tracer) load(n, o elab.NetID) bool {
	g := t.g
	if g.d.Nets[o].Port || g.d.Nets[o].Global || g.stores(o) {
		return false
	}
	w := g.walkFrom(o)
	if w.large || len(w.supply) > 0 || len(w.unknown) > 0 {
		return false
	}
	for i := range w.pass {
		if w.pass[i].end != n {
			return false
		}
	}
	return len(t.others(o)) == 0
}

// others lists the drivers of a net that are not transistors: a pin that
// is known to be an input is left out.
func (t *tracer) others(n elab.NetID) []Driver {
	g := t.g
	var out []Driver
	for _, i := range g.on(n) {
		dev := &g.d.Devices[i]
		if isMOS(dev.Kind) || dev.Kind == ir.KindCap || dev.Kind == ir.KindMutual || dev.Kind == ir.KindInstance || g.protection(dev, n) {
			continue
		}
		d := Driver{Kind: KindDevice, Devices: t.devices([]int32{i})}
		drives := false
		if dev.Kind == ir.KindBlackBox {
			d.Kind = KindBlackBox
		}
		for _, p := range dev.Terminals() {
			if p.Net != n {
				if p.Net >= 0 && !slices.Contains(d.Nets, g.name(p.Net)) && (dev.Kind != ir.KindBlackBox || g.side(p.Net) == signal) {
					d.Nets = append(d.Nets, g.name(p.Net))
				}
				continue
			}
			switch {
			case dev.Kind == ir.KindBlackBox:
				dir := t.direction(dev.Model, p.Role)
				if dir != "input" {
					drives = true
					d.Pin, d.Direction = p.Role, dir
				}
			case p.Role == elab.RoleSub, dev.Kind == ir.KindBJT && p.Role == "b", dev.Kind == ir.KindJFET && p.Role == "g",
				dev.Kind == ir.KindCtrl && p.Role != "p" && p.Role != "n":
			default:
				drives = true
			}
		}
		if drives {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Kind > out[j].Kind })
	return out
}

// direction is the direction of a pin of a black box, "" when unknown.
func (t *tracer) direction(cell, pin string) string {
	sub := t.g.d.Netlist.Subckts[ir.Key(cell)]
	if sub == nil {
		sub = t.g.d.Netlist.Subckts[cell]
	}
	if sub == nil {
		return ""
	}
	for i, p := range sub.Ports {
		if i < len(sub.PortDirs) && ir.Key(p) == ir.Key(pin) {
			switch sub.PortDirs[i] {
			case "I":
				return "input"
			case "O":
				return "output"
			case "B":
				return "inout"
			}
		}
	}
	return ""
}

// coupled sums the designed capacitors of a net by their other net.
func (t *tracer) coupled(n elab.NetID) []Coupling {
	g := t.g
	at := map[elab.NetID]*Coupling{}
	for _, i := range g.on(n) {
		dev := &g.d.Devices[i]
		if dev.Kind != ir.KindCap || dev.Parasitic {
			continue
		}
		for _, p := range dev.Terminals() {
			if p.Net == n || p.Net < 0 || p.Role == elab.RoleSub {
				continue
			}
			c := at[p.Net]
			if c == nil {
				c = &Coupling{Net: g.name(p.Net)}
				at[p.Net] = c
			}
			c.Count++
			v, m := math.NaN(), 1.0
			for _, x := range dev.Params {
				if x.Name == "c" && x.Value.IsNum {
					v = x.Value.Num
				}
				if x.Name == "m" && x.Value.IsNum {
					m = x.Value.Num
				}
			}
			c.C += v * m
		}
	}
	var out []Coupling
	for _, c := range at {
		if math.IsNaN(c.C) {
			c.C = 0 // a value is not known
		}
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].C != out[j].C {
			return out[i].C > out[j].C
		}
		return out[i].Net < out[j].Net
	})
	return out
}

func (t *tracer) devices(l []int32) []Device {
	var out []Device
	for _, i := range l {
		dev := &t.g.d.Devices[i]
		x := Device{Path: dev.Path, Kind: string(dev.Kind), Model: dev.Model}
		if len(dev.Origin) > 0 {
			x.Loc = t.loc(dev.Origin[0].Loc)
		}
		out = append(out, x)
	}
	return out
}
