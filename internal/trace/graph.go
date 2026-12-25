// Package trace finds what drives a net of an elaborated design, from the
// way its transistors are connected (specs/cli/trace.md).
package trace

import (
	"regexp"
	"sort"
	"sync/atomic"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

const (
	// railEdges is the number of channels above which a stack net that
	// reaches a supply is a switched rail.
	railEdges = 8
	// maxPaths bounds the paths of a stage, maxSteps the search itself.
	maxPaths = 10000
	maxSteps = 200000
	// maxInputs is the number of inputs up to which the function of a
	// driver is computed.
	maxInputs = 16
)

// side is what a net is: a signal, a high or a low supply.
type side int8

const (
	signal side = iota
	high
	low
)

var (
	highName = regexp.MustCompile(`(?i)^((vdd|vcc|avdd|dvdd|avcc|dvcc).*|(vpwr|vpb)!?)$`)
	lowName  = regexp.MustCompile(`(?i)^((vss|gnd|avss|dvss|agnd|dgnd).*|(vgnd|vnb)!?)$`)
)

// graph gives the devices on each net of a design and caches what the
// trace learns about the nets it meets.
type graph struct {
	d *elab.Design
	// The devices on net n (bulk pins left out) are
	// devs[start[n]:start[n+1]], in order.
	start []int32
	devs  []int32
	// bulks counts the bulk pins on a net, wells those of transistors
	// with their source and drain on other nets.
	bulks, wells []int32

	hasHigh, hasLow bool

	named   []side // supplies given by name or by option, before the checks
	forced  []bool // named by an option or ground
	checked map[elab.NetID]side
	edgesOf map[elab.NetID][]edge
	stacks  map[elab.NetID]bool
	reach   map[elab.NetID]bool
	walks   map[elab.NetID]*walk
	used    map[elab.NetID]bool // supplies met
	warned  map[elab.NetID]string
}

// edge is a transistor channel from a net, its parallel fingers merged.
type edge struct {
	to    elab.NetID
	gate  elab.NetID
	kind  ir.DeviceKind
	devs  []int32
	state int8 // 0: by its gate, +1 always on, -1 always off
}

func isMOS(k ir.DeviceKind) bool { return k == ir.KindNMOS || k == ir.KindPMOS || k == ir.KindMOS }

// mos returns the drain, gate and source nets of a transistor.
func mos(dev *elab.Device) (d, g, s elab.NetID) {
	d, g, s = elab.NoNet, elab.NoNet, elab.NoNet
	for i := range dev.Pins {
		switch dev.Pins[i].Role {
		case "d":
			d = dev.Pins[i].Net
		case "g":
			g = dev.Pins[i].Net
		case "s":
			s = dev.Pins[i].Net
		}
	}
	return d, g, s
}

// newGraph indexes the devices of d by net, in parallel (REQ-GEN-038: the
// lists are sorted, so the result does not depend on the workers).
func newGraph(d *elab.Design, pool *parallel.Pool) *graph {
	n := len(d.Nets)
	g := &graph{
		d: d, start: make([]int32, n+1), bulks: make([]int32, n), wells: make([]int32, n),
		checked: map[elab.NetID]side{}, edgesOf: map[elab.NetID][]edge{}, stacks: map[elab.NetID]bool{},
		reach: map[elab.NetID]bool{}, walks: map[elab.NetID]*walk{}, used: map[elab.NetID]bool{}, warned: map[elab.NetID]string{},
	}
	shards := parallel.Shards(len(d.Devices), 4096)
	// each calls fn once for every net of a device but its bulk.
	each := func(dev *elab.Device, fn func(elab.NetID)) {
		m := isMOS(dev.Kind)
		pins := dev.Terminals()
		for i := range pins {
			if pins[i].Net < 0 || m && pins[i].Role == "b" {
				continue
			}
			dup := false
			for j := 0; j < i; j++ {
				dup = dup || pins[j].Net == pins[i].Net && (!m || pins[j].Role != "b")
			}
			if !dup {
				fn(pins[i].Net)
			}
		}
	}
	count := make([]int32, n)
	pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			dev := &d.Devices[i]
			each(dev, func(x elab.NetID) { atomic.AddInt32(&count[x], 1) })
			if !isMOS(dev.Kind) {
				continue
			}
			dr, _, sr := mos(dev)
			for _, p := range dev.Pins {
				if p.Role == "b" && p.Net >= 0 {
					atomic.AddInt32(&g.bulks[p.Net], 1)
					if p.Net != dr && p.Net != sr {
						atomic.AddInt32(&g.wells[p.Net], 1)
					}
				}
			}
		}
	})
	for i := 0; i < n; i++ {
		g.start[i+1] = g.start[i] + count[i]
		count[i] = 0
	}
	g.devs = make([]int32, g.start[n])
	pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			each(&d.Devices[i], func(x elab.NetID) {
				g.devs[g.start[x]+atomic.AddInt32(&count[x], 1)-1] = int32(i)
			})
		}
	})
	nets := parallel.Shards(n, 4096)
	pool.For(len(nets), func(si int) {
		for i := nets[si][0]; i < nets[si][1]; i++ {
			l := g.on(elab.NetID(i))
			sort.Slice(l, func(a, b int) bool { return l[a] < l[b] })
		}
	})
	return g
}

// on lists the devices on a net.
func (g *graph) on(n elab.NetID) []int32 { return g.devs[g.start[n]:g.start[n+1]] }

func (g *graph) name(n elab.NetID) string {
	if n < 0 {
		return "(not connected)"
	}
	return g.d.Nets[n].Name
}

// nameSupplies marks the supplies: ground, the names of the built-in
// patterns, then the nets of the options (REQ-CLI-034).
func (g *graph) nameSupplies(pool *parallel.Pool, supply, ground, not []elab.NetID) {
	n := len(g.d.Nets)
	g.named, g.forced = make([]side, n), make([]bool, n)
	sh := parallel.Shards(n, 4096)
	pool.For(len(sh), func(si int) {
		for i := sh[si][0]; i < sh[si][1]; i++ {
			nt := &g.d.Nets[i]
			switch {
			case nt.Ground:
				g.named[i], g.forced[i] = low, true
			case nt.Placeholder || nt.Internal:
			case highName.MatchString(nt.Name):
				g.named[i] = high
			case lowName.MatchString(nt.Name):
				g.named[i] = low
			}
		}
	})
	defer func() {
		for _, s := range g.named {
			g.hasHigh, g.hasLow = g.hasHigh || s == high, g.hasLow || s == low
		}
	}()
	for _, l := range []struct {
		nets []elab.NetID
		s    side
	}{{supply, high}, {ground, low}, {not, signal}} {
		for _, x := range l.nets {
			g.named[x], g.forced[x] = l.s, true
		}
	}
}

// pins reports whether a net drives a gate, and whether NMOS and PMOS
// channels are on it.
func (g *graph) pins(n elab.NetID) (gate, nmos, pmos bool) {
	for _, i := range g.on(n) {
		dev := &g.d.Devices[i]
		if !isMOS(dev.Kind) {
			continue
		}
		d, gt, s := mos(dev)
		gate = gate || gt == n
		if (d == n || s == n) && d != s {
			nmos, pmos = nmos || dev.Kind != ir.KindPMOS, pmos || dev.Kind != ir.KindNMOS
		}
	}
	return gate, nmos, pmos
}

// signalLike reports whether a net drives a gate and has no channel, as an
// input, or channels of both polarities, as the output of a gate.
func (g *graph) signalLike(n elab.NetID) bool {
	gate, nmos, pmos := g.pins(n)
	return gate && nmos == pmos
}

// output reports whether an NMOS and a PMOS with the same gate net have a
// channel on a net. A gate tied to a supply does not count: such
// transistors are clamps or always on.
func (g *graph) output(n elab.NetID) bool {
	kinds := map[elab.NetID]ir.DeviceKind{}
	for _, i := range g.on(n) {
		dev := &g.d.Devices[i]
		if dev.Kind != ir.KindNMOS && dev.Kind != ir.KindPMOS {
			continue
		}
		d, gt, s := mos(dev)
		if d == s || d != n && s != n || gt < 0 || gt == n {
			continue
		}
		k, ok := kinds[gt]
		if !ok {
			kinds[gt] = dev.Kind
		} else if k != dev.Kind && (g.named[gt] == signal || !g.forced[gt] && g.bulks[gt] == 0 && g.signalLike(gt)) {
			return true
		}
	}
	return false
}

// side says whether a net is a supply.
func (g *graph) side(n elab.NetID) side {
	if n < 0 {
		return signal
	}
	s := g.named[n]
	if s == signal && g.forced[n] {
		return signal
	}
	if c, ok := g.checked[n]; ok {
		return c
	}
	switch {
	case g.forced[n]:
	case s != signal && g.bulks[n] == 0 && (g.signalLike(n) || g.output(n)):
		s = signal
		g.warned[n] = "TRC-W-SUPPLY-NAME"
	case s == signal && g.wells[n] > 1:
		if gate, _, _ := g.pins(n); !gate {
			g.warned[n] = "TRC-W-SUPPLY-MISSED"
		}
	}
	g.checked[n] = s
	if s != signal {
		g.used[n] = true
	}
	return s
}

// edges lists the channels on a net, parallel fingers merged, in device
// order.
func (g *graph) edges(n elab.NetID) []edge {
	if l, ok := g.edgesOf[n]; ok {
		return l
	}
	type key struct {
		to, gate elab.NetID
		kind     ir.DeviceKind
	}
	at := map[key]int{}
	var l []edge
	for _, i := range g.on(n) {
		dev := &g.d.Devices[i]
		if !isMOS(dev.Kind) {
			continue
		}
		d, gt, s := mos(dev)
		if d == s || d < 0 || s < 0 || d != n && s != n {
			continue
		}
		if s != n {
			d = s
		}
		k := key{d, gt, dev.Kind}
		j, ok := at[k]
		if !ok {
			j = len(l)
			at[k] = j
			e := edge{to: d, gate: gt, kind: dev.Kind}
			if gs := g.side(gt); gs != signal && dev.Kind != ir.KindMOS {
				e.state = -1
				if (gs == high) == (dev.Kind == ir.KindNMOS) {
					e.state = 1
				}
			}
			l = append(l, e)
		}
		l[j].devs = append(l[j].devs, i)
	}
	g.edgesOf[n] = l
	return l
}

// protection reports whether a diode only protects a net or is a
// junction: its other end is a supply or a bulk net.
func (g *graph) protection(dev *elab.Device, n elab.NetID) bool {
	if dev.Kind != ir.KindDiode {
		return false
	}
	for _, p := range dev.Pins {
		if (p.Role == "a" || p.Role == "k") && p.Net != n && p.Net >= 0 && (g.side(p.Net) != signal || g.bulks[p.Net] > 0) {
			return true
		}
	}
	return false
}

// stack reports whether a net is an inner net of a series stack.
func (g *graph) stack(n elab.NetID) bool {
	if v, ok := g.stacks[n]; ok {
		return v
	}
	v := g.isStack(n)
	g.stacks[n] = v
	return v
}

func (g *graph) isStack(n elab.NetID) bool {
	if g.d.Nets[n].Port || g.side(n) != signal {
		return false
	}
	var kind ir.DeviceKind
	for _, i := range g.on(n) {
		dev := &g.d.Devices[i]
		switch {
		case isMOS(dev.Kind):
			d, gt, s := mos(dev)
			if gt == n || dev.Kind == ir.KindMOS {
				return false
			}
			if d == s {
				continue
			}
			if kind == "" {
				kind = dev.Kind
			}
			if dev.Kind != kind {
				return false
			}
		case dev.Kind != ir.KindCap && !g.protection(dev, n):
			return false
		}
	}
	return kind != ""
}

// reaches reports whether channels lead from a stack net to a supply
// through stack nets only.
func (g *graph) reaches(n elab.NetID) bool {
	if v, ok := g.reach[n]; ok {
		return v
	}
	region, found := []elab.NetID{n}, false
	seen := map[elab.NetID]bool{n: true}
	for i := 0; i < len(region); i++ {
		for _, e := range g.edges(region[i]) {
			switch {
			case e.state < 0:
			case g.side(e.to) != signal:
				found = true
			case !seen[e.to] && g.stack(e.to):
				seen[e.to] = true
				region = append(region, e.to)
			}
		}
	}
	for _, x := range region {
		g.reach[x] = found
	}
	return found
}

// deadEnd reports whether the channels of a stack net lead to one net only.
// Transistors that are always off do not count, here and in stop.
func (g *graph) deadEnd(n elab.NetID) bool {
	to := elab.NoNet
	for _, e := range g.edges(n) {
		if e.state < 0 || e.to == to {
			continue
		}
		if to != elab.NoNet {
			return false
		}
		to = e.to
	}
	return g.stack(n)
}

// stop reports whether paths stop at a stack net and name it: it has many
// channels or is global, or it stores a charge on a designed capacitor and
// reaches no supply.
func (g *graph) stop(n elab.NetID) bool {
	if !g.stack(n) {
		return false
	}
	live := 0
	for _, e := range g.edges(n) {
		if e.state >= 0 {
			live++
		}
	}
	return live > railEdges || g.d.Nets[n].Global || g.stores(n) && !g.reaches(n)
}

// stores reports whether a designed capacitor is on a net.
func (g *graph) stores(n elab.NetID) bool {
	for _, i := range g.on(n) {
		if dev := &g.d.Devices[i]; dev.Kind == ir.KindCap && !dev.Parasitic {
			return true
		}
	}
	return false
}

// lit is the level a gate net needs for a transistor to conduct.
type lit struct {
	net elab.NetID
	on  bool
}

// path is a series of channels from a net to a supply (side high or low)
// or to another signal.
type path struct {
	end   elab.NetID
	side  side
	lits  []lit
	via   []elab.NetID // stack nets
	edges []edge
}

// walk is what the channels on a net lead to.
type walk struct {
	supply, pass []path
	unknown      []edge // transistors of unknown polarity
	off          int    // transistors that never conduct
	large        bool   // the search was cut
	gates        map[elab.NetID]bool
}

// walkFrom follows the channels of a net through stack nets
// (REQ-CLI-035…037).
func (g *graph) walkFrom(n elab.NetID) *walk {
	if w, ok := g.walks[n]; ok {
		return w
	}
	w := &walk{gates: map[elab.NetID]bool{}}
	g.walks[n] = w
	level := map[elab.NetID]bool{}
	on := map[elab.NetID]bool{n: true}
	off := map[int32]bool{}
	var via []elab.NetID
	var series []edge
	steps, long := 0, 0
	add := func(e edge, s side) {
		if len(series) > 1 {
			if long++; long > maxPaths {
				w.large = true
				return
			}
		}
		p := path{end: e.to, side: s, via: append([]elab.NetID{}, via...), edges: append([]edge{}, series...)}
		for _, x := range series {
			if x.state == 0 {
				p.lits = addLit(p.lits, lit{x.gate, x.kind == ir.KindNMOS})
			}
		}
		if s == signal {
			w.pass = append(w.pass, p)
		} else {
			w.supply = append(w.supply, p)
		}
	}
	var visit func(x elab.NetID)
	visit = func(x elab.NetID) {
		for _, e := range g.edges(x) {
			if w.large && x != n || on[e.to] {
				continue
			}
			if e.kind == ir.KindMOS {
				if x == n {
					w.unknown = append(w.unknown, e)
				}
				continue
			}
			if e.state < 0 {
				for _, i := range e.devs {
					off[i] = true
				}
				continue
			}
			want := e.kind == ir.KindNMOS
			had := false
			if e.state == 0 {
				w.gates[e.gate] = true
				var v bool
				if v, had = level[e.gate]; had && v != want {
					continue // never conducts
				}
				level[e.gate] = want
			}
			if steps++; steps > maxSteps {
				w.large = true
			}
			series = append(series, e)
			before := len(w.supply) + len(w.pass)
			switch s := g.side(e.to); {
			case s != signal:
				add(e, s)
			case !g.stack(e.to) || g.deadEnd(e.to) || g.stop(e.to) && !g.reaches(e.to):
				add(e, signal)
			case g.stop(e.to): // a switched rail
				s = low
				if e.kind == ir.KindPMOS {
					s = high
				}
				add(e, s)
			default:
				on[e.to] = true
				via = append(via, e.to)
				visit(e.to)
				via = via[:len(via)-1]
				delete(on, e.to)
				if x == n && !w.large && len(w.supply)+len(w.pass) == before {
					add(e, signal) // only leads back to n
				}
			}
			series = series[:len(series)-1]
			if e.state == 0 && !had {
				delete(level, e.gate)
			}
		}
	}
	visit(n)
	w.off = len(off)
	return w
}

// addLit adds a literal to a sorted list without duplicates.
func addLit(l []lit, x lit) []lit {
	i := sort.Search(len(l), func(i int) bool { return l[i].net >= x.net })
	if i < len(l) && l[i].net == x.net {
		return l
	}
	l = append(l, lit{})
	copy(l[i+1:], l[i:])
	l[i] = x
	return l
}
