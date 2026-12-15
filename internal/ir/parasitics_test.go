package ir

import (
	"encoding/json"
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

// Covers: REQ-CMP-064
func TestResSum(t *testing.T) {
	var s ResSum
	for i := 0; i < 10; i++ {
		s.Add(0.1)
	}
	if s.Units() != "1000000000" || s.Float64() != 1 {
		t.Errorf("10 × 0.1 Ω = %s units, %g Ω", s.Units(), s.Float64())
	}
	var big ResSum
	big.Add(1e12) // beyond 2⁶² units
	big.AddSum(ResUnits(-1e12))
	if !big.IsZero() {
		t.Errorf("1 TΩ − 1 TΩ = %s", big.Units())
	}
	b, err := json.Marshal(s)
	if err != nil || string(b) != `{"ohm":1,"units_1e-9":"1000000000"}` {
		t.Errorf("JSON %s %v", b, err)
	}
}
