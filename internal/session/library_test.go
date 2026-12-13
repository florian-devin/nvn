package session

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/server/api"
)

func libraryRun(t *testing.T, workers int, fixture string, o func(*api.CompareOptions)) (*Session, string) {
	t.Helper()
	s := newTestSession(t, workers)
	s.cfg.WaiversDir = t.TempDir()
	load(t, s, "a", filepath.Join(fixtures, fixture, "a/models.lib"))
	load(t, s, "b", filepath.Join(fixtures, fixture, "b/models.lib"))
	opts := s.InitialOptions()
	if o != nil {
		o(&opts)
	}
	return s, runCompare(t, s, opts)
}

// Covers: REQ-UI-012, REQ-CMP-080
func TestLibraryRunInSession(t *testing.T) {
	for _, workers := range []int{1, 4} {
		s, id := libraryRun(t, workers, "lib-corner-param", nil)
		secs, err := s.Sections("a")
		if err != nil || !secs.Library || len(secs.Sections) != 2 || secs.Sections[0].Name != "tt" || secs.Sections[1].Models != 2 {
			t.Fatalf("sections = %+v, %v", secs, err)
		}
		sum, err := s.RunSummary(id)
		if err != nil || sum.Mode != "libraries" || sum.Library == nil {
			t.Fatalf("summary = %+v, %v", sum, err)
		}
		if len(sum.Library.Columns) != 2 || sum.Library.Columns[1].Label != "ff" || sum.Library.Columns[1].ParamsChanged != 1 ||
			sum.Library.SectionsDiffering != 1 || sum.A.EntryName != "models.lib" {
			t.Errorf("library summary = %+v", sum.Library)
		}
		// Grouped by item: the parameter and the two bins, each in ff.
		page, err := s.LibraryRows(id, LibraryQuery{Parent: -1, Facets: []string{"status", "kind", "section"}})
		if err != nil || page.Error != nil {
			t.Fatalf("rows = %+v, %v", page, err)
		}
		if page.Total != 3 || !page.DefaultStatus || page.Sections != 1 {
			t.Fatalf("grouped rows = %+v", page.Rows)
		}
		var bin api.LibraryRow
		for _, r := range page.Rows {
			if strings.Join(r.Sections, ",") != "ff" || r.Rows != 2 || r.Group < 0 {
				t.Errorf("row %+v", r)
			}
			if r.Kind == "model" && bin.Label == "" {
				bin = r
			}
		}
		if !strings.HasPrefix(bin.Label, "nch L [") || bin.Changed[0] != "vth0" {
			t.Errorf("bin = %+v", bin)
		}
		if len(page.Facets["kind"]) != 2 {
			t.Errorf("facets = %+v", page.Facets)
		}
		// The per-section rows of an item, and a query.
		kids, _ := s.LibraryRows(id, LibraryQuery{Parent: bin.Group})
		if kids.Total != 1 || kids.Rows[0].SectionA != "ff" || kids.Rows[0].Index != bin.Detail {
			t.Errorf("children = %+v", kids.Rows)
		}
		if q, _ := s.LibraryRows(id, LibraryQuery{Parent: -1, Q: "kind:param dvth_n"}); q.Total != 1 {
			t.Errorf("kind:param = %+v", q)
		}
		if q, _ := s.LibraryRows(id, LibraryQuery{Parent: -1, Q: "vth0>0.41"}); q.Total != 1 {
			t.Errorf("vth0>0.41 = %d rows", q.Total)
		}
		if q, _ := s.LibraryRows(id, LibraryQuery{Parent: -1, Q: "status:identical"}); q.Total != 1 {
			t.Errorf("status:identical = %d rows", q.Total)
		}
		if q, _ := s.LibraryRows(id, LibraryQuery{Parent: -1, Q: "modle:x"}); q.Error == nil {
			t.Errorf("no query error")
		}
		// Detail of the bin: vth0 with its expressions.
		d, err := s.LibraryDetail(id, bin.Detail)
		if err != nil {
			t.Fatal(err)
		}
		var vth0 api.LibraryParam
		for _, p := range d.Params {
			if p.Name == "vth0" {
				vth0 = p
			}
		}
		if vth0.Equal || vth0.ExprA == "" || vth0.ANum == nil || len(d.Items) != 2 || !d.Params[0].Structural || d.Params[0].Name != "type" {
			t.Errorf("detail = %+v", d)
		}
		// The section parameter moves vth0 of both bins.
		var param api.LibraryRow
		for _, r := range page.Rows {
			if r.Kind == "param" {
				param = r
			}
		}
		pd, _ := s.LibraryDetail(id, param.Detail)
		if len(pd.Moves) != 2 || pd.Moves[0].Param != "vth0" {
			t.Errorf("moves = %+v", pd.Moves)
		}
		// The Models query of a move lists its row (a bin, by its own name).
		for _, mv := range pd.Moves {
			page, err := s.LibraryRows(id, LibraryQuery{Parent: -1, Group: "none", Q: "section:ff name:" + mv.Name})
			if err != nil || page.Total != 1 || page.Rows[0].Index != mv.Row {
				t.Errorf("move %+v: rows %+v, %v", mv, page.Rows, err)
			}
		}
		m, err := s.LibraryMatrix(id, "", 0, 100)
		if err != nil || m.Total != 3 || len(m.Rows[0].Cells) != 2 || m.Rows[0].Cells[0].Status != "identical" ||
			m.Rows[0].Cells[1].Status != "mismatch" || len(m.Params) != 1 || m.Params[0].Name != "dvth_n" {
			t.Errorf("matrix = %+v, %v", m, err)
		}
		// Netlist views are refused.
		if _, err := s.Nets(id, NetQuery{}); err == nil {
			t.Errorf("nets of a library run")
		}
		// Mark as expected on the card parameter of the bin.
		wl, err := s.MarkExpected(api.MarkExpectedRequest{Run: id, Row: bin.Detail, Library: true, Param: "vth0", Reason: "shift"})
		if err != nil || len(wl.Waivers) != 1 || wl.Waivers[0].Status != "applied" || wl.Waivers[0].Target.Section != "ff" ||
			wl.Waivers[0].Param != "vth0" || wl.Waivers[0].Target.Range == "" {
			t.Fatalf("waivers = %+v, %v", wl, err)
		}
		// Marking again adds no duplicate, with or without a parameter.
		for _, param := range []string{"vth0", ""} {
			if _, err := s.MarkExpected(api.MarkExpectedRequest{Run: id, Row: bin.Detail, Library: true, Param: param, Reason: "again"}); err == nil {
				t.Errorf("marked a waived row again (param %q)", param)
			}
		}
		after, _ := s.LibraryRows(id, LibraryQuery{Parent: -1})
		if after.Total != 2 {
			t.Errorf("after waiver: %d rows", after.Total)
		}
		w, _ := s.LibraryRows(id, LibraryQuery{Parent: -1, Q: "status:waived"})
		if w.Total != 1 || w.Rows[0].Label != bin.Label {
			t.Errorf("waived = %+v", w.Rows)
		}
		// Reclassification keeps the mode.
		tol := 0.5
		if sum, err := s.Reclassify(id, api.ClassificationPatch{Tolerance: &tol}); err != nil || sum.Library.Differences != 0 {
			t.Errorf("reclassify = %+v, %v", sum.Library, err)
		}
		// Exports.
		var html, csv bytes.Buffer
		if err := s.Export(id, ExportRequest{Format: "html"}, func(string, string) {}, &html); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html.String(), "Section parameters changed") || !strings.Contains(html.String(), "dvth_n") {
			t.Errorf("html report lacks the library tables")
		}
		if err := s.Export(id, ExportRequest{Format: "csv", View: "sections"}, func(string, string) {}, &csv); err != nil ||
			!strings.HasPrefix(csv.String(), "section_a,section_b,status") {
			t.Errorf("sections.csv = %q, %v", csv.String(), err)
		}
		// The query the UI sends for the Models and Subcircuits tabs, and
		// an HTML report filtered by one.
		for _, q := range []string{"status:mismatch,a-only,b-only", "kind:subckt (status:identical)"} {
			var b bytes.Buffer
			if err := s.Export(id, ExportRequest{Format: "csv", View: "models", Q: q}, func(string, string) {}, &b); err != nil {
				t.Errorf("models.csv with %q: %v", q, err)
			}
			b.Reset()
			if err := s.Export(id, ExportRequest{Format: "html", Q: q}, func(string, string) {}, &b); err != nil {
				t.Errorf("html with %q: %v", q, err)
			}
		}
	}
}

// Covers: REQ-CMP-080
func TestLibraryModeForcedAndNetlists(t *testing.T) {
	// Forced netlist mode on two model libraries: no top cell, the run
	// fails rather than comparing as libraries.
	s := newTestSession(t, 1)
	load(t, s, "a", filepath.Join(fixtures, "lib-corner-param/a/models.lib"))
	load(t, s, "b", filepath.Join(fixtures, "lib-corner-param/b/models.lib"))
	o := s.InitialOptions()
	o.CompareMode = "netlists"
	started, err := s.Run(api.RunRequest{Options: o})
	if err != nil {
		t.Fatal(err)
	}
	if j := s.Wait(started.Job); j.State != "failed" {
		t.Errorf("forced netlists = %+v", j)
	}
	s2, id2 := libraryRun(t, 1, "lib-section-renamed", func(o *api.CompareOptions) {
		o.SectionMap = map[string]string{"tt": "typical"}
	})
	sum2, _ := s2.RunSummary(id2)
	if sum2.Library == nil || sum2.Library.Columns[0].Label != "tt ↔ typical" {
		t.Errorf("section map = %+v", sum2.Library)
	}
}

// The library options of a run survive the round trip through the API
// as JSON: an empty section list or map overrides a base that sets them
// (the UI sends back the options of the last run).
func TestLibraryOptionsRoundTrip(t *testing.T) {
	base := func(string) (compare.Options, bool) {
		o := compare.Defaults()
		_ = o.ApplyPreset(compare.DefaultPreset)
		o.Sections = []string{"tt"}
		o.SectionMap = map[string]string{"tt": "typical"}
		o.ModelMap = map[string]string{"nch": "nmos"}
		return o, true
	}
	co, err := compareOptions(api.CompareOptions{}, base)
	if err != nil {
		t.Fatal(err)
	}
	co.Sections, co.SectionMap, co.ModelMap = nil, nil, nil
	data, err := json.Marshal(APIOptions(co))
	if err != nil {
		t.Fatal(err)
	}
	var back api.CompareOptions
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	got, err := compareOptions(back, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sections) != 0 || len(got.SectionMap) != 0 || len(got.ModelMap) != 0 {
		t.Errorf("after the round trip: sections %v, section_map %v, model_map %v (%s)",
			got.Sections, got.SectionMap, got.ModelMap, data)
	}
}

// A parameter is marked as expected only on a model whose card
// parameters differ: a structural pair is waived whole, and a Param the
// row cannot honour is refused rather than ignored.
func TestLibraryMarkStructural(t *testing.T) {
	s, id := libraryRun(t, 1, "lib-structural", nil)
	page, err := s.LibraryRows(id, LibraryQuery{Parent: -1, Q: "structural:true"})
	if err != nil || page.Total != 1 {
		t.Fatalf("structural rows = %+v, %v", page, err)
	}
	row := page.Rows[0].Detail
	if _, err := s.MarkExpected(api.MarkExpectedRequest{Run: id, Row: row, Library: true, Param: "vth0", Reason: "x"}); err == nil {
		t.Error("a parameter waiver on a structural pair was accepted")
	}
	wl, err := s.MarkExpected(api.MarkExpectedRequest{Run: id, Row: row, Library: true, Reason: "new model level"})
	if err != nil || len(wl.Waivers) != 1 || wl.Waivers[0].Param != "" || wl.Waivers[0].Status != "applied" {
		t.Fatalf("waivers = %+v, %v", wl, err)
	}
	if _, err := s.MarkExpected(api.MarkExpectedRequest{Run: id, Row: row, Library: true, Reason: "again"}); err == nil {
		t.Error("marked a waived row again")
	}
}

// a.name: and b.name: match the name on their side only; name: also
// matches the row name (an A model mapped to another B name).
func TestLibraryNameSides(t *testing.T) {
	s, id := libraryRun(t, 1, "lib-model-map", func(o *api.CompareOptions) {
		o.ModelMap = map[string]string{"nch_lvt": "nlvt", "pch": "plvt"}
	})
	for q, want := range map[string]int{
		"kind:model a.name:nch_lvt": 1, "kind:model b.name:nlvt": 1, "kind:model name:nch_lvt": 1,
		"kind:model b.name:nch_lvt": 0, "kind:model a.name:nlvt": 0,
		`kind:section a.name:"(file)"`: 1, "kind:family b.name:pch": 0, "kind:family b.name:plvt": 1,
	} {
		page, err := s.LibraryRows(id, LibraryQuery{Parent: -1, Group: "none", Q: "status:identical " + q})
		if err != nil || page.Error != nil || page.Total != want {
			t.Errorf("%s: %d rows, want %d (%v %v)", q, page.Total, want, err, page.Error)
		}
	}
}

// sharded returns the shard results in order whatever the number of
// workers, so the library scans built on it do not depend on scheduling.
func TestShardedOrder(t *testing.T) {
	n := 3*shard + 17
	collect := func(workers int) []int {
		var out []int
		for _, part := range sharded(parallel.New(workers), n, func(lo, hi int) []int {
			var xs []int
			for i := lo; i < hi; i++ {
				if i%7 == 0 {
					xs = append(xs, i)
				}
			}
			return xs
		}) {
			out = append(out, part...)
		}
		return out
	}
	one, four := collect(1), collect(4)
	if len(one) != (n+6)/7 || len(one) != len(four) {
		t.Fatalf("lengths %d, %d", len(one), len(four))
	}
	for i := range one {
		if one[i] != four[i] || i > 0 && one[i] <= one[i-1] {
			t.Fatalf("order differs at %d: %d, %d", i, one[i], four[i])
		}
	}
}
