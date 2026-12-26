package synth

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
)

// Format is a way to write an extraction.
type Format string

// Extraction formats: DSPF and SPEF have net sections, the others are
// flat netlists whose parasitics are named after their net.
const (
	DSPF       Format = "dspf"
	SPEF       Format = "spef"
	PexHSpice  Format = "hspice"
	PexEldo    Format = "eldo"
	PexSpectre Format = "spectre"
	PexMagic   Format = "spice"
)

// DeviceFormats lists the formats that hold the devices.
var DeviceFormats = []Format{DSPF, PexHSpice, PexEldo, PexSpectre, PexMagic}

// Extraction is a flat circuit with a parasitic network per net. The
// nodes of a net are numbered: 0 is the net itself, the others are its
// pins and its sub-nodes.
type Extraction struct {
	Ports []string
	Devs  []*Dev // nets are those of the circuit
	Nets  []*PexNet
	Coup  []Coupling
}

// PexNet is the parasitic network of a net.
type PexNet struct {
	Name string
	Pins []PexPin // node i+1
	Subs int      // nodes after the pins
	Rs   []PexR
	Cs   []PexC // to ground
}

// PexPin is a device pin that has its own node.
type PexPin struct {
	Dev *Dev
	Pin int
}

// PexR is a resistor between two nodes of a net.
type PexR struct {
	A, B int
	R    Value
}

// PexC is a capacitor from a node to ground.
type PexC struct {
	Node int
	C    Value
}

// Coupling is a capacitor between nodes of two nets.
type Coupling struct {
	A, B  *PexNet
	NA    int
	NB    int
	Value Value
}

// Ground is the net of the ground capacitors.
const Ground = "vss"

func number(v float64) Value {
	m, e, _ := strings.Cut(strconv.FormatFloat(v, 'e', 9, 64), "e")
	exp, _ := strconv.Atoi(e)
	whole, frac, _ := strings.Cut(m, ".")
	frac = strings.TrimRight(frac, "0")
	mant, _ := strconv.ParseInt(whole+frac, 10, 64)
	return Num(mant, exp-len(frac))
}

func (n *PexNet) nodes() int { return 1 + len(n.Pins) + n.Subs }

// Extract flattens a netlist and gives its nets random parasitics. The
// values are multiples of 1 mΩ and of 1 aF, capacitors at least
// smallest × 1 aF. With passives unset, only the pins of transistors,
// diodes and bipolars get nodes of their own: in a flat file, a resistor
// or a capacitor on a sub-node is a parasitic one, whatever its model.
func Extract(r *rand.Rand, n *Netlist, smallest int64, passives bool) *Extraction {
	x := &Extraction{Ports: n.Top.Ports}
	pins := map[string][]PexPin{}
	var order []string
	seen := map[string]bool{}
	for _, f := range n.Flatten() {
		d := &Dev{Name: strings.ReplaceAll(f.Path, ".", "/"), Kind: f.Kind, Model: f.Model}
		if d.Name[:1] != prefix(f.Kind) {
			d.Name = prefix(f.Kind) + d.Name
		}
		if d.Model == "" {
			// Without a model, an extracted passive is a parasitic one.
			d.Model = modelsOf(d.Kind)[0]
		}
		var names []string
		for k := range f.Params {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			d.Set(k, number(f.Params[k]))
		}
		for i, net := range f.Nets {
			net = strings.ReplaceAll(net, ".", "/")
			d.Nets = append(d.Nets, net)
			if !seen[net] {
				seen[net] = true
				order = append(order, net)
			}
			if passives || d.Kind.ValueParam() == "" {
				pins[net] = append(pins[net], PexPin{d, i})
			}
		}
		x.Devs = append(x.Devs, d)
	}
	cap := func() Value { return Num(smallest+int64(r.Intn(3000)), -18) }
	supply := map[string]bool{"0": true, "vdd": true, "vss": true}
	for _, g := range n.Globals {
		supply[g] = true
	}
	for _, name := range order {
		if supply[name] {
			continue
		}
		p := &PexNet{Name: name}
		x.Nets = append(x.Nets, p)
		if r.Intn(6) > 0 {
			p.Pins = pins[name]
			p.Subs = r.Intn(4)
			// A random tree joins the nodes, with a loop sometimes.
			for i := 1; i < p.nodes(); i++ {
				p.Rs = append(p.Rs, PexR{r.Intn(i), i, Num(int64(100+r.Intn(90000)), -3)})
			}
			if p.nodes() > 2 && r.Intn(3) == 0 {
				p.Rs = append(p.Rs, PexR{1, 2, Num(int64(100+r.Intn(90000)), -3)})
			}
		}
		for i, k := 0, r.Intn(4); i < k; i++ {
			p.Cs = append(p.Cs, PexC{r.Intn(p.nodes()), cap()})
		}
	}
	if len(x.Nets) > 1 {
		for i, k := 0, r.Intn(2*len(x.Nets)); i < k; i++ {
			a, b := x.Nets[r.Intn(len(x.Nets))], x.Nets[r.Intn(len(x.Nets))]
			if a != b {
				x.Coup = append(x.Coup, Coupling{a, b, r.Intn(a.nodes()), r.Intn(b.nodes()), cap()})
			}
		}
	}
	return x
}

// Clone returns a deep copy.
func (x *Extraction) Clone() *Extraction {
	y := &Extraction{Ports: x.Ports}
	devs := map[*Dev]*Dev{}
	for _, d := range x.Devs {
		e := *d
		e.Nets = append([]string{}, d.Nets...)
		e.Params = append([]Param{}, d.Params...)
		devs[d] = &e
		y.Devs = append(y.Devs, &e)
	}
	nets := map[*PexNet]*PexNet{}
	for _, n := range x.Nets {
		m := &PexNet{Name: n.Name, Subs: n.Subs, Rs: append([]PexR{}, n.Rs...), Cs: append([]PexC{}, n.Cs...)}
		for _, p := range n.Pins {
			m.Pins = append(m.Pins, PexPin{devs[p.Dev], p.Pin})
		}
		nets[n] = m
		y.Nets = append(y.Nets, m)
	}
	for _, c := range x.Coup {
		c.A, c.B = nets[c.A], nets[c.B]
		y.Coup = append(y.Coup, c)
	}
	return y
}

// Pair is an unordered pair of nets.
type Pair [2]string

// MakePair returns the pair of two nets.
func MakePair(a, b string) Pair {
	if b < a {
		a, b = b, a
	}
	return Pair{a, b}
}

// Units of the exact sums.
const (
	atto  = -18
	milli = -3
)

func units(v Value, exp int) int64 {
	m := v.Mant
	for e := v.Exp; e > exp; e-- {
		m *= 10
	}
	for e := v.Exp; e < exp; e++ {
		m /= 10
	}
	return m
}

// Caps are the parasitic capacitances per net pair, in aF.
func (x *Extraction) Caps() map[Pair]int64 {
	out := map[Pair]int64{}
	for _, n := range x.Nets {
		for _, c := range n.Cs {
			out[MakePair(n.Name, Ground)] += units(c.C, atto)
		}
	}
	for _, c := range x.Coup {
		out[MakePair(c.A.Name, c.B.Name)] += units(c.Value, atto)
	}
	return out
}

// DesignedCaps are the capacitances of the capacitor devices per net
// pair, in aF.
func (x *Extraction) DesignedCaps() map[Pair]int64 {
	out := map[Pair]int64{}
	for _, d := range x.Devs {
		if d.Kind != Cap || d.Nets[0] == d.Nets[1] {
			continue
		}
		c, _ := d.Get("c")
		v := c.Float()
		if m, ok := d.Get("m"); ok {
			v *= m.Float()
		}
		out[MakePair(d.Nets[0], d.Nets[1])] += int64(math.Round(v * 1e18))
	}
	return out
}

// Connected reports whether every device has a pin with its own node:
// SPEF names no other device.
func (x *Extraction) Connected() bool {
	seen := map[*Dev]bool{}
	for _, n := range x.Nets {
		for _, p := range n.Pins {
			seen[p.Dev] = true
		}
	}
	return len(seen) == len(x.Devs)
}

// Netlist is the circuit without its parasitics.
func (x *Extraction) Netlist() *Netlist {
	top := &Cell{Name: "top", Ports: x.Ports, Devs: x.Devs}
	return &Netlist{Cells: []*Cell{top}, Top: top}
}

// Resistances are the parasitic resistances per net, in mΩ.
func (x *Extraction) Resistances() map[string]int64 {
	out := map[string]int64{}
	for _, n := range x.Nets {
		for _, r := range n.Rs {
			out[n.Name] += units(r.R, milli)
		}
	}
	return out
}

// SameParasitics reports whether two extractions have the same parasitics
// up to the names of the internal nets that only capacitors reach: such a
// net is known by its capacitance alone (REQ-CMP-067). With devices, the
// file lists the devices and the nets of all their pins; without, as in
// SPEF, only the pins that have a node of their own.
func SameParasitics(a, b *Extraction, devices bool) bool {
	ra, rb := a.Resistances(), b.Resistances()
	if len(ra) != len(rb) {
		return false
	}
	for n, v := range ra {
		if w, ok := rb[n]; !ok || v != w {
			return false
		}
	}
	named := map[string]bool{Ground: true}
	for _, x := range []*Extraction{a, b} {
		for _, p := range x.Ports {
			named[p] = true
		}
		for _, n := range x.Nets {
			if len(n.Pins)+len(n.Rs) > 0 {
				named[n.Name] = true
			}
		}
		if devices {
			for _, d := range x.Devs {
				for _, n := range d.Nets {
					named[n] = true
				}
			}
		}
	}
	hash := func(x *Extraction) uint64 {
		var us []unit
		for p, v := range x.Caps() {
			us = append(us, unit{label: fmt.Sprint(v), class: []string{"pn", "pn"}, nets: p[:]})
		}
		h, _ := hashUnits(us, func(n string) bool { return named[n] })
		return h
	}
	return hash(a) == hash(b)
}

// Rebuild rewrites the parasitics without changing any total: values
// split in two, nodes added and numbered again, everything shuffled.
// Capacitors keep at least smallest × 1 aF.
func (x *Extraction) Rebuild(r *rand.Rand, smallest int64) {
	for _, n := range x.Nets {
		for i, k := 0, len(n.Rs); i < k; i++ {
			if v := units(n.Rs[i].R, milli); v > 1 && r.Intn(3) == 0 {
				// In series, over a new node.
				part := 1 + r.Int63n(v-1)
				mid := n.nodes()
				n.Subs++
				n.Rs = append(n.Rs, PexR{mid, n.Rs[i].B, Num(v-part, milli)})
				n.Rs[i].B, n.Rs[i].R = mid, Num(part, milli)
			}
		}
		for i, k := 0, len(n.Cs); i < k; i++ {
			if v := units(n.Cs[i].C, atto); v >= 2*smallest && v > 1 && r.Intn(3) == 0 {
				part := smallest + r.Int63n(v-2*smallest+1)
				n.Cs[i].C = Num(part, atto)
				n.Cs = append(n.Cs, PexC{r.Intn(n.nodes()), Num(v-part, atto)})
			}
		}
		// Sub-nodes get other numbers.
		first := 1 + len(n.Pins)
		perm := r.Perm(n.Subs)
		at := func(i int) int {
			if i < first {
				return i
			}
			return first + perm[i-first]
		}
		for i := range n.Rs {
			q := &n.Rs[i]
			q.A, q.B = at(q.A), at(q.B)
			if r.Intn(2) == 0 {
				q.A, q.B = q.B, q.A
			}
		}
		for i := range n.Cs {
			n.Cs[i].Node = at(n.Cs[i].Node)
		}
		for i := range x.Coup {
			if x.Coup[i].A == n {
				x.Coup[i].NA = at(x.Coup[i].NA)
			}
			if x.Coup[i].B == n {
				x.Coup[i].NB = at(x.Coup[i].NB)
			}
		}
		r.Shuffle(len(n.Rs), func(i, j int) { n.Rs[i], n.Rs[j] = n.Rs[j], n.Rs[i] })
		r.Shuffle(len(n.Cs), func(i, j int) { n.Cs[i], n.Cs[j] = n.Cs[j], n.Cs[i] })
	}
	for i, k := 0, len(x.Coup); i < k; i++ {
		c := &x.Coup[i]
		if r.Intn(2) == 0 {
			c.A, c.B, c.NA, c.NB = c.B, c.A, c.NB, c.NA
		}
		if v := units(c.Value, atto); v >= 2*smallest && v > 1 && r.Intn(3) == 0 {
			part := smallest + r.Int63n(v-2*smallest+1)
			d := *c
			c.Value, d.Value = Num(part, atto), Num(v-part, atto)
			d.NA = r.Intn(d.A.nodes())
			x.Coup = append(x.Coup, d)
		}
	}
	r.Shuffle(len(x.Coup), func(i, j int) { x.Coup[i], x.Coup[j] = x.Coup[j], x.Coup[i] })
	r.Shuffle(len(x.Nets), func(i, j int) { x.Nets[i], x.Nets[j] = x.Nets[j], x.Nets[i] })
	r.Shuffle(len(x.Devs), func(i, j int) { x.Devs[i], x.Devs[j] = x.Devs[j], x.Devs[i] })
}

// PexMutations are the changes of an extraction. They return "" when the
// extraction has no place for them.
var PexMutations = []struct {
	Name  string
	Apply func(r *rand.Rand, x *Extraction) string
}{
	{"ground-cap", func(r *rand.Rand, x *Extraction) string {
		n := x.some(r, func(n *PexNet) bool { return len(n.Cs) > 0 })
		if n == nil {
			return ""
		}
		c := &n.Cs[r.Intn(len(n.Cs))]
		c.C = Num(units(c.C, atto)*int64(2+r.Intn(5)), atto)
		return "a ground capacitor of " + n.Name + " grew"
	}},
	{"ground-cap-removed", func(r *rand.Rand, x *Extraction) string {
		n := x.some(r, func(n *PexNet) bool { return len(n.Cs) > 0 })
		if n == nil {
			return ""
		}
		n.Cs = n.Cs[1:]
		return "a ground capacitor of " + n.Name + " removed"
	}},
	{"ground-cap-moved", func(r *rand.Rand, x *Extraction) string {
		n := x.some(r, func(n *PexNet) bool { return len(n.Cs) > 0 })
		m := x.some(r, func(m *PexNet) bool { return m != n })
		if n == nil || m == nil {
			return ""
		}
		m.Cs = append(m.Cs, PexC{0, n.Cs[0].C})
		n.Cs = n.Cs[1:]
		return "a ground capacitor moved from " + n.Name + " to " + m.Name
	}},
	{"coupling", func(r *rand.Rand, x *Extraction) string {
		if len(x.Coup) == 0 {
			return ""
		}
		c := &x.Coup[r.Intn(len(x.Coup))]
		c.Value = Num(units(c.Value, atto)*int64(2+r.Intn(5)), atto)
		return "a coupling of " + c.A.Name + " and " + c.B.Name + " grew"
	}},
	{"coupling-moved", func(r *rand.Rand, x *Extraction) string {
		if len(x.Coup) == 0 {
			return ""
		}
		c := &x.Coup[r.Intn(len(x.Coup))]
		m := x.some(r, func(m *PexNet) bool { return m != c.A && m != c.B })
		if m == nil {
			return ""
		}
		s := fmt.Sprintf("a coupling of %s moved from %s to %s", c.A.Name, c.B.Name, m.Name)
		c.B, c.NB = m, 0
		return s
	}},
	{"coupling-to-ground", func(r *rand.Rand, x *Extraction) string {
		if len(x.Coup) == 0 {
			return ""
		}
		c := x.Coup[0]
		x.Coup = x.Coup[1:]
		c.A.Cs = append(c.A.Cs, PexC{c.NA, c.Value})
		return "the coupling of " + c.A.Name + " and " + c.B.Name + " goes to ground"
	}},
	{"resistance", func(r *rand.Rand, x *Extraction) string {
		n := x.some(r, func(n *PexNet) bool { return len(n.Rs) > 0 })
		if n == nil {
			return ""
		}
		q := &n.Rs[r.Intn(len(n.Rs))]
		q.R = Num(units(q.R, milli)*int64(2+r.Intn(5))+2000, milli)
		return "a resistor of " + n.Name + " grew"
	}},
	{"device-pin", func(r *rand.Rand, x *Extraction) string {
		// The pin of a device leaves its net for another one.
		n := x.some(r, func(n *PexNet) bool { return len(n.Pins) > 1 })
		m := x.some(r, func(m *PexNet) bool { return m != n && len(m.Pins) > 0 })
		if n == nil || m == nil {
			return ""
		}
		i := r.Intn(len(n.Pins))
		p := n.Pins[i]
		for j := range n.Pins {
			// Two pins of one device may be exchanged: not a change of net.
			if m.Pins[0].Dev == n.Pins[j].Dev {
				return ""
			}
		}
		// The node keeps its place in the network as a sub-node.
		n.dropPin(i, x.Coup)
		m.addPin(p, x.Coup)
		p.Dev.Nets[p.Pin] = m.Name
		return fmt.Sprintf("pin %d of %s moved from %s to %s", p.Pin+1, p.Dev.Name, n.Name, m.Name)
	}},
	{"device-value", func(r *rand.Rand, x *Extraction) string {
		d := x.Devs[r.Intn(len(x.Devs))]
		if d.Kind != NMOS && d.Kind != PMOS && d.Kind.ValueParam() == "" {
			return ""
		}
		name := d.Kind.ValueParam()
		if name == "" {
			name = "w"
		}
		v, _ := d.Get(name)
		d.Set(name, Num(v.Mant*2, v.Exp))
		return name + " of " + d.Name + " doubled"
	}},
}

func (x *Extraction) some(r *rand.Rand, ok func(*PexNet) bool) *PexNet {
	var all []*PexNet
	for _, n := range x.Nets {
		if ok(n) {
			all = append(all, n)
		}
	}
	if len(all) == 0 {
		return nil
	}
	return all[r.Intn(len(all))]
}

// renumber applies f to every use of a node of n.
func (n *PexNet) renumber(coup []Coupling, f func(int) int) {
	for i := range n.Rs {
		n.Rs[i].A, n.Rs[i].B = f(n.Rs[i].A), f(n.Rs[i].B)
	}
	for i := range n.Cs {
		n.Cs[i].Node = f(n.Cs[i].Node)
	}
	for i := range coup {
		if coup[i].A == n {
			coup[i].NA = f(coup[i].NA)
		}
		if coup[i].B == n {
			coup[i].NB = f(coup[i].NB)
		}
	}
}

// dropPin turns the node of pin i into the last sub-node.
func (n *PexNet) dropPin(i int, coup []Coupling) {
	last := n.nodes() - 1
	n.Pins = append(n.Pins[:i:i], n.Pins[i+1:]...)
	n.Subs++
	n.renumber(coup, func(k int) int {
		switch {
		case k == i+1:
			return last
		case k > i+1:
			return k - 1
		}
		return k
	})
}

// addPin adds a node for a pin, joined to node 0.
func (n *PexNet) addPin(p PexPin, coup []Coupling) {
	at := 1 + len(n.Pins)
	n.renumber(coup, func(k int) int {
		if k >= at {
			return k + 1
		}
		return k
	})
	n.Pins = append(n.Pins, p)
	n.Rs = append(n.Rs, PexR{0, at, Num(1500, milli)})
}
