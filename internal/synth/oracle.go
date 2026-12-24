package synth

import (
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"
)

// View says how the oracle looks at a circuit: the reductions and
// ignored parameters of the comparison options it predicts.
type View struct {
	// MergeMOS and MergeCaps are merge_parallel_mos and merge_caps.
	MergeMOS, MergeCaps bool
	// IgnoreLayout leaves out ad, as, pd, ps, nrd, nrs, sa, sb and sd.
	IgnoreLayout bool
	// IgnoreParams leaves out every parameter (topology only).
	IgnoreParams bool
}

// Views of the built-in presets.
var (
	PostLayout = View{MergeMOS: true, MergeCaps: true, IgnoreLayout: true}
	Exact      = View{}
)

var layoutParams = map[string]bool{"ad": true, "as": true, "pd": true, "ps": true,
	"nrd": true, "nrs": true, "sa": true, "sb": true, "sd": true}

// roles are the pin classes of a kind, d/s and p/n being permutable.
func roles(k Kind, i int) string {
	switch k {
	case NMOS, PMOS:
		return [...]string{"sd", "g", "sd", "b"}[i]
	case JFET:
		return [...]string{"sd", "g", "sd"}[i]
	case Res, Cap, Ind:
		return "pn"
	}
	return fmt.Sprint(i)
}

// unit is a device of the reduced circuit: its label without nets, and
// its nets by pin class.
type unit struct {
	path  string
	label string
	class []string
	nets  []string
	// vals are the parameters compared, summed over the merged devices.
	// Those of one end of a transistor are named after its net: "ad@net"
	// and "pd@net", for the drain as for the source.
	vals map[string]float64
}

func (u *unit) sig() string {
	pins := make([]string, len(u.nets))
	for i := range pins {
		pins[i] = u.class[i] + "=" + u.nets[i]
	}
	sort.Strings(pins)
	return u.label + "|" + strings.Join(pins, ",")
}

func round(v float64) string { return fmt.Sprintf("%.7g", v) }

// Reduce applies the view to a flat circuit: devices with every pin on
// one net are dropped, defaults (m = 1, nf = 1) filled in, and parallel
// devices merged.
func (v View) reduce(devs []FlatDev) []unit {
	var out []unit
	groups := map[string]int{}
	type total struct {
		sums map[string]float64
		rest string
	}
	totals := map[int]*total{}
	for _, d := range devs {
		if d.Kind == Par {
			continue
		}
		shorted := len(d.Nets) > 1
		for _, n := range d.Nets[1:] {
			shorted = shorted && n == d.Nets[0]
		}
		if shorted {
			continue
		}
		p := map[string]float64{}
		for k, x := range d.Params {
			if v.IgnoreParams || v.IgnoreLayout && layoutParams[k] {
				continue
			}
			p[k] = x
		}
		if d.Kind.MOS() && d.Nets[0] != d.Nets[2] {
			for k, to := range map[string]string{"ad": "ad@" + d.Nets[0], "pd": "pd@" + d.Nets[0],
				"as": "ad@" + d.Nets[2], "ps": "pd@" + d.Nets[2]} {
				if x, ok := p[k]; ok {
					p[to] = x
					delete(p, k)
				}
			}
		}
		m := 1.0
		if !v.IgnoreParams {
			if x, ok := p["m"]; ok {
				m = x
			}
			p["m"] = m
			if d.Kind.MOS() {
				if _, ok := p["nf"]; !ok {
					p["nf"] = 1
				}
			}
		}
		sums := map[string]float64{}
		merge := false
		switch {
		case v.IgnoreParams:
		case v.MergeMOS && d.Kind.MOS():
			merge = true
			for k, x := range p {
				switch end, _, _ := strings.Cut(k, "@"); end {
				case "w", "nf", "ad", "as", "pd", "ps":
					sums[k] = x * m
					delete(p, k)
				}
			}
			delete(p, "m")
		case v.MergeCaps && d.Kind == Cap:
			merge = true
			sums["c"] = p["c"] * m
			delete(p, "c")
			delete(p, "m")
		}
		u := unit{path: d.Path, nets: d.Nets}
		for i := range d.Nets {
			u.class = append(u.class, roles(d.Kind, i))
		}
		rest := string(d.Kind) + ":" + strings.ToLower(d.Model) + paramText(p)
		u.label, u.vals = rest, p
		if merge {
			key := u.sig()
			i, ok := groups[key]
			if !ok {
				i = len(out)
				groups[key] = i
				out = append(out, u)
				totals[i] = &total{map[string]float64{}, rest}
			}
			for k, x := range sums {
				totals[i].sums[k] += x
				out[i].vals[k] = totals[i].sums[k]
			}
			continue
		}
		out = append(out, u)
	}
	for i, t := range totals {
		out[i].label = t.rest + " sum" + paramText(t.sums)
	}
	// The parameters of an end belong to its pin.
	for i := range out {
		u := &out[i]
		if !strings.HasPrefix(u.class[0], "sd") {
			continue
		}
		for j, x := range u.nets {
			for _, k := range []string{"ad", "pd"} {
				if val, ok := u.vals[k+"@"+x]; ok && u.class[j] != "g" && u.class[j] != "b" {
					u.class[j] += " " + k + "=" + round(val)
				}
			}
		}
	}
	return out
}

// paramText lists parameters, but those of one end of a transistor.
func paramText(p map[string]float64) string {
	keys := make([]string, 0, len(p))
	for k := range p {
		if !strings.Contains(k, "@") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, " %s=%s", k, round(p[k]))
	}
	return b.String()
}

// SameNamed reports whether two circuits are equal, nets being compared
// by name.
func SameNamed(a, b *Netlist, v View) bool {
	x, y := v.reduce(a.Flatten()), v.reduce(b.Flatten())
	if len(x) != len(y) {
		return false
	}
	n := map[string]int{}
	for i := range x {
		n[x[i].sig()]++
		n[y[i].sig()]--
	}
	for _, k := range n {
		if k != 0 {
			return false
		}
	}
	return true
}

// Moved is the largest relative change of a parameter between the devices
// of the same path once reduced, so that a small part of a merged device
// counts for its share; missing devices and new parameters count as 1.
func Moved(a, b *Netlist, v View) float64 {
	x := map[string]unit{}
	for _, u := range v.reduce(a.Flatten()) {
		x[u.path] = u
	}
	worst := 0.0
	for _, u := range v.reduce(b.Flatten()) {
		e, ok := x[u.path]
		if !ok {
			return 1
		}
		worst = math.Max(worst, moved(e, u))
	}
	return worst
}

// moved is the largest relative change of a parameter of one device, 1
// when both do not have the same parameters.
func moved(a, b unit) float64 {
	if len(a.vals) != len(b.vals) {
		return 1
	}
	worst := 0.0
	for k, now := range b.vals {
		was, ok := a.vals[k]
		if !ok {
			return 1
		}
		if big := math.Max(math.Abs(now), math.Abs(was)); big > 0 {
			worst = math.Max(worst, math.Abs(now-was)/big)
		}
	}
	return worst
}

// CellsDiffer reports whether some cell differs from the cell of the same
// path, instances being devices whose model is their cell: what a
// comparison cell by cell sees of a change of topology.
func CellsDiffer(a, b *Netlist, v View) bool {
	v.IgnoreParams = true
	bodies := func(n *Netlist) map[string][]unit {
		out := map[string][]unit{}
		for _, c := range n.Used() {
			var ds []FlatDev
			for _, d := range c.Devs {
				f := FlatDev{Path: d.Name, Kind: d.Kind, Model: d.Model, Nets: append([]string{}, d.Nets...)}
				if d.Kind == Inst {
					f.Kind, f.Model = Box, d.Sub.Name
				}
				ds = append(ds, f)
			}
			// The ports are pins too: a port that moves is a change.
			out[c.Path()] = v.reduce(ds)
		}
		return out
	}
	names := func(us []unit) map[string]bool {
		m := map[string]bool{}
		for _, u := range us {
			for _, x := range u.nets {
				m[x] = true
			}
		}
		return m
	}
	x, y := bodies(a), bodies(b)
	if len(x) != len(y) {
		return true
	}
	for p, us := range x {
		vs, ok := y[p]
		if !ok {
			return true
		}
		na, nb := names(us), names(vs)
		shared := func(s string) bool { return na[s] && nb[s] }
		h, _ := hashUnits(us, shared)
		k, _ := hashUnits(vs, shared)
		if h != k {
			return true
		}
	}
	return false
}

// Changes gives the devices that differ between two circuits whose
// devices and nets have the same names, each with the largest relative
// change of its parameters; 1 for other nets, or a device on one side
// only. It is meant for a view without merges.
func Changes(a, b *Netlist, v View) map[string]float64 {
	units := func(n *Netlist) map[string]unit {
		m := map[string]unit{}
		for _, u := range v.reduce(n.Flatten()) {
			m[u.path] = u
		}
		return m
	}
	x, y := units(a), units(b)
	out := map[string]float64{}
	for p, u := range x {
		w, ok := y[p]
		switch {
		case !ok:
			out[p] = 1
		case u.sig() != w.sig():
			out[p] = moved(u, w)
		}
	}
	for p := range y {
		if _, ok := x[p]; !ok {
			out[p] = 1
		}
	}
	return out
}

// Hash is a colour-refinement invariant of the circuit: two circuits
// with different hashes are not isomorphic, whatever their names. The
// nets for which anchored returns true keep their name.
func Hash(n *Netlist, v View, anchored func(net string) bool) uint64 {
	h, _ := hashUnits(v.reduce(n.Flatten()), anchored)
	return h
}

func hashUnits(us []unit, anchored func(string) bool) (uint64, bool) {
	h := func(parts ...string) uint64 {
		f := fnv.New64a()
		for _, p := range parts {
			_, _ = f.Write([]byte(p))
			_, _ = f.Write([]byte{0})
		}
		return f.Sum64()
	}
	net := map[string]uint64{}
	for i := range us {
		for _, x := range us[i].nets {
			if anchored(x) {
				net[x] = h("net", x)
			} else {
				net[x] = h("net")
			}
		}
	}
	dev := make([]uint64, len(us))
	distinct := 0
	for round := 0; ; round++ {
		for i := range us {
			u := &us[i]
			pins := make([]string, len(u.nets))
			for j, x := range u.nets {
				pins[j] = fmt.Sprintf("%s:%x", u.class[j], net[x])
			}
			sort.Strings(pins)
			dev[i] = h(u.label, strings.Join(pins, ","))
		}
		at := map[string][]string{}
		for i := range us {
			for j, x := range us[i].nets {
				at[x] = append(at[x], fmt.Sprintf("%s:%x", us[i].class[j], dev[i]))
			}
		}
		seen := map[uint64]bool{}
		next := map[string]uint64{}
		for x, l := range at {
			sort.Strings(l)
			next[x] = h(fmt.Sprintf("%x", net[x]), strings.Join(l, ","))
			seen[next[x]] = true
		}
		net = next
		// The number of rounds is part of the hash through the colours, so
		// it must not depend on names: it only depends on the partition.
		if len(seen) == distinct || round > 60 {
			break
		}
		distinct = len(seen)
	}
	all := make([]string, len(dev))
	for i := range dev {
		all[i] = fmt.Sprintf("%016x", dev[i])
	}
	sort.Strings(all)
	return h(all...), distinct < len(net)
}
