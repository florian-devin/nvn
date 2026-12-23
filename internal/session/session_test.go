package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/server/api"
)

const fixtures = "../../testdata/compare"

func newTestSession(t *testing.T, workers int) *Session {
	t.Helper()
	o := compare.Defaults()
	_ = o.ApplyPreset(compare.DefaultPreset)
	s := New(Config{Version: "test", Pool: parallel.New(workers), TmpDir: t.TempDir(), Options: o, ProgressEvery: 5 * time.Millisecond})
	t.Cleanup(s.Close)
	return s
}

func load(t *testing.T, s *Session, side, path string) api.Side {
	t.Helper()
	job, err := s.Load(side, api.LoadRequest{Paths: []string{path}})
	if err != nil {
		t.Fatal(err)
	}
	if j := s.Wait(job); j.State != "done" {
		t.Fatalf("load %s: %+v", side, j)
	}
	st, _ := s.Side(side)
	return st
}

func runCompare(t *testing.T, s *Session, o api.CompareOptions) string {
	t.Helper()
	started, err := s.Run(api.RunRequest{Options: o})
	if err != nil {
		t.Fatal(err)
	}
	if j := s.Wait(started.Job); j.State != "done" {
		t.Fatalf("run: %+v %+v", j, j.Error)
	}
	return started.Run
}

// Covers: REQ-CMP-002, REQ-FLT-002, REQ-FLT-003, REQ-IN-012
func TestLoadCompareListReclassify(t *testing.T) {
	for _, workers := range []int{1, 4} {
		s := newTestSession(t, workers)
		events, stop := s.Subscribe()
		defer stop()
		a := load(t, s, "a", filepath.Join(fixtures, "param-tolerance/a/top.cir"))
		load(t, s, "b", filepath.Join(fixtures, "param-tolerance/b/top.cir"))
		if a.State != api.SideLoaded || a.Summary == nil || a.Summary.Devices != 4 || a.Summary.EntryName != "top.cir" {
			t.Fatalf("side A = %+v %+v", a, a.Summary)
		}
		if a.Summary.Dialect == "" || a.Summary.Confidence == "" || a.Generation != 1 {
			t.Errorf("summary dialect/generation: %+v", a.Summary)
		}
		opts := s.InitialOptions()
		opts.Tolerance = 0.01
		id := runCompare(t, s, opts)
		sum, err := s.RunSummary(id)
		if err != nil || sum.State != "done" || sum.Total != 4 {
			t.Fatalf("summary = %+v, %v", sum, err)
		}
		page, err := s.Devices(id, DeviceQuery{Facets: FacetNames})
		if err != nil {
			t.Fatal(err)
		}
		if !page.DefaultStatus || page.Total != sum.Differences {
			t.Errorf("default listing: total %d, differences %d", page.Total, sum.Differences)
		}
		// Facet counts exclude their own clause: the status facet counts
		// every row although only differences are listed.
		n := 0
		for _, f := range page.Facets["status"] {
			n += f.Count
		}
		if n != sum.Total {
			t.Errorf("status facet counts %d rows, want %d", n, sum.Total)
		}
		all, _ := s.Devices(id, DeviceQuery{Q: "status:identical,mismatch,conn,a-only,b-only", Facets: []string{"status", "type"}})
		if all.Total != sum.Total {
			t.Errorf("explicit status list gives %d rows", all.Total)
		}
		typed, _ := s.Devices(id, DeviceQuery{Q: "type:nmos", Facets: []string{"type"}})
		types := 0
		for _, f := range typed.Facets["type"] {
			types += f.Count
		}
		if types <= typed.Total && len(typed.Facets["type"]) < 2 {
			t.Errorf("type facet ignores its own clause: %+v", typed.Facets["type"])
		}
		bad, _ := s.Devices(id, DeviceQuery{Q: "modle:x"})
		if bad.Error == nil || !strings.Contains(bad.Error.Message, "Did you mean `model`") {
			t.Errorf("query error = %+v", bad.Error)
		}
		// Reclassification without re-matching: a large tolerance makes
		// parameter mismatches identical.
		tol := 0.5
		before := sum.ByStatus["mismatch"]
		sum2, err := s.Reclassify(id, api.ClassificationPatch{Tolerance: &tol})
		if err != nil {
			t.Fatal(err)
		}
		if sum2.Version != 1 || sum2.ByStatus["mismatch"] >= before && before > 0 {
			t.Errorf("reclassified: version %d, mismatches %d → %d", sum2.Version, before, sum2.ByStatus["mismatch"])
		}
		ign := []string{"w", "l", "r", "c"}
		sum3, _ := s.Reclassify(id, api.ClassificationPatch{IgnoreParams: &ign})
		if sum3.ByStatus["mismatch"] != 0 {
			t.Errorf("with every parameter ignored: %+v", sum3.ByStatus)
		}
		// Detail with source lines.
		d, err := s.DeviceDetail(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.OriginsA) == 0 || !strings.Contains(d.OriginsA[0].Text, "M1") || d.OriginsA[0].Location != "top.cir:4" {
			t.Errorf("origins = %+v", d.OriginsA)
		}
		if len(d.Terminals) != 4 || len(d.Params) == 0 {
			t.Errorf("detail = %+v", d)
		}
		var buf bytes.Buffer
		if err := s.WriteResult(id, &buf); err != nil || !json.Valid(buf.Bytes()) {
			t.Errorf("export: %v", err)
		}
		seen := map[string]bool{}
	drain:
		for {
			select {
			case ev := <-events:
				seen[ev.Name] = true
			default:
				break drain
			}
		}
		for _, name := range []string{"side.changed", "job.done", "run.updated"} {
			if !seen[name] {
				t.Errorf("no %s event", name)
			}
		}
	}
}

func TestRunsKeptAndGone(t *testing.T) {
	s := newTestSession(t, 2)
	load(t, s, "a", filepath.Join(fixtures, "mos-merge/a"))
	load(t, s, "b", filepath.Join(fixtures, "mos-merge/b"))
	var ids []string
	for i := 0; i < 3; i++ {
		ids = append(ids, runCompare(t, s, s.InitialOptions()))
	}
	if _, err := s.RunSummary(ids[0]); err == nil || err.(*Error).Status != 410 {
		t.Errorf("oldest run: %v", err)
	}
	for _, id := range ids[1:] {
		if _, err := s.RunSummary(id); err != nil {
			t.Errorf("run %s: %v", id, err)
		}
	}
	if *s.LatestRun() != ids[2] {
		t.Errorf("latest = %s", *s.LatestRun())
	}
}

func TestSidesPasteSwapUnloadAndErrors(t *testing.T) {
	s := newTestSession(t, 1)
	if _, err := s.Load("c", api.LoadRequest{Paths: []string{"x"}}); err == nil {
		t.Error("side c accepted")
	}
	if _, err := s.Load("a", api.LoadRequest{Paths: []string{"/no/such/file.sp"}}); err == nil || err.(*Error).Code != "IN-E-NOT-FOUND" {
		t.Errorf("missing file: %v", err)
	}
	if _, err := s.Run(api.RunRequest{Options: s.InitialOptions()}); err == nil {
		t.Error("run without sides accepted")
	}
	job, err := s.Paste("a", api.PasteRequest{Text: "* pasted\nR1 a b 1k\n.end\n"})
	if err != nil {
		t.Fatal(err)
	}
	s.Wait(job)
	a, _ := s.Side("a")
	if a.State != api.SideLoaded || a.Source != "paste" || a.Summary.Devices != 1 {
		t.Fatalf("pasted side = %+v", a)
	}
	load(t, s, "b", filepath.Join(fixtures, "param-tolerance/b/top.cir"))
	if err := s.Swap(); err != nil {
		t.Fatal(err)
	}
	a, _ = s.Side("a")
	b, _ := s.Side("b")
	if a.Source != "path" || b.Source != "paste" || a.Summary.Devices != 4 {
		t.Errorf("after swap: a %+v, b %+v", a, b)
	}
	if err := s.Unload("b"); err != nil {
		t.Fatal(err)
	}
	b, _ = s.Side("b")
	if b.State != api.SideEmpty {
		t.Errorf("unloaded side = %+v", b)
	}
}

// Covers: REQ-INC-008
func TestIncludeTreeAndIgnore(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("top.sp", "* top\n.include 'cell.inc'\n.include 'missing.inc'\nX1 a b cell\n.end\n")
	write("cell.inc", ".subckt cell a b\nR1 a b 1k\n.ends\n")
	s := newTestSession(t, 1)
	st := load(t, s, "a", filepath.Join(dir, "top.sp"))
	if st.Summary.MissingIncludes != 1 {
		t.Fatalf("missing includes = %d", st.Summary.MissingIncludes)
	}
	tree, err := s.Includes("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Roots) != 1 || len(tree.Roots[0].Children) != 2 || tree.Roots[0].Children[0].Status != "ok" ||
		tree.Roots[0].Children[1].Status != "not-found" {
		t.Fatalf("tree = %+v", tree)
	}
	if _, err := s.Patch("a", api.SidePatch{IgnoreIncludes: &[]string{"missing.inc"}}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Side("a")
	tree, _ = s.Includes("a")
	if st.Summary.MissingIncludes != 0 || tree.Roots[0].Children[1].Status != "ignored" {
		t.Errorf("after ignore: %d missing, status %s", st.Summary.MissingIncludes, tree.Roots[0].Children[1].Status)
	}
	// Add search path: the include resolves after re-reading.
	sub := filepath.Join(dir, "lib")
	_ = os.Mkdir(sub, 0o700)
	write("lib/missing.inc", "* found\n")
	job, err := s.Patch("a", api.SidePatch{IncludePaths: &[]string{sub}})
	if err != nil || job == "" {
		t.Fatalf("patch include paths: %q %v", job, err)
	}
	s.Wait(job)
	tree, _ = s.Includes("a")
	if tree.Roots[0].Children[1].Status != "ok" {
		t.Errorf("after adding the search path: %+v", tree.Roots[0].Children[1])
	}
	lines, err := s.Source("a", filepath.Join(dir, "top.sp"), 2, 3)
	if err != nil || len(lines.Lines) != 2 || lines.Lines[0] != ".include 'cell.inc'" || lines.Total != 5 {
		t.Errorf("source = %+v, %v", lines, err)
	}
	if _, err := s.Source("a", "/etc/passwd", 1, 2); err == nil {
		t.Error("source outside the side was served")
	}
}

func TestOptionsRoundTrip(t *testing.T) {
	for _, p := range Presets() {
		o, err := CompareOptions(p.Options)
		if err != nil {
			t.Fatal(p.Name, err)
		}
		if got := APIOptions(o); got.Tolerance != p.Options.Tolerance || got.Preset != p.Name {
			t.Errorf("%s: %+v", p.Name, got)
		}
	}
	o := Presets()[0].Options
	o.Extra = []string{"name_case = sensitive", "# comment"}
	o.Exclude = []string{"name:*dummy*"}
	co, err := CompareOptions(o)
	if err != nil || co.NameCase != "sensitive" || len(co.Exclude) != 1 {
		t.Errorf("extra: %+v %v", co.NameCase, err)
	}
	o.Exclude = []string{"modle:x"}
	if _, err := CompareOptions(o); err == nil {
		t.Error("bad scope query accepted")
	}
	o.Exclude, o.Hierarchy = nil, "per_subckt"
	if co, err := CompareOptions(o); err != nil || co.Hierarchy != "per_subckt" {
		t.Errorf("per_subckt: %v", err)
	}
	o.Hierarchy = "nested"
	if _, err := CompareOptions(o); err == nil {
		t.Error("unknown hierarchy accepted")
	}
}

// Covers: REQ-UI-020 (device_map in the run options)
func TestDeviceMapOption(t *testing.T) {
	o := Presets()[0].Options
	o.DeviceMap = []api.DevicePair{{A: " MN12 ", B: "XI3.M0"}}
	co, err := CompareOptions(o)
	if err != nil || len(co.DeviceMap) != 1 || co.DeviceMap[0] != [2]string{"MN12", "XI3.M0"} {
		t.Fatalf("device_map: %v %v", co.DeviceMap, err)
	}
	if back := APIOptions(co); len(back.DeviceMap) != 1 || back.DeviceMap[0] != (api.DevicePair{A: "MN12", B: "XI3.M0"}) {
		t.Errorf("round trip: %+v", back.DeviceMap)
	}
	// Absent keeps the base value; an empty list clears it.
	base := func(string) (compare.Options, bool) { return co, true }
	o.DeviceMap = nil
	if c2, err := compareOptions(o, base); err != nil || len(c2.DeviceMap) != 1 {
		t.Errorf("absent: %v %v", c2.DeviceMap, err)
	}
	o.DeviceMap = []api.DevicePair{}
	if c2, err := compareOptions(o, base); err != nil || len(c2.DeviceMap) != 0 {
		t.Errorf("empty: %v %v", c2.DeviceMap, err)
	}
	o.DeviceMap = []api.DevicePair{{A: "MN12"}}
	if _, err := CompareOptions(o); err == nil {
		t.Error("device_map entry without a B path accepted")
	}
}

func TestFsListAndComplete(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b10.sp", "b9.scs", ".hidden"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	_ = os.Mkdir(filepath.Join(dir, "sub"), 0o700)
	s := newTestSession(t, 1)
	l, err := s.List(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range l.Entries {
		names = append(names, e.Name+":"+e.Hint)
	}
	if strings.Join(names, ",") != "sub:,b9.scs:spectre,b10.sp:spice" {
		t.Errorf("entries = %v", names)
	}
	c := s.CompletePath(filepath.Join(dir, "b"))
	if len(c.Completions) != 2 || !strings.HasSuffix(c.Completions[0], "b9.scs") {
		t.Errorf("completions = %v", c.Completions)
	}
	if c := s.CompletePath(filepath.Join(dir, "s")); len(c.Completions) != 1 || !strings.HasSuffix(c.Completions[0], "sub/") {
		t.Errorf("dir completion = %v", c.Completions)
	}
}

// Covers: REQ-GEN-025
func TestLoadProgressAndCancel(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("* big\n")
	for i := 0; b.Len() < 4<<20; i++ {
		b.WriteString("R" + strconv.Itoa(i) + " n" + strconv.Itoa(i) + " n" + strconv.Itoa(i+1) + " 1k\n")
	}
	path := filepath.Join(dir, "big.sp")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	o := compare.Defaults()
	s := New(Config{Version: "test", Pool: parallel.New(2), TmpDir: dir, Options: o, ProgressEvery: time.Millisecond,
		BaseParse: func(side ir.Side) parse.Options {
			po := parse.DefaultOptions()
			po.ChunkSize = 4096
			return po
		}})
	defer s.Close()
	events, stop := s.Subscribe()
	defer stop()
	job, err := s.Load("a", api.LoadRequest{Paths: []string{path}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := s.Cancel(job); err != nil {
		t.Fatal(err)
	}
	j := s.Wait(job)
	if j.State != "cancelled" {
		t.Fatalf("job = %+v", j)
	}
	if el := time.Since(start); el > time.Second {
		t.Errorf("cancelled after %v", el)
	}
	if st, _ := s.Side("a"); st.State != api.SidePending || st.Summary != nil {
		t.Errorf("side after cancel = %+v", st)
	}
	// A full load reports progress with bytes read.
	job, _ = s.Load("a", api.LoadRequest{Paths: []string{path}})
	if j := s.Wait(job); j.State != "done" || j.BytesDone != j.Bytes || j.Files != 1 {
		t.Fatalf("job = %+v", j)
	}
	progress := false
	for len(events) > 0 {
		if ev := <-events; ev.Name == "job.progress" {
			progress = true
		}
	}
	if !progress {
		t.Error("no job.progress event")
	}
}

// Covers: REQ-PAR-035
func TestSideSummaryCountsParasitics(t *testing.T) {
	s := newTestSession(t, 2)
	st := load(t, s, "b", filepath.Join(fixtures, "schematic-vs-dspf/b"))
	p := st.Summary.Parasitics
	if st.Summary.Dialect != "dspf" || p.FoldedResistors == 0 || p.BySection+p.ByNaming+p.ByNetwork == 0 {
		t.Errorf("summary = %+v, parasitics %+v", st.Summary, p)
	}
}

// Review of PR 6, point 1: a run refused before it starts leaves no job.
func TestRefusedRunLeavesNoJob(t *testing.T) {
	s := newTestSession(t, 1)
	load(t, s, "a", filepath.Join(fixtures, "param-tolerance/a/top.cir"))
	load(t, s, "b", filepath.Join(fixtures, "param-tolerance/b/top.cir"))
	s.mu.Lock()
	s.sides[1].st.Dialect = "bogus" // only reachable through a bug: Load and Patch validate it
	jobs := len(s.jobs)
	s.mu.Unlock()
	if _, err := s.Run(api.RunRequest{Options: s.InitialOptions()}); err == nil {
		t.Fatal("run accepted")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.jobs) != jobs || s.nextRun != 0 {
		t.Errorf("a refused run created a job or a run ID: %d jobs, next run %d", len(s.jobs), s.nextRun)
	}
}

// Review of PR 6, point 2: refused requests do not change the side.
func TestRefusedRequestsKeepTheSide(t *testing.T) {
	s := newTestSession(t, 1)
	path := filepath.Join(fixtures, "param-tolerance/a/top.cir")
	before := load(t, s, "a", path)
	if _, err := s.Load("a", api.LoadRequest{Paths: []string{filepath.Join(fixtures, "param-tolerance/b/top.cir")}, Dialect: "bogus"}); err == nil {
		t.Fatal("bad dialect accepted by Load")
	}
	bad := "bogus"
	if _, err := s.Patch("a", api.SidePatch{Dialect: &bad, Top: &bad}); err == nil {
		t.Fatal("bad dialect accepted by Patch")
	}
	if _, err := s.Patch("a", api.SidePatch{Top: &bad, EntryFiles: &[]string{}}); err == nil {
		t.Fatal("empty entry files accepted")
	}
	after, _ := s.Side("a")
	if fmt.Sprint(after.Paths, after.Dialect, after.Top, after.Generation) != fmt.Sprint(before.Paths, before.Dialect, before.Top, before.Generation) {
		t.Errorf("side changed by refused requests: %+v → %+v", before, after)
	}
	load(t, s, "b", filepath.Join(fixtures, "param-tolerance/b/top.cir"))
	runCompare(t, s, s.InitialOptions())
}

// Review of PR 6, point 3: a side changed while a comparison re-reads it
// keeps the change.
func TestSwapDuringComparisonReload(t *testing.T) {
	for i := 0; i < 20; i++ {
		s := newTestSession(t, 2)
		load(t, s, "a", filepath.Join(fixtures, "param-tolerance/a/top.cir"))
		load(t, s, "b", filepath.Join(fixtures, "schematic-vs-dspf/b"))
		o := s.InitialOptions()
		o.Values["top_contributors"] = "7" // a reading option: the comparison re-reads both sides
		started, err := s.Run(api.RunRequest{Options: o})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Swap(); err != nil {
			t.Fatal(err)
		}
		s.Wait(started.Job)
		a, _ := s.Side("a")
		b, _ := s.Side("b")
		if a.Summary.Dialect != "dspf" || b.Summary.EntryName != "top.cir" {
			t.Fatalf("after swap during the comparison: A %s, B %s", a.Summary.EntryName, b.Summary.EntryName)
		}
		s.mu.Lock()
		okA, okB := s.sides[0].nl.Side == ir.SideA, s.sides[1].nl.Side == ir.SideB
		s.mu.Unlock()
		if !okA || !okB {
			t.Fatal("a netlist is stored on the wrong side")
		}
	}
}

// Review of PR 6, points 5 and 7.
func TestSourceEOFAndReclassifyNormalises(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.sp")
	_ = os.WriteFile(p, []byte("* one\nR1 a b 1\n"), 0o600)
	s := newTestSession(t, 1)
	load(t, s, "a", p)
	lines, err := s.Source("a", p, 1, 10)
	if err != nil || len(lines.Lines) != 2 {
		t.Errorf("lines = %q, %v", lines.Lines, err)
	}
	load(t, s, "b", p)
	id := runCompare(t, s, s.InitialOptions())
	sum, err := s.Reclassify(id, api.ClassificationPatch{IgnoreParams: &[]string{" W ", "", "w", "L"},
		IgnoreParamsFor: &[]api.ModelIgnore{{Model: "", Params: []string{"w"}}, {Model: "nch*", Params: []string{" AD", ""}}}})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(sum.Options.IgnoreParams) != "[w l]" || len(sum.Options.IgnoreParamsFor) != 1 ||
		fmt.Sprint(sum.Options.IgnoreParamsFor[0].Params) != "[ad]" {
		t.Errorf("options = %+v", sum.Options)
	}
}

// A user preset applies all its options, also those the Load screen has
// no control for (REQ-CFG-001).
func TestUserPresetOptions(t *testing.T) {
	mine := compare.Defaults()
	_ = mine.ApplyPreset("Cross-simulator")
	mine.Preset, mine.NetMap = "Mine", map[string]string{"VDDA": "VDD"}
	s := &Session{cfg: Config{Presets: StaticPresets(append(BuiltinPresets(), Preset{Name: "Mine", User: true, Options: mine}))}}
	ps := s.Presets()
	if len(ps) != 5 || !ps[4].User || ps[4].Name != "Mine" {
		t.Fatalf("presets %+v", ps)
	}
	co, err := compareOptions(ps[4].Options, s.presetBase)
	if err != nil || co.NetMap["VDDA"] != "VDD" || co.Preset != "Mine" {
		t.Errorf("user preset: %+v %v", co, err)
	}
	co.NetMap["X"] = "Y"
	if _, ok := mine.NetMap["X"]; ok {
		t.Error("the preset's options are shared with a run")
	}
	if _, err := compareOptions(api.CompareOptions{Preset: "Nope"}, s.presetBase); err == nil {
		t.Error("unknown preset accepted")
	}
}

// match_model has a Load screen switch; a request without it keeps the
// preset's value.
func TestMatchModelOption(t *testing.T) {
	o := compare.Defaults()
	a := APIOptions(o)
	if a.MatchModel == nil || !*a.MatchModel {
		t.Fatalf("APIOptions match_model: %v", a.MatchModel)
	}
	off := false
	a.MatchModel = &off
	co, err := compareOptions(a, nil)
	if err != nil || co.MatchModel {
		t.Errorf("match_model = false: %v %v", co.MatchModel, err)
	}
	co, err = compareOptions(api.CompareOptions{}, nil)
	if err != nil || !co.MatchModel {
		t.Errorf("match_model absent: %v %v", co.MatchModel, err)
	}
}

// path_separators has a Load screen control; a request without it keeps
// the preset's value, and blanks and repeats are dropped.
func TestPathSeparatorsOption(t *testing.T) {
	a := APIOptions(compare.Defaults())
	if !slices.Equal(a.PathSeparators, []string{".", "/"}) {
		t.Fatalf("APIOptions path_separators: %v", a.PathSeparators)
	}
	a.PathSeparators = []string{".", "/", " _ ", "_", ""}
	co, err := compareOptions(a, nil)
	if err != nil || !slices.Equal(co.PathSeparators, []string{".", "/", "_"}) {
		t.Errorf("path_separators: %v %v", co.PathSeparators, err)
	}
	co, err = compareOptions(api.CompareOptions{}, nil)
	if err != nil || !slices.Equal(co.PathSeparators, []string{".", "/"}) {
		t.Errorf("path_separators absent: %v %v", co.PathSeparators, err)
	}
	// An empty list is kept through JSON (no separator mapped).
	var back api.CompareOptions
	raw, _ := json.Marshal(api.CompareOptions{PathSeparators: []string{}})
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	co, err = compareOptions(back, nil)
	if err != nil || co.PathSeparators == nil || len(co.PathSeparators) != 0 {
		t.Errorf("path_separators empty: %q %v (%s)", co.PathSeparators, err, raw)
	}
}

// Unused definitions separated by blank or comment lines fold into one
// row of the side-by-side source.
func TestMergeUnused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "lib.sp")
	text := "* lib\n.subckt a\n.ends\n\n* spare cells\n.subckt b\n.ends\n.subckt c\n.ends\n.param x=1\n.subckt d\n.ends\n"
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &ir.File{Path: p}
	got := mergeUnused(f, []api.LineRange{
		{From: 2, To: 3, Cell: "a", Cells: 1},
		{From: 6, To: 7, Cell: "b", Cells: 1},
		{From: 8, To: 9, Cell: "c", Cells: 1},
		{From: 11, To: 12, Cell: "d", Cells: 1},
	})
	want := []api.LineRange{{From: 2, To: 9, Cell: "a … c", Cells: 3}, {From: 11, To: 12, Cell: "d", Cells: 1}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Covers: REQ-CMP-090
func TestModelCardFlag(t *testing.T) {
	s := newTestSession(t, 2)
	load(t, s, "a", filepath.Join(fixtures, "model-card-changed/a/top.cir"))
	load(t, s, "b", filepath.Join(fixtures, "model-card-changed/b/top.cir"))
	id := runCompare(t, s, s.InitialOptions())
	page, err := s.Devices(id, DeviceQuery{Q: "modelchanged:true status:identical,mismatch"})
	if err != nil || page.Error != nil || page.Total != 1 || !page.Rows[0].ModelChanged || page.Rows[0].Status != "identical" {
		t.Fatalf("modelchanged:true = %+v %v", page, err)
	}
	d, err := s.DeviceDetail(id, page.Rows[0].ID)
	if err != nil || d.ModelCard == nil || d.ModelCard.CardA != "nch.1" || d.ModelCard.Summary != "vth0 0.42 → 0.43" {
		t.Fatalf("detail = %+v %v", d.ModelCard, err)
	}
	all, _ := s.Devices(id, DeviceQuery{Q: "modelchanged:false status:identical"})
	if all.Total != 3 {
		t.Errorf("modelchanged:false = %d rows", all.Total)
	}
}

// Covers: REQ-CMP-090, REQ-CMP-002
func TestReclassifyModelCards(t *testing.T) {
	s := newTestSession(t, 2)
	load(t, s, "a", filepath.Join(fixtures, "model-card-changed/a/top.cir"))
	load(t, s, "b", filepath.Join(fixtures, "model-card-changed/b/top.cir"))
	id := runCompare(t, s, s.InitialOptions())
	mode := "mismatch"
	sum, err := s.Reclassify(id, api.ClassificationPatch{ModelCards: &mode})
	if err != nil || sum.Options.Values["model_cards"] != "mismatch" {
		t.Fatalf("reclassify: %+v %v", sum.Options.Values, err)
	}
	page, _ := s.Devices(id, DeviceQuery{})
	if page.Total != 1 || page.Rows[0].Status != "mismatch" || !page.Rows[0].ModelChanged {
		t.Errorf("model_cards = mismatch: %+v", page.Rows)
	}
	bad := "sometimes"
	if _, err := s.Reclassify(id, api.ClassificationPatch{ModelCards: &bad}); err == nil {
		t.Error("invalid model_cards accepted")
	}
}

// Every comparison option reaches the UI, in a field or in Values, and
// comes back unchanged.
func TestOptionValues(t *testing.T) {
	co := compare.Defaults()
	for k, v := range map[string]string{
		"net_map": "VDDA=VDD", "shorts": "a=b,c=d", "param_aliases": "mos.wid=w", "param_defaults": "mos.nf=2",
		"tolerance_per_param": "w=1%", "abs_tolerance_per_param": "l=1n", "model_param_defaults": "nch*=k2:0|vth0:0.4",
		"cap_tolerance": "0", "cap_abs_tolerance": "0.02f", "res_tolerance": "same", "ignore_options": "post,probe",
		"partial_match_threshold": "0.25", "top_contributors": "4", "compare_settings": "false",
	} {
		if err := co.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	a := APIOptions(co)
	for _, k := range compare.Keys() {
		if _, ok := a.Values[k]; ok == slices.Contains(fieldKeys, k) {
			t.Errorf("%s: in Values: %v", k, ok)
		}
	}
	if a.Values["cap_tolerance"] != "0%" || a.Values["res_tolerance"] != "same" || a.Values["tolerance_per_param"] != "w=1%" {
		t.Errorf("values = %v", a.Values)
	}
	got, err := CompareOptions(a)
	if err != nil {
		t.Fatal(err)
	}
	if g, w := config.TextOptions(got), config.TextOptions(co); !maps.Equal(g, w) {
		t.Errorf("got  %v\nwant %v", g, w)
	}

	// Without values the preset's stay; a removed default is removed.
	a.Values = nil
	if got, _ := CompareOptions(a); got.TopContributors != 16 {
		t.Errorf("top_contributors = %d", got.TopContributors)
	}
	a.Values = map[string]string{"param_defaults": "mos.m=1"}
	if got, _ := CompareOptions(a); len(got.ParamDefaults) != 1 || len(got.ParamDefaults["mos"]) != 1 {
		t.Errorf("param_defaults = %v", got.ParamDefaults)
	}
	a.Values = map[string]string{"cap_tolerance": "-1"}
	if _, err := CompareOptions(a); err == nil {
		t.Error("invalid value accepted")
	}
}
