package waiver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/parallel"
)

// The example of specs/comparison/waivers.md.
const specExample = `version = 1

[[waiver]]
id = "w-0001"
target = { kind = "device", a = "MN12", b = "XI3.M0" }
param = "w"                          # optional: only this parameter
expect = { a = "420n", b = "450n" }  # optional: only these values
reason = "Upsized in layout for matching"
created = 2026-11-26

[[waiver]]
id = "w-0002"
query = "model:rm1 status:b-only"    # waive every row matching this query
reason = "Metal resistors added by extraction"

[[waiver]]
id = "w-0003"
target = { kind = "cap", a = ["BL", "BLB"] }
reason = "Bitline coupling checked in signoff"
`

func TestDecodeSpecExample(t *testing.T) {
	f, err := Decode("w.toml", []byte(specExample))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Waivers) != 3 || len(f.Warnings) > 0 {
		t.Fatalf("%+v %v", f.Waivers, f.Warnings)
	}
	w := f.Waivers[0]
	if w.Target.Kind != "device" || w.Target.A[0] != "MN12" || w.Target.B[0] != "XI3.M0" || w.Param != "w" ||
		w.Expect.A != "420n" || w.Expect.B != "450n" || w.Created != "2026-11-26" || w.Line != 3 {
		t.Errorf("w-0001 = %+v", w)
	}
	if f.Waivers[1].Query != "model:rm1 status:b-only" || f.Waivers[2].Target.A[1] != "BLB" {
		t.Errorf("waivers %+v", f.Waivers)
	}
}

func TestDecodeErrors(t *testing.T) {
	for _, tc := range []struct{ doc, msg string }{
		{"[[waiver]]\nid = \"x\"", "w.toml:1: missing version = 1"},
		{"version = 1\n[[waiver]]\nreason = \"r\"\nquery = \"a\"", "w.toml:2: waiver: id is required"},
		{"version = 1\n[[waiver]]\nid = \"x\"\nreason = \"r\"", "w.toml:2: waiver x: give either target or query"},
		{"version = 1\n[[waiver]]\nid = \"x\"\nquery = \"(model:x\"", "w.toml:2: waiver x: query:"},
		{"version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"device\", a = \"M1\" }\nexpect = { a = \"1\", b = \"2\" }", "w.toml:2: waiver x: expect needs param"},
		{"version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"cap\", a = \"N1\" }", "w.toml:4: target: a cap target names the two nets"},
		{"version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"wire\", a = \"N1\" }", "w.toml:4: target.kind: expected device, cap, res, net, option, param or a library row kind"},
		{"version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"model\", a = \"nch\" }", "w.toml:4: target: a model target takes name and section"},
		{"version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"family\", name = \"nch\", range = { lmin = \"1u\" } }", "w.toml:4: target: range and ordinal apply to model targets only"},
		{"version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"param\", name = \"dvth\" }\nparam = \"x\"", "w.toml:2: waiver x: a param target takes expect but not param"},
		{"version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"device\", name = \"M1\" }", "w.toml:4: target: section, name, range and ordinal apply to library targets only"},
		{"version = 1\n[[waiver]]\nid = \"x\"\nquery = \"a\"\n[[waiver]]\nid = \"x\"\nquery = \"b\"", "w.toml:5: waiver id \"x\" is already used on line 2"},
	} {
		_, err := Decode("w.toml", []byte(tc.doc))
		if err == nil || !strings.HasPrefix(err.Error(), tc.msg) {
			t.Errorf("%q: got %v, want %q", tc.doc, err, tc.msg)
		}
	}
}

func TestEditKeepsTheRestOfTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "w.toml")
	f, err := Load(path)
	if err != nil || f.Exists || len(f.Waivers) != 0 {
		t.Fatalf("missing file: %+v %v", f, err)
	}
	added, err := f.Add(Waiver{Target: &Target{Kind: KindDevice, A: []string{"MN1"}}, Param: "w", Expect: &Expect{A: "1u", B: "1.2u"}, Reason: "r \"1\"", Created: "2026-11-30"})
	if err != nil || added[0].ID != "w-0001" || !f.Exists {
		t.Fatalf("add: %+v %v", added, err)
	}
	// A hand-written file: comments must survive the edits.
	if err := os.WriteFile(path, []byte(specExample+"\n# trailing comment\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f, err = Load(path); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Add(Waiver{Query: "model:x", Reason: "new"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetReason("w-0001", "Upsized, checked"); err != nil {
		t.Fatal(err)
	}
	if err := f.Delete("w-0002"); err != nil {
		t.Fatal(err)
	}
	if err := f.Delete("nope"); err != ErrNotFound {
		t.Errorf("delete unknown: %v", err)
	}
	data, _ := os.ReadFile(path)
	s := string(data)
	for _, want := range []string{"# trailing comment", "reason = \"Upsized, checked\"", "id = \"w-0003\"", "id = \"w-0004\"", "version = 1\n\n[[waiver]]"} {
		if !strings.Contains(s, want) {
			t.Errorf("file lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "w-0002") || strings.Contains(s, "# waive every row") {
		t.Errorf("w-0002 kept:\n%s", s)
	}
	g, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, w := range g.Waivers {
		ids = append(ids, w.ID)
	}
	if strings.Join(ids, ",") != "w-0001,w-0003,w-0004" || g.Waivers[0].Expect.B != "450n" || g.Waivers[0].Created != "2026-11-26" {
		t.Errorf("read back: %v %+v", ids, g.Waivers[0])
	}
}

func row(id int, status, a, b string, changed []string, params ...diff.Param) compare.DeviceRow {
	r := compare.DeviceRow{ID: id, UnderlyingStatus: status, Row: diff.Row{Status: status, Changed: changed, Params: params}}
	if a != "" {
		r.A = &compare.DeviceSide{Path: a}
	}
	if b != "" {
		r.B = &compare.DeviceSide{Path: b}
	}
	return r
}

// Covers: REQ-CMP-070
func TestApply(t *testing.T) {
	r := &compare.Result{Options: compare.Defaults()}
	r.Options.Tolerance = 0.005
	r.Summary.Topology = "differs"
	r.Devices = []compare.DeviceRow{
		row(0, diff.Identical, "MN1", "MN1", nil),
		row(1, diff.Mismatch, "MN12", "XI3.M0", []string{"w"}, diff.Param{Name: "w", A: 420e-9, B: 450e-9}),
		row(2, diff.Mismatch, "MN13", "MN13", []string{"w", "l"}, diff.Param{Name: "w", A: 1e-6, B: 2e-6}, diff.Param{Name: "l", A: 1e-7, B: 2e-7}),
		row(3, diff.BOnly, "", "RM1", nil),
		row(4, diff.AOnly, "MP5", "", nil),
	}
	r.Capacitance = []compare.CapRow{{A: &compare.CapSide{Nets: [2]string{"BLB", "BL"}}, Outside: true}, {A: &compare.CapSide{Nets: [2]string{"X", "Y"}}}}
	r.Nets = []compare.NetRow{{A: "VDD", B: "vdd", RTotalA: 10, RTotalB: 20, ROutside: true}, {A: "OUT", B: "OUT", RTotalA: 5, RTotalB: 5}}
	r.Summary.Resistance = compare.ResSummary{Compared: true, Nets: 2, Outside: 1}
	f, err := Decode("w.toml", []byte(specExample+`
[[waiver]]
id = "w-0004"
target = { kind = "device", a = "mn13" }
param = "w"
reason = "only w"

[[waiver]]
id = "w-0005"
target = { kind = "device", a = "MN12" }
param = "w"
expect = { a = "400n", b = "450n" }
reason = "old values"

[[waiver]]
id = "w-0006"
target = { kind = "device", a = "MX9" }
reason = "gone"

[[waiver]]
id = "w-0007"
target = { kind = "device", a = "MN1", b = "MN1" }
reason = "nothing to waive"

[[waiver]]
id = "w-0008"
target = { kind = "cap", a = ["X", "Y"] }
reason = "within tolerance"

[[waiver]]
id = "w-0009"
query = "nonsense"
reason = "bad"

[[waiver]]
id = "w-0010"
target = { kind = "res", a = "vdd" }
reason = "power grid re-routed"

[[waiver]]
id = "w-0011"
target = { kind = "res", b = "OUT" }
reason = "within tolerance"

[[waiver]]
id = "w-0012"
target = { kind = "res", a = "GONE" }
reason = "gone"
`))
	if err != nil {
		t.Fatal(err)
	}
	match := func(q string) (func(int) bool, error) {
		switch q {
		case "model:rm1 status:b-only":
			return func(k int) bool { return k == 3 }, nil
		}
		return nil, &Error{Msg: "unknown field"}
	}
	Apply(r, f, match, parallel.New(3))
	want := map[string]string{
		"w-0001": "applied", "w-0002": "applied", "w-0003": "applied", "w-0004": "applied",
		"w-0005": "stale", "w-0006": "stale", "w-0007": "unused", "w-0008": "unused", "w-0009": "invalid",
		"w-0010": "applied", "w-0011": "unused", "w-0012": "stale",
	}
	for _, st := range r.Waivers {
		if st.Status != want[st.ID] {
			t.Errorf("%s: %s (%s), want %s", st.ID, st.Status, st.Message, want[st.ID])
		}
	}
	if m := r.Waivers[4].Message; m != "w changed: now 420n → 450n (expected 400n → 450n)" {
		t.Errorf("stale message %q", m)
	}
	statuses := []string{}
	for _, d := range r.Devices {
		statuses = append(statuses, d.Status+"/"+d.UnderlyingStatus)
	}
	if got := strings.Join(statuses, " "); got != "identical/identical waived/mismatch mismatch/mismatch waived/b-only a-only/a-only" {
		t.Errorf("statuses %s", got)
	}
	if strings.Join(r.Devices[1].WaivedBy, ",") != "w-0001" || strings.Join(r.Devices[2].WaivedBy, ",") != "w-0004" || r.Devices[2].Waived {
		t.Errorf("waived by %v %v", r.Devices[1].WaivedBy, r.Devices[2].WaivedBy)
	}
	if !r.Capacitance[0].Waived || r.Capacitance[0].Outside || r.Summary.Capacitance.Outside != 0 {
		t.Errorf("caps %+v", r.Capacitance)
	}
	if n := r.Nets[0]; !n.RWaived || n.ROutside || strings.Join(n.RWaivedBy, ",") != "w-0010" || r.Summary.Resistance.Outside != 0 {
		t.Errorf("resistance %+v %+v", r.Nets, r.Summary.Resistance)
	}
	if r.Summary.Differences != 2 || r.Summary.Devices.ByStatus["waived"] != 2 || r.Summary.Topology != "differs" {
		t.Errorf("summary %+v", r.Summary)
	}
}

func TestExpectText(t *testing.T) {
	for _, tc := range []struct {
		v    any
		want string
	}{{420e-9, "420n"}, {1.23456e-6, "1.23456e-06"}, {nil, ""}, {"nch_lvt", "nch_lvt"}} {
		if got := ExpectText(tc.v); got != tc.want {
			t.Errorf("ExpectText(%v) = %q, want %q", tc.v, got, tc.want)
		}
		if !expected(ExpectText(tc.v), tc.v, 0, 0) {
			t.Errorf("%v does not match its own expect text", tc.v)
		}
	}
}

// Review of PR 8: editing or deleting a waiver keeps the comments and
// keys around it, also those above the next waiver.
func TestEditKeepsNeighbourComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.toml")
	src := `version = 1

[[waiver]]
id = "w-0001"
# checked with the layout team
target = { kind = "device", a = "MN1" }
custom = "kept"
reason = "old"   # first reason

# approved by J. Doe, ticket 123
[[waiver]]
id = "w-0002"
query = "model:rm1"

# approved by A. Smith
[[waiver]]
id = "w-0003"
query = "model:rm2"
reason = """
two
lines"""
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetReason("w-0001", "new \"one\""); err != nil {
		t.Fatal(err)
	}
	if err := f.SetReason("w-0002", "added"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetReason("w-0003", "x"); err == nil || !strings.Contains(err.Error(), "spans several lines") {
		t.Errorf("multi-line reason: %v", err)
	}
	data, _ := os.ReadFile(path)
	s := string(data)
	for _, want := range []string{"# checked with the layout team", `custom = "kept"`, `reason = "new \"one\""  # first reason`,
		"# approved by J. Doe, ticket 123\n[[waiver]]\nid = \"w-0002\"\nquery = \"model:rm1\"\nreason = \"added\"\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("file lacks %q:\n%s", want, s)
		}
	}
	if err := f.Delete("w-0002"); err != nil {
		t.Fatal(err)
	}
	if err := f.Delete("w-0001"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	s = string(data)
	if !strings.Contains(s, "# approved by J. Doe, ticket 123") || !strings.Contains(s, "# approved by A. Smith\n[[waiver]]\nid = \"w-0003\"") ||
		strings.Contains(s, "w-0001") || strings.Contains(s, "w-0002") {
		t.Errorf("after deletes:\n%s", s)
	}
	if g, err := Load(path); err != nil || len(g.Waivers) != 1 || g.Waivers[0].Reason != "two\nlines" {
		t.Errorf("read back: %+v %v", g, err)
	}
}

func TestReservedWaiverID(t *testing.T) {
	if _, err := Decode("w.toml", []byte("version = 1\n[[waiver]]\nid = \"file\"\nquery = \"a\"\n")); err == nil {
		t.Error("waiver id file accepted")
	}
}

// Covers: REQ-CMP-104
//
// A waiver with expect covers only the commands of a cumulative option
// that have these values, and is stale when none has.
func TestApplyCumulativeSetting(t *testing.T) {
	row := func(id int, v string) compare.SettingRow {
		return compare.SettingRow{ID: id, Kind: "option", NameA: "xa_cmd", ValueA: &compare.SettingValue{Raw: v}, Status: diff.AOnly, UnderlyingStatus: diff.AOnly}
	}
	r := &compare.Result{Summary: compare.Summary{Settings: &compare.SettingsSummary{Compared: true}},
		Settings: []compare.SettingRow{row(0, `"core 2"`), row(1, `"speed 00.25"`)}}
	f, err := Decode("w.toml", []byte(`version = 1
[[waiver]]
id = "w1"
target = { kind = "option", a = "xa_cmd" }
expect = { a = "core 2", b = "" }
reason = "one command"
[[waiver]]
id = "w2"
target = { kind = "option", a = "xa_cmd" }
expect = { a = "speed 0 0.25", b = "" }
reason = "stale: words are kept apart"
`))
	if err != nil {
		t.Fatal(err)
	}
	Apply(r, f, nil, nil)
	if r.Settings[0].Status != diff.Waived || r.Settings[1].Status != diff.AOnly ||
		r.Waivers[0].Status != compare.WaiverApplied || r.Waivers[1].Status != compare.WaiverStale ||
		r.Waivers[1].Message != "no command of option A xa_cmd has the expected values speed 0 0.25 → —" {
		t.Errorf("rows %+v waivers %+v", r.Settings, r.Waivers)
	}
}

// Covers: REQ-CMP-102
//
// Settings targets: an option waived by its A name, a B-only parameter
// by its B name, and an option whose expected values changed (stale).
func TestApplySettings(t *testing.T) {
	num := func(raw string, n float64) *compare.SettingValue { return &compare.SettingValue{Raw: raw, Num: &n} }
	r := &compare.Result{Summary: compare.Summary{Topology: "matches", Settings: &compare.SettingsSummary{Compared: true}},
		Settings: []compare.SettingRow{
			{ID: 0, Kind: "option", NameA: "reltol", NameB: "RELTOL", ValueA: num("1e-3", 1e-3), ValueB: num("1e-4", 1e-4), Status: diff.Mismatch, UnderlyingStatus: diff.Mismatch},
			{ID: 1, Kind: "option", NameA: "abstol", NameB: "abstol", ValueA: num("1e-12", 1e-12), ValueB: num("1e-13", 1e-13), Status: diff.Mismatch, UnderlyingStatus: diff.Mismatch},
			{ID: 2, Kind: "param", NameB: "vdd", ValueB: num("0.8", 0.8), Status: diff.BOnly, UnderlyingStatus: diff.BOnly},
		}}
	f, err := Decode("w.toml", []byte(`version = 1
[[waiver]]
id = "w1"
target = { kind = "option", a = "RelTol" }
reason = "signoff accuracy"
[[waiver]]
id = "w2"
target = { kind = "param", b = "vdd" }
reason = "B only"
[[waiver]]
id = "w3"
target = { kind = "option", a = "abstol" }
expect = { a = "1e-12", b = "1e-14" }
reason = "stale"
[[waiver]]
id = "w4"
target = { kind = "option", a = "gmin" }
reason = "not found"
`))
	if err != nil {
		t.Fatal(err)
	}
	Apply(r, f, nil, nil)
	got := []string{r.Settings[0].Status, r.Settings[1].Status, r.Settings[2].Status}
	if got[0] != diff.Waived || got[1] != diff.Mismatch || got[2] != diff.Waived {
		t.Errorf("statuses %v", got)
	}
	states := map[string]string{}
	for _, w := range r.Waivers {
		states[w.ID] = w.Status
	}
	if states["w1"] != compare.WaiverApplied || states["w2"] != compare.WaiverApplied || states["w3"] != compare.WaiverStale || states["w4"] != compare.WaiverStale {
		t.Errorf("waiver states %v", states)
	}
	if s := r.Summary.Settings; s.Waived != 2 || s.Differences != 1 {
		t.Errorf("summary %+v", s)
	}
	if _, err := Decode("w.toml", []byte("version = 1\n[[waiver]]\nid = \"x\"\ntarget = { kind = \"option\", name = \"reltol\" }\nreason = \"r\"\n")); err == nil {
		t.Error("an option target with name must be refused")
	}
}
