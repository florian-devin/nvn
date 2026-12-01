package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/server/api"
)

func names(fs []api.SavedFilter) string {
	var out []string
	for _, f := range fs {
		s := f.View + "/" + f.Name
		if f.Builtin {
			s += "*"
		}
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

func TestSettingsAndSavedFilters(t *testing.T) {
	s := newTestSession(t, 1)
	if st := s.Settings(); st.Editable || st.PageSize != 100 || len(st.Filters) != 5 {
		t.Errorf("no config: %+v", st)
	}
	if _, err := s.SaveFilter("devices", "x", api.SavedFilterRequest{Query: "status:mismatch"}); err == nil {
		t.Error("saved without a config file")
	}
	s.cfg.ConfigFile = filepath.Join(t.TempDir(), "nvn", "config.toml")
	ps, size, idle := "Cross-simulator", 250, "30m"
	st, err := s.UpdateSettings(api.SettingsPatch{DefaultPreset: &ps, PageSize: &size, IdleTimeout: &idle})
	if err != nil || st.DefaultPreset != "Cross-simulator" || st.PageSize != 250 || st.IdleTimeout != "30m0s" || !st.Editable {
		t.Fatalf("update: %+v %v", st, err)
	}
	bad := "Nope"
	if _, err := s.UpdateSettings(api.SettingsPatch{DefaultPreset: &bad}); err == nil {
		t.Error("unknown preset accepted")
	}
	st, err = s.SaveFilter("devices", "Big W", api.SavedFilterRequest{Query: "changed:w delta.w>10%"})
	if err != nil || !strings.HasSuffix(names(st.Filters), "devices/Big W") {
		t.Fatalf("save: %v %v", names(st.Filters), err)
	}
	if _, err := s.SaveFilter("devices", "big w", api.SavedFilterRequest{Query: "status:a-only"}); err == nil || err.(*Error).Code != "FLT-E-FILTER-EXISTS" {
		t.Errorf("duplicate: %v", err)
	}
	for _, tc := range []struct{ view, name, q, code string }{
		{"devices", "x", "modle:x", "FLT-E-QUERY"},
		{"devices", "x", " ", "FLT-E-QUERY"},
		{"source", "x", "a", "API-E-BAD-REQUEST"},
		{"nets", "", "method:unmatched", "FLT-E-FILTER-NAME"},
	} {
		if _, err := s.SaveFilter(tc.view, tc.name, api.SavedFilterRequest{Query: tc.q}); err == nil || err.(*Error).Code != tc.code {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	// Renaming a built-in filter hides it; deleting one hides it too.
	st, err = s.SaveFilter("devices", "Extra in B", api.SavedFilterRequest{Query: "status:b-only", Rename: "Extra devices in B"})
	if err != nil || strings.Contains(names(st.Filters), "Extra devices in B") {
		t.Errorf("rename built-in: %v %v", names(st.Filters), err)
	}
	if st, err = s.DeleteFilter("devices", "W-only changes"); err != nil || strings.Contains(names(st.Filters), "W-only") {
		t.Errorf("delete built-in: %v %v", names(st.Filters), err)
	}
	if st, err = s.DeleteFilter("devices", "big w"); err != nil || strings.Contains(names(st.Filters), "Big W") {
		t.Errorf("delete: %v %v", names(st.Filters), err)
	}
	if _, err := s.DeleteFilter("devices", "big w"); err == nil {
		t.Error("deleted twice")
	}
	if st, err = s.RestoreFilters(); err != nil || names(st.Filters) != "devices/Size changes > 5 %*,devices/Missing transistors*,devices/Extra devices in B*,devices/W-only changes*,devices/Gate on word lines*,devices/Extra in B" {
		t.Errorf("restore: %v %v", names(st.Filters), err)
	}
	data, _ := os.ReadFile(s.cfg.ConfigFile)
	if !strings.Contains(string(data), "page_size = 250") || strings.Contains(string(data), "hidden_builtin_filters") {
		t.Errorf("config file:\n%s", data)
	}
}

// memPresets is a preset store in memory.
type memPresets struct{ list []Preset }

func (m *memPresets) List() []Preset { return m.list }
func (m *memPresets) Save(name, _, _ string, o compare.Options, _ bool) (string, error) {
	m.list = append(m.list, Preset{Name: name, User: true, Options: o})
	return "/p/" + name + ".toml", nil
}
func (m *memPresets) Delete(name string) error {
	for i, p := range m.list {
		if p.Name == name {
			m.list = append(m.list[:i], m.list[i+1:]...)
		}
	}
	return nil
}
func (m *memPresets) Export(name string) ([]byte, error)          { return []byte("version = 1\n"), nil }
func (m *memPresets) Import(string, []byte, bool) (string, error) { return "", nil }
func (m *memPresets) Rename(name, to string) error {
	for i := range m.list {
		if m.list[i].Name == name {
			m.list[i].Name = to
		}
	}
	return nil
}

func TestRenameAndDeletePreset(t *testing.T) {
	s := newTestSession(t, 1)
	store := &memPresets{list: append(BuiltinPresets(), Preset{Name: "Mine", User: true}, Preset{Name: "Other", User: true})}
	s.cfg.Presets = store
	s.cfg.ConfigFile = filepath.Join(t.TempDir(), "config.toml")
	mine := "Mine"
	if _, err := s.UpdateSettings(api.SettingsPatch{DefaultPreset: &mine}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RenamePreset("Cross-simulator", api.PresetPatch{Name: "x"}); err == nil {
		t.Error("renamed a built-in preset")
	}
	if _, err := s.RenamePreset("mine", api.PresetPatch{Name: "other"}); err == nil || err.(*Error).Code != "CFG-E-PRESET-EXISTS" {
		t.Errorf("rename onto another: %v", err)
	}
	ps, err := s.RenamePreset("Mine", api.PresetPatch{Name: "SRAM"})
	if err != nil || ps[4].Name != "SRAM" || s.Settings().DefaultPreset != "SRAM" {
		t.Errorf("rename: %+v %v %s", ps, err, s.Settings().DefaultPreset)
	}
	if ps, err = s.DeletePreset("sram"); err != nil || len(ps) != 5 || s.Settings().DefaultPreset != compare.DefaultPreset {
		t.Errorf("delete: %+v %v", ps, err)
	}
	if _, err := s.DeletePreset("sram"); err == nil {
		t.Error("deleted twice")
	}
}

func TestStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nvn", "state.toml")
	s := newTestSession(t, 1)
	s.cfg.State = &config.State{Path: path}
	load(t, s, "a", filepath.Join(fixtures, "param-tolerance/a/top.cir"))
	load(t, s, "b", filepath.Join(fixtures, "param-tolerance/b/top.cir"))
	o := BuiltinPresets()[3].Options
	runCompare(t, s, APIOptions(o))
	s.Close()
	st, err := config.LoadState(path)
	if err != nil || st.LastPreset != "Cross-simulator" || len(st.RecentPaths) != 2 || !strings.HasSuffix(st.RecentPaths[0], "b/top.cir") {
		t.Fatalf("state: %+v %v", st, err)
	}
	// A new session starts from it.
	s2 := New(Config{Version: "test", TmpDir: t.TempDir(), State: st})
	defer s2.Close()
	if r := s2.Recent(); len(r) != 2 {
		t.Errorf("recent paths not restored: %v", r)
	}
}

// Covers: Browse devices (specs/filtering/overview.md#exploring-one-side)
func TestBrowseDevices(t *testing.T) {
	s := newTestSession(t, 2)
	if _, err := s.SideDevices("a", SideDeviceQuery{}); err == nil {
		t.Error("listed an empty side")
	}
	load(t, s, "a", filepath.Join(fixtures, "param-tolerance/a/top.cir"))
	page, err := s.SideDevices("a", SideDeviceQuery{})
	if err != nil || page.Total != 4 || page.Rows[0].Path != "C1" || page.Error != nil {
		t.Fatalf("all: %+v %v", page, err)
	}
	m1 := page.Rows[1]
	if m1.Path != "M1" || m1.Type != "nmos" || m1.Model != "nch" || len(m1.Pins) != 4 || m1.Pins[0].Role != "d" || m1.Source != "top.cir:4" {
		t.Errorf("M1: %+v", m1)
	}
	// Normalised parameters: the value of R1 is r.
	page, _ = s.SideDevices("a", SideDeviceQuery{Q: "r>100", Sort: "type", Desc: true})
	if page.Total != 1 || page.Rows[0].Path != "R1" {
		t.Errorf("r>100: %+v", page)
	}
	page, _ = s.SideDevices("a", SideDeviceQuery{Q: "type:mos", Sort: "model"})
	if page.Total != 2 {
		t.Errorf("type:mos: %d", page.Total)
	}
	page, _ = s.SideDevices("a", SideDeviceQuery{Q: "status:mismatch"})
	if page.Error == nil || page.Total != 4 {
		t.Errorf("invalid query: %+v", page.Error)
	}
	if _, err := s.SideDevices("a", SideDeviceQuery{Sort: "delta"}); err == nil {
		t.Error("unknown sort key accepted")
	}
	if _, err := s.SideDevices("c", SideDeviceQuery{}); err == nil {
		t.Error("unknown side accepted")
	}
}

func TestIncludePathsAndNetlistRules(t *testing.T) {
	s := newTestSession(t, 1)
	s.cfg.ConfigFile = filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(s.cfg.ConfigFile, []byte("version = 1\n# mine\n[netlist]\ntop = \"TOP\"\n"), 0o644)
	st := s.Settings()
	if st.NetlistRules.DuplicateSubckt != "last" || len(st.NetlistRules.GroundAliases) != 3 || len(st.IncludePaths.Common) != 0 {
		t.Errorf("defaults: %+v", st)
	}
	rules := st.NetlistRules
	rules.BlackboxCells, rules.DuplicateSubckt, rules.SubnodePattern = []string{"sram*", " "}, "first", `^(.*)_\d+$`
	st, err := s.UpdateSettings(api.SettingsPatch{
		IncludePaths: &api.IncludePaths{Common: []string{"/pdk/models"}, A: []string{"/a1", "/a2"}},
		NetlistRules: &rules,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(st.IncludePaths.A, ",") != "/a1,/a2" || st.IncludePaths.Common[0] != "/pdk/models" || len(st.IncludePaths.B) != 0 ||
		st.NetlistRules.BlackboxCells[0] != "sram*" || st.NetlistRules.DuplicateSubckt != "first" || st.NetlistRules.SubnodePattern != `^(.*)_\d+$` {
		t.Errorf("after update: %+v", st)
	}
	data, _ := os.ReadFile(s.cfg.ConfigFile)
	for _, want := range []string{"# mine", `top = "TOP"`, `include_paths = ["/pdk/models"]`, "[netlist.a]", `duplicate_subckt = "first"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config lacks %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "title_line") || strings.Contains(string(data), "ground_aliases") {
		t.Errorf("defaults written:\n%s", data)
	}
	bad := rules
	bad.SubnodePattern = "("
	if _, err := s.UpdateSettings(api.SettingsPatch{NetlistRules: &bad}); err == nil {
		t.Error("invalid regular expression accepted")
	}
	bad = rules
	bad.TitleLine = "sometimes"
	if _, err := s.UpdateSettings(api.SettingsPatch{NetlistRules: &bad}); err == nil {
		t.Error("invalid title_line accepted")
	}
}

// Review of PR 8: names that collide with fixed routes are refused.
func TestReservedNames(t *testing.T) {
	s := newTestSession(t, 1)
	store := &memPresets{list: append(BuiltinPresets(), Preset{Name: "Mine", User: true})}
	s.cfg.Presets = store
	if _, err := s.SavePreset("import", api.SavePresetRequest{Options: Presets()[0].Options}); err == nil {
		t.Error("a preset named import was saved")
	}
	if _, err := s.RenamePreset("Mine", api.PresetPatch{Name: "Import"}); err == nil {
		t.Error("a preset was renamed import")
	}
}

// Review of PR 8: list items may contain commas.
func TestNetlistRulesWithCommas(t *testing.T) {
	s := newTestSession(t, 1)
	s.cfg.ConfigFile = filepath.Join(t.TempDir(), "config.toml")
	rules := s.Settings().NetlistRules
	rules.ParasiticNamePatterns = []string{`^r[0-9]{1,3}$`, `^c_\w+$`}
	rules.ModelLibraryGlobs = []string{"/pdk/{a,b}/*.lib"}
	st, err := s.UpdateSettings(api.SettingsPatch{NetlistRules: &rules})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(st.NetlistRules.ParasiticNamePatterns, " ") != `^r[0-9]{1,3}$ ^c_\w+$` || st.NetlistRules.ModelLibraryGlobs[0] != "/pdk/{a,b}/*.lib" {
		t.Errorf("read back: %+v", st.NetlistRules)
	}
	// Saving again (unchanged) works.
	if _, err := s.UpdateSettings(api.SettingsPatch{NetlistRules: &st.NetlistRules}); err != nil {
		t.Errorf("second save: %v", err)
	}
}
