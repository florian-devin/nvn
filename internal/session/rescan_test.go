package session

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/server/api"
)

// rescanFixture writes a schematic and a DSPF whose BL–BLB pair has n
// parasitic capacitors, some on sub-nodes and some on a node that only
// the resistor network folds into BL.
func rescanFixture(t *testing.T, n int) (string, string, float64) {
	t.Helper()
	dir := t.TempDir()
	a := filepath.Join(dir, "top.sp")
	_ = os.WriteFile(a, []byte(".subckt top BL BLB vss\nC1 BL BLB 10f\nCg BL vss 1f\n.ends\n"), 0o600)
	var b strings.Builder
	b.WriteString("*|DSPF 1.3\n*|DESIGN \"top\"\n*|DIVIDER /\n*|DELIMITER :\n.SUBCKT top BL BLB vss\n*|GROUND_NET vss\n")
	// A section the re-scan of BL–BLB never reads.
	// It is long enough for the excerpt to start from a line checkpoint.
	b.WriteString("*|NET other 1PF\nRo other other:1 1\n")
	for i := 0; i < 8000; i++ {
		fmt.Fprintf(&b, "Co%d other:1 vss 2f\n", i)
	}
	b.WriteString("*|NET BL 1PF\n*|P (BL B 0 0 0)\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "R%d BL:%d BL:%d 1\n", i, i-1, i)
	}
	b.WriteString("R0 BL BL:0 1\nRx BL:3 nx_far 2\n")
	b.WriteString("*|NET BLB 1PF\n*|P (BLB B 0 0 0)\nRB BLB BLB:1 1\n")
	sum := 0.0
	for i := 1; i <= n; i++ {
		v := float64(i) * 0.01
		node := fmt.Sprintf("BL:%d", i)
		if i%5 == 0 {
			node = "nx_far"
		}
		fmt.Fprintf(&b, "C%d %s BLB:1 %gf\n", i, node, v)
		sum += v * 1e-15
	}
	b.WriteString("Cg1 BL:2 vss 1f\n.ENDS\n")
	p := filepath.Join(dir, "top.dspf")
	_ = os.WriteFile(p, []byte(b.String()), 0o600)
	return a, p, sum
}

// Covers: REQ-CMP-061
func TestCapRescanListsEveryCapacitor(t *testing.T) {
	for _, workers := range []int{1, 4} {
		a, b, sum := rescanFixture(t, 40)
		s := newTestSession(t, workers)
		load(t, s, "a", a)
		load(t, s, "b", b)
		o := s.InitialOptions()
		o.Extra = []string{"top_contributors = 4"}
		id := runCompare(t, s, o)
		page, err := s.Caps(id, CapQuery{Q: "pair:BL,BLB"})
		if err != nil || page.Total != 1 {
			t.Fatalf("pair: %+v %v", page, err)
		}
		row := page.Rows[0]
		if row.CountB != 40 || math.Abs(row.CB-sum) > 1e-20 {
			t.Fatalf("row = %+v (sum %g)", row, sum)
		}
		el, _ := s.CapElements(id, row.ID, "b", false, ElementQuery{})
		if el.Complete || len(el.Elements) != 4 || el.Job != "" {
			t.Fatalf("before the re-scan: %+v", el)
		}
		started, err := s.Rescan(id, row.ID, "b", false)
		if err != nil {
			t.Fatal(err)
		}
		if j := s.Wait(started.Job); j.State != "done" {
			t.Fatalf("re-scan job: %+v", j)
		}
		again, _ := s.Rescan(id, row.ID, "b", false)
		if again.Job != started.Job {
			t.Error("a finished re-scan was started again")
		}
		el, err = s.CapElements(id, row.ID, "b", false, ElementQuery{Limit: 25})
		if err != nil || !el.Complete || !el.Rescanned || el.Total != 40 || len(el.Elements) != 25 {
			t.Fatalf("after the re-scan: %+v, %v", el, err)
		}
		if el.Elements[0].Name != "C40" || el.Elements[0].Line != lineOf(t, b, "C40 ") {
			t.Errorf("largest first, at its line in the side's file: %+v", el.Elements[0])
		}
		if n := rescanExcerpts.Load(); n == 0 {
			t.Error("the re-scan did not read the nets' sections only")
		}
		rest, _ := s.CapElements(id, row.ID, "b", false, ElementQuery{Offset: 25, Limit: 25})
		total := 0.0
		names := map[string]bool{}
		for _, e := range append(el.Elements, rest.Elements...) {
			total += e.Value
			names[e.Name] = true
		}
		if len(names) != 40 || math.Abs(total-sum) > 1e-20 || !names["C5"] {
			t.Errorf("listed %d capacitors, sum %g (want %g)", len(names), total, sum)
		}
		// Side A: one designed capacitor, already complete.
		started, _ = s.Rescan(id, row.ID, "a", false)
		s.Wait(started.Job)
		ea, _ := s.CapElements(id, row.ID, "a", false, ElementQuery{})
		if !ea.Complete || ea.Total != 1 || ea.Elements[0].DeviceID < 0 {
			t.Errorf("side A: %+v", ea)
		}
		// A reclassification drops the re-scans of the previous version.
		tol := 0.2
		if _, err := s.Reclassify(id, api.ClassificationPatch{Tolerance: &tol}); err != nil {
			t.Fatal(err)
		}
		if el, _ := s.CapElements(id, row.ID, "b", false, ElementQuery{}); el.Rescanned {
			t.Error("re-scan kept across a reclassification")
		}
	}
}

func TestCapRescanRefusesChangedFiles(t *testing.T) {
	a, b, _ := rescanFixture(t, 10)
	s := newTestSession(t, 1)
	load(t, s, "a", a)
	load(t, s, "b", b)
	o := s.InitialOptions()
	o.Extra = []string{"top_contributors = 4"}
	id := runCompare(t, s, o)
	page, _ := s.Caps(id, CapQuery{Q: "pair:BL,BLB"})
	_ = os.WriteFile(b, []byte("* changed\n"), 0o600)
	started, err := s.Rescan(id, page.Rows[0].ID, "b", false)
	if err != nil {
		t.Fatal(err)
	}
	j := s.Wait(started.Job)
	if j.State != "failed" || j.Error == nil || !strings.Contains(j.Error.Message, "changed since the comparison") {
		t.Errorf("job = %+v", j)
	}
	if el, _ := s.CapElements(id, page.Rows[0].ID, "b", false, ElementQuery{}); el.RescanError == "" {
		t.Errorf("elements = %+v", el)
	}
}

// Parasitics inside a cell instantiated twice land on the same flat pair:
// the re-scan lists the capacitors of both instances under their paths.
func TestCapRescanHierarchical(t *testing.T) {
	dir := t.TempDir()
	cell := ".subckt unit a b\nRa a a:1 1\nRb b b:1 1\nC1 a:1 b:1 1f\nC2 a:1 b:1 2f\nC3 a:1 b:1 3f\n.ends\n"
	top := cell + ".subckt top BL BLB\nX1 BL BLB unit\nX2 BL BLB unit\n.ends\n"
	p := filepath.Join(dir, "top.sp")
	_ = os.WriteFile(p, []byte(top), 0o600)
	for _, mode := range []string{"flatten", "per_subckt"} {
		s := newTestSession(t, 2)
		load(t, s, "a", p)
		load(t, s, "b", p)
		o := s.InitialOptions()
		o.Hierarchy = mode
		o.Extra = []string{"top_contributors = 2"}
		id := runCompare(t, s, o)
		q := "pair:BL,BLB"
		want := 6
		if mode == "per_subckt" {
			q, want = "pair:unit.a,unit.b", 3
		}
		page, err := s.Caps(id, CapQuery{Q: q})
		if err != nil || page.Total != 1 || page.Rows[0].CountA != int64(want) {
			t.Fatalf("%s: %+v %v", mode, page, err)
		}
		started, err := s.Rescan(id, page.Rows[0].ID, "a", false)
		if err != nil {
			t.Fatal(err)
		}
		if j := s.Wait(started.Job); j.State != "done" {
			t.Fatalf("%s: job %+v", mode, j)
		}
		el, _ := s.CapElements(id, page.Rows[0].ID, "a", false, ElementQuery{Sort: "name"})
		var names []string
		for _, e := range el.Elements {
			names = append(names, e.Name)
		}
		wantNames := "X1.C1 X1.C2 X1.C3 X2.C1 X2.C2 X2.C3"
		if mode == "per_subckt" {
			wantNames = "unit.C1 unit.C2 unit.C3"
		}
		if !el.Complete || strings.Join(names, " ") != wantNames {
			t.Errorf("%s: %v complete=%v", mode, names, el.Complete)
		}
	}
}

// The re-scan and the ground merge know the cells nested in another one.
func TestRescanNestedCell(t *testing.T) {
	cell := ".subckt unit a vss\nRa a a:1 1\nRb vss vss:1 1\nC1 a:1 vss:1 1f\nC2 a:1 vss:1 2f\nC3 a:1 vss:1 3f\n.ends unit\n"
	top := ".subckt wrap a vss\n" + cell + "X1 a vss unit\n.ends wrap\n.subckt top BL VSS\nX1 BL VSS wrap\nX2 BL VSS wrap\n.ends\n"
	p := filepath.Join(t.TempDir(), "top.sp")
	_ = os.WriteFile(p, []byte(top), 0o600)
	for _, x := range []struct{ mode, query, names string }{
		{"flatten", "pair:BL,VSS", "X1.X1.C1 X1.X1.C2 X1.X1.C3 X2.X1.C1 X2.X1.C2 X2.X1.C3"},
		{"per_subckt", "pair:wrap.unit.a,wrap.unit.vss", "wrap.unit.C1 wrap.unit.C2 wrap.unit.C3"},
	} {
		s := newTestSession(t, 2)
		load(t, s, "a", p)
		load(t, s, "b", p)
		o := s.InitialOptions()
		o.Hierarchy = x.mode
		o.Extra = []string{"top_contributors = 2"}
		id := runCompare(t, s, o)
		page, err := s.Caps(id, CapQuery{Q: x.query})
		if err != nil || page.Total != 1 {
			t.Fatalf("%s: %+v %v", x.mode, page, err)
		}
		started, err := s.Rescan(id, page.Rows[0].ID, "a", false)
		if err != nil {
			t.Fatal(err)
		}
		if j := s.Wait(started.Job); j.State != "done" {
			t.Fatalf("%s: job %+v", x.mode, j)
		}
		el, _ := s.CapElements(id, page.Rows[0].ID, "a", false, ElementQuery{Sort: "name"})
		var names []string
		for _, e := range el.Elements {
			names = append(names, e.Name)
		}
		if got := strings.Join(names, " "); !el.Complete || got != x.names {
			t.Errorf("%s: %v complete=%v", x.mode, got, el.Complete)
		}
	}
	isGround := groundSet(compare.Options{Hierarchy: "per_subckt", CapGroundNames: []string{"vss"}},
		map[string]bool{"wrap": true, "wrap.unit": true})
	for n, want := range map[string]bool{"wrap.vss": true, "wrap.unit.VSS": true, "wrap.unit.a": false, "wrap.x1.vss": false} {
		if isGround(n) != want {
			t.Errorf("ground %s = %v", n, !want)
		}
	}
}

// The capacitors of a conditional branch are listed for the instances that
// take it only.
// Covers: REQ-PAR-027
func TestRescanConditionalBranch(t *testing.T) {
	text := "* t\n.subckt unit a vss m=1\nC_1 a vss 1f\nR_1 a n1 1\nR_2 n1 n2 1\n.if (m==1)\nC_2 n2 vss 2f\n.else\nC_3 a vss 3f\nC_4 a vss 4f\n.endif\n.ends unit\n" +
		".subckt top BL VSS\nX1 BL VSS unit\nX2 BL VSS unit m=2\n.ends\n"
	p := filepath.Join(t.TempDir(), "top.sp")
	_ = os.WriteFile(p, []byte(text), 0o600)
	s := newTestSession(t, 2)
	load(t, s, "a", p)
	load(t, s, "b", p)
	o := s.InitialOptions()
	o.Extra = []string{"top_contributors = 1"}
	id := runCompare(t, s, o)
	page, err := s.Caps(id, CapQuery{Q: "pair:BL,VSS"})
	if err != nil || page.Total != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	started, err := s.Rescan(id, page.Rows[0].ID, "a", false)
	if err != nil {
		t.Fatal(err)
	}
	if j := s.Wait(started.Job); j.State != "done" {
		t.Fatalf("job %+v", j)
	}
	el, _ := s.CapElements(id, page.Rows[0].ID, "a", false, ElementQuery{Sort: "name"})
	var names []string
	for _, e := range el.Elements {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, " "); !el.Complete || got != "X1.C_1 X1.C_2 X2.C_1 X2.C_3 X2.C_4" {
		t.Errorf("%v complete=%v", got, el.Complete)
	}
}

// lineOf returns the 1-based line of the first line of a file starting
// with prefix.
func lineOf(t *testing.T, path, prefix string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(l, prefix) {
			return i + 1
		}
	}
	return 0
}

// A side with another file than the DSPF one (a wrapper defining
// parameters) is never re-scanned from an excerpt: the excerpt would lose
// that context.
//
// Covers: REQ-CMP-061
func TestDSPFExcerptOnlyForASingleFile(t *testing.T) {
	_, b, _ := rescanFixture(t, 4)
	nl := &ir.Netlist{
		Files: []*ir.File{{ID: 0, Path: b}, {ID: 1, Path: filepath.Join(filepath.Dir(b), "wrapper.sp")}},
		DSPF:  &ir.DSPFInfo{Nets: []ir.DSPFNet{{Name: "BL", Loc: ir.Loc{File: 0, Line: 7}}}},
	}
	keys := []map[string]bool{{"bl": true}}
	if x, err := dspfExcerpt(nl, keys); err != nil || x != nil {
		t.Fatalf("two files: excerpt %v, %v", x, err)
	}
	nl.Files = nl.Files[:1]
	x, err := dspfExcerpt(nl, keys)
	if err != nil || x == nil {
		t.Fatalf("one file: excerpt %v, %v", x, err)
	}
	x.remove()
}
