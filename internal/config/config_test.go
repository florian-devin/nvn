package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The example files of specs/config/presets-and-config.md decode.
func TestSpecExamples(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "presets/sram-pex.toml", `# ~/.config/nvn/presets/sram-pex.toml
version = 1
name = "SRAM PEX review"
description = "Schematic vs Calibre PEX for SRAM macros"
base = "Schematic vs post-layout"

[options]
tolerance = "1%"
ignore_params = ["ad", "as", "pd", "ps", "sa", "sb"]
exclude = ["cell:decap*"]
net_map = { "VDDA" = "VDD" }
`)
	cfgPath := write(t, dir, "config.toml", `# ~/.config/nvn/config.toml
version = 1
default_preset = "SRAM PEX review"
jobs = 0                # use every core allocated to the LSF job
idle_timeout = "15m"
page_size = 100

[netlist]
include_paths = ["/pdk/n7/models"]
model_library_globs = ["/pdk/**"]

[[saved_filter]]
view = "devices"
name = "Big W changes"
query = "changed:w delta.w>10%"
`)
	cfg, err := Load(cfgPath, KindConfig)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Warnings) > 0 {
		t.Errorf("warnings: %v", cfg.Warnings)
	}
	if cfg.Jobs == nil || *cfg.Jobs != 0 || cfg.IdleTimeout == nil || cfg.IdleTimeout.Minutes() != 15 || cfg.PageSize != 100 {
		t.Errorf("general settings: %+v", cfg)
	}
	if len(cfg.SavedFilters) != 1 || cfg.SavedFilters[0].Query != "changed:w delta.w>10%" {
		t.Errorf("saved filters: %+v", cfg.SavedFilters)
	}
	presets := LoadPresets(filepath.Join(dir, "presets"))
	if len(presets.Errors) > 0 {
		t.Fatal(presets.Errors)
	}
	eff, err := Resolve(Inputs{Config: cfg, Presets: presets})
	if err != nil {
		t.Fatal(err)
	}
	co, origins, err := eff.Apply()
	if err != nil {
		t.Fatal(err)
	}
	if co.Preset != "SRAM PEX review" || co.Tolerance != 0.01 || co.NetMap["VDDA"] != "VDD" ||
		strings.Join(co.IgnoreParams, " ") != "ad as pd ps sa sb" || co.Exclude[0] != "cell:decap*" {
		t.Errorf("options: %+v", co)
	}
	// From the built-in base.
	if co.NetNames != "exact" || co.IgnoreInstanceNames || co.CapTolerance != 0.005 {
		t.Errorf("base preset not applied: %+v", co)
	}
	if o := origins["tolerance"]; o.Layer != LayerPreset || o.Name != "SRAM PEX review" || o.Line != 8 {
		t.Errorf("origin of tolerance: %+v", o)
	}
	if o := origins["net_names"]; o.Layer != LayerPreset || o.Name != "Schematic vs post-layout" {
		t.Errorf("origin of net_names: %+v", o)
	}
	nl := eff.Netlist()
	if len(nl) != 2 || nl[0].Key != "netlist.include_paths" || nl[0].Value != "/pdk/n7/models" {
		t.Errorf("netlist settings: %+v", nl)
	}
}

// Covers: REQ-CFG-001
func TestLayerOrder(t *testing.T) {
	dir := t.TempDir()
	cfg := mustDecode(t, KindConfig, `version = 1
[options]
tolerance = "3%"
merge_series_r = true
min_cap = "1f"
`)
	presets := LoadPresets(dir)
	opts := mustDecode(t, KindOptions, `version = 1
preset = "Cross-simulator"
[options]
merge_series_r = false
match_model = false
[netlist.b]
top = "TOP_B"
`)
	flags := []Setting{{Key: "match_model", Value: "true", Origin: Origin{Layer: LayerFlags}}, {Key: "netlist.top", Value: "T"}}
	eff, err := Resolve(Inputs{Config: cfg, Presets: presets, Options: opts, Flags: flags})
	if err != nil {
		t.Fatal(err)
	}
	co, origins, err := eff.Apply()
	if err != nil {
		t.Fatal(err)
	}
	// The built-in preset (from the options file) overrides the user
	// config for the options it sets; the rest of the config stays.
	if co.Preset != "Cross-simulator" || co.Tolerance != 0.0001 || co.MinCap != 0 {
		t.Errorf("preset over config: %+v", co)
	}
	if co.MergeSeriesR || !co.MatchModel {
		t.Errorf("options file and flags: merge_series_r %v match_model %v", co.MergeSeriesR, co.MatchModel)
	}
	if origins["merge_series_r"].Layer != LayerOptions || origins["match_model"].Layer != LayerFlags {
		t.Errorf("origins: %+v", origins)
	}
	if a, b := eff.TopCells(); a != "T" || b != "T" {
		t.Errorf("top cells %q %q (flags come last)", a, b)
	}
	// A command-line preset wins over the options file's.
	eff, _ = Resolve(Inputs{Config: cfg, Presets: presets, Options: opts, Preset: "schematic vs schematic"})
	if eff.Preset.Name != "Schematic vs schematic" {
		t.Errorf("preset %q", eff.Preset.Name)
	}
}

func mustDecode(t *testing.T, kind Kind, s string) *File {
	t.Helper()
	f, err := Decode("f.toml", []byte(s), kind)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// Covers: REQ-CFG-002
func TestErrorsAndWarnings(t *testing.T) {
	for _, tc := range []struct {
		kind Kind
		doc  string
		err  string
	}{
		{KindConfig, "jobs = 1", "f.toml:1: missing version = 1"},
		{KindConfig, "version = 2", "f.toml:1: version 2 is not supported"},
		{KindConfig, "version = 1\njobs = -1", "f.toml:2: jobs: expected a non-negative integer"},
		{KindConfig, "version = 1\nidle_timeout = 15", "f.toml:2: idle_timeout: expected a duration"},
		{KindConfig, "version = 1\nwindow = \"yes\"", "f.toml:2: window: expected \"auto\", \"always\" or \"never\""},
		{KindConfig, "version = 1\nwindow_timeout = \"0s\"", "f.toml:2: window_timeout: expected a positive duration"},
		{KindConfig, "version = 1\nmemory_limit = \"lots\"", "f.toml:2: memory_limit: expected a size"},
		{KindPreset, "version = 1\n[options]\ntolerance = true", "f.toml:3: options.tolerance: expected a percentage"},
		{KindPreset, "version = 1\n[options]\nnet_names = \"fuzzy\"", "f.toml:3: options.net_names: expected exact, ports or auto"},
		{KindOptions, "version = 1\n[netlist.a]\ndialect = \"verilog\"", "f.toml:3: netlist.a.dialect: expected auto, spice"},
		{KindOptions, "version = 1\n[options]\nexclude = [\"kind:\"]", "f.toml:3: options.exclude:"},
		{KindOptions, "version = 1\n[options]\nshorts = [[\"a\"]]", "f.toml:3: options.shorts: expected pairs"},
		{KindOptions, "version = 1\nx = ", "f.toml:2:"},
		{KindConfig, "version = 1\n[[saved_filter]]\nview = \"devices\"", "f.toml:2: saved_filter: name and query are required"},
	} {
		_, err := Decode("f.toml", []byte(tc.doc), tc.kind)
		if err == nil || !strings.HasPrefix(err.Error(), tc.err) {
			t.Errorf("%q: got %v, want %q", tc.doc, err, tc.err)
		}
	}
	f := mustDecode(t, KindOptions, "version = 1\ntolerance = \"1%\"\nfuture = 1\n[options]\nscale = 1\n[netlist]\nwhatever = 2\n")
	want := []string{
		"f.toml:2: unknown key tolerance (comparison options go under [options])",
		"f.toml:3: unknown key future",
		"f.toml:5: unknown key options.scale (netlist options go under [netlist])",
		"f.toml:7: unknown key netlist.whatever",
	}
	if strings.Join(f.Warnings, "\n") != strings.Join(want, "\n") {
		t.Errorf("warnings:\n%s\nwant:\n%s", strings.Join(f.Warnings, "\n"), strings.Join(want, "\n"))
	}
}

func TestTextForms(t *testing.T) {
	f := mustDecode(t, KindOptions, `version = 1
[options]
shorts = [["VDD", "VDDA"], ["VSS", "GND"]]
device_map = [["MN12", "XI3.M0"], ["X1/MP1", "X1/MP1_2"]]
param_aliases = { mos = { wf = "w" } }
param_defaults = { mos = { nf = 1 } }
ignore_params_for = [{ model = "nch*", params = ["sa", "sb"] }]
exclude = ["kind:cap", "cell:x* kind:nmos"]
min_cap = 1e-17
tolerance = 0.01
[netlist]
defines = { vdd = "1.8", corner = "tt" }
recursive = true
`)
	co := compare.Defaults()
	for _, s := range f.Settings {
		if strings.HasPrefix(s.Key, "netlist.") {
			continue
		}
		if err := co.Set(s.Key, s.Value); err != nil {
			t.Fatalf("%s = %q: %v", s.Key, s.Value, err)
		}
	}
	if len(co.DeviceMap) != 2 || co.DeviceMap[1] != [2]string{"X1/MP1", "X1/MP1_2"} {
		t.Errorf("device_map: %v", co.DeviceMap)
	}
	if got := FormatOptions(co)["device_map"]; got != `[["MN12", "XI3.M0"], ["X1/MP1", "X1/MP1_2"]]` {
		t.Errorf("device_map written as %s", got)
	}
	if len(co.Shorts) != 2 || co.Shorts[1] != [2]string{"VSS", "GND"} || co.ParamAliases["mos"]["wf"] != "w" ||
		co.IgnoreParamsFor[0].Model != "nch*" || len(co.IgnoreParamsFor[0].Params) != 2 ||
		len(co.Exclude) != 2 || co.MinCap != 1e-17 || co.Tolerance != 0.01 {
		t.Errorf("options: %+v", co)
	}
	last := f.Settings[len(f.Settings)-2]
	if last.Key != "netlist.defines" || last.Value != "vdd=1.8,corner=tt" {
		t.Errorf("defines: %+v", last)
	}
}

// The library options read from TOML and write back the same
// (specs/config/presets-and-config.md#comparison-options).
func TestLibraryOptions(t *testing.T) {
	text := `version = 1
[options]
compare_mode = "libraries"
sections = ["tt", "ff"]
section_map = { "(file)" = "ff", tt = "typical" }
bin_range_params = ["lmin", "lmax", "nfinmin", "nfinmax"]
compare_section_params = false
model_param_defaults = [{ model = "nch*", params = { k2 = 0, vth0 = "0.4" } }]
`
	f := mustDecode(t, KindOptions, text)
	co := compare.Defaults()
	for _, s := range f.Settings {
		if err := co.Set(s.Key, s.Value); err != nil {
			t.Fatalf("%s = %q: %v", s.Key, s.Value, err)
		}
	}
	d := co.ModelParamDefaults
	if co.CompareMode != "libraries" || strings.Join(co.Sections, ",") != "tt,ff" || co.SectionMap["(file)"] != "ff" ||
		co.SectionMap["tt"] != "typical" || len(co.BinRangeParams) != 4 || co.CompareSectionParams ||
		len(d) != 1 || d[0].Model != "nch*" || d[0].Params["k2"] != 0 || d[0].Params["vth0"] != 0.4 {
		t.Fatalf("options: %+v", co)
	}
	// Written back as TOML (saved presets), they read the same.
	var b strings.Builder
	b.WriteString("version = 1\n[options]\n")
	formatted := FormatOptions(co)
	for _, k := range []string{"compare_mode", "sections", "section_map", "bin_range_params", "compare_section_params", "model_param_defaults"} {
		b.WriteString(k + " = " + formatted[k] + "\n")
	}
	again := compare.Defaults()
	for _, s := range mustDecode(t, KindOptions, b.String()).Settings {
		if err := again.Set(s.Key, s.Value); err != nil {
			t.Fatalf("%s = %q: %v\n%s", s.Key, s.Value, err, b.String())
		}
	}
	if FormatOptions(again)["model_param_defaults"] != formatted["model_param_defaults"] || again.SectionMap["(file)"] != "ff" {
		t.Errorf("round trip:\n%s", b.String())
	}
	for _, bad := range []string{`compare_mode = "both"`, `bin_range_params = ["lmin"]`, `model_param_defaults = [{ model = "n", params = { k2 = "x" } }]`} {
		if _, err := Decode("o.toml", []byte("version = 1\n[options]\n"+bad+"\n"), KindOptions); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestPresets(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.toml", "version = 1\nname = \"A\"\nbase = \"B\"\n[options]\ntolerance = \"2%\"\n")
	write(t, dir, "b.toml", "version = 1\n[options]\nmerge_series_r = true\ntolerance = \"5%\"\n")
	write(t, dir, "loop.toml", "version = 1\nbase = \"loop\"\n")
	write(t, dir, "bad.toml", "version = 1\n[options]\ntolerance = \"x\"\n")
	write(t, dir, "builtin.toml", "version = 1\nname = \"Cross-simulator\"\n")
	p := LoadPresets(dir)
	if strings.Join(p.Names(), ",") != "A,b,loop" || len(p.Errors) != 2 {
		t.Fatalf("names %v errors %v", p.Names(), p.Errors)
	}
	c, err := p.Resolve("a")
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "A" || c.Builtin != compare.DefaultPreset || len(c.Files) != 2 || c.Files[0].Name != "b" {
		t.Errorf("chain %+v", c)
	}
	eff := &Effective{Preset: c}
	for _, f := range c.Files {
		eff.After = append(eff.After, f.Settings...)
	}
	co, _, err := eff.Apply()
	if err != nil || co.Tolerance != 0.02 || !co.MergeSeriesR {
		t.Errorf("A over b: %+v %v", co, err)
	}
	if _, err := p.Resolve("loop"); err == nil || !strings.Contains(err.Error(), "its own base") {
		t.Errorf("loop: %v", err)
	}
	if _, err := p.Resolve("nope"); err == nil || !strings.Contains(err.Error(), "user presets: A, b, loop") {
		t.Errorf("unknown: %v", err)
	}
	// A preset file given by path.
	c, err = p.Resolve(filepath.Join(dir, "b.toml"))
	if err != nil || c.Name != "b" {
		t.Errorf("by path: %+v %v", c, err)
	}
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	o := compare.Defaults()
	_ = o.ApplyPreset("Cross-simulator")
	o.Tolerance = 0.01
	o.NetMap = map[string]string{"VDDA": "VDD"}
	o.Exclude = []string{"cell:x* kind:nmos", "kind:cap"}
	o.IgnoreParamsFor = append(o.IgnoreParamsFor, diff.ModelIgnore{Model: "nch*", Params: []string{"sa", "sb"}})
	o.Shorts = [][2]string{{"a", "b"}}
	o.ParamAliases = map[string]map[string]string{"mos": {"wf": "w"}}
	o.CapTolerance = 0.02
	path, err := Save(dir, "My \"PEX\" review", "desc", "cross-simulator", o, false, LoadPresets(dir))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "my-pex-review.toml" {
		t.Errorf("path %s", path)
	}
	data, _ := os.ReadFile(path)
	// Only the options that differ from the base are written.
	if strings.Contains(string(data), "merge_caps") || !strings.Contains(string(data), "tolerance = 0.01\n") {
		t.Errorf("file:\n%s", data)
	}
	p := LoadPresets(dir)
	f := p.Get("my \"pex\" review")
	if f == nil || f.Base != "Cross-simulator" || f.Description != "desc" || len(f.Warnings) > 0 {
		t.Fatalf("read back: %+v %v", f, p.Errors)
	}
	c, err := p.Resolve(f.Name)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := (&Effective{Preset: c, After: f.Settings}).Apply()
	if err != nil {
		t.Fatal(err)
	}
	o.Preset = f.Name
	if a, b := fmt.Sprint(FormatOptions(got)), fmt.Sprint(FormatOptions(o)); a != b {
		t.Errorf("round trip:\n%s\nwant\n%s", a, b)
	}
	if _, err := Save(dir, "my \"PEX\" REVIEW", "", "", o, false, p); err != ErrExists {
		t.Errorf("second save: %v", err)
	}
	if path2, err := Save(dir, "My \"PEX\" review", "", "", o, true, p); err != nil || path2 != path {
		t.Errorf("overwrite: %v %s", err, path2)
	}
	if _, err := Save(dir, "schematic VS schematic", "", "", o, true, p); err == nil {
		t.Error("saved over a built-in preset")
	}
	if _, err := Save(dir, "my pex review", "", "", o, false, LoadPresets(dir)); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("same file name: %v", err)
	}
}

// Covers: REQ-CLI-011 (config key window), REQ-CLI-012 (window_timeout)
func TestWindowKeys(t *testing.T) {
	f, err := Decode("f.toml", []byte("version = 1\nwindow = \"never\"\nwindow_timeout = \"40s\"\n"), KindConfig)
	if err != nil {
		t.Fatal(err)
	}
	if f.Window != "never" || f.WindowTimeout == nil || f.WindowTimeout.Seconds() != 40 || len(f.Warnings) != 0 {
		t.Fatalf("%+v", f)
	}
}
