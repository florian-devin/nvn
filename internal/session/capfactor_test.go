package session

import (
	"os"
	"path/filepath"
	"testing"
)

// Covers: REQ-CMP-066
//
// Multiples of an undefined name have their own rows: the ground merge
// sums them per factor, they stay out of the totals, and the re-scan
// lists the capacitors of the row's factor only.
func TestCapsCommonFactor(t *testing.T) {
	dir := t.TempDir()
	write := func(name, k string) string {
		p := filepath.Join(dir, name)
		text := "* " + name + "\n.subckt top a vss gnd\nC1 a vss '" + k + "*number'\nC2 a gnd '1*number'\nC3 a vss 1p\nC4 a vss '2*other'\n.ends\n"
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	s := newTestSession(t, 2)
	load(t, s, "a", write("a.cir", "3"))
	load(t, s, "b", write("b.cir", "5"))
	id := runCompare(t, s, s.InitialOptions())
	page, err := s.Caps(id, CapQuery{Q: "factor:number", GroundMerge: true})
	if err != nil || page.Total != 1 {
		t.Fatalf("factor:number = %+v, %v", page.Rows, err)
	}
	r := page.Rows[0]
	if r.CA != 4 || r.CB != 6 || r.Delta != 0.5 || !r.Outside || r.Factor != "number" || r.CountA != 2 {
		t.Errorf("row = %+v", r)
	}
	if page.Summary.TotalA != 1e-12 || page.Summary.CapsA != 4 {
		t.Errorf("summary = %+v", page.Summary)
	}
	// Farads come first whatever the size of the multiples.
	all, err := s.Caps(id, CapQuery{})
	if err != nil || len(all.Rows) < 3 || all.Rows[0].Factor != "" {
		t.Errorf("rows = %+v, %v", all.Rows, err)
	}
	started, err := s.Rescan(id, r.ID, "b", true)
	if err != nil {
		t.Fatal(err)
	}
	if j := s.Wait(started.Job); j.State != "done" {
		t.Fatalf("re-scan: %+v", j)
	}
	el, err := s.CapElements(id, r.ID, "b", true, ElementQuery{})
	if err != nil || !el.Rescanned || !el.Complete || len(el.Elements) != 2 || el.Elements[0].Value != 5 || el.Elements[1].Value != 1 {
		t.Errorf("elements = %+v, %v", el, err)
	}
}
