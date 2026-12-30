package match

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

// ring adds an inverter ring whose nets and devices start with tag; en, when
// set, is a net that gates every stage.
func ring(tag string, n int, en string, w float64) []dev {
	var out []dev
	for i := range n {
		in, o := fmt.Sprintf("%s%d", tag, i), fmt.Sprintf("%s%d", tag, (i+1)%n)
		out = append(out, nmos(fmt.Sprintf("M%s%d", tag, i), o, in, "0", w))
		if en != "" {
			out = append(out, nmos(fmt.Sprintf("E%s%d", tag, i), o, en, "0", w))
		}
	}
	return out
}

// renamed gives other names to the devices and nets, except the ground.
func renamed(devs []dev, r *rand.Rand) []dev {
	out := make([]dev, len(devs))
	for i, k := range r.Perm(len(devs)) {
		d := devs[k]
		d.name = "z" + d.name
		d.pins = slices.Clone(d.pins)
		for j, p := range d.pins {
			if p[2:] != "0" {
				d.pins[j] = p[:2] + "z" + p[2:]
			}
		}
		out[i] = d
	}
	return out
}

func groupsOf(a, b []dev, o Options) *Result {
	o.MatchModel, o.PartialThreshold = true, 0.5
	if o.NetNames == "" {
		o.NetNames = "auto"
	}
	return Match(design(ir.SideA, a), design(ir.SideB, b), o)
}

// Covers: REQ-CMP-058
func TestGroups(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	// three branches between the same nets, the last one of another size.
	branch := func(i int, w float64) []dev {
		m := fmt.Sprint("m", i)
		return []dev{nmos("A"+m, "x", "g", m, w), nmos("B"+m, m, "h", "0", 1)}
	}
	branches := append(append(branch(0, 1), branch(1, 1)...), branch(2, 3)...)
	res := groupsOf(branches, renamed(branches, r), Options{})
	want := []Group{{2, 2}, {2, 2}, {2, 2}} // two devices and the net between them
	if !slices.Equal(res.Groups, want) {
		t.Errorf("branches: groups %v, want %v", res.Groups, want)
	}
	if res.DevGroupA[0] == 0 || res.DevGroupA[0] != res.DevGroupA[2] || res.DevGroupA[4] != 0 || res.DevGroupA[5] != 0 {
		t.Errorf("branches: device groups %v", res.DevGroupA)
	}
	// Equal names decide.
	if res = groupsOf(branches, branches, Options{IgnoreInstanceNames: true}); len(res.Groups) != 0 {
		t.Errorf("equal names: groups %v", res.Groups)
	}
	// So does one pair given by the user.
	b := renamed(branches, rand.New(rand.NewSource(1)))
	res = groupsOf(branches, b, Options{NetMap: map[string]string{"m0": "zm1"}})
	if len(res.Groups) != 0 || res.NetA[2] != int32(slices.IndexFunc(design(ir.SideB, b).Nets, func(n elab.Net) bool { return n.Name == "zm1" })) {
		t.Errorf("net_map: groups %v", res.Groups)
	}
	// A branch that B does not have: which one is arbitrary.
	res = groupsOf(branches, renamed(slices.Delete(slices.Clone(branches), 2, 4), r), Options{})
	if len(res.Groups) != 3 || res.Groups[0] != (Group{2, 1}) || res.DevGroupA[0] != res.DevGroupA[2] || !slices.Contains(res.DevGroupB, res.DevGroupA[0]) {
		t.Errorf("missing branch: groups %v, %v", res.Groups, res.DevGroupA)
	}
	// A branch changed in B can stand for either of A.
	other := slices.Clone(branches)
	other[1].params = map[string]float64{"w": 7, "l": 1}
	res = groupsOf(branches, renamed(other, r), Options{})
	if len(res.Groups) != 3 || res.Groups[0] != (Group{2, 2}) {
		t.Errorf("changed branch: groups %v", res.Groups)
	}
	// No pair is made: nothing is ambiguous.
	if res = groupsOf(branches, []dev{{"R1", "res", "r", []string{"p=x", "n=0"}, nil}}, Options{}); len(res.Groups) != 0 {
		t.Errorf("nothing paired: groups %v", res.Groups)
	}
}

// Rings of different lengths are told apart, also when each hangs on a net
// of its own that exists twice.
//
// Covers: REQ-CMP-058
func TestGroupsRings(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	plain := append(ring("p", 3, "", 1), ring("q", 5, "", 1)...)
	res := groupsOf(plain, renamed(plain, r), Options{})
	if want := []Group{{3, 3}, {5, 5}, {3, 3}, {5, 5}}; !slices.Equal(res.Groups, want) {
		t.Errorf("rings: groups %v, want %v", res.Groups, want)
	}
	var joined []dev
	for k := range 2 {
		en := fmt.Sprint("en", k)
		joined = append(joined, ring(fmt.Sprint("p", k), 3, en, 1)...)
		joined = append(joined, ring(fmt.Sprint("q", k), 5, en, 1)...)
	}
	res = groupsOf(joined, renamed(joined, r), Options{})
	if want := []Group{{6, 6}, {6, 6}, {10, 10}, {10, 10}, {2, 2}, {6, 6}, {10, 10}}; !slices.Equal(sorted(res.Groups), sorted(want)) {
		t.Errorf("joined rings: groups %v, want %v", res.Groups, want)
	}
}

func sorted(gs []Group) []Group {
	gs = slices.Clone(gs)
	slices.SortFunc(gs, func(x, y Group) int { return int(x.A-y.A)*100 + int(x.B-y.B) })
	return gs
}

// orbits returns the devices and nets that some symmetry of a small design
// exchanges, found by trying all of them: the oracle of the groups.
func orbits(d *elab.Design) (dev, net []int32) {
	nd, nn := len(d.Devices), len(d.Nets)
	df, nf := newForest(nd), newForest(nn)
	same := func(x, y *elab.Device) bool {
		if Label(x, true) != Label(y, true) || len(x.Params) != len(y.Params) {
			return false
		}
		for i := range x.Params {
			if x.Params[i].Value.Num != y.Params[i].Value.Num {
				return false
			}
		}
		return true
	}
	devTo, netTo := make([]int32, nd), make([]int32, nn)
	devUsed, netUsed := make([]bool, nd), make([]bool, nn)
	for i := range netTo {
		netTo[i] = -1
	}
	// place maps the devices from i on; true when a symmetry was found.
	var place func(order []int, i int) bool
	place = func(order []int, i int) bool {
		if i == len(order) {
			for v, w := range devTo {
				df.union(int32(v), w)
			}
			for v, w := range netTo {
				if w >= 0 {
					nf.union(int32(v), w)
				}
			}
			return true
		}
		v := order[i]
		x := &d.Devices[v]
		for w := range nd {
			y := &d.Devices[w]
			if devUsed[w] || !same(x, y) || i == 0 && w != int(devTo[v]) {
				continue
			}
			for _, swap := range []bool{false, true} {
				if i == 0 && w == v && !swap {
					continue // a symmetry that only turns the device over
				}
				var set []elab.NetID
				ok := true
				for k, p := range x.Pins {
					q := y.Pins[k]
					if swap && k != 1 && k < 3 {
						q = y.Pins[2-k]
					}
					if netTo[p.Net] == q.Net {
						continue
					}
					if netTo[p.Net] >= 0 || netUsed[q.Net] || d.Nets[p.Net].Ground != d.Nets[q.Net].Ground {
						ok = false
						break
					}
					netTo[p.Net], netUsed[q.Net] = int32(q.Net), true
					set = append(set, p.Net)
				}
				if ok {
					devUsed[w], devTo[v] = true, int32(w)
					if place(order, i+1) {
						return true
					}
					devUsed[w] = false
				}
				for _, n := range set {
					netUsed[netTo[n]], netTo[n] = false, -1
				}
			}
		}
		return false
	}
	reset := func() {
		for i := range devUsed {
			devUsed[i] = false
		}
		for i := range netTo {
			netTo[i], netUsed[i] = -1, false
		}
	}
	for v := range nd {
		// Neighbours first, so that wrong choices show at once.
		order := []int{v}
		for len(order) < nd {
			next := -1
			for w := range nd {
				if slices.Contains(order, w) {
					continue
				}
				if next < 0 {
					next = w
				}
				near := slices.ContainsFunc(order, func(o int) bool {
					return slices.ContainsFunc(d.Devices[o].Pins[:3], func(p elab.Pin) bool {
						return !d.Nets[p.Net].Ground && slices.ContainsFunc(d.Devices[w].Pins[:3], func(q elab.Pin) bool { return p.Net == q.Net })
					})
				})
				if near {
					next = w
					break
				}
			}
			order = append(order, next)
		}
		for w := range nd {
			if w != v && df.find(int32(v)) == df.find(int32(w)) {
				continue
			}
			reset()
			devTo[v] = int32(w)
			place(order, 0)
		}
	}
	return df, nf
}

// On random small circuits, the groups of a comparison with a renamed copy
// are exactly the devices and nets that a symmetry of the circuit exchanges.
//
// Covers: REQ-CMP-058
func TestGroupsAreSymmetries(t *testing.T) {
	grouped := 0
	for seed := range int64(400) {
		r := rand.New(rand.NewSource(seed))
		var devs []dev
		// A few copies of random blocks, on shared nets.
		for b := range 1 + r.Intn(2) {
			var block [][3]int
			nets := 2 + r.Intn(3)
			for range 1 + r.Intn(3) {
				block = append(block, [3]int{r.Intn(nets + 2), r.Intn(nets + 2), r.Intn(nets + 2)})
			}
			for c := range 1 + r.Intn(3) {
				for i, x := range block {
					n := func(k int) string {
						switch {
						case k == nets:
							return "0"
						case k > nets:
							return "s"
						}
						return fmt.Sprintf("n%d_%d_%d", b, c, k)
					}
					devs = append(devs, nmos(fmt.Sprintf("M%d_%d_%d", b, c, i), n(x[0]), n(x[1]), n(x[2]), float64(1+i%2)))
				}
			}
		}
		a := design(ir.SideA, devs)
		res := groupsOf(devs, renamed(devs, r), Options{})
		df, nf := orbits(a)
		check := func(what string, f forest, group []int32, name func(i int) string) {
			for i := range f {
				alone := true
				for j := range f {
					same := i != j && f.find(int32(i)) == f.find(int32(j))
					alone = alone && !same
					if i != j && same != (at(group, int32(i)) > 0 && at(group, int32(i)) == at(group, int32(j))) {
						t.Errorf("seed %d: %s %s and %s: interchangeable %v, groups %v", seed, what, name(i), name(j), same, group)
						return
					}
				}
				if !alone {
					grouped++
				}
			}
		}
		check("devices", df, res.DevGroupA, func(i int) string { return a.Devices[i].Path })
		check("nets", nf, res.NetGroupA, func(i int) string { return a.Nets[i].Name })
	}
	if grouped < 1000 {
		t.Errorf("only %d devices and nets in groups: the test proves little", grouped)
	}
}
