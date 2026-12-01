package diff

import (
	"math"
	"testing"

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
		ok    bool
	}{
		{"1p*number", "2p*number", 2, true},
		{"number*1p", "1p*number", 1, true},
		{"2*w/l", "3*w/l", 1.5, true},
		{"-1p*number", "-2p*number", 2, true},
		{"1p*number", "1p*other", 0, false}, // depends on the names
		{"1p*number", "1p*number+1f", 0, false},
		{"1p*number", "2p", 0, false}, // depends on number
		{"1p*number", "unknownfunc(2)", 0, false},
	}
	for _, c := range cases {
		r, _, ok := symbolicRatio(val(t, c.a), val(t, c.b))
		if ok != c.ok || ok && math.Abs(r-c.ratio) > 1e-12 {
			t.Errorf("%s → %s: ratio %v ok %v, want %v %v", c.a, c.b, r, ok, c.ratio, c.ok)
		}
	}
}
