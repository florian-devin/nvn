package ir

import (
	"math/rand"
	"testing"
)

// Covers: REQ-CMP-062
func TestCapSumExactAndOrderFree(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	vals := make([]float64, 5000)
	for i := range vals {
		vals[i] = r.Float64() * 1e-14
		if i%7 == 0 {
			vals[i] = -vals[i]
		}
	}
	vals = append(vals, 3e-5, -2e-5) // beyond 64 bits of 1e-24 F
	var a CapSum
	for _, v := range vals {
		a.Add(v)
	}
	// Shuffled, and summed in two halves merged afterwards.
	r.Shuffle(len(vals), func(i, j int) { vals[i], vals[j] = vals[j], vals[i] })
	var b1, b2 CapSum
	for i, v := range vals {
		if i%2 == 0 {
			b1.Add(v)
		} else {
			b2.Add(v)
		}
	}
	b1.AddSum(b2)
	if a != b1 {
		t.Fatalf("sums differ: %s vs %s", a.Units(), b1.Units())
	}
	var c CapSum
	c.Add(0.913e-15)
	c.Add(0.087e-15)
	if c.Units() != "1000000000" || c.Float64() != 1e-15 {
		t.Errorf("1f: %s %g", c.Units(), c.Float64())
	}
	var n CapSum
	n.Add(-1e-24)
	if n.Units() != "-1" || !n.Less(CapSum{}) {
		t.Errorf("negative: %s", n.Units())
	}
	var big CapSum
	big.Add(1)
	if f := big.Float64(); f < 0.999999 || f > 1.000001 {
		t.Errorf("1 F: %s", big.Units())
	}
}
