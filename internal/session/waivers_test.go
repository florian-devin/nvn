package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/server/api"
)

// Covers: REQ-CMP-070, REQ-CMP-071
func TestMarkExpectedAndWaiverPanel(t *testing.T) {
	s := newTestSession(t, 2)
	dir := t.TempDir()
	s.cfg.WaiversDir = filepath.Join(dir, "waivers")
	load(t, s, "a", filepath.Join(fixtures, "param-tolerance/a/top.cir"))
	load(t, s, "b", filepath.Join(fixtures, "param-tolerance/b/top.cir"))
	id := runCompare(t, s, Presets()[0].Options)

	list, err := s.Waivers("")
	want := filepath.Join(dir, "waivers", "top-vs-top.toml")
	if err != nil || list.File != want || !list.Default || list.Exists || len(list.Waivers) != 0 {
		t.Fatalf("empty list: %+v %v", list, err)
	}
	before, _ := s.RunSummary(id)
	page, _ := s.Devices(id, DeviceQuery{Q: "name:M1"})
	if len(page.Rows) != 1 || page.Rows[0].Status != "mismatch" {
		t.Fatalf("M1 rows %+v", page.Rows)
	}
	m1 := page.Rows[0].ID
	list, err = s.MarkExpected(api.MarkExpectedRequest{Run: id, Row: m1, Reason: "upsized"})
	if err != nil {
		t.Fatal(err)
	}
	if !list.Exists || len(list.Waivers) != 1 || list.Counts["applied"] != 1 {
		t.Fatalf("after mark: %+v", list)
	}
	w := list.Waivers[0]
	if w.ID != "w-0001" || w.Param != "w" || w.Expect.A != "420n" || w.Expect.B != "450n" || w.Status != "applied" || w.Reason != "upsized" {
		t.Errorf("waiver %+v", w)
	}
	after, _ := s.RunSummary(id)
	if after.Differences != before.Differences-1 || after.ByStatus["waived"] != 1 || after.Version <= before.Version || after.Waivers["applied"] != 1 {
		t.Errorf("summary before %+v after %+v", before, after)
	}
	detail, _ := s.DeviceDetail(id, m1)
	if detail.Row.Status != "waived" || !detail.Row.Waived || strings.Join(detail.WaivedBy, ",") != "w-0001" {
		t.Errorf("detail %+v", detail.Row)
	}
	if _, err := s.MarkExpected(api.MarkExpectedRequest{Run: id, Row: m1}); err == nil {
		t.Error("marked twice")
	}
	// The waiver is kept by a new run (re-run keeps it applied).
	id2 := runCompare(t, s, Presets()[0].Options)
	if sum, _ := s.RunSummary(id2); sum.ByStatus["waived"] != 1 {
		t.Errorf("new run: %+v", sum.ByStatus)
	}
	if list, err = s.SetWaiverReason("w-0001", api.WaiverPatch{Reason: " checked "}); err != nil || list.Waivers[0].Reason != "checked" {
		t.Errorf("reason: %+v %v", list, err)
	}
	// Another file with a value lock that no longer holds: stale.
	other := filepath.Join(dir, "other.toml")
	if err := os.WriteFile(other, []byte("version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"device\", a = \"M1\" }\nparam = \"w\"\nexpect = { a = \"400n\", b = \"450n\" }\nreason = \"old\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err = s.SetWaiversFile(api.WaiverFileRequest{Path: other})
	if err != nil || list.File != other || list.Default || list.Waivers[0].Status != "stale" {
		t.Errorf("other file: %+v %v", list, err)
	}
	if sum, _ := s.RunSummary(id2); sum.ByStatus["waived"] != 0 || sum.Differences != before.Differences {
		t.Errorf("stale waiver applied: %+v", sum)
	}
	if _, err := s.SetWaiversFile(api.WaiverFileRequest{Path: "relative.toml"}); err == nil {
		t.Error("relative path accepted")
	}
	// Back to the default file; delete the waiver.
	if list, err = s.SetWaiversFile(api.WaiverFileRequest{}); err != nil || list.File != want {
		t.Fatalf("default again: %+v %v", list, err)
	}
	if list, err = s.DeleteWaiver("w-0001"); err != nil || len(list.Waivers) != 0 {
		t.Errorf("delete: %+v %v", list, err)
	}
	if _, err := s.DeleteWaiver("w-0001"); err == nil {
		t.Error("deleted twice")
	}
	if sum, _ := s.RunSummary(id2); sum.Differences != before.Differences {
		t.Errorf("after delete: %+v", sum)
	}
}
