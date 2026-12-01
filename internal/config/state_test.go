package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateRoundTripAndLastPreset(t *testing.T) {
	path := StateFile(func(k string) string { return map[string]string{"XDG_STATE_HOME": t.TempDir()}[k] })
	st, err := LoadState(path)
	if err != nil || st.LastPreset != "" || len(st.RecentPaths) != 0 {
		t.Fatalf("missing file: %+v %v", st, err)
	}
	st.LastPreset, st.RecentPaths = "Cross-simulator", []string{"/d/a \"x\".cir", "/d/b"}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(path)
	if err != nil || got.LastPreset != "Cross-simulator" || len(got.RecentPaths) != 2 || got.RecentPaths[0] != "/d/a \"x\".cir" {
		t.Errorf("read back: %+v %v", got, err)
	}
	os.WriteFile(path, []byte("version = 1\nrecent_paths = [\n"), 0o644)
	if st, err := LoadState(path); err == nil || len(st.RecentPaths) != 0 {
		t.Errorf("invalid file: %+v %v", st, err)
	}
	if StateFile(func(k string) string { return map[string]string{"HOME": "/home/u"}[k] }) != filepath.Join("/home/u", ".local", "state", "nvn", "state.toml") {
		t.Error("default state file")
	}

	p := LoadPresets("")
	eff, _ := Resolve(Inputs{Presets: p, LastPreset: "cross-simulator"})
	if eff.Preset.Name != "Cross-simulator" {
		t.Errorf("last preset not used: %s", eff.Preset.Name)
	}
	eff, err = Resolve(Inputs{Presets: p, LastPreset: "Gone"})
	if err != nil || eff.Preset.Name != "Schematic vs post-layout" {
		t.Errorf("missing last preset: %v %v", eff, err)
	}
	eff, _ = Resolve(Inputs{Presets: p, LastPreset: "Cross-simulator", Config: &File{DefaultPreset: "Schematic vs schematic"}})
	if eff.Preset.Name != "Schematic vs schematic" {
		t.Errorf("default_preset should win over the last preset: %s", eff.Preset.Name)
	}
}
