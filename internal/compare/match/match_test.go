package match

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/units"
)

type dev struct {
	name, kind, model string
	pins              []string // role=net
	params            map[string]float64
}

// design builds a flat design by hand: nets are created in order of use.
func design(side ir.Side, devs []dev, ports ...string) *elab.Design {
	d := &elab.Design{Side: side, Netlist: &ir.Netlist{Side: side}}
	idx := map[string]elab.NetID{}
	net := func(n string) elab.NetID {
		if id, ok := idx[n]; ok {
			return id
		}
		id := elab.NetID(len(d.Nets))
		idx[n] = id
		d.Nets = append(d.Nets, elab.Net{Name: n, Key: n, Norm: n, Ground: n == "0", Global: n == "0"})
		return id
	}
	for _, p := range ports {
		d.Nets[net(p)].Port = true
	}
	for _, x := range devs {
		e := elab.Device{Path: x.name, NormPath: x.name, Kind: ir.DeviceKind(x.kind), Model: x.model, ModelKey: x.model}
		for _, p := range x.pins {
			e.Pins = append(e.Pins, elab.Pin{Role: p[:1], Net: net(p[2:])})
		}
		for _, k := range []string{"ad", "as", "l", "r", "w"} {
			if v, ok := x.params[k]; ok {
				e.Params = append(e.Params, elab.Param{Name: k, Value: ir.Value{Num: v, IsNum: true}})
			}
		}
		d.Devices = append(d.Devices, e)
	}
	return d
}

func nmos(name, d, g, s string, w float64) dev {
	return dev{name, "nmos", "nch", []string{"d=" + d, "g=" + g, "s=" + s, "b=0"}, map[string]float64{"w": w, "l": 1}}
}

func TestLabel(t *testing.T) {
	a := design(ir.SideA, []dev{nmos("M1", "x", "y", "z", 1)}).Devices[0]
	if got := Label(&a, true); got != "nmos|nch|b:1|g:1|sd:2" {
		t.Errorf("label %q", got)
	}
	if got := Label(&a, false); got != "nmos||b:1|g:1|sd:2" {
		t.Errorf("label without model %q", got)
	}
}

func TestCorrespondenceAndScore(t *testing.T) {
	a := design(ir.SideA, []dev{nmos("M1", "x", "g", "y", 1)}).Devices[0]
	// Drain and source swapped on B: the permutable pins follow the nets.
	b := design(ir.SideB, []dev{nmos("M1", "y", "g", "x", 1)}).Devices[0]
	same := func(n elab.NetID) elab.NetID {
		// A nets x g y 0 are B nets y(0)… map by name.
		return map[elab.NetID]elab.NetID{0: 2, 1: 1, 2: 0, 3: 3}[n]
	}
	corr := Correspondence(&a, &b, same)
	if corr[0] != 2 || corr[2] != 0 || corr[1] != 1 || corr[3] != 3 {
		t.Errorf("correspondence %v", corr)
	}
	if s := Score(&a, &b, same); s != 1 {
		t.Errorf("score %g", s)
	}
	none := func(elab.NetID) elab.NetID { return -1 }
	if s := Score(&a, &b, none); s != 0 {
		t.Errorf("score without paired nets %g", s)
	}
	half := func(n elab.NetID) elab.NetID {
		if p, ok := map[elab.NetID]elab.NetID{1: 1, 3: 3}[n]; ok {
			return p
		}
		return -1
	}
	if s := Score(&a, &b, half); s != 0.5 {
		t.Errorf("score with two paired nets %g", s)
	}
}

func TestDistance(t *testing.T) {
	a := design(ir.SideA, []dev{nmos("M1", "x", "g", "y", 1)}).Devices[0]
	b := design(ir.SideB, []dev{nmos("M1", "x", "g", "y", 1.5)}).Devices[0]
	if d := (&matcher{}).distance(&a, &b, nil); math.Abs(d-1.0/3) > 1e-12 {
		t.Errorf("distance %g", d)
	}
	b.Params = b.Params[:1] // only l
	if d := (&matcher{}).distance(&a, &b, nil); d != oneSided {
		t.Errorf("distance with a missing parameter %g", d)
	}
}

// Covers: REQ-CMP-066
func TestDistanceCommonFactor(t *testing.T) {
	c := func(s string) *elab.Device {
		x, err := expr.Parse(s, units.SPICE)
		if err != nil {
			t.Fatal(err)
		}
		return &elab.Device{Kind: ir.KindCap, Params: []elab.Param{{Name: "c", Value: ir.Value{Raw: s, Expr: x}}}}
	}
	for _, x := range []struct {
		a, b string
		want float64
	}{{"3*n", "n*3", 0}, {"3*n", "4*n", 0.25}, {"3*n", "3*k", 1}} {
		if d := (&matcher{}).distance(c(x.a), c(x.b), nil); math.Abs(d-x.want) > 1e-12 {
			t.Errorf("%s, %s: distance %g, want %g", x.a, x.b, d, x.want)
		}
	}
}

func bruteForce(c [][]float64) float64 {
	n := len(c)
	best := math.Inf(1)
	perm := make([]int, n)
	used := make([]bool, n)
	var rec func(i int, sum float64)
	rec = func(i int, sum float64) {
		if i == n {
			best = math.Min(best, sum)
			return
		}
		for j := 0; j < n; j++ {
			if !used[j] {
				used[j], perm[i] = true, j
				rec(i+1, sum+c[i][j])
				used[j] = false
			}
		}
	}
	rec(0, 0)
	return best
}

func TestHungarian(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for trial := 0; trial < 50; trial++ {
		n := 1 + r.Intn(6)
		c := make([][]float64, n)
		for i := range c {
			c[i] = make([]float64, n)
			for j := range c[i] {
				c[i][j] = -float64(r.Intn(5)) / 4
			}
		}
		as := hungarian(c)
		sum := 0.0
		seen := map[int]bool{}
		for i, j := range as {
			sum += c[i][j]
			seen[j] = true
		}
		if len(seen) != n || math.Abs(sum-bruteForce(c)) > 1e-9 {
			t.Fatalf("trial %d: assignment %v cost %g, optimum %g", trial, as, sum, bruteForce(c))
		}
	}
}

func chain() []dev {
	return []dev{
		nmos("M1", "a", "in", "0", 1), nmos("M2", "b", "a", "0", 2),
		nmos("M3", "out", "b", "0", 3), {"R1", "res", "", []string{"p=out", "n=in"}, map[string]float64{"r": 1e3}},
	}
}

// Covers: REQ-CMP-040
func TestMatchByTopology(t *testing.T) {
	a := design(ir.SideA, chain(), "in", "out")
	bd := chain()
	for i := range bd {
		bd[i].name = "X" + bd[i].name
	}
	// Shuffle the B devices.
	bd[0], bd[3] = bd[3], bd[0]
	b := design(ir.SideB, bd, "in", "out")
	r := Match(a, b, Options{NetNames: "auto", IgnoreInstanceNames: true, MatchModel: true, PartialThreshold: 0.5})
	want := []int32{3, 1, 2, 0}
	for i, p := range r.DevA {
		if p != want[i] || r.DevMethod[i] != Topology {
			t.Errorf("A device %d paired with %d (%s), want %d", i, p, r.DevMethod[i], want[i])
		}
	}
	for i, p := range r.NetA {
		if p < 0 || a.Nets[i].Name != b.Nets[p].Name {
			t.Errorf("net %s paired with %d", a.Nets[i].Name, p)
		}
	}
	if r.Stats.Heuristic != 0 {
		t.Errorf("heuristic pairs %d", r.Stats.Heuristic)
	}
}

func TestAnchors(t *testing.T) {
	a := design(ir.SideA, chain(), "in", "out")
	b := design(ir.SideB, chain(), "in", "out")
	r := Match(a, b, Options{NetNames: "ports", IgnoreInstanceNames: false, MatchModel: true, PartialThreshold: 0.5})
	for i, n := range a.Nets {
		want := Topology
		switch n.Name {
		case "in", "out", "0":
			want = AnchorPort
		}
		if r.NetMethod[i] != want {
			t.Errorf("net %s: %s, want %s", n.Name, r.NetMethod[i], want)
		}
	}
	for i := range a.Devices {
		if r.DevMethod[i] != AnchorName {
			t.Errorf("device %d: %s, want anchor-name", i, r.DevMethod[i])
		}
	}
}

// Covers: REQ-CMP-040
func TestTieBreakPrefersNameThenDistance(t *testing.T) {
	// Two devices in parallel between the same nets: indistinguishable.
	mk := func(n1, n2 string, w1, w2 float64) []dev {
		return []dev{nmos(n1, "x", "g", "0", w1), nmos(n2, "x", "g", "0", w2)}
	}
	o := Options{NetNames: "auto", IgnoreInstanceNames: true, MatchModel: true, PartialThreshold: 0.5}
	// Same names in the other order: the name decides.
	r := Match(design(ir.SideA, mk("MA", "MB", 1, 2)), design(ir.SideB, mk("MB", "MA", 1, 2)), o)
	if r.DevA[0] != 1 || r.DevMethod[0] != TieBreak || r.DevClass[0] != 2 {
		t.Errorf("by name: %v %v %v", r.DevA, r.DevMethod, r.DevClass)
	}
	// Different names: the sizes decide, both pairs at once.
	r = Match(design(ir.SideA, mk("MA", "MB", 1, 2)), design(ir.SideB, mk("P", "Q", 2, 1)), o)
	if r.DevA[0] != 1 || r.DevA[1] != 0 {
		t.Errorf("by size: %v", r.DevA)
	}
	if r.Stats.Heuristic != 0 || r.DevMethod[0] != Topology {
		t.Errorf("by size: heuristic %d, first pair %s", r.Stats.Heuristic, r.DevMethod[0])
	}
	// Other sizes: the parameter distance decides.
	r = Match(design(ir.SideA, mk("MA", "MB", 1, 2)), design(ir.SideB, mk("P", "Q", 2.1, 1.1)), o)
	if r.DevA[0] != 1 || r.DevA[1] != 0 {
		t.Errorf("by distance: %v", r.DevA)
	}
	// One tie-break; the second pair is then unique.
	if r.Stats.Heuristic != 1 || r.DevMethod[0] != Topology {
		t.Errorf("heuristic %d, second pair %s", r.Stats.Heuristic, r.DevMethod[0])
	}
}

func TestPartialAndLeftovers(t *testing.T) {
	a := design(ir.SideA, append(chain(), nmos("M9", "a", "b", "0", 7)), "in", "out")
	bd := chain()
	bd[1].pins[1] = "g=out" // M2's gate moved
	b := design(ir.SideB, bd, "in", "out")
	r := Match(a, b, Options{NetNames: "ports", IgnoreInstanceNames: true, MatchModel: true, PartialThreshold: 0.5})
	if r.DevA[4] != -1 {
		t.Errorf("M9 paired with %d", r.DevA[4])
	}
	if r.DevA[1] != 1 || r.DevMethod[1] != Partial || r.DevScore[1] != 0.75 {
		t.Errorf("M2: %d %s %g", r.DevA[1], r.DevMethod[1], r.DevScore[1])
	}
	if r.ClosestA[4] != -1 {
		t.Errorf("closest of M9: %d", r.ClosestA[4])
	}
}

// dacSlices builds n symmetric switch slices that share a sampling net:
// each slice has a switch to vref driven by its own control net (from an
// inverter chain), a sampling switch on samp and an edge dummy whose gate
// is tied to ground, except for slice faulty, whose dummy gate is on samp.
func dacSlices(n, faulty int) []dev {
	var ds []dev
	ds = append(ds, nmos("MSB", "samp", "clk", "0", 1))
	for k := 0; k < n; k++ {
		s := string(rune('0' + k))
		in := "start"
		if k > 0 {
			in = "ctl" + string(rune('0'+k-1))
		}
		g := "0"
		if k == faulty {
			g = "samp"
		}
		ds = append(ds,
			nmos("XI"+s+"/MN", "ctl"+s, in, "0", 1),
			nmos("XSW"+s+"/MMN", "bp"+s, "ctl"+s, "vref", 1),
			nmos("XSW"+s+"/MMS", "bp"+s, "samp", "vin", 1),
			nmos("XSW"+s+"/MMD", "bp"+s, g, "vref", 1),
		)
	}
	return ds
}

// Covers: REQ-CMP-040, REQ-CMP-042
func TestPartialPrefersEqualNamesAroundAModifiedDummy(t *testing.T) {
	// The dummy of slice 2 has its gate moved from ground to samp. samp
	// is not a port, so its degree differs and refinement alone pairs
	// nothing around it: partial pairing must keep the dummies of the
	// other slices with their namesakes instead of shifting them by one.
	ports := []string{"start", "clk", "vref", "vin"}
	a := design(ir.SideA, dacSlices(6, -1), ports...)
	b := design(ir.SideB, dacSlices(6, 2), ports...)
	r := Match(a, b, Options{NetNames: "ports", IgnoreInstanceNames: true, MatchModel: true, PartialThreshold: 0.5})
	for i, p := range r.DevA {
		if p < 0 || a.Devices[i].Path != b.Devices[p].Path {
			t.Errorf("%s paired with %d", a.Devices[i].Path, p)
		}
	}
	for i, p := range r.NetA {
		if p < 0 || a.Nets[i].Name != b.Nets[p].Name {
			t.Errorf("net %s paired with %d", a.Nets[i].Name, p)
		}
	}
	if r.Stats.Heuristic != 1 {
		t.Errorf("heuristic pairs %d, want 1 (the modified dummy)", r.Stats.Heuristic)
	}
}

// Covers: REQ-CMP-040, REQ-CMP-042
func TestModifiedDummyOnHubNetWithDifferentNames(t *testing.T) {
	// Same circuit as above, but every B device is renamed: names cannot
	// help. Unambiguous partial pairs go first, the slice nets they reach
	// are paired by vote, and only then are the equal-score dummies
	// paired, each with the dummy of its own slice.
	ports := []string{"start", "clk", "vref", "vin"}
	a := design(ir.SideA, dacSlices(6, -1), ports...)
	bd := dacSlices(6, 2)
	for i := range bd {
		bd[i].name = "Q" + bd[i].name
	}
	b := design(ir.SideB, bd, ports...)
	r := Match(a, b, Options{NetNames: "ports", IgnoreInstanceNames: true, MatchModel: true, PartialThreshold: 0.5})
	for i, p := range r.DevA {
		if p < 0 || "Q"+a.Devices[i].Path != b.Devices[p].Path {
			t.Errorf("%s paired with %d", a.Devices[i].Path, p)
		}
	}
	for i, p := range r.NetA {
		if p < 0 || a.Nets[i].Name != b.Nets[p].Name {
			t.Errorf("net %s paired with %d", a.Nets[i].Name, p)
		}
	}
	if r.Stats.Heuristic != 1 {
		t.Errorf("heuristic pairs %d, want 1 (the modified dummy)", r.Stats.Heuristic)
	}
}

// inverterChain builds n inverters in series between ports in and out;
// with drop > 0, the NMOS of every drop-th inverter is left out.
func inverterChain(n, drop int, prefix string) []dev {
	var ds []dev
	for i := 1; i <= n; i++ {
		in, out := fmt.Sprintf("n%d", i-1), fmt.Sprintf("n%d", i)
		if i == 1 {
			in = "in"
		}
		if i == n {
			out = "out"
		}
		ds = append(ds, dev{fmt.Sprintf("%sXI%d/MP", prefix, i), "pmos", "pch", []string{"d=" + out, "g=" + in, "s=vdd", "b=vdd"}, map[string]float64{"w": 1, "l": 1}})
		if drop == 0 || i%drop != 0 {
			ds = append(ds, nmos(fmt.Sprintf("%sXI%d/MN", prefix, i), out, in, "0", 0.5))
		}
	}
	return ds
}

// Covers: REQ-CMP-043
func TestPartialPairingTimeOnLongChain(t *testing.T) {
	// 1 % of the NMOS removed from a chain of 1,000 inverters with other
	// names: partial pairing and votes recover the chain step by step.
	// Voting before every partial pass, or deferring the ambiguous pairs
	// of large (greedy) groups, made this take minutes; it takes about
	// 2 s on one core.
	if testing.Short() || raceEnabled {
		t.Skip("timing test")
	}
	ports := []string{"in", "out", "vdd"}
	a := design(ir.SideA, inverterChain(1000, 0, ""), ports...)
	b := design(ir.SideB, inverterChain(1000, 100, "Q"), ports...)
	start := time.Now()
	r := Match(a, b, Options{NetNames: "ports", IgnoreInstanceNames: true, MatchModel: true, PartialThreshold: 0.5})
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("matching took %v, want under 5 s", d)
	}
	only := 0
	for _, p := range r.DevA {
		if p < 0 {
			only++
		}
	}
	if only != 10 {
		t.Errorf("%d A-only devices, want the 10 removed NMOS", only)
	}
}
