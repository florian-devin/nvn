package expr

import (
	"errors"
	"math"
	"strconv"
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
		{"0*number", 0, "number"},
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
func (foldEnv) Func(n string) (*Func, bool) {
	if n != "f" {
		return nil, false
	}
	body, _ := Parse("x*2+k", units.SPICE)
	return &Func{Name: "f", Args: []string{"x"}, Body: body}, true
}

// Covers: REQ-PAR-025
func TestFold(t *testing.T) {
	for in, want := range map[string]string{
		"k*number":          "(3*number)",
		"(k+1)*number":      "(4*number)",
		"number*sqrt(k+1)":  "(number*2)",
		"number":            "number",
		"k*2":               "6",
		"v(k)*k":            "(v(k)*3)",
		"f(number)":         "((number*2)+3)",
		"f(f(number))":      "((((number*2)+3)*2)+3)",
		"k>2 ? number : 1":  "number",
		"valif(k,number,1)": "number",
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

type defEnv struct {
	foldEnv
	defs map[string]string
}

func (e defEnv) Definition(n string) (*Node, Env, bool) {
	d, ok := e.defs[n]
	if !ok {
		return nil, nil, false
	}
	x, err := Parse(d, units.SPICE)
	return x, e, err == nil
}

// Covers: REQ-PAR-025
func TestFoldDefinitions(t *testing.T) {
	e := defEnv{foldEnv{"k": 3}, map[string]string{"c": "k*number", "d0": "number"}}
	n, _ := Parse("2*c", units.SPICE)
	if got, named := Fold(n, e); !named || got.Text() != "(2*(3*number))" {
		t.Errorf("2*c = %s", got.Text())
	}
	// Doubling definitions stop at the size limit.
	for i := 1; i < 40; i++ {
		p := "d" + strconv.Itoa(i-1)
		e.defs["d"+strconv.Itoa(i)] = p + "+" + p
	}
	n, _ = Parse("d39", units.SPICE)
	if got, named := Fold(n, e); named || got != n {
		t.Error("a definition that is too large must be kept as written")
	}
}

// Covers: REQ-PAR-025
func TestFoldHiddenCycle(t *testing.T) {
	s := NewScope(nil, true)
	for name, def := range map[string]string{"a": "n*b", "b": "a*1"} {
		x, _ := Parse(def, units.SPICE)
		s.Define(name, x)
	}
	n, _ := Parse("a", units.SPICE)
	if got, _ := Fold(n, s); got.Text() != "(n*(a*1))" {
		t.Errorf("a = %s", got.Text())
	}
}

// Covers: REQ-CMP-066
func TestClose(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"3+n", "3.003+n", true}, {"3+n", "3.1+n", false}, {"3+n", "3+k", false}, {"3+n", "3-n", false}} {
		x, _ := Parse(c.a, units.SPICE)
		y, _ := Parse(c.b, units.SPICE)
		if Close(x, y, 0.005) != c.want {
			t.Errorf("Close(%s, %s) != %v", c.a, c.b, c.want)
		}
	}
}
