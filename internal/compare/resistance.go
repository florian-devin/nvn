package compare

import (
	"math"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

// ResSummary is the resistance part of the run summary
// (specs/comparison/resistance.md#reporting).
type ResSummary struct {
	// Compared is set when both sides have parasitic resistance
	// (REQ-CMP-065); otherwise Reason says why not.
	Compared bool   `json:"compared"`
	Reason   string `json:"reason,omitempty"`
	// Nets counts the paired nets with resistance on at least one side;
	// Outside those outside tolerance (unwaived).
	Nets       int     `json:"nets"`
	Outside    int     `json:"outside"`
	ResistorsA int64   `json:"resistors_a"`
	ResistorsB int64   `json:"resistors_b"`
	TotalA     float64 `json:"total_a"`
	TotalB     float64 `json:"total_b"`
}

// sideRes sums the total resistance and resistor count of a side's nets.
func sideRes(d *elab.Design) (ir.ResSum, int64) {
	var s ir.ResSum
	var n int64
	for i := range d.Nets {
		if d.Nets[i].Placeholder {
			continue
		}
		s.AddSum(d.Nets[i].Res)
		n += d.Nets[i].ResCount
	}
	return s, n
}

// resistance compares the total resistance of the paired nets of the net
// rows (specs/comparison/resistance.md#comparison).
func (c *Compare) resistance(r *Result) {
	ta, na := sideRes(c.A.Design)
	tb, nb := sideRes(c.B.Design)
	s := ResSummary{ResistorsA: na, ResistorsB: nb, TotalA: ta.Float64(), TotalB: tb.Float64()}
	switch {
	case c.Options.ParasiticResistors == "keep":
		s.Reason = "parasitic_resistors = keep"
	case na == 0 && nb == 0:
		s.Reason = "neither side has parasitic resistors"
	case na == 0:
		s.Reason = "side A has no parasitic resistors"
	case nb == 0:
		s.Reason = "side B has no parasitic resistors"
	default:
		s.Compared = true
	}
	rel, abs := c.Options.EffectiveResTolerance(), c.Options.ResAbsTolerance
	for i := range r.Nets {
		n := &r.Nets[i]
		if n.A == "" || n.B == "" || n.RCountA+n.RCountB == 0 {
			continue
		}
		s.Nets++
		if s.Compared && ResOutside(n.RTotalA, n.RTotalB, rel, abs) {
			n.ROutside = true
			s.Outside++
		}
	}
	r.Summary.Resistance = s
}

// ResOutside reports whether two total resistances differ by more than
// max(rel × max(|a|, |b|), abs).
func ResOutside(a, b, rel, abs float64) bool {
	return math.Abs(b-a) > math.Max(rel*math.Max(math.Abs(a), math.Abs(b)), abs)
}

// ResDelta is the relative change of a net's total resistance, or +Inf
// when side A has none and side B has some.
func ResDelta(a, b float64) float64 {
	switch {
	case a != 0:
		return (b - a) / math.Abs(a)
	case b != 0:
		return math.Inf(1)
	}
	return 0
}
