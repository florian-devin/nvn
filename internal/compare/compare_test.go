package compare_test

import (
	"github.com/florian-devin/nvn/internal/gen"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

func sub(body string) string { return header + ".subckt top a b c d\n" + body + "\n.ends\n" }

func statuses(r *compare.Result) map[string]int { return r.Summary.Devices.ByStatus }

func hasDiag(r *compare.Result, code string) bool {
	for _, d := range r.Diagnostics {
		if d.Code == code {
			return true
		}
	}
	return false
}

// Covers: REQ-CMP-010
func TestNameNormalisation(t *testing.T) {
	o := &normalize.Options{Fold: true, PathSeparators: []string{".", "/"}, BusBits: true, StripBang: true}
	cases := map[string]string{
		"XI0/MN12":   "xi0.mn12",
		"BL[3]":      "bl<3>",
		"bl(12)":     "bl<12>",
		`net\<0\>`:   "net<0>",
		"vdd!":       "vdd",
		"x[a]":       "x[a]",
		"A/B.C<2>":   "a.b.c<2>",
		"!":          "!",
		"f(1:0)":     "f<1:0>",
		"XI3.XI1.M0": "xi3.xi1.m0",
	}
	for in, want := range cases {
		if got := normalize.Name(in, o); got != want {
			t.Errorf("Name(%q) = %q, want %q", in, got, want)
		}
	}
	// A Spectre side with VSS and vss: kept distinct, reported.
	sp := "simulator lang=spectre\nmodel nch bsim4 type=n\nsubckt top a b\nM1 (a b VSS VSS) nch\nM2 (b a vss vss) nch\nends top\n"
	r := run(t, sp, sp, 1, "name_case=insensitive")
	if !hasDiag(r, "CMP-W-NAME-COLLISION") {
		t.Error("want CMP-W-NAME-COLLISION")
	}
	if r.Summary.Nets.NetsA != 4 {
		t.Errorf("nets merged by case folding: %+v", r.Summary.Nets)
	}
}

func TestGroundAliasesAndShorts(t *testing.T) {
	a := sub("M1 a b 0 0 nch w=1u l=1u\nM2 c b gnd gnd nch w=1u l=1u")
	b := sub("M1 a b gnd! gnd! nch w=1u l=1u\nM2 c b 0 0 nch w=1u l=1u")
	r := run(t, a, b, 1)
	if d := differences(r); len(d) > 0 || r.Summary.Topology != "matches" {
		t.Errorf("ground aliases: %v", d)
	}
	if !hasDiag(r, "CMP-I-GROUND-ALIAS") {
		t.Error("want CMP-I-GROUND-ALIAS")
	}
	r = run(t, a, b, 1, "merge_ground_aliases=false")
	if r.Summary.Topology == "matches" {
		t.Error("without ground merging the topology must differ")
	}
	// .connect merges two nets.
	ac := header + ".connect x y\n.subckt top a b\n.ends\nM1 a b x 0 nch w=1u l=1u\nM2 b a y 0 nch w=1u l=1u\n"
	bc := header + ".subckt top a b\n.ends\nM1 a b x 0 nch w=1u l=1u\nM2 b a x 0 nch w=1u l=1u\n"
	if r := run(t, ac, bc, 1); r.Summary.Topology != "matches" {
		t.Errorf(".connect not applied: %v", differences(r))
	}
}

// Covers: REQ-CMP-011
func TestParamAliasesAndDefaults(t *testing.T) {
	a := sub("M1 a b c 0 nch w=1u l=1u nfing=2 mult=1\nR1 a b 1k\nC1 c d 2f")
	b := sub("M1 a b c 0 nch w=1u l=1u nf=2\nR1 a b resistance=1k\nC1 c d c=2f")
	r := run(t, a, b, 1, "merge_parallel_mos=false")
	if d := differences(r); len(d) > 0 {
		t.Errorf("aliases: %v", d)
	}
	// m=1 on one side, absent on the other.
	r = run(t, sub("M1 a b c 0 nch w=1u l=1u m=1"), sub("M1 a b c 0 nch w=1u l=1u"), 1, "merge_parallel_mos=false")
	if d := differences(r); len(d) > 0 {
		t.Errorf("default m: %v", d)
	}
	// A parameter missing without default is a difference.
	r = run(t, sub("M1 a b c 0 nch w=1u l=1u sa=1u"), sub("M1 a b c 0 nch w=1u l=1u"), 1, "ignore_params=")
	if statuses(r)[diff.Mismatch] != 1 {
		t.Errorf("missing sa: %v", differences(r))
	}
}

// Covers: REQ-CMP-050
func TestTolerance(t *testing.T) {
	if !diff.Equal(100, 100.4, 0.005, 0) || diff.Equal(100, 101, 0.005, 0) {
		t.Error("relative tolerance")
	}
	if !diff.Equal(0, 1e-18, 0, 2e-18) || diff.Equal(0, 1e-18, 0.5, 0) {
		t.Error("absolute tolerance")
	}
	a, b := sub("R1 a b 100"), sub("R1 a b 100.4")
	if r := run(t, a, b, 1); statuses(r)[diff.Identical] != 1 {
		t.Errorf("within 0.5%%: %v", differences(r))
	}
	r := run(t, a, b, 1, "tolerance=0.1%")
	if statuses(r)[diff.Mismatch] != 1 || r.Devices[0].Summary != "r 100 → 100.4 Ω" {
		t.Errorf("outside 0.1%%: %v", differences(r))
	}
	if d := r.Devices[0].DeltaMax; d < 0.0039 || d > 0.0041 {
		t.Errorf("delta_max %g", d)
	}
	r = run(t, a, b, 1, "tolerance=0", "tolerance_per_param=r=1%")
	if statuses(r)[diff.Identical] != 1 {
		t.Errorf("per-parameter tolerance: %v", differences(r))
	}
	r = run(t, a, b, 1, "tolerance=0", "abs_tolerance_per_param=r=0.5")
	if statuses(r)[diff.Identical] != 1 {
		t.Errorf("absolute per-parameter tolerance: %v", differences(r))
	}
	r = run(t, a, b, 1, "tolerance=0", "ignore_params=r")
	if statuses(r)[diff.Identical] != 1 || !r.Devices[0].Params[0].Ignored {
		t.Errorf("ignored parameter: %v", differences(r))
	}
	r = run(t, sub("M1 a b c 0 nch w=1u l=1u"), sub("M1 a b c 0 nch w=2u l=1u"), 1, "ignore_params_for=nch*=w")
	if statuses(r)[diff.Identical] != 1 {
		t.Errorf("ignore_params_for: %v", differences(r))
	}
	r = run(t, sub("M1 a b c 0 nch w=1u l=1u"), sub("M1 a b c 0 nch w=2u l=2u"), 1, "compare_params=l")
	if got := r.Devices[0].Changed; len(got) != 1 || got[0] != "l" {
		t.Errorf("compare_params: %v", got)
	}
}

func TestExpressionsCompareAsText(t *testing.T) {
	a := sub("V1 a 0 pulse(0 1 1n)\nR1 a b 1k")
	r := run(t, a, a, 1, "exclude_sources=false")
	if d := differences(r); len(d) > 0 {
		t.Errorf("sources as text: %v", d)
	}
	r = run(t, a, sub("V1 a 0 pulse(0 2 1n)\nR1 a b 1k"), 1, "exclude_sources=false")
	if statuses(r)[diff.Mismatch] != 1 {
		t.Errorf("changed source: %v", differences(r))
	}
}

// Names count by default, in every preset; a renamed device still pairs.
func TestNamesByDefault(t *testing.T) {
	for _, name := range append([]string{""}, compare.Presets...) {
		o := compare.Defaults()
		if name != "" {
			if err := o.ApplyPreset(name); err != nil {
				t.Fatal(err)
			}
		}
		if o.NetNames != "exact" || o.IgnoreInstanceNames {
			t.Errorf("%q: net_names %s, ignore_instance_names %v", name, o.NetNames, o.IgnoreInstanceNames)
		}
	}
	a := sub("M1 a b n1 0 nch w=1u l=1u\nM2 n1 c d 0 nch w=1u l=1u")
	r := run(t, a, sub("M1 a b n1 0 nch w=1u l=1u\nM7 n1 c d 0 nch w=1u l=1u"), 1)
	if statuses(r)[diff.Identical] != 2 || r.Summary.Devices.ByMethod[string(match.AnchorName)] != 1 {
		t.Errorf("devices %+v", r.Summary.Devices)
	}
}

func TestOneSidedAndConn(t *testing.T) {
	a := sub("M1 a b c 0 nch w=1u l=1u\nM2 c b d 0 nch w=1u l=1u\nR1 a d 1k\nR9 b d 5k")
	b := sub("M1 a b c 0 nch w=1u l=1u\nM2 c b d 0 nch w=1u l=1u\nR1 a c 1k")
	r := run(t, a, b, 1, "ignore_instance_names=true")
	st := statuses(r)
	if st[diff.AOnly] != 1 || st[diff.Conn] != 1 || st[diff.Identical] != 2 {
		t.Fatalf("statuses %v: %v", st, differences(r))
	}
	for _, d := range r.Devices {
		switch d.Status {
		case diff.Conn:
			if d.Method != match.Partial || len(d.Terminals) != 2 || !strings.Contains(d.Summary, "nets differ") {
				t.Errorf("conn row %+v", d)
			}
		case diff.AOnly:
			if d.Summary != "Not found in B" || d.A.Path != "R9" {
				t.Errorf("a-only row %+v", d)
			}
		}
	}
	if r.Summary.Topology != "differs" || !hasDiag(r, "CMP-W-PARTIAL-MATCH") {
		t.Errorf("topology %s", r.Summary.Topology)
	}
}

// Covers: REQ-CMP-040
func TestSymmetricArray(t *testing.T) {
	cell := ".subckt bit bl blb wl\nM1 bl wl q 0 nch w=1u l=1u\nM2 blb wl qb 0 nch w=1u l=1u\nM3 q qb 0 0 nch w=2u l=1u\nM4 qb q 0 0 nch w=2u l=1u\n.ends\n"
	var xa, xb []string
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			x := "X" + string(rune('a'+r)) + string(rune('a'+c))
			xa = append(xa, x+" bl"+itoa(c)+" blb"+itoa(c)+" wl"+itoa(r)+" bit")
			xb = append(xb, "XY"+itoa(15-r*4-c)+" bl"+itoa(c)+" blb"+itoa(c)+" wl"+itoa(r)+" bit")
		}
	}
	ports := ".subckt top bl0 bl1 bl2 bl3 blb0 blb1 blb2 blb3 wl0 wl1 wl2 wl3\n"
	a := header + cell + ports + strings.Join(xa, "\n") + "\n.ends\n"
	b := header + cell + ports + strings.Join(xb, "\n") + "\n.ends\n"
	r := run(t, a, b, 2)
	if d := differences(r); len(d) > 0 || r.Summary.Topology != "matches" {
		t.Errorf("array: %v", d)
	}
	// Without port names the array is symmetric: tie-breaking resolves it.
	r = run(t, a, b, 2, "net_names=auto")
	if d := differences(r); len(d) > 0 || r.Summary.Topology != "matches" {
		t.Errorf("array, auto: %v", d)
	}
	if r.Summary.Matching.TieBreaks == 0 {
		t.Error("expected tie-breaks")
	}
}

func TestAnchorsAndMaps(t *testing.T) {
	a := sub("M1 a b c 0 nch w=1u l=1u\nM2 c d a 0 nch w=1u l=1u")
	b := strings.Replace(sub("M1 a b c 0 nch_svt w=1u l=1u\nM2 c d a 0 nch_svt w=1u l=1u"), ".model nch nmos", ".model nch_svt nmos level=1\n.model nch nmos", 1)
	if r := run(t, a, b, 1); r.Summary.Devices.ByStatus[diff.AOnly] != 2 {
		t.Errorf("different models must not match: %v", differences(r))
	}
	if r := run(t, a, b, 1, "model_map=nch=nch_svt"); len(differences(r)) > 0 {
		t.Errorf("model_map: %v", differences(r))
	}
	r := run(t, a, b, 1, "match_model=false")
	if statuses(r)[diff.Mismatch] != 2 || r.Devices[0].Changed[0] != "model" {
		t.Errorf("match_model=false: %v", differences(r))
	}
	// net_map anchors renamed ports.
	b2 := strings.ReplaceAll(sub("M1 a b c 0 nch w=1u l=1u\nM2 c d a 0 nch w=1u l=1u"), " a ", " aa ")
	b2 = strings.Replace(b2, ".subckt top aa", ".subckt top aa", 1)
	r = run(t, a, b2, 1, "net_map=a=aa")
	found := false
	for _, n := range r.Nets {
		if n.A == "a" && n.B == "aa" && n.Method == match.AnchorUser {
			found = true
		}
	}
	if !found {
		t.Errorf("net_map anchor not used: %+v", r.Nets)
	}
	// Instance names as anchors.
	r = run(t, a, a, 1, "ignore_instance_names=false")
	for _, d := range r.Devices {
		if d.Method != match.AnchorName {
			t.Errorf("method %s, want anchor-name", d.Method)
		}
	}
}

func TestReductions(t *testing.T) {
	// Parallel capacitors merge per net pair.
	r := run(t, sub("C1 a b 1f\nC2 b a 2f"), sub("C7 a b 3f"), 1)
	if d := differences(r); len(d) > 0 {
		t.Errorf("merge_caps: %v", d)
	}
	if r.Summary.SidesA.Reduction.MergedCaps != 1 {
		t.Errorf("merged caps %+v", r.Summary.SidesA.Reduction)
	}
	// Shorted devices are dropped.
	r = run(t, sub("M1 a b c 0 nch w=1u l=1u\nMD a a a a nch w=1u l=1u"), sub("M1 a b c 0 nch w=1u l=1u"), 1)
	if d := differences(r); len(d) > 0 || r.Summary.SidesA.Reduction.Shorted != 1 {
		t.Errorf("shorted: %v %+v", d, r.Summary.SidesA.Reduction)
	}
	// Series and parallel resistors.
	r = run(t, sub("R1 a n1 1k\nR2 n1 n2 2k\nR3 n2 b 3k"), sub("R1 a b 6k"), 1, "merge_series_r=true")
	if d := differences(r); len(d) > 0 {
		t.Errorf("merge_series_r: %v", d)
	}
	r = run(t, sub("R1 a b 2k\nR2 b a 2k"), sub("R1 a b 1k"), 1, "merge_parallel_r=true")
	if d := differences(r); len(d) > 0 {
		t.Errorf("merge_parallel_r: %v", d)
	}
	// Parallel MOS with different l are not merged.
	r = run(t, sub("M1 a b c 0 nch w=1u l=1u\nM2 a b c 0 nch w=1u l=2u"), sub("M1 a b c 0 nch w=2u l=1u"), 1)
	if r.Summary.SidesA.Reduction.MergedMOS != 0 {
		t.Errorf("different l merged: %+v", r.Summary.SidesA.Reduction)
	}
}

// Covers: REQ-CMP-060
func TestCapacitancePairs(t *testing.T) {
	a := sub("M1 a b c 0 nch w=1u l=1u\nC1 a b 1f\nC2 b c 2f\nC3 c 0 5f")
	b := sub("M1 a b c 0 nch w=1u l=1u\nC1 b a 1f\nC3 c 0 6f\nC4 a c 1f")
	r := run(t, a, b, 1, "cap_tolerance=1%")
	got := map[string]compare.CapRow{}
	for _, c := range r.Capacitance {
		s := c.A
		if s == nil {
			s = c.B
		}
		got[s.Nets[0]+"-"+s.Nets[1]] = c
	}
	if c := got["a-b"]; c.Outside || c.CA != c.CB {
		t.Errorf("a-b %+v", c)
	}
	if c := got["b-c"]; !c.Outside || !c.Removed {
		t.Errorf("b-c removed %+v", c)
	}
	if c := got["c-0"]; !c.Outside || !c.Ground || c.Delta < 0.19 || c.Delta > 0.21 {
		t.Errorf("c-0 %+v", c)
	}
	if c := got["a-c"]; !c.New || !c.Outside {
		t.Errorf("a-c new %+v", c)
	}
	if s := r.Summary.Capacitance; s.Pairs != 4 || s.Outside != 3 || s.CapsA != 3 || s.CapsB != 3 {
		t.Errorf("summary %+v", s)
	}
}

// Covers: REQ-CMP-002
func TestReclassifyWithoutRematching(t *testing.T) {
	o := compare.Defaults()
	_ = o.ApplyPreset(compare.DefaultPreset)
	na := load(t, "a.cir", sub("R1 a b 100"), ir.SideA, 1)
	nb := load(t, "b.cir", sub("R1 a b 102"), ir.SideB, 1)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1)})
	if r := c.Classify("t"); r.Summary.Differences != 1 {
		t.Fatalf("want one difference")
	}
	m := c.Match
	c.Options.Tolerance = 0.05
	if r := c.Classify("t"); r.Summary.Differences != 0 || c.Match != m {
		t.Errorf("reclassification with 5%% tolerance: %d differences", r.Summary.Differences)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// Covers: REQ-CMP-043
//
// A chain of inverters anchored at both ends is the worst case of colour
// refinement (a long path peeled one stage per round): the edges scanned
// must grow like (V + E) log V, not quadratically.
func TestMatchingWorkBound(t *testing.T) {
	work := func(cells int) (float64, float64) {
		var b strings.Builder
		if err := gen.Write(&b, gen.Spec{Format: gen.Schematic, Cells: cells}); err != nil {
			t.Fatal(err)
		}
		r := run(t, b.String(), b.String(), 2)
		if r.Summary.Differences != 0 {
			t.Fatalf("%d differences", r.Summary.Differences)
		}
		v := float64(4 * cells) // devices and nets, both sides
		e := float64(16 * cells)
		return float64(r.Summary.Matching.EdgeVisits), (v + e) * math.Log2(v)
	}
	w1, b1 := work(500)
	w2, b2 := work(8000)
	t.Logf("500 cells: %g visits (%.2f of the bound); 8000 cells: %g (%.2f)", w1, w1/b1, w2, w2/b2)
	if w2/b2 > 1.5*w1/b1 || w2 > 4*b2 {
		t.Errorf("edge visits %g for 8000 cells (bound %g), %g for 500 (bound %g)", w2, b2, w1, b1)
	}
}
