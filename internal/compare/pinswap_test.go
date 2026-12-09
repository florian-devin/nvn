package compare_test

import (
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// runPinSwap compares a and b with the pin_swap items given to both sides.
func runPinSwap(t *testing.T, a, b string, items ...string) *compare.Result {
	t.Helper()
	o := compare.Defaults()
	if err := o.ApplyPreset(compare.DefaultPreset); err != nil {
		t.Fatal(err)
	}
	po := parse.DefaultOptions()
	if err := po.SetList("pin_swap", items); err != nil {
		t.Fatal(err)
	}
	na := load(t, "a.cir", a, ir.SideA, 1)
	nb := load(t, "b.cir", b, ir.SideB, 1)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1), ParseA: &po, ParseB: &po})
	if c.Fatal {
		t.Fatalf("comparison failed: %v", c.Diags.List)
	}
	return c.Classify("test")
}

// Covers: REQ-PAR-037
// A black-box cell whose drain and source (pins 1 and 3) are swapped on
// one side is a connectivity difference, unless pin_swap declares them
// permutable.
func TestPinSwapBlackBox(t *testing.T) {
	a := ".subckt top vdd g n vdds sub\nXMM3 vdd g n vdds sub PULLMOS\n.ends\n"
	b := ".subckt top vdd g n vdds sub\nXMM3 n g vdd vdds sub PULLMOS\n.ends\n"
	if r := run(t, a, b, 1); statuses(r)["conn"] != 1 {
		t.Fatalf("without pin_swap: %v", differences(r))
	}
	if r := runPinSwap(t, a, b, "PULLMOS:1/3"); len(differences(r)) > 0 || r.Summary.Topology != "matches" {
		t.Errorf("with pin_swap: %v", differences(r))
	}
	// Other pins stay distinct: swapping 1 and 2 is still a difference.
	if r := runPinSwap(t, a, b, "PULLMOS:1/2"); statuses(r)["conn"] != 1 {
		t.Errorf("pin_swap on other pins: %v", differences(r))
	}
	// A rule for another cell does not apply.
	if r := runPinSwap(t, a, b, "OTHER:1/3"); statuses(r)["conn"] != 1 {
		t.Errorf("pin_swap on another cell: %v", differences(r))
	}
}
