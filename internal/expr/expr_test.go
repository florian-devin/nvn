package expr

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/units"
)

func evalString(t *testing.T, s string, sc *Scope) (float64, error) {
	t.Helper()
	n, err := Parse(s, units.SPICE)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return Eval(n, sc)
}

func TestEvaluate(t *testing.T) {
	sc := NewScope(nil, true)
	sc.DefineValue("w", 2e-6)
	sc.DefineValue("NF", 2)
	cases := []struct {
		in   string
		want float64
	}{
		{"1+2*3", 7}, {"(1+2)*3", 9}, {"2**3**2", 512}, {"2^3", 8}, {"-2**2", -4},
		{"10/4", 2.5}, {"1-2-3", -4}, {"0.42u*2", 0.84e-6}, {"W*2", 4e-6},
		{"w/nf", 1e-6}, {"1<2", 1}, {"2<=1", 0}, {"3>2 && 1", 1}, {"0 || 0", 0},
		{"1==1", 1}, {"1!=1", 0}, {"!0", 1}, {"1 ? 5 : 6", 5}, {"0 ? 5 : 1 ? 7 : 8", 7},
		{"abs(-3)", 3}, {"sqrt(16)", 4}, {"max(1,5,3)", 5}, {"min(4,2)", 2},
		{"int(2.7)", 2}, {"int(-2.7)", -2}, {"floor(-2.5)", -3}, {"ceil(1.2)", 2},
		{"round(2.5)", 3}, {"sgn(-4)", -1}, {"pwr(-2,2)", -4}, {"pow(2,10)", 1024},
		{"log10(1000)", 3}, {"ln(1)", 0}, {"log(1)", 0}, {"atan2(0,1)", 0},
		{"agauss(1u, 0.1u, 3)", 1e-6}, {"gauss(5,1)", 5}, {"unif(2, 0.5)", 2},
		{"int((nf+1)/2) * W/nf * 0.29", 0.29e-6},
		{"nint(2.6)", 3}, {"nint(2.5)", 2}, {"trunc(-2.7)", -2}, {"db(100)", 40}, {"sign(3,-2)", -3},
		{"stp(2)", 1}, {"stp(0)", 0}, {"uramp(-1)", 0}, {"hypot(3,4)", 5}, {"fmod(7,4)", 3}, {"pwrs(-2,2)", -4},
		{"dmax(1,4,2)", 4}, {"dmin(3,1,2)", 1}, {"asinh(0)", 0}, {"arctan(0)", 0},
		{"limit(5,1,3)", 3}, {"limit(0,1,3)", 1}, {"limit(2,1,3)", 2}, {"limit(7,2)", 7},
		{"table(1.5, 1,10, 2,20)", 15}, {"table(0, 1,10, 2,20)", 10}, {"table(9, 1,10, 2,20)", 20},
		{"if(w>0, 1, 2)", 1}, {"VALIF(0, unknown, 2)", 2}, {"ternary_fcn(1, 3, unknown)", 3},
		{"1meg", 1e6}, {"+3", 3}, {" 2 * ( 3 + 4 ) ", 14},
	}
	for _, c := range cases {
		got, err := evalString(t, c.in, sc)
		if err != nil || math.Abs(got-c.want) > 1e-12*math.Max(1, math.Abs(c.want)) {
			t.Errorf("%q = %g, %v; want %g", c.in, got, err, c.want)
		}
	}
}

func TestSyntaxErrors(t *testing.T) {
	for _, s := range []string{"", "1+", "(1", "1)", "max(1,", "1 ? 2", "2 $ 3", "a b"} {
		if _, err := Parse(s, units.SPICE); err == nil {
			t.Errorf("Parse(%q) succeeded", s)
		}
	}
}

func TestLimits(t *testing.T) {
	deep := strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300)
	if _, err := Parse(deep, units.SPICE); !errors.Is(err, ErrLimit) {
		t.Errorf("deep nesting: %v, want ErrLimit", err)
	}
	long := strings.Repeat("1+", MaxLength/2) + "1"
	if _, err := Parse(long, units.SPICE); !errors.Is(err, ErrLimit) {
		t.Errorf("long expression: %v, want ErrLimit", err)
	}
	// A chain of 1,500 parameters exceeds the reference chain depth.
	chain := func() *Scope {
		sc := NewScope(nil, true)
		sc.DefineValue("p0", 1)
		for i := 1; i <= 1500; i++ {
			n, _ := Parse("p"+strconv.Itoa(i-1)+"+1", units.SPICE)
			sc.Define("p"+strconv.Itoa(i), n)
		}
		return sc
	}
	if _, err := chain().Param("p1500"); !errors.Is(err, ErrLimit) {
		t.Errorf("long chain: %v, want ErrLimit", err)
	}
	if v, err := chain().Param("p900"); err != nil || v != 901 {
		t.Errorf("p900 = %g, %v", v, err)
	}
}

// Covers: REQ-PAR-023
func TestUndefinedAndCycles(t *testing.T) {
	sc := NewScope(nil, true)
	if _, err := evalString(t, "x*2", sc); !IsUndefined(err) {
		t.Errorf("undefined name: %v", err)
	}
	if _, err := evalString(t, "foo(2)", sc); !IsUndefined(err) {
		t.Errorf("undefined function: %v", err)
	}
	a, _ := Parse("b+1", units.SPICE)
	b, _ := Parse("a*2", units.SPICE)
	sc.Define("a", a)
	sc.Define("b", b)
	var cyc *CycleError
	if _, err := sc.Param("a"); !errors.As(err, &cyc) {
		t.Errorf("cycle: %v", err)
	}
	if _, err := sc.Param("b"); !errors.As(err, &cyc) {
		t.Errorf("cycle on b: %v", err)
	}
}

// Covers: REQ-PAR-022
func TestResolutionOrder(t *testing.T) {
	// Global: w=1u, k=3. Command line -D w=5u replaces the global w.
	global := NewScope(nil, true)
	w, _ := Parse("1u", units.SPICE)
	global.Define("w", w)
	global.DefineValue("k", 3)
	global.DefineValue("w", 5e-6) // -D w=5u
	// Subcircuit defaults: l=2*k (enclosing scope: k), w2=w (global w).
	sub := NewScope(global, true)
	l, _ := Parse("2*k", units.SPICE)
	sub.Define("l", l)
	w2, _ := Parse("w", units.SPICE)
	sub.Define("w2", w2)
	sub.DefineValue("m", 1)
	// Caller scope defines m=4; the instance overrides l with 'm*10',
	// evaluated in the caller's scope.
	caller := NewScope(global, true)
	caller.DefineValue("m", 4)
	inst := NewScope(sub, true)
	o, _ := Parse("m*10", units.SPICE)
	inst.DefineIn("l", o, caller)

	check := func(sc *Scope, name string, want float64) {
		t.Helper()
		v, err := sc.Param(name)
		if err != nil || math.Abs(v-want) > 1e-15 {
			t.Errorf("%s = %g, %v; want %g", name, v, err, want)
		}
	}
	check(inst, "l", 40)    // instance override, caller's m
	check(inst, "m", 1)     // subcircuit default
	check(inst, "k", 3)     // global
	check(inst, "w2", 5e-6) // default referring to a global replaced by -D
	check(sub, "l", 6)      // default without override
}

func TestUserFunctions(t *testing.T) {
	sc := NewScope(nil, true)
	body, _ := Parse("a*b+1", units.SPICE)
	sc.DefineFunc(&Func{Name: "F", Args: []string{"a", "b"}, Body: body})
	if v, err := evalString(t, "f(2,3)*2", sc); err != nil || v != 14 {
		t.Errorf("f(2,3)*2 = %g, %v", v, err)
	}
	if _, err := evalString(t, "f(2)", sc); err == nil {
		t.Error("wrong argument count accepted")
	}
}

func TestNormalisedText(t *testing.T) {
	a, _ := Parse("2*W + 1u", units.SPICE)
	b, _ := Parse("(2 * w)+1e-6", units.SPICE)
	if a.String() != b.String() {
		t.Errorf("%q != %q", a.String(), b.String())
	}
	if a.Text() != "((2*W)+1e-06)" {
		t.Errorf("Text = %q", a.Text())
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"1+2*w", "max(a,b)?c:-d**2", "((", "1e", "a<=b||!c"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := Parse(s, units.SPICE)
		if err != nil {
			return
		}
		sc := NewScope(nil, true)
		sc.DefineValue("a", 1)
		_, _ = Eval(n, sc)
		_ = n.String()
	})
}
