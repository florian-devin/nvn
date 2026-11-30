package compare_test

import (
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

const hier = `* hierarchical
.model nch nmos level=1
.model pch pmos level=1
.subckt inv a y vdd vss
MP y a vdd vdd pch w=1u l=0.1u
MN y a vss vss nch w=0.5u l=0.1u
.ends
.subckt buf a y vdd vss
X1 a m vdd vss inv
X2 m y vdd vss inv
.ends
.subckt top in out vdd vss
X1 in m vdd vss buf
X2 m out vdd vss buf
C1 out vss 1f
.ends
`

// Covers: REQ-CMP-021
func TestPerSubcktSelfIdentical(t *testing.T) {
	for _, w := range []int{1, 4} {
		r := run(t, hier, hier, w, "hierarchy=per_subckt")
		if r.Summary.Differences != 0 || r.Summary.Topology != "matches" {
			t.Fatalf("self comparison: %+v", r.Summary)
		}
		if len(r.Cells) != 3 {
			t.Fatalf("cells = %+v", r.Cells)
		}
		want := map[string]int64{"top": 1, "buf": 2, "inv": 4}
		for _, c := range r.Cells {
			if c.Status != "identical" || c.InstancesA != want[c.CellA] || c.InstancesB != want[c.CellB] {
				t.Errorf("cell = %+v", c)
			}
		}
		// Each cell is compared once: inv has 2 devices, not 8.
		if r.Summary.Devices.DevicesA != 2+2+3 {
			t.Errorf("devices = %d", r.Summary.Devices.DevicesA)
		}
	}
}

// Covers: REQ-CMP-021
func TestPerSubcktRefusesFlatSide(t *testing.T) {
	o := compare.Defaults()
	_ = o.ApplyPreset(compare.DefaultPreset)
	o.Hierarchy = "per_subckt"
	flat := ".subckt top a y vdd vss\nMN y a vss vss nch w=1u l=0.1u\n.ends\n"
	na := load(t, "a.cir", hier, ir.SideA, 1)
	nb := load(t, "b.cir", flat, ir.SideB, 1)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1)})
	r := c.Classify("test")
	if !c.Fatal || !hasDiag(r, "CMP-E-FLAT") {
		t.Fatalf("flat side accepted: %+v", c.Diags.List)
	}
}

func TestPerSubcktCaseInsensitiveCells(t *testing.T) {
	upper := `.model nch nmos level=1
.model pch pmos level=1
.SUBCKT INV A Y VDD VSS
MN Y A VSS VSS nch w=0.5u l=0.1u
MP Y A VDD VDD pch w=1u l=0.1u
.ENDS
.subckt BUF a y vdd vss
X1 a m vdd vss INV
X2 m y vdd vss INV
.ends
.subckt top in out vdd vss
X1 in m vdd vss buf
X2 m out vdd vss buf
C1 out vss 1f
.ends
`
	r := run(t, hier, upper, 2, "hierarchy=per_subckt")
	if r.Summary.Differences != 0 {
		t.Fatalf("differences: %+v", r.Summary.Devices.ByStatus)
	}
}

// Cells paired through cell_map under names that differ in case, with
// case-sensitive names: the parent's black boxes still match.
func TestPerSubcktCellMapCaseSensitive(t *testing.T) {
	b := strings.ReplaceAll(strings.ReplaceAll(hier, ".subckt inv ", ".subckt INVERTER "), " inv\n", " INVERTER\n")
	r := run(t, hier, b, 1, "hierarchy=per_subckt", "name_case=sensitive", "cell_map=inv=INVERTER")
	if r.Summary.Differences != 0 {
		var rows []string
		for _, d := range r.Devices {
			if d.Status != "identical" {
				rows = append(rows, d.Status+" "+d.Summary)
			}
		}
		t.Fatalf("differences: %v", rows)
	}
}
