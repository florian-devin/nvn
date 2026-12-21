package expr

import (
	"errors"
	"math"
	"testing"

	"github.com/florian-devin/nvn/internal/units"
)

// Covers: REQ-CMP-066
func TestFactor(t *testing.T) {
	for _, c := range []struct {
		in     string
		coef   float64
		factor string
	}{
		{"3*number", 3, "number"},
		{"Number*5", 5, "number"},
		{"number", 1, "number"},
		{"-(2*number)", -2, "number"},
		{"3*number+2*number", 5, "number"},
		{"3*number-3*number", 0, ""},
		{"2*3", 6, ""},
		{"4*a*b/2", 2, "a*b"},
		{"b*2*a", 2, "a*b"},
		{"3/number", 3, "1/number"},
		{"3*a/a", 3, ""},
		{"(2*a)**2", 4, "a**2"},
		{"a*a", 1, "a**2"},
		{"(a*b)**0.5", 1, "((a*b)**0.5)"},
		{"2*n+4", 2, "(2+n)"},
		{"4*n+8", 4, "(2+n)"},
		{"2*(n+2)", 2, "(2+n)"},
		{"a-b", 1, "(a-b)"},
		{"3*sqrt(n)", 3, "sqrt(n)"},
	} {
		n, err := Parse(c.in, units.SPICE)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		k, f, ok := Factor(n)
		if !ok || math.Abs(k-c.coef) > 1e-12 || f != c.factor {
			t.Errorf("%s: %g × %q (%v), want %g × %q", c.in, k, f, ok, c.coef, c.factor)
		}
	}
	n, _ := Parse("number/0", units.SPICE)
	if _, _, ok := Factor(n); ok {
		t.Error("number/0 has no finite coefficient")
	}
}

type foldEnv map[string]float64

func (e foldEnv) Param(n string) (float64, error) {
	if v, ok := e[n]; ok {
		return v, nil
	}
	return 0, errors.New("undefined")
}
func (foldEnv) Func(string) (*Func, bool) { return nil, false }

// Covers: REQ-PAR-025
func TestFold(t *testing.T) {
	for in, want := range map[string]string{
		"k*number":         "(3*number)",
		"(k+1)*number":     "(4*number)",
		"number*sqrt(k+1)": "(number*2)",
		"number":           "number",
		"k*2":              "6",
	} {
		n, err := Parse(in, units.SPICE)
		if err != nil {
			t.Fatal(err)
		}
		before := n.Text()
		got, named := Fold(n, foldEnv{"k": 3})
		if got.Text() != want || named != (in != "number") || n.Text() != before {
			t.Errorf("%s: %s (%v), want %s", in, got.Text(), named, want)
		}
	}
}
