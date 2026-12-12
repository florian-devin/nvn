package compare_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// Covers: REQ-GEN-040
//
// Every netlist of the open-source corpus that has a top cell compares
// with itself without difference (model libraries have none).
func TestCorpusSelfCompare(t *testing.T) {
	var files []string
	_ = filepath.WalkDir("../../testdata/external", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		switch filepath.Ext(p) {
		case ".spice", ".sp", ".cir", ".cdl", ".scs", ".spi":
			files = append(files, p)
		}
		return nil
	})
	if len(files) < 10 {
		t.Fatalf("only %d corpus files", len(files))
	}
	pool := parallel.New(2)
	for _, f := range files {
		load := func(side ir.Side) *ir.Netlist {
			po := parse.DefaultOptions()
			po.Side, po.Entries, po.Pool = side, []string{f}, pool
			return parse.Load(po)
		}
		o := compare.Defaults()
		_ = o.ApplyPreset(compare.DefaultPreset)
		c := compare.Run(load(ir.SideA), load(ir.SideB), o, compare.Env{Pool: pool})
		if c.Fatal {
			if c.A.Design != nil && strings.Contains(codes(c.A.Design.Diags.List), "ELAB-E-NO-TOP") {
				continue
			}
			t.Errorf("%s: fatal", f)
			continue
		}
		r := c.Classify("t")
		if r.Summary.Differences != 0 || r.Summary.Topology != "matches" || r.Summary.Devices.Total == 0 {
			t.Errorf("%s: %d differences, topology %s, %d devices", f, r.Summary.Differences, r.Summary.Topology, r.Summary.Devices.Total)
		}
	}
}

func codes(ds []ir.Diagnostic) string {
	var s []string
	for _, d := range ds {
		s = append(s, d.Code)
	}
	return strings.Join(s, " ")
}

// Covers: REQ-CMP-080, REQ-CMP-089
//
// The model libraries of the corpus compare with themselves in library
// mode without difference; their missing includes are reported.
func TestCorpusLibrarySelfCompare(t *testing.T) {
	pool := parallel.New(2)
	for _, f := range []string{"skywater-sky130-fd-pr/sky130.lib.spice", "ihp-open-pdk/cornerMOSlv.lib"} {
		path := filepath.Join("../../testdata/external", f)
		load := func(side ir.Side) *parse.Library {
			po := parse.DefaultOptions()
			po.Side, po.Entries, po.Pool = side, []string{path}, pool
			return parse.LoadLibrary(po)
		}
		a, b := load(ir.SideA), load(ir.SideB)
		if m := compare.ChooseMode(a, b); !m.Libraries {
			t.Errorf("%s: not compared as libraries: %s", f, m.Reason)
		}
		o := compare.Defaults()
		_ = o.ApplyPreset(compare.DefaultPreset)
		r := compare.RunLibraries(a, b, o, pool).Classify("t")
		s := r.Library.Summary
		if s.Differences != 0 || r.Summary.Topology != "matches" || s.Sections.Identical < 9 {
			t.Errorf("%s: %+v", f, s)
		}
		if !strings.Contains(codes(r.Diagnostics), "INC-E-NOT-FOUND") {
			t.Errorf("%s: missing includes not reported: %s", f, codes(r.Diagnostics))
		}
	}
}
