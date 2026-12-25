package diff

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/units"
)

func val(t *testing.T, s string) ir.Value {
	t.Helper()
	if n, ok := units.Parse(s, units.SPICE); ok {
		return ir.Value{Raw: s, Num: n, IsNum: true}
	}
	e, err := expr.Parse(s, units.SPICE)
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return ir.Value{Raw: s, Expr: e}
}

// Covers: REQ-CMP-052
func TestSymbolicRatio(t *testing.T) {
	cases := []struct {
		a, b  string
		ratio float64
		sign  int
		ok    bool
	}{
		{"1p*number", "2p*number", 2, 0, true}, // the sign of A depends on number
		{"number*1p", "1p*number", 1, 0, true},
		{"2*w/l", "3*w/l", 1.5, 1, true},
		{"1p*number*number", "2p*number*number", 2, 1, true},
		{"-1p*number*number", "-2p*number*number", 2, -1, true},
		{"1p*number", "1p*other", 0, 0, false}, // depends on the names
		{"1p*number", "1p*number+1f", 0, 0, false},
		{"1p*number", "2p", 0, 0, false}, // depends on number
		{"cpar+1f", "cpar+2f", 0, 0, false},
		{"0.6u*k+1.1u*k", "1.2u*k+0.5u*k", 1, 0, true},
		// Each term is seen alone, its own names near 1.
		{"k*1f+cpar", "k*2f+cpar", 0, 0, false},
		{"cpar+1f*k", "cpar+2f*k", 0, 0, false},
		{"2*cpar+k*j*1f", "2*cpar+k*j*2f", 0, 0, false},
		{"cpar+other+k*1f", "cpar+other+k*2f", 0, 0, false},
		{"m*(cpar+k*1f)", "m*(cpar+k*2f)", 0, 0, false},
		{"d+m*(cpar+k*1f)", "d+m*(cpar+k*2f)", 0, 0, false},
		{"abs(cpar)+1f", "abs(cpar)+2f", 0, 0, false},
		{"cpar/l+1f", "cpar/l+2f", 0, 0, false},
		{"1/l+1f", "1/l+2f", 0, 0, false},
		{"cpar-1f", "cpar-2f", 0, 0, false},
		{"k*1f+cpar", "cpar+1f*k", 1, 0, true},
		// So is each argument of max() and min().
		{"max(w*l,1f)", "max(w*l,2f)", 0, 0, false},
		{"MAX(1f,w*l)", "MAX(2f,w*l)", 0, 0, false},
		{"dmax(w,l,1f*k)", "dmax(w,l,2f*k)", 0, 0, false},
		{"max(cpar+1f,w)", "max(cpar+2f,w)", 0, 0, false},
		{"k*max(w*l,1f)+cpar", "k*max(w*l,2f)+cpar", 0, 0, false},
		{"min(w,100)", "min(w,200)", 0, 0, false},
		{"min(cpar+1f,w)", "min(cpar+2f,w)", 0, 0, false},
		{"min(1/l,100)", "min(1/l,200)", 0, 0, false},
		{"max(w*l,1f)", "max(1f,l*w)", 1, 1, true},
		{"max(w*l,1f)", "2*max(1f,l*w)", 2, 1, true},
		{"min(w*l,1f)", "min(1f,l*w)", 1, 1, true},
		// Terms that cancel out when seen alone tell nothing.
		{"min(k,q)-(q+l)", "min(k,q)-(l+q)", 1, 0, true},
		{"(2+l)+(q-2)", "(q-2)+(2+l)", 1, 0, true},
		{"k*1f+cpar", "2*cpar+2f*k", 2, 0, true},
		{"k**12*2", "2*k**12", 1, 1, true}, // no sum: no name near 0
		{"1p*number", "unknownfunc(2)", 0, 0, false},
		// Only constant for positive names: caught by negative samples.
		{"abs(number)", "2*abs(number)", 2, 1, true}, // abs is evaluated
		{"max(number, 0)+1", "2*max(number, 0)+2", 2, 1, true},
		{"number < 0 ? 1 : 2", "number < 0 ? 2 : 4", 2, 1, true},
		{"number", "abs(number)", 0, 0, false},
		{"number", "max(number, 0)", 0, 0, false},
		{"1p*number", "number < 0 ? -1p*number : 1p*number", 0, 0, false},
	}
	for _, c := range cases {
		r, sign, ok := symbolicRatio(val(t, c.a), val(t, c.b))
		if ok != c.ok || ok && (math.Abs(r-c.ratio) > 1e-12 || sign != c.sign) {
			t.Errorf("%s → %s: ratio %v sign %d ok %v, want %v %d %v", c.a, c.b, r, sign, ok, c.ratio, c.sign, c.ok)
		}
	}
}

// Nested calls must not multiply the work, even when no name can be scaled.
//
// Covers: REQ-CMP-052
func TestSymbolicRatioNested(t *testing.T) {
	a := strings.Repeat("min(k,", 60) + "1f" + strings.Repeat(")", 60)
	if _, _, ok := symbolicRatio(val(t, a), val(t, "2*"+a)); ok {
		t.Error("a ratio for more terms than maxTerms")
	}
}

// Expressions in a full parameter comparison: delta, its sign, the
// tolerance and the Equal flag.
//
// Covers: REQ-CMP-052, REQ-CMP-056
func TestParamsOfExpressions(t *testing.T) {
	param := func(t *testing.T, a, b string, tol float64) Param {
		t.Helper()
		da := elab.Device{Kind: ir.KindCap, Params: []elab.Param{{Name: "c", Value: val(t, a)}}}
		db := elab.Device{Kind: ir.KindCap, Params: []elab.Param{{Name: "c", Value: val(t, b)}}}
		o := Options{Tolerance: tol}
		for _, p := range o.Params(&da, &db) {
			if p.Name == "c" {
				return p
			}
		}
		t.Fatal("no c parameter")
		return Param{}
	}
	delta := func(p Param) string {
		if p.Delta == nil {
			return "none"
		}
		return strconv.FormatFloat(*p.Delta, 'g', 6, 64)
	}
	cases := []struct {
		a, b  string
		tol   float64
		delta string
		equal bool
	}{
		{"1p*number", "2p*number", 0.005, "1", false},
		{"2p*number", "1p*number", 0.005, "-0.5", false},
		{"1p*number", "number*1p", 0.005, "0", true},               // differs as text only
		{"1p*number", "1.004p*number", 0.005, "0.004", true},       // within tolerance
		{"-1p*number*number", "-2p*number*number", 0, "-1", false}, // A < 0: (b − a) / |a|
		{"1p*number", "2p", 0.005, "none", false},                  // a number against an expression
		{"2p", "1p*number", 0.005, "none", false},
		{"1p*number", "abs(1p*number)", 0.005, "none", false},
		// A small term next to a name is not a rounding (REQ-CMP-056).
		{"cpar+1f", "cpar+2f", 0, "none", false},
		{"cpar+1f", "cpar+2f", 0.005, "none", false},
		{"cpar+10f", "cpar+20f", 0, "none", false},
		{"cpar+1a", "cpar+1.001a", 0, "none", false},
		{"cpar+1f", "cpar+1.001f", 0.005, "none", true},
		{"cpar+1f", "1f+cpar", 0, "0", true},
		{"k*1f+cpar", "k*2f+cpar", 0, "none", false},
		{"k*1f+cpar", "k*2f+cpar", 0.005, "none", false},
		{"k*1f+cpar", "k*1.001f+cpar", 0.005, "none", true},
		{"max(w*l,1f)", "max(w*l,2f)", 0, "none", false},
		{"max(w*l,1f)", "max(w*l,2f)", 0.005, "none", false},
		{"max(w*l,1f)", "max(w*l,1.001f)", 0.005, "none", true},
		{"max(w*l,1f)", "max(1f,w*l)", 0, "0", true},
		{"0.6u*k+1.1u*k", "1.2u*k+0.5u*k", 0, "0", true},
	}
	for _, c := range cases {
		p := param(t, c.a, c.b, c.tol)
		if delta(p) != c.delta || p.Equal != c.equal {
			t.Errorf("%s → %s: delta %s equal %v, want %s %v", c.a, c.b, delta(p), p.Equal, c.delta, c.equal)
		}
	}
}
