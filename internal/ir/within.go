package ir

import "math"

// RoundOff is the smallest relative difference between two values that is
// taken for a difference. Below it, the last binary digits only tell how a
// value was computed: 0.6u + 1.1u and 1.2u + 0.5u (REQ-CMP-056).
const RoundOff = 1e-12

// Within reports whether a and b are equal within the relative tolerance
// rel, never less than RoundOff, or the absolute tolerance abs
// (REQ-CMP-050).
func Within(a, b, rel, abs float64) bool {
	if math.IsInf(a, 0) || math.IsInf(b, 0) {
		return a == b
	}
	return math.Abs(b-a) <= math.Max(math.Max(rel, RoundOff)*math.Max(math.Abs(a), math.Abs(b)), abs)
}

// Delta is the relative change (b − a) / |a| for a ≠ 0, and 0 for values
// that only differ by their rounding.
func Delta(a, b float64) float64 {
	if Within(a, b, 0, 0) {
		return 0
	}
	return (b - a) / math.Abs(a)
}

// FloatSum adds numbers with the rounding errors carried along (Neumaier),
// so that the error does not grow with the number of terms: 100,000
// fingers of 0.1u are 10m, as one device with m = 100000.
type FloatSum struct{ sum, err float64 }

// Add adds x.
func (s *FloatSum) Add(x float64) {
	t := s.sum + x
	if math.Abs(s.sum) >= math.Abs(x) {
		s.err += (s.sum - t) + x
	} else {
		s.err += (x - t) + s.sum
	}
	s.sum = t
}

// Float64 is the value of the sum.
func (s *FloatSum) Float64() float64 {
	if v := s.sum + s.err; !math.IsNaN(v) {
		return v
	}
	return s.sum // a term or the sum is infinite
}
