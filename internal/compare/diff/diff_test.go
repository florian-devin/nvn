package diff

import (
	"math"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

func nv(v float64) ir.Value { return ir.Value{Num: v, IsNum: true} }

func dev(kind ir.DeviceKind, model string, params map[string]float64, nets ...elab.NetID) elab.Device {
	d := elab.Device{Kind: kind, Model: model, ModelKey: model, Path: "X", NormPath: "x", Origin: []elab.Origin{{}}}
	roles := []string{"p", "n"}
	if kind == ir.KindNMOS {
		roles = []string{"d", "g", "s", "b"}
	}
	for i, n := range nets {
		d.Pins = append(d.Pins, elab.Pin{Role: roles[i], Net: n})
	}
	for _, k := range []string{"c", "l", "m", "nf", "r", "sa", "w"} {
		if v, ok := params[k]; ok {
			d.Params = append(d.Params, elab.Param{Name: k, Value: nv(v)})
		}
	}
	return d
}

// Covers: REQ-CMP-050
func TestEqual(t *testing.T) {
	cases := []struct {
		a, b, rel, abs float64
		want           bool
	}{
		{100, 100.5, 0.005, 0, true},
		{100, 100.51, 0.005, 0, false},
		{-100, -100.5, 0.005, 0, true},
		{0, 0, 0, 0, true},
		{0, 1e-18, 0.5, 0, false},
		{0, 1e-18, 0, 1e-18, true},
		{1e-15, 1.2e-15, 0.1, 0.5e-15, true}, // abs wins
	}
	for _, c := range cases {
		if got := Equal(c.a, c.b, c.rel, c.abs); got != c.want {
			t.Errorf("Equal(%g, %g, %g, %g) = %v", c.a, c.b, c.rel, c.abs, got)
		}
	}
}

func find(ps []Param, n string) Param {
	for _, p := range ps {
		if p.Name == n {
			return p
		}
	}
	return Param{}
}

func TestParams(t *testing.T) {
	o := &Options{Tolerance: 0.01, TolerancePerParam: map[string]float64{"l": 0}, IgnoreParams: []string{"sa"},
		Defaults: map[string]map[string]float64{"any": {"m": 1}, "mos": {"nf": 1}}}
	a := dev(ir.KindNMOS, "nch", map[string]float64{"w": 1e-6, "l": 1e-7, "sa": 1, "m": 1})
	b := dev(ir.KindNMOS, "nch", map[string]float64{"w": 1.005e-6, "l": 1.001e-7, "nf": 1, "sa": 2, "c": 0})
	ps := o.Params(&a, &b)
	if p := find(ps, "w"); !p.Equal || p.Delta == nil || math.Abs(*p.Delta-0.005) > 1e-9 {
		t.Errorf("w %+v", p)
	}
	if p := find(ps, "l"); p.Equal {
		t.Errorf("l with zero tolerance %+v", p)
	}
	if p := find(ps, "sa"); !p.Ignored || p.Equal {
		t.Errorf("sa %+v", p)
	}
	if p := find(ps, "m"); !p.Equal || !p.Default {
		t.Errorf("m default %+v", p)
	}
	if p := find(ps, "nf"); !p.Equal || !p.Default {
		t.Errorf("nf default %+v", p)
	}
	if p := find(ps, "c"); p.Equal || p.A != nil {
		t.Errorf("c without default %+v", p)
	}
	// a = 0: absolute delta, marked new.
	z := dev(ir.KindRes, "", map[string]float64{"r": 0})
	r := dev(ir.KindRes, "", map[string]float64{"r": 5})
	if p := find(o.Params(&z, &r), "r"); !p.New || *p.Delta != 5 {
		t.Errorf("new %+v", p)
	}
	// Different model keys add a model row.
	b.ModelKey, b.Model = "nch_svt", "nch_svt"
	if p := find(o.Params(&a, &b), "model"); p.Equal || p.A != "nch" {
		t.Errorf("model %+v", p)
	}
	o2 := &Options{CompareParams: []string{"l"}, IgnoreFor: []ModelIgnore{{Model: "nch*", Params: []string{"l"}}}}
	if p := find(o2.Params(&a, &b), "w"); !p.Ignored {
		t.Error("compare_params does not ignore w")
	}
	if p := find(o2.Params(&a, &b), "l"); !p.Ignored {
		t.Error("ignore_params_for does not ignore l")
	}
}

func TestStatuses(t *testing.T) {
	nets := func(names ...string) []elab.Net {
		var ns []elab.Net
		for _, n := range names {
			ns = append(ns, elab.Net{Name: n})
		}
		return ns
	}
	a := &elab.Design{Nets: nets("x", "y", "z"), Devices: []elab.Device{
		dev(ir.KindRes, "", map[string]float64{"r": 100}, 0, 1),
		dev(ir.KindRes, "", map[string]float64{"r": 100}, 0, 1),
		dev(ir.KindRes, "", map[string]float64{"r": 100}, 1, 2),
	}}
	b := &elab.Design{Nets: nets("X", "Y", "Z"), Devices: []elab.Device{
		dev(ir.KindRes, "", map[string]float64{"r": 100}, 1, 0), // pins swapped: same
		dev(ir.KindRes, "", map[string]float64{"r": 150}, 0, 1),
		dev(ir.KindRes, "", map[string]float64{"r": 100}, 1, 0), // conn: z moved to x
	}}
	b.Devices[1].Origin = append(b.Devices[1].Origin, elab.Origin{})
	b.Devices[1].Merges = elab.MergedParallel
	m := &match.Result{DevA: []int32{0, 1, 2}, DevB: []int32{0, 1, 2},
		DevMethod: []match.Method{match.Topology, match.Topology, match.Partial}, DevClass: []int32{2, 2, 0},
		NetA: []int32{0, 1, 2}, NetMethod: []match.Method{match.AnchorPort, match.Topology, match.Vote}}
	c := &Context{A: a, B: b, M: m, O: &Options{Tolerance: 0.005}}
	want := []string{Identical, Mismatch, Conn}
	for i, w := range want {
		r := c.Device(int32(i), int32(i))
		if r.Status != w {
			t.Errorf("row %d: %s, want %s (%+v)", i, r.Status, w, r)
		}
	}
	if r := c.Device(1, 1); r.Summary != "Σr 100 → 150 Ω (2 merged)" || r.DeltaMax != 0.5 || len(r.Changed) != 1 {
		t.Errorf("summary %q delta %g", r.Summary, r.DeltaMax)
	}
	if r := c.Device(2, 2); r.Summary != "nets differ on n" || r.Terminals[1].Paired || len(r.Terminals) != 2 {
		t.Errorf("conn %+v", r)
	}
	if r := c.Device(0, 0); r.Terminals != nil || r.Explanation != "Matched by connectivity — 2/2 terminals, same model. Same name." {
		t.Errorf("identical %+v", r)
	}
	if r := c.Device(-1, 2); r.Status != BOnly || r.Summary != "Not found in A" || r.Terminals[0].B != "Y" {
		t.Errorf("b-only %+v", r)
	}
	if r := c.Device(2, -1); r.Status != AOnly || r.Summary != "Not found in B" {
		t.Errorf("a-only %+v", r)
	}
}

// REQ-CMP-034: the summary marks with Σ only the parameters the merge
// summed: l for a MOS stack, w for parallel devices, both for parallel
// stacks.
func TestSummaryOfMerges(t *testing.T) {
	ps := []Param{{Name: "l", A: 0.4e-6, B: 0.5e-6}, {Name: "w", A: 1e-6, B: 2e-6}}
	c := &Context{}
	cases := []struct {
		m    elab.MergeKind
		k    ir.DeviceKind
		l, w string
	}{
		{elab.MergedSeries, ir.KindNMOS, "Σl", "w"},
		{elab.MergedParallel, ir.KindNMOS, "l", "Σw"},
		{elab.MergedSeries | elab.MergedParallel, ir.KindPMOS, "Σl", "Σw"},
		{elab.MergedSeries, ir.KindInd, "l", "w"},
		{0, ir.KindNMOS, "l", "w"},
	}
	for _, x := range cases {
		gl, gw := c.summaryOf(ps, "l", x.k, 2, x.m), c.summaryOf(ps, "w", x.k, 2, x.m)
		if !strings.HasPrefix(gl, x.l+" ") || !strings.HasPrefix(gw, x.w+" ") {
			t.Errorf("merges %d kind %s: %q, %q", x.m, x.k, gl, gw)
		}
	}
}
