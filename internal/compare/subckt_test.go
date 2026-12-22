package compare_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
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

// nested has two cells inner with other contents, each nested in its own
// cell, and a top-level one.
const nested = `* nested
.subckt inner x y
R1 x y 7
.ends inner
.subckt outer a b w=5
.subckt inner x y
R1 x y 42
R2 x y 'w'
.ends inner
X1 a b inner
.ends outer
.subckt other a b
.subckt inner x y
C1 x y 1f
.ends inner
X1 a b inner
X2 a b inner
.ends other
.subckt top p q
X1 p q outer
X2 p q outer w=6
X3 p q other
X4 p q inner
.ends top
`

func cellStatuses(r *compare.Result) map[string]string {
	out := map[string]string{}
	for _, c := range r.Cells {
		out[c.CellA+"/"+c.CellB] = c.Status
	}
	return out
}

func wantCells(t *testing.T, r *compare.Result, want map[string]string) {
	t.Helper()
	if got := cellStatuses(r); !maps.Equal(got, want) {
		t.Errorf("cells = %v, want %v", got, want)
	}
}

// changedDevices lists the devices that differ.
func changedDevices(r *compare.Result) string {
	var out []string
	for _, d := range r.Devices {
		if d.Status == "identical" {
			continue
		}
		s := d.A
		if s == nil {
			s = d.B
		}
		out = append(out, d.Status+" "+s.Path)
	}
	return strings.Join(out, ", ")
}

// The content of a definition nested in another cell is compared as a
// cell of its own, named after the cells around it.
//
// Covers: REQ-CMP-021
func TestPerSubcktNestedDefinitions(t *testing.T) {
	for _, w := range []int{1, 4} {
		r := run(t, nested, nested, w, "hierarchy=per_subckt")
		if r.Summary.Differences != 0 {
			t.Fatalf("self comparison: %s", changedDevices(r))
		}
		count := map[string]int64{"top": 1, "outer": 2, "outer.inner": 2, "other": 1, "other.inner": 2, "inner": 1}
		if len(r.Cells) != len(count) {
			t.Fatalf("cells = %+v", r.Cells)
		}
		for _, c := range r.Cells {
			if c.InstancesA != count[c.CellA] || c.InstancesB != count[c.CellA] {
				t.Errorf("cell = %+v", c)
			}
		}
		r = run(t, nested, strings.ReplaceAll(nested, "R1 x y 42", "R1 x y 99"), w, "hierarchy=per_subckt")
		if got := changedDevices(r); got != "mismatch outer.inner.R1" {
			t.Errorf("differences: %s", got)
		}
		wantCells(t, r, map[string]string{"top/top": "identical", "outer/outer": "identical", "outer.inner/outer.inner": "differs",
			"other/other": "identical", "other.inner/other.inner": "identical", "inner/inner": "identical"})
	}
}

// A nested definition reads the defaults of the cell around it.
func TestPerSubcktNestedParameters(t *testing.T) {
	r := run(t, nested, strings.ReplaceAll(nested, "a b w=5", "a b w=8"), 1, "hierarchy=per_subckt")
	if got := changedDevices(r); got != "mismatch outer.inner.R2" {
		t.Errorf("differences: %s", got)
	}
}

// A top cell whose only cell is nested in it is not flat.
func TestPerSubcktNestedOnly(t *testing.T) {
	a := ".subckt top p q\n.subckt inner x y\nR1 x y 42\n.ends inner\nX1 p q inner\n.ends top\n"
	r := run(t, a, strings.ReplaceAll(a, "42", "99"), 1, "hierarchy=per_subckt")
	if got := changedDevices(r); got != "mismatch top.inner.R1" {
		t.Errorf("differences: %s, %v", got, r.Diagnostics)
	}
}

// Nested definitions follow the pair of the cell around them, and
// cell_map names them by path.
func TestPerSubcktNestedCellMap(t *testing.T) {
	b := strings.NewReplacer(".subckt outer ", ".subckt shell ", ".ends outer", ".ends shell", "p q outer", "p q shell").Replace(nested)
	r := run(t, nested, b, 1, "hierarchy=per_subckt", "cell_map=outer=shell")
	if got := changedDevices(r); got != "" {
		t.Errorf("renamed parent: %s", got)
	}
	if got := cellStatuses(r)["outer.inner/shell.inner"]; got != "identical" {
		t.Errorf("cells = %v", cellStatuses(r))
	}
	// Only the inner of outer is renamed: the others keep their name.
	i := strings.Index(nested, ".subckt outer")
	j := strings.Index(nested, ".ends outer")
	b = nested[:i] + strings.NewReplacer("inner x y", "core u v", ".ends inner", ".ends core", "a b inner", "a b core",
		"R1 x y", "R1 u v", "R2 x y", "R2 u v").Replace(nested[i:j]) + nested[j:]
	r = run(t, nested, b, 1, "hierarchy=per_subckt", "cell_map=outer.inner=outer.core")
	if got := changedDevices(r); got != "" {
		t.Errorf("renamed nested cell: %s", got)
	}
	// Without cell_map they are different cells.
	r = run(t, nested, b, 1, "hierarchy=per_subckt")
	got := cellStatuses(r)
	if got["outer.inner/"] != "a-only" || got["/outer.core"] != "b-only" || got["inner/inner"] != "identical" {
		t.Errorf("cells = %v", got)
	}
	// device_map entries go to the innermost cell they name.
	b = strings.ReplaceAll(nested, "R1 x y 42\nR2 x y 'w'", "R1 x y 'w'\nR2 x y 42")
	r = run(t, nested, b, 1, "hierarchy=per_subckt", "device_map=outer.inner.R1=outer.inner.R2,outer.inner.R2=outer.inner.R1")
	if got := changedDevices(r); got != "" || hasDiag(r, "CMP-W-DEVICE-MAP") {
		t.Errorf("device_map: %s %v", got, r.Diagnostics)
	}
}

// Without a top cell, nested definitions are compared too, used or not.
//
// Covers: REQ-CMP-022
func TestAllCellsNestedDefinitions(t *testing.T) {
	a := ".subckt u a b\n.subckt used x y\nR1 x y 1\n.ends used\n.subckt spare x y\nR1 x y 2\n.ends spare\nX1 a b used\n.ends u\n" +
		".subckt v a b\nR1 a b 3\n.ends v\n"
	b := strings.ReplaceAll(strings.ReplaceAll(a, "R1 x y 1", "R1 x y 10"), "R1 x y 2", "R1 x y 20")
	r := run(t, a, b, 2)
	wantCells(t, r, map[string]string{"u/u": "identical", "u.used/u.used": "differs", "u.spare/u.spare": "differs", "v/v": "identical"})
}

// Two instances that refer to cells not paired with each other differ,
// even when nothing in these cells makes a device row.
func TestPerSubcktNestedAgainstTopLevel(t *testing.T) {
	inner := func(body string) string { return ".subckt inner x y\n" + body + ".ends inner\n" }
	outer := func(in string) string { return ".subckt outer a b\n" + in + "X1 a b inner\nR9 a b 1\n.ends outer\n" }
	top := ".subckt top p q\nX1 p q outer\n.ends top\n"
	para := func(c string) string { return inner("Ra x x:1 1\nRb y y:1 1\nC1 x:1 y:1 " + c + "\n") }
	useBoth := ".subckt top p q\nX1 p q outer\nX2 p q inner\n.ends top\n"
	same := inner("R1 x y 7\n")
	for _, c := range []struct{ name, a, b string }{
		{"parasitics", outer(para("1p")) + top, para("9p") + outer("") + top},
		{"source", outer(inner("V1 x y 1\n")) + same + useBoth, same + outer("") + useBoth},
		{"empty", same + outer("") + useBoth, same + outer(inner("")) + useBoth},
	} {
		for _, x := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			r := run(t, "* t\n"+x[0], "* t\n"+x[1], 2, "hierarchy=per_subckt")
			if r.Summary.Differences == 0 || !strings.Contains(changedDevices(r), "outer.X1") {
				t.Errorf("%s: differences: %q", c.name, changedDevices(r))
			}
		}
	}
	// cell_map pairs them.
	r := run(t, "* t\n"+outer(same)+top, "* t\n"+same+outer("")+top, 1, "hierarchy=per_subckt", "cell_map=outer.inner=inner")
	if got := changedDevices(r); got != "" {
		t.Errorf("cell_map: %s", got)
	}
	// An empty cell nested in a renamed cell is the same black box.
	a := "* t\n" + outer(inner("")) + top
	r = run(t, a, strings.ReplaceAll(a, "outer", "shell"), 1, "hierarchy=per_subckt", "cell_map=outer=shell")
	if got := changedDevices(r); got != "" {
		t.Errorf("renamed parent: %s", got)
	}
}

// A cell on one side only that holds parasitics and no device counts as a
// difference, nested or not, also when the other side has an empty cell of
// that name.
func TestPerSubcktParasiticOnlyCell(t *testing.T) {
	cell := func(name, body string) string { return ".subckt " + name + " x y\n" + body + ".ends\n" }
	const para = "Ra x x:1 1\nRb y y:1 1\nC1 x:1 y:1 1p\n"
	rest := cell("v", "R1 x y 5\n") + cell("w", "R1 x y 6\n")
	top := ".subckt top p q\nX1 p q u\nX2 p q v\n.ends\n"
	nest := func(body string) string {
		return ".subckt u x y\n" + cell("in", body) + "X1 x y in\n.ends\n"
	}
	const per = "hierarchy=per_subckt"
	for _, c := range []struct {
		name, a, b, cell string
		set              []string
		want             int
	}{
		{"absent", cell("u", para) + rest, rest, "u", nil, 1},
		{"empty", cell("u", para) + rest + top, cell("u", "") + rest + top, "u", []string{per}, 1},
		{"nested", nest(para) + rest + top, nest("") + rest + top, "u.in", []string{per}, 1},
		{"devices", cell("u", para+"R5 x y 3\n") + rest, rest, "u", []string{"exclude=type:cap"}, 1},
		{"excluded", cell("u", para+"D5 x y dd\n") + rest, rest, "u", []string{"exclude=type:diode"}, 0},
		{"source", cell("u", "V1 x y 1\n") + rest, rest, "u", nil, 0},
	} {
		for k, x := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			r := run(t, "* t\n"+x[0], "* t\n"+x[1], 2, c.set...)
			topo := map[bool]string{true: "differs", false: "matches"}[c.want > 0]
			if r.Summary.Differences != c.want || r.Summary.Topology != topo {
				t.Errorf("%s: %d differences, topology %s", c.name, r.Summary.Differences, r.Summary.Topology)
			}
			r.Recount()
			if r.Summary.Differences != c.want || r.Summary.Topology != topo {
				t.Errorf("%s: after Recount: %d differences, topology %s", c.name, r.Summary.Differences, r.Summary.Topology)
			}
			for _, row := range r.Cells {
				if name := []string{row.CellA, row.CellB}[k]; name == c.cell && (row.Differences != c.want ||
					row.Status != []string{"a-only", "b-only"}[k]) {
					t.Errorf("%s: row %+v", c.name, row)
				}
			}
		}
	}
}

// blackbox_cells selects one nested cell by its path, and every cell of a
// name by the name.
func TestPerSubcktBlackboxPath(t *testing.T) {
	src := func(r string) string {
		return "* t\n.subckt u x y\n.subckt in x y\nR1 x y " + r + "\n.ends\nX1 x y in\n.ends\n" +
			".subckt z x y\n.subckt in x y\nR1 x y " + r + "\n.ends\nX1 x y in\n.ends\n" +
			".subckt top p q\nX1 p q u\nX2 p q z\n.ends\n"
	}
	for glob, want := range map[string]string{"U.in": "mismatch z.in.R1", "in": "", "*.in": "", "none": "mismatch u.in.R1, mismatch z.in.R1"} {
		po := parse.DefaultOptions()
		po.BlackboxCells = []string{glob}
		var nls [2]*ir.Netlist
		for i, r := range []string{"1", "2"} {
			x := po
			x.Side = []ir.Side{ir.SideA, ir.SideB}[i]
			p := filepath.Join(t.TempDir(), "t.cir")
			if err := os.WriteFile(p, []byte(src(r)), 0o600); err != nil {
				t.Fatal(err)
			}
			x.Entries = []string{p}
			nls[i] = parse.Load(x)
		}
		o := compare.Defaults()
		_ = o.ApplyPreset(compare.DefaultPreset)
		o.Hierarchy = "per_subckt"
		r := compare.Run(nls[0], nls[1], o, compare.Env{Pool: parallel.New(1), ParseA: &po, ParseB: &po}).Classify("test")
		if got := changedDevices(r); got != want {
			t.Errorf("%s: %q, want %q", glob, got, want)
		}
	}
}
