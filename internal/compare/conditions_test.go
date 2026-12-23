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
