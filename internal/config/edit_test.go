package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditKeepsComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nvn", "config.toml")
	// A missing file is created.
	if err := Edit(path, map[string]string{"page_size": "250"}, nil); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path, KindConfig)
	if err != nil || f.PageSize != 250 {
		t.Fatalf("created: %+v %v", f, err)
	}
	src := `# my config
version = 1
default_preset = "Old"   # chosen by hand
jobs = 4

[netlist]
include_paths = [
  "/pdk/a",   # first
]

[[saved_filter]]
view = "devices"
name = "Mine"
query = "status:mismatch"

[options]
tolerance = "1%"
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	filters := []SavedFilter{{View: "nets", Name: "Unmatched", Query: "method:unmatched"}, {View: "devices", Name: "W \"big\"", Query: "delta.w>10%"}}
	if err := Edit(path, map[string]string{"default_preset": `"SRAM"`, "jobs": "", "idle_timeout": `"30m"`,
		"hidden_builtin_filters": `["devices/W-only changes"]`}, &filters); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	s := string(data)
	for _, want := range []string{"# my config", "default_preset = \"SRAM\"\n", "idle_timeout = \"30m\"", "\"/pdk/a\",   # first", "[options]\ntolerance = \"1%\""} {
		if !strings.Contains(s, want) {
			t.Errorf("edited file lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "jobs") || strings.Contains(s, "Mine") {
		t.Errorf("removed key or filter kept:\n%s", s)
	}
	f, err = Load(path, KindConfig)
	if err != nil {
		t.Fatal(err)
	}
	if f.DefaultPreset != "SRAM" || f.Jobs != nil || len(f.SavedFilters) != 2 || f.SavedFilters[1].Name != `W "big"` || f.HiddenFilters[0] != "devices/W-only changes" {
		t.Errorf("read back: %+v", f)
	}
	got, builtin := Filters(f)
	if len(got) != 6 || !builtin[3] || builtin[4] || got[4].Name != "Unmatched" {
		t.Errorf("filters: %v %v", got, builtin)
	}
	// A multi-line value is not edited.
	if err := Edit(path, nil, nil); err != nil {
		t.Errorf("no-op edit: %v", err)
	}
	os.WriteFile(path, []byte("version = 1\nhidden_builtin_filters = [\n  \"a/b\",\n]\n"), 0o644)
	if err := Edit(path, map[string]string{"hidden_builtin_filters": "[]"}, nil); err == nil || !strings.Contains(err.Error(), "spans several lines") {
		t.Errorf("multi-line: %v", err)
	}
}
