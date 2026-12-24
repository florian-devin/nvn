package reduce

import (
	"testing"

	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/units"
)

func nv(v float64) ir.Value { return ir.Value{Num: v, IsNum: true} }

// build makes a design with nets n0…n9 (n0 is a port) and the devices.
func build(devs ...elab.Device) *elab.Design {
	d := &elab.Design{}
	for i := 0; i < 10; i++ {
		d.Nets = append(d.Nets, elab.Net{Name: "n" + string(rune('0'+i)), Port: i == 0})
	}
	for i := range devs {
		devs[i].Origin = []elab.Origin{{Path: devs[i].Path}}
	}
	d.Devices = devs
	return d
}

func two(path string, k ir.DeviceKind, p, n elab.NetID, name string, v float64) elab.Device {
	return elab.Device{Path: path, Kind: k, Pins: []elab.Pin{{Role: "p", Net: p}, {Role: "n", Net: n}}, Params: []elab.Param{{Name: name, Value: nv(v)}}}
}

func mos(path string, d, g, s elab.NetID, w, l float64) elab.Device {
	return elab.Device{Path: path, Kind: ir.KindNMOS, ModelKey: "nch",
		Pins:   []elab.Pin{{Role: "d", Net: d}, {Role: "g", Net: g}, {Role: "s", Net: s}, {Role: "b", Net: 9}},
		Params: []elab.Param{{Name: "l", Value: nv(l)}, {Name: "w", Value: nv(w)}}}
}

func get(d *elab.Device, n string) float64 { v, _ := normalize.Get(d, n); return v.Num }

func TestEqualAndText(t *testing.T) {
	e := func(s string) ir.Value {
		n, err := expr.Parse(s, units.SPICE)
		if err != nil {
			t.Fatal(err)
		}
		return ir.Value{Raw: s, Expr: n}
	}
	cases := []struct {
		a, b ir.Value
		rel  float64
		want bool
	}{
		{nv(100), nv(100.4), 0.005, true},
		{nv(100), nv(101), 0.005, false},
		{nv(-1), nv(-1), 0, true},
		{nv(0), nv(0), 0, true},
		{nv(1), e("w*2"), 1, false},
		{e("W * 2"), e("w*2"), 0, true},
		// Case-folded, white space removed (specs/comparison/parameter-diff.md).
		{ir.Value{Raw: "Pulse(0 1)"}, ir.Value{Raw: "pulse( 0 1 )"}, 0, true},
		{ir.Value{Raw: "pulse(0 1)"}, ir.Value{Raw: "pulse(0 2)"}, 0, false},
	}
	for _, c := range cases {
		if got := Equal(c.a, c.b, c.rel); got != c.want {
			t.Errorf("Equal(%q, %q, %g) = %v", c.a.Raw, c.b.Raw, c.rel, got)
		}
	}
}

func TestShortedAndCaps(t *testing.T) {
	d := build(
		two("C1", ir.KindCap, 1, 2, "c", 1e-15),
		two("C2", ir.KindCap, 2, 1, "c", 2e-15),
		two("C3", ir.KindCap, 1, 3, "c", 1e-15),
		two("CS", ir.KindCap, 4, 4, "c", 1e-15),
	)
	normalize.Set(&d.Devices[1], "m", 2)
	st := Run(d, Options{DropShorted: true, MergeCaps: true})
	if st.Shorted != 1 || st.MergedCaps != 1 || len(d.Devices) != 2 {
		t.Fatalf("stats %+v, %d devices", st, len(d.Devices))
	}
	if c := get(&d.Devices[0], "c"); c < 4.99e-15 || c > 5.01e-15 || len(d.Devices[0].Origin) != 2 {
		t.Errorf("merged c %g, origins %d", c, len(d.Devices[0].Origin))
	}
}

func TestResistors(t *testing.T) {
	// Series chain n1-n5-n6-n2-n0: n5, n6 and n2 join two resistors only;
	// n0 is a port and stops the chain.
	d := build(
		two("R1", ir.KindRes, 1, 5, "r", 1e3),
		two("R2", ir.KindRes, 6, 5, "r", 2e3),
		two("R3", ir.KindRes, 6, 2, "r", 3e3),
		two("R4", ir.KindRes, 2, 0, "r", 1e3),
		two("R5", ir.KindRes, 0, 3, "r", 1e3),
	)
	st := Run(d, Options{MergeSeriesR: true})
	if st.MergedSeriesR != 3 || len(d.Devices) != 2 {
		t.Fatalf("series: %+v, %d devices", st, len(d.Devices))
	}
	if r := get(&d.Devices[0], "r"); r != 7e3 {
		t.Errorf("series r %g", r)
	}
	if p := d.Devices[0].Pins; p[0].Net != 1 || p[1].Net != 0 {
		t.Errorf("series ends %+v", p)
	}
	// Parallel resistors with a multiplier.
	d = build(two("R1", ir.KindRes, 1, 2, "r", 2e3), two("R2", ir.KindRes, 2, 1, "r", 4e3))
	normalize.Set(&d.Devices[1], "m", 2)
	if st := Run(d, Options{MergeParallelR: true}); st.MergedParallel != 1 || get(&d.Devices[0], "r") != 1e3 {
		t.Errorf("parallel: %+v r %g", st, get(&d.Devices[0], "r"))
	}
	// Different models do not merge.
	d = build(two("R1", ir.KindRes, 1, 2, "r", 2e3), two("R2", ir.KindRes, 1, 2, "r", 2e3))
	d.Devices[1].ModelKey = "rpoly"
	if st := Run(d, Options{MergeParallelR: true}); st.MergedParallel != 0 {
		t.Errorf("different models merged")
	}
}

// Covers: REQ-CMP-032
func TestParallelMOS(t *testing.T) {
	d := build(
		mos("M1", 1, 2, 3, 1e-6, 1e-7),
		mos("M2", 3, 2, 1, 2e-6, 1e-7),     // d and s swapped
		mos("M3", 1, 2, 3, 1e-6, 1.004e-7), // l within 0.5 %
		mos("M4", 1, 2, 3, 1e-6, 2e-7),     // other l
		mos("M5", 1, 4, 3, 1e-6, 1e-7),     // other gate
	)
	normalize.Set(&d.Devices[1], "m", 2)
	normalize.Set(&d.Devices[2], "nf", 2)
	normalize.Set(&d.Devices[0], "ad", 1e-12)
	st := Run(d, Options{MergeParallelMOS: true, Tolerance: 0.005})
	if st.MergedMOS != 2 || len(d.Devices) != 3 {
		t.Fatalf("stats %+v, %d devices", st, len(d.Devices))
	}
	h := &d.Devices[0]
	if w, nf, m := get(h, "w"), get(h, "nf"), get(h, "m"); w < 5.99e-6 || w > 6.01e-6 || nf != 5 || m != 1 {
		t.Errorf("merged w %g nf %g m %g", w, nf, m)
	}
	if _, ok := normalize.Get(h, "ad"); !ok {
		// ad present on one device only: kept as written on the head.
		t.Error("ad dropped")
	}
	// A parameter present on one device only prevents the merge.
	d = build(mos("M1", 1, 2, 3, 1e-6, 1e-7), mos("M2", 1, 2, 3, 1e-6, 1e-7))
	normalize.Set(&d.Devices[1], "delvto", 0.01)
	if st := Run(d, Options{MergeParallelMOS: true}); st.MergedMOS != 0 {
		t.Error("merged despite delvto on one device")
	}
	// Per-finger layout parameters never prevent the merge; the merged
	// device keeps one only when all fingers agree.
	d = build(mos("M1", 1, 2, 3, 1e-6, 1e-7), mos("M2", 3, 2, 1, 1e-6, 1e-7), mos("M3", 1, 2, 3, 1e-6, 1e-7))
	// Seen from the nets, M2 being drawn the other way round: nrd is 0.1,
	// 0.2, 0.1 and nrs is 0.3 everywhere.
	for i, x := range [][2]float64{{0.1, 0.3}, {0.3, 0.2}, {0.1, 0.3}} {
		normalize.Set(&d.Devices[i], "nrd", x[0])
		normalize.Set(&d.Devices[i], "nrs", x[1])
	}
	normalize.Set(&d.Devices[1], "sa", 1e-7)
	if st := Run(d, Options{MergeParallelMOS: true, Tolerance: 0.005}); st.MergedMOS != 2 || get(&d.Devices[0], "w") < 2.99e-6 {
		t.Fatalf("layout parameters prevented the merge: %+v", st)
	}
	h = &d.Devices[0]
	for p, want := range map[string]bool{"nrd": false, "sa": false, "nrs": true} {
		if _, ok := normalize.Get(h, p); ok != want {
			t.Errorf("merged %s present %v, want %v", p, ok, want)
		}
	}
	if v := get(h, "nrs"); v != 0.3 {
		t.Errorf("merged nrs %g, want 0.3", v)
	}
	// Any other parameter that differs still prevents it.
	d = build(mos("M1", 1, 2, 3, 1e-6, 1e-7), mos("M2", 1, 2, 3, 1e-6, 1e-7))
	normalize.Set(&d.Devices[0], "sca", 0.1)
	normalize.Set(&d.Devices[1], "sca", 0.2)
	if st := Run(d, Options{MergeParallelMOS: true}); st.MergedMOS != 0 {
		t.Error("merged despite a different sca")
	}
}
