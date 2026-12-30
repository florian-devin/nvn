package match

import (
	"fmt"
	"maps"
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
	// Sizes tell the devices of a side apart also when the other side has
	// nothing to compare them with: a branch or a kind of device is missing.
	two := append(branch(0, 1), branch(1, 3)...)
	if res = groupsOf(two, renamed(branch(1, 3), r), Options{}); len(res.Groups) != 0 {
		t.Errorf("missing branch of another size: groups %v", res.Groups)
	}
	loads := append(append(branch(0, 1), branch(1, 1)...),
		dev{"R0", "res", "r", []string{"p=m0", "n=0"}, map[string]float64{"r": 1}},
		dev{"R1", "res", "r", []string{"p=m1", "n=0"}, map[string]float64{"r": 2}})
	res = groupsOf(loads, renamed(loads[:4], r), Options{})
	if res.DevGroupA != nil && res.DevGroupA[4] != 0 {
		t.Errorf("missing resistors of two sizes: groups %v", res.DevGroupA)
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
	// value is a parameter seen from the other end when swap is set.
	value := func(d *elab.Device, name string, swap bool) float64 {
		if swap && (name == "ad" || name == "as") {
			name = map[string]string{"ad": "as", "as": "ad"}[name]
		}
		for i := range d.Params {
			if d.Params[i].Name == name {
				return d.Params[i].Value.Num
			}
		}
		return -1
	}
	same := func(x, y *elab.Device, swap bool) bool {
		if Label(x, true) != Label(y, true) || len(x.Params) != len(y.Params) {
			return false
		}
		for i := range x.Params {
			if x.Params[i].Value.Num != value(y, x.Params[i].Name, swap) {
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
			if devUsed[w] || i == 0 && w != int(devTo[v]) {
				continue
			}
			for _, swap := range []bool{false, true} {
				if i == 0 && w == v && !swap {
					continue // a symmetry that only turns the device over
				}
				if !same(x, y, swap) {
					continue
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

// randomBlocks draws copies of one or two random blocks, on shared nets.
func randomBlocks(r *rand.Rand, areas bool) []dev {
	var devs []dev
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
				d := nmos(fmt.Sprintf("M%d_%d_%d", b, c, i), n(x[0]), n(x[1]), n(x[2]), float64(1+i%2))
				if areas {
					d.params["ad"], d.params["as"] = float64(1+r.Intn(2)), float64(1+r.Intn(2))
				}
				devs = append(devs, d)
			}
		}
	}
	return devs
}

// On random small circuits, the groups are exactly the devices and nets that
// the symmetries of the two sides exchange, the classes of A and B being
// linked by the pairs. B is a renamed copy, or lacks a device, or has one of
// another size.
//
// Covers: REQ-CMP-058
func TestGroupsAreSymmetries(t *testing.T) {
	for _, areas := range []bool{false, true} {
		for change, kind := range []string{"copy", "removed", "resized"} {
			grouped := 0
			for seed := range int64(300) {
				r := rand.New(rand.NewSource(seed))
				devs := randomBlocks(r, areas)
				other := renamed(devs, r)
				k := r.Intn(len(other))
				switch change {
				case 1:
					other = slices.Delete(other, k, k+1)
				case 2:
					other[k].params = maps.Clone(other[k].params)
					other[k].params["w"] = 7
				}
				a, b := design(ir.SideA, devs), design(ir.SideB, other)
				res := groupsOf(devs, other, Options{})
				da, na := orbits(a)
				db, nb := orbits(b)
				check := func(what string, fa, fb forest, partner, ga, gb []int32) {
					n := int32(len(fa))
					f := newForest(len(fa) + len(fb))
					paired := make([]bool, len(f))
					for i := range fa {
						f.union(int32(i), fa.find(int32(i)))
					}
					for i := range fb {
						f.union(n+int32(i), n+fb.find(int32(i)))
					}
					for i, p := range partner {
						if p >= 0 {
							f.union(int32(i), n+p)
						}
					}
					var count [2][]int
					count[0], count[1] = make([]int, len(f)), make([]int, len(f))
					for i := range f {
						root := f.find(int32(i))
						if int32(i) < n {
							count[0][root]++
							paired[root] = paired[root] || partner[i] >= 0
						} else {
							count[1][root]++
						}
					}
					id := map[int32]int32{}
					for i := range f {
						root := f.find(int32(i))
						g := at(gb, int32(i)-n)
						if int32(i) < n {
							g = at(ga, int32(i))
						}
						want := paired[root] && max(count[0][root], count[1][root]) > 1
						first, seen := id[root]
						if want != (g > 0) || seen && first != g {
							t.Errorf("%s, areas %v, seed %d: %s %d of %d: in a group: %v, groups %v %v", kind, areas, seed, what, i, n, want, ga, gb)
							return
						}
						id[root] = g
						if want {
							grouped++
						}
					}
					used := map[int32]bool{}
					for _, g := range id {
						if g > 0 && used[g] {
							t.Errorf("%s, areas %v, seed %d: %s: group %d joins two", kind, areas, seed, what, g)
						}
						used[g] = true
					}
				}
				check("device", da, db, res.DevA, res.DevGroupA, res.DevGroupB)
				check("net", na, nb, res.NetA, res.NetGroupA, res.NetGroupB)
			}
			if grouped < 500 {
				t.Errorf("%s, areas %v: only %d devices and nets in groups: the test proves little", kind, areas, grouped)
			}
		}
	}
}
