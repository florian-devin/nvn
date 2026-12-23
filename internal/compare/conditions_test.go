package compare_test

import (
	"strings"
	"testing"
)

const spHead = "simulator lang=spectre\nmodel nch bsim4 type=n\n"

// Covers: REQ-PAR-027
func TestSpectreIf(t *testing.T) {
	base := spHead + `parameters mode=1
subckt cell a b
parameters fast=0
if (fast==1) {
  M1 (a b 0 0) nch w=1u l=1u
  M2 (b a 0 0) nch w=1u l=1u
} else if (fast==2)
  M1 (a b 0 0) nch w=2u l=1u
else {
  M1 (a b 0 0) nch w=3u l=1u
}
ends cell
I1 (x y) cell fast=1
I2 (x z) cell fast=2
I3 (y z) cell
if (mode==1) { M9 (x y z 0) nch w=5u l=1u }
else { M9 (x y z 0) nch w=6u l=1u }
`
	r := run(t, base, base, 1)
	if d := differences(r); len(d) > 0 || r.Summary.Devices.Total != 5 {
		t.Fatalf("self: %v, %+v", d, r.Summary.Devices)
	}
	if hasDiag(r, "LEX-W-CONDITION") {
		t.Error("unexpected LEX-W-CONDITION")
	}
	for name, c := range map[string]struct {
		old, new string
		n        int
	}{
		"first branch":     {"M2 (b a 0 0) nch w=1u", "M2 (b a 0 0) nch w=7u", 1},
		"single statement": {"nch w=2u", "nch w=7u", 1},
		"else":             {"nch w=3u", "nch w=7u", 1},
		"top level":        {"nch w=5u", "nch w=7u", 1},
		"branch not taken": {"nch w=6u", "nch w=7u", 0},
		"instance":         {"I3 (y z) cell", "I3 (y z) cell fast=2", 1},
	} {
		if d := differences(run(t, base, strings.Replace(base, c.old, c.new, 1), 1)); len(d) != c.n {
			t.Errorf("%s: %d differences, want %d: %v", name, len(d), c.n, d)
		}
	}
}

// Covers: REQ-PAR-027
func TestSpiceIfPerInstance(t *testing.T) {
	cell := header + `.param tech=1
.subckt cell a b mode=1
.if (tech==1)
M0 a a b 0 nch w=1u l=1u
.endif
.if (mode==1)
.param k=1u
M1 a b 0 0 nch w='2*k' l=1u
C_1 a b 1f
.elseif (mode==2)
M1 a b 0 0 nch w=4u l=1u
.if (tech==1)
R1 a b 10k
.endif
.else
.param k=3u
M1 b a 0 0 nch w=k l=1u
R_1 a a2 1
C_2 a2 b 5f
.endif
.ends
`
	top := func(modes ...string) string {
		s := cell
		for i, m := range modes {
			s += "X" + itoa(i) + " n" + itoa(i) + " c cell" + m + "\n"
		}
		return s
	}
	a := top("", " mode=2", " mode=3")
	r := run(t, a, a, 1)
	if d := differences(r); len(d) > 0 || r.Summary.Devices.Total != 7 {
		t.Fatalf("self: %v, %+v", d, r.Summary.Devices)
	}
	flat := header + `M0 n0 n0 c 0 nch w=1u l=1u
M1 n0 c 0 0 nch w=2u l=1u
C_1 n0 c 1f
M2 n1 n1 c 0 nch w=1u l=1u
M3 n1 c 0 0 nch w=4u l=1u
R1 n1 c 10k
M4 n2 n2 c 0 nch w=1u l=1u
M5 c n2 0 0 nch w=3u l=1u
C_2 n2 c 5f
`
	r = run(t, a, flat, 1)
	if d := differences(r); len(d) > 0 || r.Summary.Topology != "matches" {
		t.Errorf("against the flat netlist: %v", d)
	}
	for _, x := range r.Capacitance {
		if x.Outside || x.New || x.Removed {
			t.Errorf("capacitance %+v", x)
		}
	}
	if d := differences(run(t, a, top("", " mode=2", ""), 1)); len(d) == 0 {
		t.Error("mode=3 against mode=1: no difference")
	}
}

// Covers: REQ-PAR-027
func TestConditionDiagnostics(t *testing.T) {
	cell := header + ".subckt cell a b\n.if (nope==1)\nM1 a b 0 0 nch w=1u l=1u\n.else\nM1 a b 0 0 nch w=2u l=1u\n.endif\n.ends\n"
	a := cell + "X1 p q cell\nX2 q r cell\n"
	r := run(t, a, a, 1)
	n := 0
	for _, d := range r.Diagnostics {
		if d.Code == "LEX-W-CONDITION" {
			n++
		}
	}
	if n != 2 { // once per side
		t.Errorf("%d LEX-W-CONDITION, want 2", n)
	}
	// An instance may set a parameter that the cell does not declare.
	if d := differences(run(t, cell+"X1 p q cell nope=1\n", cell+"X1 p q cell nope=2\n", 1)); len(d) != 1 {
		t.Errorf("undeclared parameter: %v", d)
	}
	// A cell compared on its own takes its default branches, and says so.
	b := header + ".subckt cell a b mode=1\n.if (mode==1)\nM1 a b 0 0 nch w=1u l=1u\n.else\nM1 a b 0 0 nch w=2u l=1u\n.endif\n.ends\nX1 p q cell mode=2\n"
	r = run(t, b, b, 1, "hierarchy=per_subckt")
	if !hasDiag(r, "ELAB-W-CONDITION") {
		t.Error("want ELAB-W-CONDITION")
	}
}

// Covers: REQ-PAR-026
func TestUserFunctions(t *testing.T) {
	spice := func(def string) string {
		return header + def + "\n.param u=1u\n.subckt cell a b n=2\nM1 a b 0 0 nch w='f(u)*n' l=1u\n.ends\nX1 p q cell\n"
	}
	spectre := func(body string) string {
		return spHead + "real f(real x) {\n  return " + body + ";\n}\nreal g(real a, real b) { return f(a)+b; }\nparameters u=1u\n" +
			"subckt cell (a b)\nparameters n=2\nM1 (a b 0 0) nch w=f(u)*n l=g(u,1u)\nends cell\nI1 (p q) cell\n"
	}
	want := func(a, b string, n int) {
		t.Helper()
		r := run(t, a, b, 1)
		if d := differences(r); len(d) != n {
			t.Errorf("%d differences, want %d: %v\n%s\n%s", len(d), n, d, a, b)
		}
		if hasDiag(r, "PAR-W-UNSUPPORTED") || hasDiag(r, "PAR-E-SYNTAX") {
			t.Errorf("diagnostics: %+v", r.Diagnostics)
		}
	}
	want(spice(".param f(x)='x*2'"), spice(".func f(x) {2*x}"), 0)
	want(spice(".param f(x)='x*2'"), spice(".param z=1 f(x)='x*3' y=2"), 1)
	want(spectre("x*2"), spectre("2*x"), 0)
	want(spectre("x*2"), spectre("x*3"), 1)
	// Also when an argument has no value.
	want(strings.Replace(spice(".param f(x)='x*2'"), "f(u)", "f(unknown)", 1),
		strings.Replace(spice(".param f(x)='x*3'"), "f(u)", "f(unknown)", 1), 1)
}

// checkPair compares a and b and checks the number of device differences,
// capacitance rows that differ and the diagnostic, "" for none.
func checkPair(t *testing.T, name, a, b string, devices, caps int, code string) {
	t.Helper()
	r := run(t, a, b, 1)
	if d := differences(r); len(d) != devices {
		t.Errorf("%s: %d device differences, want %d: %v", name, len(d), devices, d)
	}
	n := 0
	for _, x := range r.Capacitance {
		if x.Outside || x.New || x.Removed {
			n++
		}
	}
	if n != caps {
		t.Errorf("%s: %d capacitance differences, want %d: %+v", name, n, caps, r.Capacitance)
	}
	found := code == ""
	for _, d := range r.Diagnostics {
		found = found || d.Code == code
		if d.Code != code && d.Severity != "info" {
			t.Errorf("%s: %s: %s", name, d.Code, d.Message)
		}
	}
	if !found {
		t.Errorf("%s: no %s", name, code)
	}
}

// A function belongs to the cell it is defined in.
//
// Covers: REQ-PAR-026
func TestLocalFunctions(t *testing.T) {
	src := func(f string) string {
		return header + ".param f(x)='5*x'\n" +
			".subckt c1 a b n=1\n" + f + "\nM1 a b 0 0 nch w='f(1u)*n' l='f(1u)'\n.subckt in a b\nM1 b a 0 0 nch w='f(1u)' l=1u\n.ends\nX1 a b in\n.ends\n" +
			".subckt c2 a b\n.func f(x) {x}\nM1 a b 0 0 nch w='f(1u)' l=1u\n.ends\n" +
			"X1 p q c1\nX2 q r c2\nM3 r s 0 0 nch w='f(1u)' l=1u\n"
	}
	flat := header + "M1 p q 0 0 nch w=2u l=2u\nM2 q p 0 0 nch w=2u l=1u\nM4 q r 0 0 nch w=1u l=1u\nM3 r s 0 0 nch w=5u l=1u\n"
	checkPair(t, "flat", src(".param f(x)='2*x'"), flat, 0, 0, "")
	checkPair(t, "changed", src(".param f(x)='2*x'"), src(".param f(x)='3*x'"), 2, 0, "")
	cond := func(mode string) string {
		return header + ".param f(x)='x'\n.subckt c a b\n.if (f(1)==1)\nM1 a b 0 0 nch w=1u l=1u\n.else\nM1 a b 0 0 nch w=2u l=1u\n.endif\n.func f(x) {" + mode + "*x}\n.ends\nX1 p q c\n"
	}
	checkPair(t, "condition", cond("1"), cond("2"), 1, 0, "")
}

// What a branch defines for every instance is reported.
//
// Covers: REQ-PAR-027
func TestDefinitionsInBranches(t *testing.T) {
	for name, c := range map[string][3]string{
		"function": {".param f(x)='x'", ".param f(x)='2*x'", "M1 a b 0 0 nch w='f(1u)' l=1u"},
		"model":    {".model nx nmos", ".model nx pmos", "M1 a b 0 0 nx w=1u l=1u"},
		"option":   {".option scale=1", ".option scale=2", "M1 a b 0 0 nch w=1u l=1u"},
		"subckt": {".subckt in a b\nM1 a b 0 0 nch w=1u l=1u\n.ends", ".subckt in a b\nM1 a b 0 0 nch w=1u l=1u\n.ends",
			"X1 a b in"},
	} {
		src := header + ".subckt c a b mode=1\n.if (mode==1)\n" + c[0] + "\n.else\n" + c[1] + "\n.endif\n" + c[2] + "\n.ends\nX1 p q c\n"
		checkPair(t, name, src, src, 0, 0, "PAR-W-CONDITION")
	}
}

// The parasitics of a branch use the network of the cell.
//
// Covers: REQ-PAR-027, REQ-CMP-031
func TestConditionalParasitics(t *testing.T) {
	src := func(r1, cond, end string) string {
		return header + ".subckt cell a b mode=1\nR_1 " + r1 + " n1 1\nR_3 n1 n2 1\nM2 a b 0 0 nch w=1u l=1u\n" +
			cond + "C_1 n2 b 5f\nR_4 n2 n3 1\nM3 n3 b 0 0 nch w=2u l=1u\n" + end + ".ends\nX1 p q cell\n"
	}
	in, out := ".if (mode==1)\n", ".endif\n"
	checkPair(t, "same", src("a", in, out), src("a", in, out), 0, 0, "CMP-W-FOLD-MERGES-NETS")
	simple := func(r1, cond, end string) string {
		return header + ".subckt cell a b mode=1\nR_1 " + r1 + " n1 1\nR_3 n1 n2 1\nM2 a b 0 0 nch w=1u l=1u\n" +
			cond + "C_1 n4 b 5f\nR_4 n2 n4 1\n" + end + ".ends\nX1 p q cell\n"
	}
	checkPair(t, "flat", simple("a", in, out), simple("a", "", ""), 0, 0, "")
	checkPair(t, "other net", simple("a", in, out), simple("b", in, out), 0, 1, "")
	checkPair(t, "nested", simple("a", in+in, out+out), simple("a", "", ""), 0, 0, "")

	// A resistor of a branch cannot move what the cell or another block
	// connects: it is kept, and reported.
	body := func(net string) string {
		return header + ".subckt cell a b mode=1\nM2 a b 0 0 nch w=1u l=1u\nC_1 n1 b 5f\n" + in + "R_1 " + net + " n1 1\n" + out + ".ends\nX1 p q cell\n"
	}
	checkPair(t, "node of the body", body("a"), body("0"), 1, 0, "CMP-W-FOLD-MERGES-NETS")
	blocks := func(net string) string {
		return header + ".subckt cell a b mode=1\nM2 a b 0 0 nch w=1u l=1u\n" + in + "C_1 n1 b 5f\n" + out + in + "R_1 " + net + " n1 1\n" + out + ".ends\nX1 p q cell\n"
	}
	checkPair(t, "node of two blocks", blocks("a"), blocks("0"), 1, 0, "CMP-W-FOLD-MERGES-NETS")
}

// A condition sees the parameters its block sets as they are before it.
//
// Covers: REQ-PAR-027
func TestConditionOnParameterItSets(t *testing.T) {
	src := func(params, block, inst string) string {
		return header + ".param g=1\n.subckt cell a b " + params + "\n" + block + "M1 a b 0 0 nch w='k*1u' l=1u\n.ends\nX1 p q cell " + inst + "\n"
	}
	flat := func(w string) string { return header + "M1 p q 0 0 nch w=" + w + " l=1u\n" }
	set := ".if (k==1)\n.param k=2\n.endif\n"
	checkPair(t, "header", src("k=1", set, ""), flat("2u"), 0, 0, "")
	checkPair(t, "changed", src("k=1", set, ""), src("k=1", strings.Replace(set, "k=2", "k=3", 1), ""), 1, 0, "")
	checkPair(t, "not taken", src("k=5", set, ""), flat("5u"), 0, 0, "")
	checkPair(t, "instance", src("k=1", set, "k=4"), flat("4u"), 0, 0, "")
	clamp := ".if (k<3)\n.param k=3\n.elseif (k>8)\n.param k=8\n.endif\n"
	for k, w := range map[string]string{"1": "3u", "5": "5u", "9": "8u"} {
		checkPair(t, "clamp "+k, src("k="+k, clamp, ""), flat(w), 0, 0, "")
	}
	// Whatever the order in which the block sets them, or the branch.
	two := func(then, elseif, end string) string {
		return header + ".subckt cell a b w=0.5u nf=9 z='w*nf'\n.if (w<1u && z<100u)\n" + then + "\n.elseif (w<3u)\n" + elseif + "\n.else\n" + end +
			"\n.endif\nM1 a b 0 0 nch w='w*nf' l=1u\n.ends\nX1 p q cell\nX2 q r cell w=2u\nX3 r s cell w=4u\n"
	}
	three := func(w1, w2, w3 string) string {
		return header + "M1 p q 0 0 nch w=" + w1 + " l=1u\nM2 q r 0 0 nch w=" + w2 + " l=1u\nM3 r s 0 0 nch w=" + w3 + " l=1u\n"
	}
	for _, then := range []string{".param nf=3\n.param w=1u", ".param w=1u\n.param nf=3", ".param nf=3 w=1u"} {
		// An instance that sets w keeps its value.
		checkPair(t, "two parameters", two(then, ".param nf=5", ".param nf=2"), three("3u", "10u", "8u"), 0, 0, "")
		checkPair(t, "two parameters, changed", two(then, ".param nf=5", ".param nf=2"), two(strings.Replace(then, "nf=3", "nf=4", 1), ".param nf=5", ".param nf=2"), 1, 0, "")
	}
	checkPair(t, "later branch", two(".param nf=3", ".param w=7u", ".param w=8u nf=2"), three("1.5u", "18u", "8u"), 0, 0, "")
	// The value without the block follows what another branch sets.
	follows := func(def string) string {
		return header + ".subckt cell a b m=2 w=1u nf='w*3e6'\n.if (m==1)\n.param nf=7\n.elseif (nf<4)\n.param w=2u\n.endif\n" + def + "M1 a b 0 0 nch w='nf*1u' l=1u\n.ends\nX1 p q cell\n"
	}
	checkPair(t, "follows", follows(""), flat("6u"), 0, 0, "")
	bare := ".if (k)\n.param j=3\n.param k=0\n.endif\n.if (j==3)\n.param k=6\n.endif\n"
	checkPair(t, "bare name", src("k=1 j=0", bare, ""), flat("6u"), 0, 0, "")
	// Many branches, and many blocks that set the same parameter.
	var elseifs, blocks strings.Builder
	elseifs.WriteString(".if (k==0)\n.param k=1\n")
	for i := range 600 {
		elseifs.WriteString(".elseif (k==" + itoa(1000+i) + ")\n.param k=" + itoa(i) + "\n")
		blocks.WriteString(".if (k==" + itoa(i) + ")\n.param k=" + itoa(i+1) + "\n.endif\n")
	}
	elseifs.WriteString(".endif\n")
	checkPair(t, "600 elseif", src("k=1590", elseifs.String(), ""), flat("590u"), 0, 0, "")
	checkPair(t, "600 blocks", src("k=300", blocks.String(), ""), flat("600u"), 0, 0, "")
	nested := ".if (k==1)\n.param k=2\n.if (k==2)\n.param k=7\n.endif\n.endif\n"
	checkPair(t, "nested", src("k=1", nested, ""), flat("7u"), 0, 0, "")
	// Also when the condition reaches the parameter through others.
	through := func(k string) string { return ".if (w<1u)\n.param k=" + k + "\n.endif\n" }
	checkPair(t, "through others", src("k=1 v='k*0.5' w='v*1u'", through("2"), ""), flat("2u"), 0, 0, "")
	checkPair(t, "through others, changed", src("k=1 v='k*0.5' w='v*1u'", through("2"), ""), src("k=1 v='k*0.5' w='v*1u'", through("3"), ""), 1, 0, "")
	checkPair(t, "through others, not taken", src("k=4 v='k*0.5' w='v*1u'", through("2"), ""), flat("4u"), 0, 0, "")
	// The branch taken is the one whose parameters are used.
	device := ".if (k==1)\n.param k=2\nM2 b a 0 0 nch w=9u l=1u\n.endif\n"
	checkPair(t, "device", src("k=1", device, ""), flat("2u")+"M2 q p 0 0 nch w=9u l=1u\n", 0, 0, "")
}

// The parameters of a cell count wherever the cell defines them.
//
// Covers: REQ-PAR-027
func TestConditionOnLaterParameter(t *testing.T) {
	src := func(mode string) string {
		return header + ".param mode=1\n.subckt cell a b\n.if (mode==1)\nM1 a b 0 0 nch w=1u l=1u\n.else\nM1 a b 0 0 nch w=2u l=1u\n.endif\n" +
			".subckt in a b\n.param other=1\n.ends\n.param mode=" + mode + "\n.ends\nX1 p q cell\n"
	}
	checkPair(t, "after", src("1"), src("2"), 1, 0, "")
	flat := header + "M1 p q 0 0 nch w=2u l=1u\n"
	checkPair(t, "flat", src("2"), flat, 0, 0, "")
}

// Covers: REQ-PAR-026
func TestSpectreFunctionCase(t *testing.T) {
	src := func(f, g string) string {
		return spHead + "real f(real w, real W) {\n return " + f + ";\n}\nreal F(real w, real W) {\n return " + g + ";\n}\n" +
			"M1 (a b 0 0) nch w=f(1u,2u) l=1u\nM2 (b c 0 0) nch w=F(1u,2u) l=1u\n"
	}
	checkPair(t, "flat", src("w", "W*2"), spHead+"M1 (a b 0 0) nch w=1u l=1u\nM2 (b c 0 0) nch w=4u l=1u\n", 0, 0, "")
	checkPair(t, "changed", src("w", "W*2"), src("w*3", "W*2"), 1, 0, "")
}

// Covers: REQ-PAR-023
func TestNotFinite(t *testing.T) {
	src := func(w string) string { return header + "M1 a b 0 0 nch w='" + w + "' l=1u\n" }
	for _, w := range []string{"atanh(1)", "acosh(0.5)", "fmod(1,0)", "db(0)", "1/0", "sqrt(-1)"} {
		checkPair(t, w, src(w), src("1u"), 1, 0, "EXPR-W-UNDEFINED")
	}
	checkPair(t, "finite result", src("min(1/0,1u)"), src("1u"), 0, 0, "")
}
