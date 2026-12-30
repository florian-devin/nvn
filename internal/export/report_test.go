package export

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
)

func sampleResult() *compare.Result {
	r := &compare.Result{Version: "1.0.0", Options: compare.Defaults(),
		Inputs: map[string]compare.SideInfo{
			"a": {Top: "top", Files: []compare.FileInfo{{Path: "/d/sram <ctrl>.cir", Dialect: "spice", Entry: true, Size: 1234, SHA256: "ab12"}}},
			"b": {Top: "top", Files: []compare.FileInfo{{Path: "/d/sram.dspf", Dialect: "dspf", Entry: true}}},
		},
		Run: &compare.RunInfo{OptionOrigins: map[string]string{"tolerance": "command line"}},
	}
	_ = r.Options.ApplyPreset(compare.DefaultPreset)
	r.Summary.Topology, r.Summary.Differences = "differs", 1
	r.Devices = []compare.DeviceRow{
		{A: &compare.DeviceSide{Path: "MN1", Model: "nch"}, B: &compare.DeviceSide{Path: "MN1", Model: "nch"}, Row: diff.Row{Status: diff.Identical}},
		{A: &compare.DeviceSide{Path: "MN12", Model: "nch"}, B: &compare.DeviceSide{Path: "XI3.M0", Model: "nch"}, Kind: "nmos",
			Row: diff.Row{Status: diff.Mismatch, Summary: "w 420n → 450n", DeltaMax: 0.0714}},
		{B: &compare.DeviceSide{Path: "RM1", Model: "rm1"}, UnderlyingStatus: diff.BOnly, Waived: true, WaivedBy: []string{"w-0002"},
			Row: diff.Row{Status: diff.Waived, Summary: "Not found in A"}},
	}
	r.Waivers = []compare.WaiverState{{ID: "w-0002", Status: "applied", Rows: 1, Line: 9}}
	r.WaiversFile = "/home/u/w.toml"
	return r
}

// Covers: REQ-EXP-001
func TestReportIsSelfContained(t *testing.T) {
	var b bytes.Buffer
	if err := WriteHTML(&b, sampleResult(), ReportOptions{}); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	// No external resource: no URL scheme other than data:, no src or
	// href attribute, no import.
	if m := regexp.MustCompile(`(?i)(https?:|ftp:|//[a-z0-9.-]+\.[a-z]{2,}/|\bsrc\s*=|\bhref\s*=|@import|url\((?:["']?)(?:[^d"']|d[^a]))`).FindString(s); m != "" {
		t.Errorf("external reference %q in the report", m)
	}
	for _, want := range []string{
		"<title>sram &lt;ctrl&gt; vs sram — nvn report</title>",
		"Topology differs · 1 differences",
		`font-family:"Inter";font-weight:400`, "data:font/woff2;base64,",
		`id="t-devices" class="hide-identical"`, `<tr class="identical">`,
		"Waived (B only)", "w-0002", "Waiver file: /home/u/w.toml",
		`data-v="0.0714">&#43;7.1 %`, "ab12", "command line",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	// Differences come before identical rows.
	if strings.Index(s, ">MN12<") > strings.Index(s, ">MN1<") {
		t.Error("identical row listed before the differences")
	}
}

func TestReportCap(t *testing.T) {
	maxRows = 1
	defer func() { maxRows = MaxReportRows }()
	var b bytes.Buffer
	if err := WriteHTML(&b, sampleResult(), ReportOptions{Keep: func(i int) bool { return i > 0 }}); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	if !strings.Contains(s, "1 rows · 1 more not shown") || !strings.Contains(s, "capped at 1 rows: export CSV or JSON") {
		t.Error("cap not reported")
	}
	if strings.Contains(s, ">MN1<") {
		t.Error("row outside the view listed")
	}
}

// A library report filtered by a view: Keep indexes library rows, so it
// must not be applied to the devices of the macro-model cells, which can
// outnumber the rows.
func TestLibraryReportKeepIndexesRows(t *testing.T) {
	r := sampleResult()
	r.Library = &library.Result{SectionsA: []string{"tt"}, SectionsB: []string{"tt"}, Rows: []library.Row{
		{ID: "model:tt:nch", Kind: library.KindModel, SectionA: "tt", SectionB: "tt", Name: "nch", NameA: "nch", NameB: "nch",
			Status: diff.Mismatch, UnderlyingStatus: diff.Mismatch, Summary: "vth0 0.4 → 0.41"},
	}}
	keep := func(i int) bool {
		if i >= len(r.Library.Rows) {
			t.Fatalf("Keep(%d) called with %d library rows", i, len(r.Library.Rows))
		}
		return true
	}
	var b bytes.Buffer
	if err := WriteHTML(&b, r, ReportOptions{Keep: keep}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "vth0 0.4 → 0.41") {
		t.Error("library row missing from the report")
	}
}

// Covers: REQ-CMP-090
func TestReportShowsModelCards(t *testing.T) {
	r := sampleResult()
	r.Devices = append(r.Devices, compare.DeviceRow{A: &compare.DeviceSide{Path: "MN7", Model: "nch"}, B: &compare.DeviceSide{Path: "MN7", Model: "nch"},
		Kind: "nmos", Row: diff.Row{Status: diff.Identical, ModelChanged: true, ModelCardSummary: "vth0 0.42 → 0.43"}})
	var b bytes.Buffer
	if err := WriteHTML(&b, r, ReportOptions{}); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	if !strings.Contains(s, "model card: vth0 0.42 → 0.43") || !strings.Contains(s, "Topology differs · 1 differences") {
		t.Error("flagged pair not shown, or counted as a difference")
	}
	// Listed with the differences, before the identical rows.
	if strings.Index(s, ">MN7<") > strings.Index(s, ">MN1<") {
		t.Error("flagged identical pair listed with the identical rows")
	}
}

// Covers: REQ-CMP-065
func TestReportAndCSVShowNetResistance(t *testing.T) {
	r := sampleResult()
	r.Options.ResTolerance = 0.01
	r.Summary.Resistance = compare.ResSummary{Compared: true, Nets: 3, Outside: 1, TotalA: 30, TotalB: 45}
	r.Nets = []compare.NetRow{
		{A: "mid", B: "mid", RTotalA: 4.6, RTotalB: 5.8, RCountA: 4, RCountB: 4, ROutside: true},
		{A: "vdd", B: "vdd", RTotalA: 20, RTotalB: 30, RCountA: 9, RCountB: 9, RWaived: true, RWaivedBy: []string{"w-0006"}},
		{A: "out", B: "out", RTotalA: 2, RTotalB: 2.02, RCountA: 2, RCountB: 2},
	}
	var b bytes.Buffer
	if err := WriteHTML(&b, r, ReportOptions{}); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{"Net resistance differing", "1 / 3", "4.6Ω", "5.8Ω", "w-0006", "total 30Ω → 45Ω"} {
		if !strings.Contains(s, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if strings.Contains(s, "2.02Ω") {
		t.Error("net within tolerance listed")
	}
	b.Reset()
	if err := WriteNets(&b, r, nil); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(b.String(), "\n")
	if !strings.HasSuffix(lines[0], ",rtotal_a,rtotal_b,rcount_a,rcount_b,r_outside,r_waived,group") ||
		!strings.HasSuffix(lines[1], ",4.6,5.8,4,4,true,false,") || !strings.HasSuffix(lines[2], ",20,30,9,9,false,true,") {
		t.Errorf("nets.csv:\n%s", b.String())
	}
}
