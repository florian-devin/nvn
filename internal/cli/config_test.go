package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/config"
)

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The options of a golden case given in an options file, ./nvn.toml or
// a user preset give the same result as with --set (REQ-CFG-001).
func TestOptionsFileLayers(t *testing.T) {
	dir, _ := filepath.Abs(filepath.Join(compareCases, "param-tolerance"))
	want, wantCode, _ := runCase(t, dir, 1)
	want = withoutRun(t, want)
	tmp := t.TempDir()
	options := `version = 1
[options]
tolerance = "1%"
tolerance_per_param = { r = "10%" }
ignore_params = ["ad", "as"]
`
	run := func(name string, args []string, vars map[string]string, cwd string) {
		t.Helper()
		args = append(append([]string{"compare", "--json", "-", "--no-summary", "-j", "1"}, args...), filepath.Join(dir, "a"), filepath.Join(dir, "b"))
		e, out, errb := env(args, vars)
		e.Cwd = cwd
		code := Main(e)
		got := withoutRun(t, normalizeJSON(t, out.String(), dir))
		if code != wantCode || !bytes.Equal(got, want) {
			t.Errorf("%s: exit %d (want %d), result differs: %v; stderr: %s", name, code, wantCode, !bytes.Equal(got, want), errb.String())
		}
	}
	optPath := writeFile(t, filepath.Join(tmp, "opts.toml"), options)
	run("--options", []string{"--options", optPath}, nil, tmp)

	proj := filepath.Join(tmp, "proj")
	writeFile(t, filepath.Join(proj, "nvn.toml"), options)
	run("./nvn.toml", nil, nil, proj)

	cfgHome := filepath.Join(tmp, "cfg")
	writeFile(t, filepath.Join(cfgHome, "nvn", "presets", "p.toml"), strings.Replace(options, "version = 1\n", "version = 1\nname = \"Loose\"\n", 1))
	// The preset name is recorded in the result: compare it apart.
	args := []string{"compare", "--json", "-", "--no-summary", "-j", "1", "--preset", "loose", filepath.Join(dir, "a"), filepath.Join(dir, "b")}
	e, out, errb := env(args, map[string]string{"XDG_CONFIG_HOME": cfgHome})
	e.Cwd = tmp
	if code := Main(e); code != wantCode {
		t.Fatalf("--preset loose: exit %d; stderr %s", code, errb.String())
	}
	got := withoutRun(t, normalizeJSON(t, out.String(), dir))
	if !bytes.Equal(bytes.Replace(got, []byte(`"preset": "Loose"`), []byte(`"preset": "Schematic vs post-layout"`), 1), want) {
		t.Error("--preset loose: result differs")
	}
}

// withoutRun drops the run information (the option origins differ
// between layers) from an indented result.
func withoutRun(t *testing.T, b []byte) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "run")
	out, _ := json.MarshalIndent(m, "", "  ")
	return out
}

func normalizeJSON(t *testing.T, s, dir string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jsonIndent(&buf, s); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	return []byte(strings.ReplaceAll(buf.String(), dir, "."))
}

// Covers: REQ-CFG-002
func TestConfigErrors(t *testing.T) {
	tmp := t.TempDir()
	bad := writeFile(t, filepath.Join(tmp, "bad.toml"), "version = 1\n[options]\ntolerance = \"much\"\n")
	warn := writeFile(t, filepath.Join(tmp, "warn.toml"), "version = 1\nfuture_key = 1\n")
	for _, tc := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"compare", "--options", bad, "a", "b"}, ExitUsage, bad + ":3: options.tolerance: expected a percentage"},
		{[]string{"compare", "--config", filepath.Join(tmp, "none.toml"), "a", "b"}, ExitUsage, "none.toml: cannot read"},
		{[]string{"presets", "--config", warn}, ExitOK, warn + ":2: unknown key future_key"},
	} {
		e, _, errb := env(tc.args, nil)
		e.Cwd = tmp
		if code := Main(e); code != tc.code || !strings.Contains(errb.String(), tc.msg) {
			t.Errorf("%v: exit %d, stderr %q; want %d and %q", tc.args, code, errb.String(), tc.code, tc.msg)
		}
	}
}

func TestPresetsCommand(t *testing.T) {
	cfgHome := t.TempDir()
	writeFile(t, filepath.Join(cfgHome, "nvn", "config.toml"), "version = 1\ndefault_preset = \"SRAM\"\n")
	writeFile(t, filepath.Join(cfgHome, "nvn", "presets", "sram.toml"), `version = 1
name = "SRAM"
description = "SRAM PEX review"
base = "Post-layout vs post-layout"
[options]
tolerance = "2%"
net_map = { VDDA = "VDD" }
ignore_params_for = [{ model = "nch*", params = ["sa", "sb"] }]
shorts = [["a", "b"]]
[netlist.b]
top = "TOP"
`)
	vars := map[string]string{"XDG_CONFIG_HOME": cfgHome}
	e, out, errb := env([]string{"presets"}, vars)
	if code := Main(e); code != ExitOK {
		t.Fatalf("presets: %d %s", code, errb.String())
	}
	for _, s := range []string{"  Schematic vs post-layout\n", "User presets (" + filepath.Join(cfgHome, "nvn", "presets") + "):\n", "  SRAM (default) — SRAM PEX review\n"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("presets list lacks %q:\n%s", s, out.String())
		}
	}
	// show prints a preset file that reads back to the same options.
	for _, name := range []string{"sram", "Cross-simulator"} {
		e, out, errb = env([]string{"presets", "show", name}, vars)
		if code := Main(e); code != ExitOK {
			t.Fatalf("presets show: %d %s", code, errb.String())
		}
		f, err := config.Decode("show.toml", []byte(out.String()), config.KindPreset)
		if err != nil || len(f.Warnings) > 0 {
			t.Fatalf("show output does not read back: %v %v\n%s", err, f, out.String())
		}
		p := config.LoadPresets(filepath.Join(cfgHome, "nvn", "presets"))
		orig, _ := p.Resolve(name)
		effOrig := &config.Effective{Preset: orig}
		for _, f := range orig.Files {
			effOrig.After = append(effOrig.After, f.Settings...)
		}
		want, _, _ := effOrig.Apply()
		effShow := &config.Effective{Preset: &config.Chain{Name: f.Name, Builtin: orDefault(f.Base)}, After: f.Settings}
		got, _, err := effShow.Apply()
		if err != nil {
			t.Fatal(err)
		}
		if jsonOf(got) != jsonOf(want) {
			t.Errorf("%s: show output gives\n%s\nwant\n%s", name, jsonOf(got), jsonOf(want))
		}
	}
}

func orDefault(s string) string {
	if s == "" {
		return "Schematic vs post-layout"
	}
	return s
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func jsonIndent(buf *bytes.Buffer, s string) error { return json.Indent(buf, []byte(s), "", "  ") }

// Covers: Save as preset (specs/ui/screens/load-and-configure.md#footer-bar)
func TestPresetStoreSave(t *testing.T) {
	cfgHome := t.TempDir()
	vars := map[string]string{"XDG_CONFIG_HOME": cfgHome}
	writeFile(t, filepath.Join(cfgHome, "nvn", "config.toml"), "version = 1\n[options]\nmerge_series_r = true\n")
	e, _, errb := env(nil, vars)
	e.defaults()
	l, err := loadLayers(e, defaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	store := newPresetStore(e, l)
	if n := len(store.List()); n != 4 {
		t.Fatalf("%d presets", n)
	}
	o := store.List()[3].Options // Cross-simulator over the user config
	o.Tolerance, o.NetMap = 0.02, map[string]string{"VDDA": "VDD"}
	o.Preset = "Mine"
	path, err := store.Save("Mine", "my review", "Cross-simulator", o, false)
	if err != nil {
		t.Fatal(err, errb.String())
	}
	if path != filepath.Join(cfgHome, "nvn", "presets", "mine.toml") {
		t.Errorf("path %s", path)
	}
	list := store.List()
	if len(list) != 5 || list[4].Name != "Mine" || !list[4].User || list[4].Description != "my review" {
		t.Fatalf("list %+v", list)
	}
	if jsonOf(list[4].Options) != jsonOf(o) {
		t.Errorf("saved preset gives\n%s\nwant\n%s", jsonOf(list[4].Options), jsonOf(o))
	}
	if _, err := store.Save("mine", "", "Mine", o, false); err != config.ErrExists {
		t.Errorf("second save: %v", err)
	}
	// Saving again from the user preset keeps its built-in base.
	o.Tolerance = 0.03
	if _, err := store.Save("Mine", "", "Mine", o, true); err != nil {
		t.Fatal(err)
	}
	if f := config.LoadPresets(filepath.Join(cfgHome, "nvn", "presets")).Get("mine"); f == nil || f.Base != "Cross-simulator" {
		t.Errorf("overwritten preset %+v", f)
	}
	if err := store.Rename("Mine", "SRAM review"); err != nil {
		t.Fatal(err)
	}
	p := config.LoadPresets(filepath.Join(cfgHome, "nvn", "presets"))
	if f := p.Get("sram review"); f == nil || f.Path != path || p.Get("mine") != nil || store.List()[4].Name != "SRAM review" {
		t.Errorf("renamed: %+v %v", f, p.Names())
	}
	// Review of PR 8: a preset other presets are based on is neither
	// deleted nor renamed.
	writeFile(t, filepath.Join(cfgHome, "nvn", "presets", "team.toml"), "version = 1\nname = \"Team\"\nbase = \"sram review\"\n")
	store.reload()
	if err := store.Delete("SRAM review"); !errors.Is(err, config.ErrInUse) || !strings.Contains(err.Error(), "Team") {
		t.Errorf("delete a base: %v", err)
	}
	if err := store.Rename("SRAM review", "Other"); !errors.Is(err, config.ErrInUse) {
		t.Errorf("rename a base: %v", err)
	}
	os.Remove(filepath.Join(cfgHome, "nvn", "presets", "team.toml"))
	store.reload()
	// Export, then import under the same name (refused) and another one.
	data, err := store.Export("SRAM review")
	if err != nil || !strings.Contains(string(data), `name = "SRAM review"`) {
		t.Fatalf("export: %v %s", err, data)
	}
	if _, err := store.Import("x.toml", data, false); err != config.ErrExists {
		t.Errorf("import over an existing preset: %v", err)
	}
	other := strings.Replace(string(data), `name = "SRAM review"`, `name = "From a colleague"`, 1)
	if name, err := store.Import("colleague.toml", []byte(other), false); err != nil || name != "From a colleague" || len(store.List()) != 6 {
		t.Errorf("import: %q %v %d", name, err, len(store.List()))
	}
	noName := "version = 1\nbase = \"Cross-simulator\"\n[options]\ntolerance = \"2%\"\n"
	if name, err := store.Import("team pex.toml", []byte(noName), false); err != nil || name != "team pex" || store.List()[6].Options.Tolerance != 0.02 {
		t.Errorf("import without name: %q %v", name, err)
	}
	for _, bad := range []string{"version = 1\n[options]\ntolerance = \"x\"\n", "version = 1\nname = \"Cross-simulator\"\n", "version = 1\nname = \"y\"\nfuture = 1\n"} {
		if _, err := store.Import("bad.toml", []byte(bad), false); err == nil {
			t.Errorf("imported %q", bad)
		}
	}
	if err := store.Delete("SRAM review"); err != nil || len(store.List()) != 6 {
		t.Errorf("delete: %v %d", err, len(store.List()))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("preset file kept: %v", err)
	}
}

// Covers: REQ-CMP-070, REQ-CLI-007
func TestCompareWaivers(t *testing.T) {
	dir, _ := filepath.Abs(filepath.Join(compareCases, "param-tolerance"))
	tmp := t.TempDir()
	run := func(waivers string, extra ...string) (int, string, string) {
		t.Helper()
		path := writeFile(t, filepath.Join(tmp, "w.toml"), waivers)
		args := append([]string{"compare", "-j", "1", "--waivers", path}, extra...)
		args = append(append(args, caseArgs(t, dir)...), filepath.Join(dir, "a"), filepath.Join(dir, "b"))
		e, out, errb := env(args, nil)
		e.Cwd = tmp
		return Main(e), out.String(), errb.String()
	}
	all := `version = 1
[[waiver]]
id = "w-0001"
target = { kind = "device", a = "M1", b = "M1" }
param = "w"
expect = { a = "420n", b = "450n" }
reason = "upsized"
[[waiver]]
id = "w-0002"
query = "type:cap"
reason = "caps"
[[waiver]]
id = "w-0003"
target = { kind = "cap", a = ["c", "b"] }
reason = "coupling"
`
	code, out, errb := run(all)
	if code != ExitOK {
		t.Fatalf("all waived: exit %d\n%s%s", code, out, errb)
	}
	for _, s := range []string{"Topology matches · 0 differences", "2 waived", "w.toml: 3 applied, 0 unused, 0 stale, 0 invalid", "0 outside"} {
		if !strings.Contains(out, s) {
			t.Errorf("summary lacks %q:\n%s", s, out)
		}
	}
	code, out, _ = run(strings.Replace(all, `"420n"`, `"400n"`, 1), "--json", "-")
	if code != ExitDifferences {
		t.Errorf("stale waiver: exit %d", code)
	}
	var res struct {
		Waivers []struct{ ID, Status, Message string } `json:"waivers"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Waivers[0].Status != "stale" || res.Waivers[0].Message != "w changed: now 420n → 450n (expected 400n → 450n)" {
		t.Errorf("waivers %+v", res.Waivers)
	}
	if code, _, errb := run("version = 1\n[[waiver]]\nid = \"x\"\n"); code != ExitUsage || !strings.Contains(errb, "w.toml:2: waiver x: give either target or query") {
		t.Errorf("invalid file: exit %d %s", code, errb)
	}
	e, _, eb := env([]string{"compare", "--waivers", filepath.Join(tmp, "none.toml"), filepath.Join(dir, "a"), filepath.Join(dir, "b")}, nil)
	if code := Main(e); code != ExitInput || !strings.Contains(eb.String(), "none.toml: cannot read") {
		t.Errorf("missing file: exit %d %s", code, eb.String())
	}
}

// Covers: REQ-EXP-001 (CSV), REQ-CLI-006
func TestCompareCSVAndView(t *testing.T) {
	dir, _ := filepath.Abs(filepath.Join(compareCases, "param-tolerance"))
	out := t.TempDir()
	args := append([]string{"compare", "-j", "2", "--no-summary", "--csv", out, "--csv-params", "w,l", "--view", "type:nmos,pmos",
		"--report", filepath.Join(out, "sub", "report.html")},
		caseArgs(t, dir)...)
	e, _, errb := env(append(args, filepath.Join(dir, "a"), filepath.Join(dir, "b")), nil)
	if code := Main(e); code != ExitDifferences {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// The view rule of the UI: no status clause lists the differences
	// only (review of PR 8), so M2 (identical) is left out.
	dev := strings.Split(strings.TrimSpace(read("devices.csv")), "\n")
	if len(dev) != 2 || dev[0] != "status,underlying_status,kind,model_a,model_b,path_a,path_b,nets_a,nets_b,changed,delta_max,summary,waived,method,merged_a,merged_b,source_a,source_b,model_changed,modelcard,group,w_a,w_b,l_a,l_b" {
		t.Fatalf("devices.csv:\n%s", strings.Join(dev, "\n"))
	}
	if html := read("sub/report.html"); !strings.Contains(html, "<title>top vs top — nvn report</title>") || !strings.Contains(html, "type:nmos,pmos") {
		t.Error("report not written or without the view query")
	}
	m1 := dev[1]
	for _, s := range []string{"mismatch,mismatch,nmos,nch,nch,M1,M1,d=a;g=b;s=c;b=0,d=a;g=b;s=c;b=0,w,", ",4.2e-07,4.5e-07,1e-07,1e-07", dir + "/a/top.cir:4,"} {
		if !strings.Contains(m1, s) {
			t.Errorf("M1 row lacks %q: %s", s, m1)
		}
	}
	caps := read("capacitance.csv")
	if !strings.HasPrefix(caps, "net_a1,net_a2,net_b1,net_b2,c_a,c_b,count_a,count_b,delta,outside,unmatched,waived,factor\n") || !strings.Contains(caps, ",1e-14,1.2e-14,1,1,") {
		t.Errorf("capacitance.csv:\n%s", caps)
	}
	if lines := strings.Count(read("nets.csv"), "\n"); lines != 5 {
		t.Errorf("nets.csv has %d lines", lines)
	}
	if s := read("subcircuits.csv"); s != "cell_a,cell_b,path,status,devices_a,devices_b,differences\n" {
		t.Errorf("subcircuits.csv of a flat design: %q", s)
	}
	withIdentical := append(append([]string{}, args...), "--view", "type:nmos status:identical,mismatch", filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	if e, _, errb := env(withIdentical, nil); Main(e) != ExitDifferences {
		t.Fatalf("view with identical: %s", errb.String())
	}
	if n := strings.Count(read("devices.csv"), "\n"); n != 3 {
		t.Errorf("status:identical,mismatch: %d lines, want 3", n)
	}
	e, _, errb = env(append(args[:len(args):len(args)], "--view", "modle:x", filepath.Join(dir, "a"), filepath.Join(dir, "b")), nil)
	if code := Main(e); code != ExitUsage || !strings.Contains(errb.String(), "--view:") {
		t.Errorf("bad view: exit %d %s", code, errb.String())
	}
}

// nvn compare does not depend on the state of the UI.
func TestBatchIgnoresState(t *testing.T) {
	dir, _ := filepath.Abs(filepath.Join(compareCases, "param-tolerance"))
	state := t.TempDir()
	writeFile(t, filepath.Join(state, "nvn", "state.toml"), "version = 1\nlast_preset = \"Cross-simulator\"\n")
	e, out, _ := env([]string{"compare", "--json", "-", filepath.Join(dir, "a"), filepath.Join(dir, "b")}, map[string]string{"XDG_STATE_HOME": state})
	Main(e)
	if !strings.Contains(out.String(), `"preset":"Schematic vs post-layout"`) {
		t.Error("the batch run used the last preset of the UI")
	}
}

// Review of PR 8: a pattern with a comma in a configuration file reaches
// the parser whole.
func TestListOptionsWithCommas(t *testing.T) {
	tmp := t.TempDir()
	opts := writeFile(t, filepath.Join(tmp, "o.toml"), "version = 1\n[netlist]\nparasitic_name_patterns = ['^r[0-9]{1,3}$']\nblackbox_cells = [\"x{a,b}\"]\n")
	o, err := parseArgs([]string{"parse", "--options", opts, filepath.Join(compareCases, "param-tolerance", "a")})
	if err != nil {
		t.Fatal(err)
	}
	e, _, errb := env(nil, nil)
	e.defaults()
	e.Cwd = tmp
	l, err := loadLayers(e, o)
	if err != nil {
		t.Fatal(err, errb.String())
	}
	po, err := parseOptionsFrom(e, o, 1, l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(po.ParasiticNamePatterns, " ") != "^r[0-9]{1,3}$" || strings.Join(po.BlackboxCells, " ") != "x{a,b}" {
		t.Errorf("patterns %q, cells %q", po.ParasiticNamePatterns, po.BlackboxCells)
	}
}
