package normalize

import (
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

func nv(v float64) ir.Value { return ir.Value{Num: v, IsNum: true} }

// Covers: REQ-CMP-010
func TestName(t *testing.T) {
	cases := []struct {
		in, want string
		o        Options
	}{
		{"XI0/MN12", "xi0.mn12", Options{Fold: true, PathSeparators: []string{".", "/"}}},
		{"XI0/MN12", "XI0/MN12", Options{}},
		{"BL[3]", "BL<3>", Options{BusBits: true}},
		{"BL[3]", "BL[3]", Options{}},
		{"d(1:0)", "d<1:0>", Options{BusBits: true}},
		{"x[a]", "x[a]", Options{BusBits: true}},
		{`net\<0\>`, "net<0>", Options{}},
		{"vdd!", "vdd", Options{StripBang: true}},
		{"!", "!", Options{StripBang: true}},
		{"VDD!", "VDD!", Options{}},
	}
	for _, c := range cases {
		if got := Name(c.in, &c.o); got != c.want {
			t.Errorf("Name(%q, %+v) = %q, want %q", c.in, c.o, got, c.want)
		}
	}
}

func TestGetSetKeepOrder(t *testing.T) {
	d := &elab.Device{}
	for _, n := range []string{"w", "a", "m", "l"} {
		Set(d, n, 1)
	}
	var names []string
	for _, p := range d.Params {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "a,l,m,w" {
		t.Errorf("order %v", names)
	}
	Set(d, "m", 3)
	if v, ok := Get(d, "m"); !ok || v.Num != 3 || len(d.Params) != 4 {
		t.Errorf("m = %+v", v)
	}
	if _, ok := Get(d, "nf"); ok {
		t.Error("nf found")
	}
}

// Covers: REQ-CMP-032
func TestTotals(t *testing.T) {
	cases := []struct {
		w, m, nf  float64
		perFinger bool
		wantW     float64
		wantNF    float64
	}{
		{0.8e-6, 2, 1, false, 1.6e-6, 2},
		{1e-6, 1, 2, false, 1e-6, 2},
		{1e-6, 1, 2, true, 2e-6, 2},
		{1e-6, 3, 2, true, 6e-6, 6},
	}
	for _, c := range cases {
		d := &elab.Device{Kind: ir.KindNMOS, Params: []elab.Param{{Name: "ad", Value: nv(1e-12)}, {Name: "m", Value: nv(c.m)}, {Name: "nf", Value: nv(c.nf)}, {Name: "w", Value: nv(c.w)}}}
		Totals(d, c.perFinger)
		w, _ := Get(d, "w")
		nf, _ := Get(d, "nf")
		m, _ := Get(d, "m")
		ad, _ := Get(d, "ad")
		if !near(w.Num, c.wantW) || nf.Num != c.wantNF || m.Num != 1 || !near(ad.Num, 1e-12*c.m) {
			t.Errorf("%+v: w %g nf %g m %g ad %g", c, w.Num, nf.Num, m.Num, ad.Num)
		}
	}
	// A non-numeric m leaves the device unchanged.
	d := &elab.Device{Params: []elab.Param{{Name: "m", Value: ir.Value{Raw: "k"}}, {Name: "w", Value: nv(1)}}}
	Totals(d, false)
	if w, _ := Get(d, "w"); w.Num != 1 {
		t.Error("changed with a symbolic m")
	}
}

func near(a, b float64) bool { return a-b < 1e-18 && b-a < 1e-18 || a/b > 0.999999 && a/b < 1.000001 }

// Covers: REQ-CMP-011
func TestDeviceParameters(t *testing.T) {
	nl := &ir.Netlist{Side: ir.SideA, Models: map[string]*ir.Model{"nch.3": {Name: "nch.3", BinOf: "nch"}}}
	d := &elab.Design{Side: ir.SideA, Netlist: nl, Devices: []elab.Device{
		{Path: "XI0/R1", Kind: ir.KindRes, Params: []elab.Param{{Name: "", Value: nv(1e3)}, {Name: "TC1", Value: nv(0)}}},
		{Path: "M1", Kind: ir.KindNMOS, Model: "NCH.3", Params: []elab.Param{{Name: "NFING", Value: nv(2)}, {Name: "MULT", Value: nv(1)}, {Name: "W", Value: nv(1e-6)}}},
		{Path: "C1", Kind: ir.KindCap, Spectre: true, Params: []elab.Param{{Name: "capacitance", Value: nv(1e-15)}, {Name: "W", Value: nv(1)}}},
		{Path: "D1", Kind: ir.KindDiode, Params: []elab.Param{{Name: "", Value: nv(2)}, {Name: "perim", Value: nv(3)}}},
		{Path: "M2", Kind: ir.KindPMOS, Model: "pch", Params: []elab.Param{{Name: "fin", Value: nv(4)}}},
	}}
	o := &Options{Fold: true, PathSeparators: []string{".", "/"}, ModelMap: map[string]string{"pch": "PCH_SVT"},
		ParamAliases: map[string]map[string]string{"mos": {"fin": "nfin"}}}
	Devices(d, o)
	names := func(i int) string {
		var s []string
		for _, p := range d.Devices[i].Params {
			s = append(s, p.Name)
		}
		return strings.Join(s, ",")
	}
	want := []string{"r,tc1", "m,nf,w", "W,c", "area,pj", "nfin"}
	for i, w := range want {
		if got := names(i); got != w {
			t.Errorf("device %d: params %s, want %s", i, got, w)
		}
	}
	if d.Devices[0].NormPath != "xi0.r1" || d.Devices[1].ModelKey != "nch" || d.Devices[4].ModelKey != "pch_svt" {
		t.Errorf("path %q, model keys %q %q", d.Devices[0].NormPath, d.Devices[1].ModelKey, d.Devices[4].ModelKey)
	}
}

func TestNetsGroundShortsCollisions(t *testing.T) {
	d := &elab.Design{Side: ir.SideA, Netlist: &ir.Netlist{Shorts: [][2]string{{"x", "y"}}}}
	for _, n := range []string{"0", "GND", "x", "y", "VSS", "vss", "XI1.gnd"} {
		d.Nets = append(d.Nets, elab.Net{Name: n, Key: n, Internal: strings.Contains(n, ".")})
	}
	d.Devices = []elab.Device{{Kind: ir.KindRes, Pins: []elab.Pin{{Role: "p", Net: 1}, {Role: "n", Net: 3}}}}
	d.Caps = []elab.CapPair{{Nets: [2]elab.NetID{2, 3}, Count: 1}, {Nets: [2]elab.NetID{0, 2}, Count: 2}}
	st := Nets(d, &Options{Fold: true, MergeGround: true, GroundAliases: []string{"0", "gnd"}, TopContributors: 4})
	if len(st.Ground) != 2 || st.Shorts != 1 || st.Collisions != 1 || st.IntraCaps != 1 {
		t.Fatalf("stats %+v", st)
	}
	if len(d.Nets) != 5 || !d.Nets[0].Ground || d.Nets[0].Aliases[0] != "GND" {
		t.Errorf("nets %+v", d.Nets)
	}
	if p := d.Devices[0].Pins; p[0].Net != 0 || p[1].Net != 1 {
		t.Errorf("pins %+v", p)
	}
	if len(d.Caps) != 1 || d.Caps[0].Count != 2 {
		t.Errorf("caps %+v", d.Caps)
	}
	// VSS and vss stay distinct and lose their name for anchoring.
	if d.Nets[2].Norm != "" || d.Nets[3].Norm != "" || d.Nets[4].Norm != "xi1.gnd" {
		t.Errorf("norms %q %q %q", d.Nets[2].Norm, d.Nets[3].Norm, d.Nets[4].Norm)
	}
}
