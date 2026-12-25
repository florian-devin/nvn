package ir

import (
	"math"
	"testing"
)

// Covers: REQ-CMP-050, REQ-CMP-056
func TestWithin(t *testing.T) {
	// Computed at run time: constants would be added exactly.
	add := func(a, b float64) float64 { return a + b }
	x, y := add(0.6e-6, 1.1e-6), add(1.2e-6, 0.5e-6)
	if x == y {
		t.Fatal("the two sums are the same number: the case shows nothing")
	}
	inf := math.Inf(1)
	for _, c := range []struct {
		a, b, rel, abs float64
		want           bool
	}{
		{x, y, 0, 0, true},
		{-x, -y, 0, 0, true},
		{0, 0, 0, 0, true},
		{1, 1 + 1e-11, 0, 0, false},
		{1.7e-6, 1.700001e-6, 0, 0, false},
		{0, 1e-30, 0, 0, false},
		{1, -1, 0, 0, false},
		{0, 1e-18, 0, 2e-18, true},
		{100, 100.4, 0.005, 0, true},
		{100, 101, 0.005, 0, false},
		{inf, inf, 0, 0, true},
		{inf, 1, 0.5, 0, false},
		{inf, -inf, 0, 0, false},
	} {
		if got := Within(c.a, c.b, c.rel, c.abs); got != c.want {
			t.Errorf("Within(%g, %g, %g, %g) = %v", c.a, c.b, c.rel, c.abs, got)
		}
		if got := Within(c.b, c.a, c.rel, c.abs); got != c.want {
			t.Errorf("Within(%g, %g, %g, %g) = %v", c.b, c.a, c.rel, c.abs, got)
		}
	}
	if d := Delta(x, y); d != 0 {
		t.Errorf("Delta of a rounding = %g", d)
	}
	if d := Delta(-2, -1); d != 0.5 {
		t.Errorf("Delta(-2, -1) = %g", d)
	}
}

// Covers: REQ-CMP-056
func TestFloatSum(t *testing.T) {
	const n = 1_000_000
	plain := 0.0
	var s FloatSum
	for range n {
		plain += 0.1e-6
		s.Add(0.1e-6)
	}
	if Within(plain, 0.1, 0, 0) {
		t.Error("a plain sum is precise enough: the case shows nothing")
	}
	if !Within(s.Float64(), 0.1, 0, 0) {
		t.Errorf("sum = %.17g", s.Float64())
	}
	s.Add(math.Inf(1))
	if !math.IsInf(s.Float64(), 1) {
		t.Errorf("sum with an infinite term = %g", s.Float64())
	}
}
