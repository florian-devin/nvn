package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/server/api"
)

func TestPreludeText(t *testing.T) {
	got := preludeText("number = 1\n\n.param w0=1u", "* B only\nnumber=2 k=3", false)
	want := "* nvn: Parameters of the Load screen\n.param number = 1\n.param w0=1u\n* B only\n.param number=2 k=3\n"
	if got != want {
		t.Errorf("prelude:\n%q\nwant\n%q", got, want)
	}
	if preludeText("  \n", "", false) != "" {
		t.Error("empty text gives a prelude")
	}
	// A side forced to Spectre gets Spectre statements.
	if got := preludeText("number = 1", "", true); got != "// nvn: Parameters of the Load screen\nparameters number = 1\n" {
		t.Errorf("Spectre prelude: %q", got)
	}
}

// Parameters typed on the Load screen are read before the netlist: for
// both sides, then for one side (which wins); a definition in the netlist
// itself still wins over them.
//
// Covers: REQ-IN-013
func TestPreludeDefinesParameters(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := write("a.sp", ".subckt top a b c\nC1 a b 1p*number\nC2 b c 1p*fixed\nM1 a b c c nch w=1u l=0.1u\n.ends\n")
	b := write("b.sp", ".param fixed=5\n.subckt top a b c\nC1 a b 2p*number\nC2 b c 1p*fixed\nM1 a b c c nch w=1u l=0.1u\n.ends\n")
	s := newTestSession(t, 2)
	load(t, s, "a", a)
	load(t, s, "b", b)
	warnings := func(letter string) int {
		page, err := s.Diagnostics(letter, 0, 1000, "")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, d := range page.Rows {
			if d.Code == "EXPR-W-UNDEFINED" {
				n++
			}
		}
		return n
	}
	if warnings("a") == 0 {
		t.Fatal("no warning for the undefined parameters")
	}
	started, err := s.SetPrelude(api.PreludeRequest{Text: "number = 1\nfixed = 1"})
	if err != nil || len(started.Jobs) != 2 {
		t.Fatalf("SetPrelude: %+v, %v", started, err)
	}
	for _, j := range started.Jobs {
		if st := s.Wait(j); st.State != "done" {
			t.Fatalf("job %s: %+v", j, st)
		}
	}
	if w := warnings("a") + warnings("b"); w != 0 {
		t.Errorf("%d undefined parameters left", w)
	}
	if s.Prelude() != "number = 1\nfixed = 1" || !strings.Contains(strings.Join(s.Sides().A.Summary.EntryFiles, ","), "a.sp") ||
		len(s.Sides().A.Summary.EntryFiles) != 1 {
		t.Errorf("entry files: %v", s.Sides().A.Summary.EntryFiles)
	}
	// Side B alone: number = 3 (its own text wins over the common one).
	p := "number = 3"
	job, err := s.Patch("b", api.SidePatch{Prelude: &p})
	if err != nil || job == "" {
		t.Fatalf("patch: %q, %v", job, err)
	}
	s.Wait(job)
	id := runCompare(t, s, s.InitialOptions())
	page, err := s.Devices(id, DeviceQuery{Q: "type:cap"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range page.Rows {
		got[r.A.Path] = r.Summary
	}
	// C1: 1p × 1 against 2p × 3. C2: fixed is 1 on A (Parameters) and 5 on
	// B (the netlist's own .param wins over the Parameters).
	if got["C1"] != "c 1p → 6p F" || got["C2"] != "c 1p → 5p F" {
		t.Errorf("rows: %v", got)
	}
}

// The prelude file is written once per text, is not counted in the side
// summary, never makes a side out of no netlist, and is removed with the
// session when nvn has no private temporary directory.
//
// Covers: REQ-IN-013
func TestPreludeFiles(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.sp")
	if err := os.WriteFile(a, []byte(".subckt top a b\nC1 a b '1p*number'\n.ends\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(Config{})
	sum := load(t, s, "a", a).Summary
	files, size := sum.Files, sum.Size
	started, err := s.SetPrelude(api.PreludeRequest{Text: "number = 1"})
	if err != nil {
		t.Fatal(err)
	}
	s.Wait(started.Jobs[0])
	sd := s.sides[0]
	first := sd.preludePath
	if first == "" || s.Sides().A.Summary.Files != files || s.Sides().A.Summary.Size != size {
		t.Fatalf("prelude %q, summary files %d size %d (want %d, %d)", first, s.Sides().A.Summary.Files, s.Sides().A.Summary.Size, files, size)
	}
	// Reading the side again with the same text reuses the file.
	s.mu.Lock()
	p, err := s.writePrelude(sd)
	s.mu.Unlock()
	if err != nil || p != first {
		t.Errorf("same text: %q, want %q (%v)", p, first, err)
	}
	// A folder without netlist is still an error, Parameters or not.
	empty := t.TempDir()
	if job, err := s.Load("b", api.LoadRequest{Paths: []string{empty}}); err == nil {
		if st := s.Wait(job); st.State != "failed" {
			t.Errorf("empty folder with Parameters: %+v", st)
		}
	}
	pd := s.preludeDir
	s.Close()
	if _, err := os.Stat(pd); pd == "" || !os.IsNotExist(err) {
		t.Errorf("prelude directory %q left after Close (%v)", pd, err)
	}
}
