package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/server/api"
)

func dspfRun(t *testing.T, workers int) (*Session, string) {
	t.Helper()
	s := newTestSession(t, workers)
	load(t, s, "a", filepath.Join(fixtures, "schematic-vs-dspf/a/top.cir"))
	load(t, s, "b", filepath.Join(fixtures, "schematic-vs-dspf/b/buf.dspf"))
	o := s.InitialOptions()
	o.Preset = "Schematic vs post-layout"
	return s, runCompare(t, s, o)
}

func pairName(r api.CapRow) string {
	n := r.NetsA
	if n[0] == "" {
		n = r.NetsB
	}
	return n[0] + "-" + n[1]
}

// Covers: REQ-CMP-060
func TestCapsListingAndGroundMerge(t *testing.T) {
	for _, workers := range []int{1, 4} {
		s, id := dspfRun(t, workers)
		page, err := s.Caps(id, CapQuery{Facets: capFacets})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total == 0 || page.Summary.Pairs != page.Total || page.Summary.CapsB == 0 {
			t.Fatalf("page = %+v", page)
		}
		// Default sort: |Δ| descending.
		for i := 1; i < len(page.Rows); i++ {
			if page.Rows[i].AbsDelta > page.Rows[i-1].AbsDelta {
				t.Errorf("rows not sorted by |Δ|: %+v", page.Rows)
			}
		}
		if len(page.Facets["outside"]) == 0 || len(page.Facets["net"]) == 0 {
			t.Errorf("facets = %+v", page.Facets)
		}
		mid, err := s.Caps(id, CapQuery{Q: "pair:mid,vss"})
		if err != nil || mid.Total != 1 || mid.Rows[0].CB < 0.29e-15 || mid.Rows[0].CB > 0.31e-15 {
			t.Fatalf("pair:mid,vss = %+v, %v", mid, err)
		}
		rev, _ := s.Caps(id, CapQuery{Q: "pair:vss,mid"})
		if rev.Total != 1 {
			t.Errorf("pair is not unordered: %+v", rev)
		}
		big, _ := s.Caps(id, CapQuery{Q: "c.b>1f"})
		if big.Total != 1 || pairName(big.Rows[0]) != "out-vss" && pairName(big.Rows[0]) != "vss-out" {
			t.Errorf("c.b>1f = %+v", big.Rows)
		}
		bad, _ := s.Caps(id, CapQuery{Q: "c.x>1f"})
		if bad.Error == nil || !strings.Contains(bad.Error.Message, "c.a or c.b") {
			t.Errorf("c.x error = %+v", bad.Error)
		}
		// Ground merge sums every pair to vss into {net, GND}.
		g, err := s.Caps(id, CapQuery{GroundMerge: true, Limit: 1000})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range g.Rows {
			if r.Ground && r.NetsA[1] != GroundNet && r.NetsB[1] != GroundNet {
				t.Errorf("ground row not merged: %+v", r)
			}
		}
		if g.Summary.TotalB != page.Summary.TotalB {
			t.Errorf("merging changed the total: %v != %v", g.Summary.TotalB, page.Summary.TotalB)
		}
		el, err := s.CapElements(id, mid.Rows[0].ID, "b", false, ElementQuery{})
		if err != nil || len(el.Elements) != 1 || el.Elements[0].Name == "" || el.Elements[0].Line == 0 || !el.Complete {
			t.Errorf("elements = %+v, %v", el, err)
		}
		cl, _ := s.Caps(id, CapQuery{Q: "pair:out,vss"})
		el, _ = s.CapElements(id, cl.Rows[0].ID, "a", false, ElementQuery{})
		if len(el.Elements) != 1 || el.Elements[0].DeviceID < 0 {
			t.Errorf("designed capacitor not linked to its device row: %+v", el)
		}
	}
}

func TestNetsListingAndDetail(t *testing.T) {
	s, id := dspfRun(t, 2)
	page, err := s.Nets(id, NetQuery{Facets: netFacets})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total == 0 || page.Summary.Paired == 0 || page.Summary.Paired != page.Summary.Anchored+page.Summary.Auto {
		t.Fatalf("page = %+v", page)
	}
	ports, _ := s.Nets(id, NetQuery{PortsOnly: true})
	for _, r := range ports.Rows {
		if !r.Port && !r.Global {
			t.Errorf("not a port: %+v", r)
		}
	}
	mid, err := s.Nets(id, NetQuery{Q: "a.net:mid"})
	if err != nil || mid.Total != 1 || mid.Rows[0].B != "mid" {
		t.Fatalf("mid = %+v, %v", mid, err)
	}
	d, err := s.NetDetail(id, mid.Rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.DeviceCount != 4 || len(d.Devices) != 4 || d.Explanation == "" || len(d.Caps) == 0 {
		t.Errorf("detail = %+v", d)
	}
	if _, err := s.Nets(id, NetQuery{Sort: "nope"}); err == nil {
		t.Error("unknown sort key accepted")
	}
}

// Covers: REQ-CMP-065
func TestNetsResistance(t *testing.T) {
	s := newTestSession(t, 2)
	load(t, s, "a", filepath.Join(fixtures, "net-resistance/a/buf.dspf"))
	load(t, s, "b", filepath.Join(fixtures, "net-resistance/b/buf.dspf"))
	o := s.InitialOptions()
	o.Preset = "Post-layout vs post-layout"
	id := runCompare(t, s, o)
	page, err := s.Nets(id, NetQuery{Q: "routside:true"})
	if err != nil {
		t.Fatal(err)
	}
	rs := page.Summary.Resistance
	if !rs.Compared || rs.Outside != 1 || rs.Nets != 2 || rs.Tolerance != o.Tolerance || rs.AbsTolerance != 1 {
		t.Errorf("summary %+v", rs)
	}
	if page.Total != 1 || page.Rows[0].A != "mid" || page.Rows[0].RTotalA != 4.6 || page.Rows[0].RTotalB != 5.8 ||
		!page.Rows[0].ROutside || page.Rows[0].RCountB != 4 {
		t.Fatalf("rows %+v", page.Rows)
	}
	sorted, err := s.Nets(id, NetQuery{Q: "rtotal.b>1", Sort: "rdelta", Desc: true})
	if err != nil || sorted.Total != 2 || sorted.Rows[0].A != "mid" || sorted.Rows[1].A != "out" {
		t.Errorf("sorted by rdelta %+v %v", sorted.Rows, err)
	}
	// A schematic against an extraction: not compared.
	s2, id2 := dspfRun(t, 1)
	p2, err := s2.Nets(id2, NetQuery{Q: "routside:true"})
	if err != nil || p2.Total != 0 || p2.Summary.Resistance.Compared || p2.Summary.Resistance.Reason == "" {
		t.Errorf("schematic vs extraction: %+v %v", p2.Summary.Resistance, err)
	}
}

func TestSubcktsTree(t *testing.T) {
	s := newTestSession(t, 2)
	load(t, s, "a", filepath.Join(fixtures, "extra-device/a/top.cir"))
	load(t, s, "b", filepath.Join(fixtures, "extra-device/b/top.cir"))
	id := runCompare(t, s, s.InitialOptions())
	page, err := s.Subckts(id, SubcktQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Mode != "flatten" || page.Total < 3 || page.Rows[0].Path != "" || page.Rows[0].Depth != 0 {
		t.Fatalf("page = %+v", page)
	}
	all, _ := s.Subckts(id, SubcktQuery{ShowAll: true})
	top := all.Rows[0]
	if top.DevicesA != 8 || top.Children != 2 || !top.Expanded {
		t.Errorf("top = %+v", top)
	}
	if page.Rows[0].Expanded != true || page.Total != 3 {
		t.Errorf("the top row is not expanded by default: %+v", page.Rows)
	}
	collapsed, _ := s.Subckts(id, SubcktQuery{ShowAll: true, Toggled: []string{""}})
	if collapsed.Total != 1 {
		t.Errorf("collapsing the top left %d rows", collapsed.Total)
	}
	x1, _ := s.Subckts(id, SubcktQuery{Q: "path:x1"})
	if x1.Total != 1 || x1.Rows[0].Query != "path:X1" || x1.Rows[0].CellA != "nand2" {
		t.Errorf("x1 = %+v", x1.Rows)
	}
}

func TestSubcktsVirtualHierarchy(t *testing.T) {
	s := newTestSession(t, 1)
	load(t, s, "a", filepath.Join(fixtures, "schematic-vs-dspf/b/buf.dspf"))
	load(t, s, "b", filepath.Join(fixtures, "schematic-vs-dspf/a/top.cir"))
	o := s.InitialOptions()
	o.Preset = "Schematic vs post-layout"
	id := runCompare(t, s, o)
	page, err := s.Subckts(id, SubcktQuery{ShowAll: true})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range page.Rows {
		names = append(names, r.Path)
		if r.Path != "" && (!r.Virtual || r.Query == "") {
			t.Errorf("row = %+v", r)
		}
	}
	if len(page.Rows) != 3 {
		t.Errorf("virtual rows = %q", names)
	}
}

func TestSourceFind(t *testing.T) {
	s := newTestSession(t, 1)
	p, _ := filepath.Abs(filepath.Join(fixtures, "extra-device/a/top.cir"))
	load(t, s, "a", p)
	f, err := s.Find("a", p, "NAND2", 1)
	if err != nil || f.Line != 4 || f.Wrapped {
		t.Errorf("find = %+v, %v", f, err)
	}
	f, _ = s.Find("a", p, "nand2", 5)
	if f.Line <= 5 {
		t.Errorf("find from 5 = %+v", f)
	}
	f, _ = s.Find("a", p, "* a", 3)
	if f.Line != 1 || !f.Wrapped {
		t.Errorf("wrapped = %+v", f)
	}
	f, _ = s.Find("a", p, "zzz", 1)
	if f.Line != 0 {
		t.Errorf("missing = %+v", f)
	}
}

// Covers: REQ-CMP-021
func TestPerSubcktRun(t *testing.T) {
	s := newTestSession(t, 2)
	load(t, s, "a", filepath.Join(fixtures, "per-subckt/a/top.cir"))
	b := load(t, s, "b", filepath.Join(fixtures, "per-subckt/b/top.cir"))
	if b.Summary.Flat {
		t.Fatal("hierarchical side reported flat")
	}
	o := s.InitialOptions()
	o.Hierarchy = "per_subckt"
	o.Extra = []string{"cell_map = inv=inverter"}
	id := runCompare(t, s, o)
	page, err := s.Subckts(id, SubcktQuery{Facets: []string{"status"}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Mode != "per_subckt" || page.Total != 5 || page.WithDiffs != 3 {
		t.Fatalf("page = %+v", page)
	}
	byA := map[string]api.SubcktRow{}
	for _, r := range page.Rows {
		byA[r.CellA+"/"+r.CellB] = r
	}
	inv := byA["inv/inverter"]
	if inv.Status != "identical" || !inv.Mapped || inv.InstancesA != 2 || inv.Query != "(a.cell=inv OR b.cell=inverter)" {
		t.Errorf("inv = %+v", inv)
	}
	nand := byA["nand2/nand2"]
	dev, err := s.Devices(id, DeviceQuery{Q: nand.Query})
	if err != nil || dev.Total != 1 || dev.Rows[0].A.Path != "nand2.MN1" {
		t.Errorf("devices of nand2 = %+v, %v", dev, err)
	}
	if byA["spare/"].Status != "unused" || byA["spare/"].Query != "" || byA["/tie"].Status != "b-only" {
		t.Errorf("rows = %+v", page.Rows)
	}

	// A flat side refuses the mode before any job starts.
	flat := newTestSession(t, 1)
	load(t, flat, "a", filepath.Join(fixtures, "per-subckt/a/top.cir"))
	fb := load(t, flat, "b", filepath.Join(fixtures, "schematic-vs-dspf/b/buf.dspf"))
	if !fb.Summary.Flat {
		t.Fatal("DSPF side not reported flat")
	}
	if _, err := flat.Run(api.RunRequest{Options: o}); err == nil || !strings.Contains(err.Error(), "B is flat") {
		t.Errorf("run on a flat side: %v", err)
	}
}

// The views are built in parallel over fixed shards: their answers do not
// depend on the number of workers (REQ-GEN-038). The netlist is larger
// than one shard and has a virtual hierarchy.
func TestViewsSameWithAnyWorkers(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.sp")
	var b strings.Builder
	b.WriteString(".model nch nmos level=1\n")
	for i := 0; i < 20000; i++ {
		fmt.Fprintf(&b, "M%d/N%d n%d n%d n%d 0 nch w=%gu l=0.1u\n", i/300, i, i, i+1, (i*7)%20000, 1+float64(i%5)*0.1)
		fmt.Fprintf(&b, "C%d n%d n%d %gf\n", i, i, (i*13+5)%20000, 1+float64(i%3))
	}
	_ = os.WriteFile(p, []byte(b.String()), 0o600)
	answers := func(workers int) string {
		s := newTestSession(t, workers)
		load(t, s, "a", p)
		load(t, s, "b", p)
		id := runCompare(t, s, s.InitialOptions())
		var out []any
		sub, err := s.Subckts(id, SubcktQuery{ShowAll: true, Limit: 1000, Facets: []string{"status"}})
		if err != nil {
			t.Fatal(err)
		}
		nets, _ := s.Nets(id, NetQuery{Sort: "ctotal", Desc: true, Limit: 1000, Facets: netFacets})
		caps, _ := s.Caps(id, CapQuery{Sort: "pair", Limit: 1000, Facets: capFacets})
		gcaps, _ := s.Caps(id, CapQuery{Sort: "cb", Desc: true, Limit: 1000, GroundMerge: true})
		detail, _ := s.NetDetail(id, nets.Rows[3].ID)
		for _, x := range []any{&sub, &nets, &caps, &gcaps} {
			switch v := x.(type) {
			case *api.SubcktPage:
				v.ElapsedMicros = 0
			case *api.NetPage:
				v.ElapsedMicros = 0
			case *api.CapPage:
				v.ElapsedMicros = 0
			}
		}
		out = append(out, sub, nets, caps, gcaps, detail)
		if sub.Total < 60 || caps.Total < 1000 {
			t.Fatalf("too small: %d subcircuit rows, %d pairs", sub.Total, caps.Total)
		}
		js, _ := json.Marshal(out)
		return string(js)
	}
	if one, four := answers(1), answers(4); one != four {
		t.Error("views differ between 1 and 4 workers")
	}
}

// Two cell libraries without a top cell: the default options compare
// every cell with the one of the same name, flat cells included.
//
// Covers: REQ-CMP-022
func TestAllCellsRun(t *testing.T) {
	s := newTestSession(t, 2)
	a := load(t, s, "a", filepath.Join(fixtures, "all-cells/a/cells.sp"))
	load(t, s, "b", filepath.Join(fixtures, "all-cells/b/cells.sp"))
	if !a.Summary.NoTop || strings.Join(a.Summary.RootCells, ",") != "buf,nand2,old" {
		t.Fatalf("side A: no_top=%v roots=%v", a.Summary.NoTop, a.Summary.RootCells)
	}
	id := runCompare(t, s, s.InitialOptions())
	rs, err := s.RunSummary(id)
	if err != nil || !rs.Options.AllCells || rs.Options.Hierarchy != "flatten" {
		t.Fatalf("run options: %+v, %v", rs.Options, err)
	}
	page, err := s.Subckts(id, SubcktQuery{})
	if err != nil || page.Mode != "per_subckt" || page.Total != 5 {
		t.Fatalf("page = %+v, %v", page, err)
	}
	status := map[string]string{}
	for _, r := range page.Rows {
		status[r.CellA+"/"+r.CellB] = r.Status
	}
	want := map[string]string{"buf/buf": "identical", "inv/inv": "identical", "nand2/nand2": "differs", "old/": "a-only", "/tie": "b-only"}
	for k, v := range want {
		if status[k] != v {
			t.Errorf("%s: %q, want %q (rows %v)", k, status[k], v, status)
		}
	}
	// Per subcircuit chosen explicitly: flat cells are accepted too.
	o := s.InitialOptions()
	o.Hierarchy = "per_subckt"
	runCompare(t, s, o)
}
