package elab_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

func design(t *testing.T, name, text string, o elab.Options) *elab.Design {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	po := parse.DefaultOptions()
	po.Side = ir.SideA
	po.Entries = []string{p}
	nl := parse.Load(po)
	if o.Pool == nil {
		o.Pool = parallel.New(2)
	}
	return elab.Elaborate(nl, o)
}

func param(d *elab.Device, name string) (ir.Value, bool) {
	for _, p := range d.Params {
		if strings.EqualFold(p.Name, name) {
			return p.Value, true
		}
	}
	return ir.Value{}, false
}

func codes(d *elab.Design) string {
	var c []string
	for _, x := range d.Diags.List {
		c = append(c, x.Code)
	}
	return strings.Join(c, " ")
}

// Covers: REQ-CMP-020
func TestTopSelection(t *testing.T) {
	cells := ".subckt inv a y\nM1 y a 0 0 nch\n.ends\n.subckt buf a y\nX1 a m inv\nX2 m y inv\n.ends\n"
	cases := []struct {
		name, text, top, want, reason string
	}{
		{"implicit.cir", cells + "X0 i o buf\n", "", "", "implicit"},
		{"only.cir", cells, "", "buf", "only-root"},
		{"user.cir", cells + "X0 i o buf\n", "inv", "inv", "user"},
		{"chain.cir", cells + ".subckt chain a y\nX1 a y buf\n.ends\n.subckt other a y\nM1 a y 0 0 nch\n.ends\n", "", "chain", "file-stem"},
		{"top.cir", cells + ".subckt big a y\nX1 a m buf\nX2 m y buf\n.ends\n.subckt small a y\nM1 a y 0 0 nch\n.ends\n", "", "big", "most-devices"},
		{"src.cir", cells + "V1 a 0 1\n", "", "buf", "only-root"},
	}
	for _, c := range cases {
		o := elab.DefaultOptions()
		o.Top = c.top
		d := design(t, c.name, "* t\n.model nch nmos level=1\n"+c.text, o)
		if d.Fatal || d.Top != c.want || d.TopReason != c.reason {
			t.Errorf("%s: top %q (%s), want %q (%s); %s", c.name, d.Top, d.TopReason, c.want, c.reason, codes(d))
		}
	}
	d := design(t, "none.cir", "* t\n.model nch nmos level=1\n.subckt a x\nX1 x b\n.ends\n.subckt b x\nX1 x a\n.ends\n", elab.DefaultOptions())
	if !d.Fatal || !strings.Contains(codes(d), "ELAB-E-NO-TOP") {
		t.Errorf("cyclic cells: want ELAB-E-NO-TOP, got %s", codes(d))
	}
	o := elab.DefaultOptions()
	o.Top = "missing"
	if d := design(t, "m.cir", "* t\n"+cells, o); !d.Fatal {
		t.Error("missing user top: want fatal")
	}
}

func TestDSPFDesignTop(t *testing.T) {
	text := "*|DSPF 1.3\n*|DESIGN \"core\"\n*|DIVIDER /\n*|DELIMITER :\n.SUBCKT other a\nM1 a a 0 0 nch\n.ENDS\n.SUBCKT core a b\nM1 a b 0 0 nch\n.ENDS\n"
	d := design(t, "x.dspf", text, elab.DefaultOptions())
	if d.Top != "core" || d.TopReason != "dspf-design" {
		t.Errorf("top %q (%s)", d.Top, d.TopReason)
	}
}

// Covers: REQ-PAR-022, REQ-PAR-021, REQ-PAR-034
func TestFlattenParamsAndMultipliers(t *testing.T) {
	text := `* t
.model nch nmos level=1
.param wn=1u
.option scale=0.5
.subckt leaf a y w=1u
M1 y a 0 0 nch w={2*w} l=0.2u m=3
M2 y a 0 nch w=w l=0.2u
.ends
.subckt mid a y
X1 a y leaf w={wn*3} m=2
.ends
X0 in out mid
`
	d := design(t, "f.cir", text, elab.DefaultOptions())
	if len(d.Devices) != 2 {
		t.Fatalf("%d devices", len(d.Devices))
	}
	m1, m2 := &d.Devices[0], &d.Devices[1]
	if m1.Path != "X0.X1.M1" {
		t.Errorf("path %s", m1.Path)
	}
	if w, _ := param(m1, "w"); !w.IsNum || abs(w.Num-3e-6) > 1e-18 {
		t.Errorf("w = %+v, want 2*3u*0.5 = 3u", w)
	}
	if l, _ := param(m1, "l"); abs(l.Num-0.1e-6) > 1e-18 {
		t.Errorf("l = %g, want 0.1u after scale", l.Num)
	}
	if m, _ := param(m1, "m"); m.Num != 6 {
		t.Errorf("m = %g, want 6", m.Num)
	}
	if m, _ := param(m2, "m"); m.Num != 2 {
		t.Errorf("m on M2 = %g, want 2 (instance multiplier)", m.Num)
	}
	if len(m2.Pins) != 4 || !d.Nets[m2.Pins[3].Net].Placeholder || m2.Pins[3].Role != "b" {
		t.Errorf("3-terminal MOS: %+v", m2.Pins)
	}
	if got := d.Nets[m1.Pins[1].Net].Name; got != "in" {
		t.Errorf("gate net %s, want in", got)
	}
	if len(d.Instances) != 2 || d.Instances[1].Path != "X0.X1" || d.Instances[1].Cell != "leaf" {
		t.Errorf("instances %+v", d.Instances)
	}
}

func TestGlobalsAndInternalNets(t *testing.T) {
	text := "* t\n.model nch nmos level=1\n.global vdd\n.subckt c a\nM1 a n vdd 0 nch\nM2 n a vdd 0 nch\n.ends\nX1 p c\nX2 p c\n"
	d := design(t, "g.cir", text, elab.DefaultOptions())
	names := map[string]bool{}
	for _, n := range d.Nets {
		names[n.Name] = true
	}
	for _, want := range []string{"p", "vdd", "0", "X1.n", "X2.n"} {
		if !names[want] {
			t.Errorf("missing net %s in %v", want, names)
		}
	}
	if len(d.Nets) != 5 {
		t.Errorf("%d nets", len(d.Nets))
	}
}

func TestExcludeSourcesAndBlackBoxes(t *testing.T) {
	text := "* t\n.subckt top a b\nV1 a 0 1\nX1 a b nand2\nXP a b 0 0 sky130_fd_pr__nfet_01v8 w=1 l=0.15\n.ends\n"
	d := design(t, "s.cir", text, elab.DefaultOptions())
	if d.Stats.ExcludedSources != 1 || len(d.Devices) != 2 {
		t.Fatalf("stats %+v, %d devices", d.Stats, len(d.Devices))
	}
	if d.Devices[0].Kind != ir.KindBlackBox || d.Devices[0].Model != "nand2" {
		t.Errorf("black box %+v", d.Devices[0])
	}
	if d.Devices[1].Kind != ir.KindNMOS || d.Devices[1].Pins[0].Role != "d" {
		t.Errorf("PDK device %+v", d.Devices[1])
	}
}

func TestRecursion(t *testing.T) {
	text := "* t\n.model nch nmos level=1\n.subckt a x\nM1 x x 0 0 nch\nX1 x a\n.ends\nX0 p a\n"
	d := design(t, "r.cir", text, elab.DefaultOptions())
	if !strings.Contains(codes(d), "ELAB-E-RECURSION") {
		t.Errorf("want ELAB-E-RECURSION, got %s", codes(d))
	}
}

// Covers: REQ-GEN-038
func TestFlattenShardsDeterministic(t *testing.T) {
	var b strings.Builder
	b.WriteString("* t\n.model nch nmos level=1\n.subckt inv a y\nM1 y a 0 0 nch\n.ends\n")
	for i := 0; i < 5000; i++ {
		b.WriteString("X")
		b.WriteString(itoa(i))
		b.WriteString(" n" + itoa(i) + " n" + itoa(i+1) + " inv\n")
	}
	var first *elab.Design
	for _, w := range []int{1, 3, 8} {
		o := elab.DefaultOptions()
		o.Pool = parallel.New(w)
		d := design(t, "x.cir", b.String(), o)
		if first == nil {
			first = d
			continue
		}
		if len(d.Nets) != len(first.Nets) || len(d.Devices) != len(first.Devices) {
			t.Fatalf("workers %d: sizes differ", w)
		}
		for i := range d.Nets {
			if d.Nets[i].Name != first.Nets[i].Name {
				t.Fatalf("workers %d: net %d is %s, want %s", w, i, d.Nets[i].Name, first.Nets[i].Name)
			}
		}
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// Covers: REQ-CMP-020, REQ-CMP-022
func TestNoTop(t *testing.T) {
	lib := ".subckt inv a y\nM1 y a 0 0 nch\n.ends\n.subckt buf a y\nX1 a n inv\nX2 n y inv\n.ends\n.subckt nand a b y\nM1 y a 0 0 nch\nM2 y b 0 0 nch\n.ends\n"
	cases := []struct {
		name, file, text, top string
		want                  string
	}{
		{"several roots", "lib.sp", lib, "", "buf,nand"},
		{"one root", "lib.sp", ".subckt inv a y\nM1 y a 0 0 nch\n.ends\n.subckt buf a y\nX1 a n inv\n.ends\n", "", ""},
		{"user top", "lib.sp", lib, "nand", ""},
		{"root named like the file", "nand.sp", lib, "", ""},
		{"top-level elements", "lib.sp", lib + "X1 i o nand\n", "", ""},
	}
	for _, c := range cases {
		d := design(t, c.file, c.text, elab.Options{})
		got := strings.Join(elab.NoTop(d.Netlist, elab.Options{Top: c.top}), ",")
		if got != c.want {
			t.Errorf("%s: NoTop = %q, want %q", c.name, got, c.want)
		}
	}
	// Every definition is listed, walked from every root; a root counts once.
	d := design(t, "lib.sp", lib, elab.Options{})
	h := elab.Cells(d.Netlist, elab.Options{AllCells: true})
	var got []string
	for _, u := range h.Used {
		got = append(got, fmt.Sprintf("%s:%d", u.Cell.Name, u.Instances))
	}
	if strings.Join(got, " ") != "buf:1 inv:2 nand:1" || len(h.Unused) != 0 || h.Top != "" {
		t.Errorf("cells: %v, unused %d, top %q", got, len(h.Unused), h.Top)
	}
}

// The side-by-side source folds the definitions the top cell does not
// reach (specs/ui/screens/source.md).
func TestUnreached(t *testing.T) {
	text := "* lib\n" +
		".subckt inv a y\nM1 y a 0 0 nch\n.ends\n" + // 2-4
		".subckt spare a y\n+ extra=1\nM1 y a 0 0 nch\n.ends spare\n" + // 5-8
		".subckt buf a y\nX1 a m inv\nX2 m y inv\n.ends\n" + // 9-12
		".subckt bb a y\n.ends\n" + // 13-14
		".subckt top a y\nX1 a y buf\n.ends\n" + // 15-17
		".subckt inv a y\nM1 y a 0 0 pch\n.ends\n" // 18-20: replaces 2-4
	ranges := func(top string) string {
		d := design(t, "lib.sp", text, elab.Options{Top: top})
		var out []string
		for _, s := range elab.Unreached(d.Netlist, d.Top, d.TopReason, parallel.New(2)) {
			out = append(out, fmt.Sprintf("%s:%d-%d", s.Name, s.Loc.Line, max(s.End.Line, s.End.EndLine)))
		}
		return strings.Join(out, " ")
	}
	if got, want := ranges("top"), "inv:2-4 spare:5-8 bb:13-14"; got != want {
		t.Errorf("top: %q, want %q", got, want)
	}
	if got, want := ranges("buf"), "inv:2-4 spare:5-8 bb:13-14 top:15-17"; got != want {
		t.Errorf("buf: %q, want %q", got, want)
	}
	if got := elab.Unreached(design(t, "lib.sp", text, elab.Options{}).Netlist, "", "all-cells", nil); got != nil {
		t.Errorf("all cells: %v", got)
	}
}

// Covers: REQ-PAR-022, REQ-PAR-025
func TestTopCellParameters(t *testing.T) {
	p := filepath.Join(t.TempDir(), "top.sp")
	if err := os.WriteFile(p, []byte("* t\n.subckt top a b k=3\nC1 a b 'k*1p'\n.ends\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		defs []parse.Define
		want float64
	}{{nil, 3e-12}, {[]parse.Define{{Name: "k", Value: "7"}}, 7e-12}} {
		po := parse.DefaultOptions()
		po.Entries, po.Defines = []string{p}, c.defs
		d := elab.Elaborate(parse.Load(po), elab.Options{Top: "top", Pool: parallel.New(1)})
		if len(d.Devices) != 1 {
			t.Fatalf("devices = %+v", d.Devices)
		}
		var got float64
		for _, q := range d.Devices[0].Params {
			if q.Value.IsNum && q.Name != "m" {
				got = q.Value.Num
			}
		}
		if math.Abs(got-c.want) > 1e-18 {
			t.Errorf("-D %v: %g, want %g", c.defs, got, c.want)
		}
	}
}

// Covers: REQ-PAR-022
//
// Instance expressions are evaluated in the caller's scope first, also for
// names the instance sets itself; other parameters of the instance only
// serve for names the caller does not define.
func TestInstanceExpressionsUseCallerScope(t *testing.T) {
	d := design(t, "t.sp", `* t
.param g=3
.subckt u p n w=1 l=1
C1 p n 'w*1p'
C2 p n 'l*1p'
.ends
.subckt mid a b w=1
X1 a b u w='w*2' l='w*3'
X2 a b u g=1 w='g*2'
X3 a b u q=2 w='q*4'
M1 a b a b nch w='w*2' l='w*3'
.ends
.subckt top a b
X0 a b mid w=5
X9 a b u w='g*2' g='g*2'
.ends
`, elab.Options{Top: "top"})
	got := map[string]float64{}
	for i := range d.Devices {
		for _, p := range d.Devices[i].Params {
			if p.Value.IsNum {
				got[d.Devices[i].Path+" "+p.Name] = p.Value.Num
			}
		}
	}
	for k, want := range map[string]float64{
		"X0.X1.C1 ": 10e-12, "X0.X1.C2 ": 15e-12, "X0.X2.C1 ": 6e-12, "X0.X3.C1 ": 8e-12,
		"X0.M1 w": 10, "X0.M1 l": 15, "X9.C1 ": 6e-12,
	} {
		if v, ok := got[k]; !ok || math.Abs(v-want) > 1e-9*want {
			t.Errorf("%s = %g, want %g (%v)", k, v, want, got)
		}
	}
}

// Covers: REQ-PAR-022
func TestInstanceExpressionsSiblingsAndSpectre(t *testing.T) {
	for _, c := range []struct {
		name, file, text, param string
		want                    float64
	}{
		{"xschem", "a.sp", "* t\n.subckt top a b\nM1 a b a b nch W=2 L=1 ad='W*0.29'\n.ends\n", "ad", 0.58},
		{"xschem, global W", "b.sp", "* t\n.param W=5\n.subckt top a b\nM1 a b a b nch W=2 L=1 ad='W*0.29'\n.ends\n", "ad", 1.45},
		{"spectre", "c.scs", "simulator lang=spectre\nparameters k=3\nsubckt u (p n)\nparameters k=1\nC1 (p n) capacitor c=k\nends u\nsubckt top (a b)\nX1 (a b) u k=k*2\nends top\n", "", 6},
	} {
		d := design(t, c.file, c.text, elab.Options{Top: "top"})
		if len(d.Devices) != 1 {
			t.Fatalf("%s: %d devices", c.name, len(d.Devices))
		}
		if v, ok := param(&d.Devices[0], c.param); !ok || math.Abs(v.Num-c.want) > 1e-9 {
			t.Errorf("%s: %s = %+v, want %g", c.name, c.param, v, c.want)
		}
	}
}

// Covers: REQ-PAR-022
//
// A cell defined inside another one sees the parameters of the instance of
// the enclosing cell before the global ones.
func TestNestedDefinitionsSeeEnclosingParameters(t *testing.T) {
	check := func(name string, d *elab.Design, want map[string]float64) {
		t.Helper()
		if len(d.Devices) != len(want) {
			t.Errorf("%s: %d devices, want %d", name, len(d.Devices), len(want))
		}
		for i := range d.Devices {
			v, ok := param(&d.Devices[i], "w")
			w, known := want[d.Devices[i].Path]
			if !ok || !known || !v.IsNum || math.Abs(v.Num-w) > 1e-9 {
				t.Errorf("%s: %s w = %+v, want %g", name, d.Devices[i].Path, v, w)
			}
		}
	}
	const spice = `* t
.param w=7 g=100
.subckt outer a w=5
.param q='w*2'
.subckt leaf p
M1 p p 0 0 nch w='w+g'
.ends leaf
.subckt inner p r='q+1'
M1 p p 0 0 nch w=r
M2 p p 0 0 nch w=w
X1 p leaf
.ends inner
.subckt mid p w=3
X1 p leaf
M1 p p 0 0 nch w=w
.ends mid
X1 a inner
X2 a inner r='w*3'
X3 a mid
.ends outer
.subckt other a w=1
X1 a plain
.ends other
.subckt plain a
M1 a a 0 0 nch w=w
.ends plain
.subckt top a
X1 a outer
X2 a outer w=2
X3 a outer
X4 a other
.ends top
`
	want := map[string]float64{"X4.X1.M1": 7} // plain is not nested: global w
	for x, w := range map[string]float64{"X1": 5, "X2": 2, "X3": 5} {
		want[x+".X1.M1"] = 2*w + 1
		want[x+".X1.M2"] = w
		want[x+".X1.X1.M1"] = w + 100
		want[x+".X2.M1"] = 3 * w
		want[x+".X2.M2"] = w
		want[x+".X2.X1.M1"] = w + 100
		want[x+".X3.X1.M1"] = w + 100 // where leaf is defined, not its caller mid
		want[x+".X3.M1"] = 3
	}
	check("spice", design(t, "t.sp", spice, elab.Options{Top: "top"}), want)

	// The enclosing cell is the top cell.
	check("top cell", design(t, "u.sp", "* t\n.param w=7\n.subckt top a w=5\n.subckt in p\nM1 p p 0 0 nch w=w\n.ends in\nX1 a in\n.ends top\n",
		elab.Options{Top: "top"}), map[string]float64{"X1.M1": 5})

	const spectre = `simulator lang=spectre
parameters w=7
subckt outer (a)
parameters w=5
subckt inner (p)
M1 (p p 0 0) nch w=w*2
ends inner
X1 (a) inner
ends outer
subckt top (a)
X1 (a) outer
X2 (a) outer w=2
ends top
model nch bsim4 type=n
`
	check("spectre", design(t, "t.scs", spectre, elab.Options{Top: "top"}), map[string]float64{"X1.X1.M1": 10, "X2.X1.M1": 4})
}
