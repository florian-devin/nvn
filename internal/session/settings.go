package session

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/toml"
)

// Settings of the user config edited in the Settings dialog
// (specs/ui/screens/settings.md). The file is read again for every
// request, so that hand edits show at once, and edited line by line
// (config.Edit), so that comments are kept.

// filterViews are the views saved filters apply to, with the schema
// name used by the query package.
var filterViews = map[string]string{"devices": "devices", "capacitance": "capacitance", "nets": "nets", "subcircuits": "subckts"}

// loadConfig reads the user config; a missing file is empty.
func (s *Session) loadConfig() (*config.File, error) {
	if s.cfg.ConfigFile == "" {
		return nil, nil
	}
	f, err := config.Load(s.cfg.ConfigFile, config.KindConfig)
	if err != nil {
		if _, statErr := os.Stat(s.cfg.ConfigFile); errors.Is(statErr, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

// Settings returns the settings of the user config.
func (s *Session) Settings() api.Settings {
	out := api.Settings{ConfigFile: s.cfg.ConfigFile, Editable: s.cfg.ConfigFile != "", DefaultPreset: compare.DefaultPreset,
		PageSize: 100, IdleTimeout: "15m", Filters: []api.SavedFilter{}}
	f, err := s.loadConfig()
	if err != nil {
		out.Error, out.Editable = err.Error(), false
	}
	if f != nil {
		if f.DefaultPreset != "" {
			out.DefaultPreset = f.DefaultPreset
		}
		if f.PageSize > 0 {
			out.PageSize = f.PageSize
		}
		if f.IdleTimeout != nil {
			out.IdleTimeout = f.IdleTimeout.String()
		}
	}
	out.IncludePaths = api.IncludePaths{Common: []string{}, A: []string{}, B: []string{}}
	out.NetlistRules = api.NetlistRules{BlackboxCells: []string{}, PinSwap: []string{}, NMOSCells: []string{}, PMOSCells: []string{}, NotMOSCells: []string{}, DuplicateSubckt: "last", TitleLine: "auto",
		ModelLibraries: "declarations", ModelLibraryGlobs: []string{}, ParasiticNamePatterns: []string{},
		GroundAliases: append([]string{}, compare.Defaults().GroundAliases...)}
	if f != nil {
		r := &out.NetlistRules
		for _, x := range f.Settings {
			switch x.Key {
			case "netlist.include_paths":
				out.IncludePaths.Common = settingList(x)
			case "netlist.a.include_paths":
				out.IncludePaths.A = settingList(x)
			case "netlist.b.include_paths":
				out.IncludePaths.B = settingList(x)
			case "netlist.blackbox_cells":
				r.BlackboxCells = settingList(x)
			case "netlist.nmos_cells":
				r.NMOSCells = settingList(x)
			case "netlist.pmos_cells":
				r.PMOSCells = settingList(x)
			case "netlist.not_mos_cells":
				r.NotMOSCells = settingList(x)
			case "netlist.pin_swap":
				r.PinSwap = settingList(x)
			case "netlist.duplicate_subckt":
				r.DuplicateSubckt = x.Value
			case "netlist.title_line":
				r.TitleLine = x.Value
			case "netlist.model_libraries":
				r.ModelLibraries = x.Value
			case "netlist.model_library_globs":
				r.ModelLibraryGlobs = settingList(x)
			case "netlist.parasitic_name_patterns":
				r.ParasiticNamePatterns = settingList(x)
			case "netlist.subnode_pattern":
				r.SubnodePattern = x.Value
			case "ground_aliases":
				r.GroundAliases = textList(x.Value)
			}
		}
	}
	list, builtin := config.Filters(f)
	for i, x := range list {
		out.Filters = append(out.Filters, api.SavedFilter{View: x.View, Name: x.Name, Query: x.Query, Builtin: builtin[i]})
	}
	return out
}

func (s *Session) editConfig(set map[string]string, filters *[]config.SavedFilter) error {
	if s.cfg.ConfigFile == "" {
		return errorf(409, "CFG-E-NO-CONFIG", "settings cannot be saved: no config directory (set HOME or XDG_CONFIG_HOME)")
	}
	if err := config.Edit(s.cfg.ConfigFile, set, filters); err != nil {
		return errorf(409, "CFG-E-CONFIG", "%v", err)
	}
	return nil
}

// UpdateSettings changes general settings (PUT /config). The default
// preset and the idle timeout apply from the next start of nvn; the
// page size at once in the UI.
func (s *Session) UpdateSettings(p api.SettingsPatch) (api.Settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	set := map[string]string{}
	if p.DefaultPreset != nil {
		name, found := strings.TrimSpace(*p.DefaultPreset), false
		for _, x := range s.presetList() {
			if strings.EqualFold(x.Name, name) {
				name, found = x.Name, true
			}
		}
		if !found {
			return api.Settings{}, errorf(400, "CFG-E-OPTION", "unknown preset %q", name)
		}
		set["default_preset"] = toml.Quote(name)
	}
	if p.PageSize != nil {
		if *p.PageSize < 10 || *p.PageSize > 1000 {
			return api.Settings{}, errorf(400, "CFG-E-OPTION", "page_size: expected 10 to 1000 rows")
		}
		set["page_size"] = strconv.Itoa(*p.PageSize)
	}
	if p.IdleTimeout != nil {
		d, err := time.ParseDuration(strings.TrimSpace(*p.IdleTimeout))
		if err != nil || d < 0 {
			return api.Settings{}, errorf(400, "CFG-E-OPTION", "idle_timeout: expected a duration such as 15m (0 disables)")
		}
		set["idle_timeout"] = toml.Quote(d.String())
	}
	if p.IncludePaths != nil {
		set["netlist.include_paths"] = listValue(p.IncludePaths.Common)
		set["netlist.a.include_paths"] = listValue(p.IncludePaths.A)
		set["netlist.b.include_paths"] = listValue(p.IncludePaths.B)
	}
	if r := p.NetlistRules; r != nil {
		po := parse.DefaultOptions()
		// Lists keep their items whole: a pattern may contain commas.
		for k, list := range map[string][]string{"blackbox_cells": r.BlackboxCells, "pin_swap": r.PinSwap,
			"nmos_cells": r.NMOSCells, "pmos_cells": r.PMOSCells, "not_mos_cells": r.NotMOSCells,
			"model_library_globs": r.ModelLibraryGlobs, "parasitic_name_patterns": r.ParasiticNamePatterns} {
			if err := po.SetList(k, list); err != nil {
				return api.Settings{}, errorf(400, "CFG-E-OPTION", "%s: %v", k, err)
			}
		}
		netlist := map[string]string{
			"duplicate_subckt": r.DuplicateSubckt, "title_line": r.TitleLine, "model_libraries": r.ModelLibraries,
			"subnode_pattern": strings.TrimSpace(r.SubnodePattern),
		}
		for k, v := range netlist {
			if v != "" {
				if err := po.Set(k, v); err != nil {
					return api.Settings{}, errorf(400, "CFG-E-OPTION", "%s: %v", k, err)
				}
			}
		}
		if err := po.Validate(); err != nil {
			return api.Settings{}, errorf(400, "CFG-E-OPTION", "%v", err)
		}
		set["netlist.blackbox_cells"] = listValue(r.BlackboxCells)
		set["netlist.pin_swap"] = listValue(r.PinSwap)
		set["netlist.nmos_cells"] = listValue(r.NMOSCells)
		set["netlist.pmos_cells"] = listValue(r.PMOSCells)
		set["netlist.not_mos_cells"] = listValue(r.NotMOSCells)
		set["netlist.model_library_globs"] = listValue(r.ModelLibraryGlobs)
		set["netlist.parasitic_name_patterns"] = listValue(r.ParasiticNamePatterns)
		// Values equal to the default are removed, so that a later change
		// of the default applies.
		defaults := map[string]string{"duplicate_subckt": "last", "title_line": "auto", "model_libraries": "declarations"}
		for _, k := range []string{"duplicate_subckt", "title_line", "model_libraries", "subnode_pattern"} {
			set["netlist."+k] = ""
			if v := netlist[k]; v != "" && v != defaults[k] {
				set["netlist."+k] = toml.Quote(v)
			}
		}
		set["options.ground_aliases"] = listValue(r.GroundAliases)
		if strings.Join(clean(r.GroundAliases), ",") == strings.Join(compare.Defaults().GroundAliases, ",") {
			set["options.ground_aliases"] = ""
		}
	}
	if err := s.editConfig(set, nil); err != nil {
		return api.Settings{}, err
	}
	return s.Settings(), nil
}

func clean(list []string) []string {
	out := []string{}
	for _, x := range list {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// listValue writes a list as a TOML array, "" (remove the key) when empty.
func listValue(list []string) string {
	c := clean(list)
	if len(c) == 0 {
		return ""
	}
	return toml.StringArray(c)
}

// settingList returns the items of a list setting: the TOML array when
// it was written as one, else its comma-separated text.
func settingList(x config.Setting) []string {
	if x.List != nil {
		return clean(x.List)
	}
	return textList(x.Value)
}

// textList splits the text form of a list (comma-separated).
func textList(v string) []string {
	return clean(strings.Split(v, ","))
}

// checkFilter validates a saved filter.
func (s *Session) checkFilter(view, name, q string) error {
	schemaName, ok := filterViews[view]
	if !ok {
		return errorf(400, "API-E-BAD-REQUEST", "unknown view %q (expected devices, capacitance, nets or subcircuits)", view)
	}
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\n\r\x00") {
		return errorf(400, "FLT-E-FILTER-NAME", "a saved filter needs a name of one line (100 characters at most)")
	}
	n, perr := query.Parse(q)
	if perr != nil {
		return errorf(400, "FLT-E-QUERY", "%s", perr.Message)
	}
	if strings.TrimSpace(q) == "" {
		return errorf(400, "FLT-E-QUERY", "the query is empty")
	}
	schema := s.schema(schemaName, "")
	if schemaName == "devices" {
		// Filters are kept for later runs, with other parameters.
		schema = query.DeviceSchema(nil)
		schema.AnyParam = true
	}
	if errs := query.Check(n, schema); len(errs) > 0 {
		return errorf(400, "FLT-E-QUERY", "%s", errs[0].Message)
	}
	return nil
}

// SaveFilter saves a query of a view with a name
// (PUT /saved-filters/{view}/{name}); with Rename, it replaces the
// filter of that name. A user filter may take the name of a built-in
// one, which it then hides.
func (s *Session) SaveFilter(view, name string, req api.SavedFilterRequest) (api.Settings, error) {
	name, q := strings.TrimSpace(name), strings.TrimSpace(req.Query)
	if err := s.checkFilter(view, name, q); err != nil {
		return api.Settings{}, err
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	f, err := s.loadConfig()
	if err != nil {
		return api.Settings{}, errorf(409, "CFG-E-CONFIG", "%v", err)
	}
	current, _ := config.Filters(f)
	same := func(x config.SavedFilter, n string) bool { return x.View == view && strings.EqualFold(x.Name, n) }
	if !req.Overwrite && !strings.EqualFold(req.Rename, name) {
		for _, x := range current {
			if same(x, name) {
				return api.Settings{}, errorf(409, "FLT-E-FILTER-EXISTS", "a saved filter named %q already exists", name)
			}
		}
	}
	var user []config.SavedFilter
	var hidden []string
	if f != nil {
		hidden = append(hidden, f.HiddenFilters...)
		for _, x := range f.SavedFilters {
			if !same(x, name) && (req.Rename == "" || !same(x, req.Rename)) {
				user = append(user, config.SavedFilter{View: x.View, Name: x.Name, Query: x.Query})
			}
		}
	}
	user = append(user, config.SavedFilter{View: view, Name: name, Query: q})
	set := map[string]string{}
	if req.Rename != "" && !strings.EqualFold(req.Rename, name) && config.IsBuiltinFilter(view, req.Rename) {
		hidden = append(hidden, config.FilterKey(view, req.Rename))
		set["hidden_builtin_filters"] = toml.StringArray(hidden)
	}
	if err := s.editConfig(set, &user); err != nil {
		return api.Settings{}, err
	}
	return s.Settings(), nil
}

// DeleteFilter deletes a saved filter; a built-in one is hidden.
func (s *Session) DeleteFilter(view, name string) (api.Settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	f, err := s.loadConfig()
	if err != nil {
		return api.Settings{}, errorf(409, "CFG-E-CONFIG", "%v", err)
	}
	var user []config.SavedFilter
	var hidden []string
	found := false
	if f != nil {
		hidden = append(hidden, f.HiddenFilters...)
		for _, x := range f.SavedFilters {
			if x.View == view && strings.EqualFold(x.Name, name) {
				found = true
				continue
			}
			user = append(user, config.SavedFilter{View: x.View, Name: x.Name, Query: x.Query})
		}
	}
	set := map[string]string{}
	if !found {
		visible, builtin := config.Filters(f)
		for i, x := range visible {
			if builtin[i] && x.View == view && strings.EqualFold(x.Name, name) {
				found = true
				hidden = append(hidden, config.FilterKey(x.View, x.Name))
				set["hidden_builtin_filters"] = toml.StringArray(hidden)
			}
		}
		if !found {
			return api.Settings{}, errorf(404, "API-E-NOT-FOUND", "no saved filter %q for %s", name, view)
		}
	}
	if err := s.editConfig(set, &user); err != nil {
		return api.Settings{}, err
	}
	return s.Settings(), nil
}

// RestoreFilters shows the built-in saved filters again.
func (s *Session) RestoreFilters() (api.Settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if err := s.editConfig(map[string]string{"hidden_builtin_filters": ""}, nil); err != nil {
		return api.Settings{}, err
	}
	return s.Settings(), nil
}

// DeletePreset deletes a user preset (DELETE /presets/{name}); when it
// is the default preset, the default returns to the built-in one.
func (s *Session) DeletePreset(name string) ([]api.Preset, error) {
	name, err := s.userPreset(name)
	if err != nil {
		return nil, err
	}
	s.presetMu.Lock()
	err = s.cfg.Presets.Delete(name)
	s.presetMu.Unlock()
	if errors.Is(err, config.ErrInUse) {
		return nil, errorf(409, "CFG-E-PRESET-USED", "cannot delete %q: %v", name, err)
	}
	if err != nil {
		return nil, errorf(409, "CFG-E-PRESET-SAVE", "cannot delete the preset: %v", err)
	}
	s.followDefault(name, "")
	return s.Presets(), nil
}

// RenamePreset renames a user preset (PATCH /presets/{name}).
func (s *Session) RenamePreset(name string, p api.PresetPatch) ([]api.Preset, error) {
	name, err := s.userPreset(name)
	if err != nil {
		return nil, err
	}
	to := strings.TrimSpace(p.Name)
	if to == "" || len(to) > 100 || strings.ContainsAny(to, "\n\r\x00") {
		return nil, errorf(400, "CFG-E-PRESET-NAME", "a preset needs a name of one line (100 characters at most)")
	}
	if config.IsReserved(to) {
		return nil, errorf(400, "CFG-E-PRESET-NAME", "%q is a built-in preset or a reserved name: choose another name", to)
	}
	for _, x := range s.presetList() {
		if strings.EqualFold(x.Name, to) && !strings.EqualFold(x.Name, name) {
			return nil, errorf(409, "CFG-E-PRESET-EXISTS", "a preset named %q already exists", x.Name)
		}
	}
	s.presetMu.Lock()
	err = s.cfg.Presets.Rename(name, to)
	s.presetMu.Unlock()
	if errors.Is(err, config.ErrInUse) {
		return nil, errorf(409, "CFG-E-PRESET-USED", "cannot rename %q: %v", name, err)
	}
	if err != nil {
		return nil, errorf(409, "CFG-E-PRESET-SAVE", "cannot rename the preset: %v", err)
	}
	s.followDefault(name, to)
	return s.Presets(), nil
}

// ExportPreset returns the file of a user preset (GET /presets/{name}).
func (s *Session) ExportPreset(name string) (string, []byte, error) {
	name, err := s.userPreset(name)
	if err != nil {
		return "", nil, err
	}
	s.presetMu.Lock()
	data, err := s.cfg.Presets.Export(name)
	s.presetMu.Unlock()
	if err != nil {
		return "", nil, errorf(409, "CFG-E-PRESET-SAVE", "cannot read the preset: %v", err)
	}
	return config.FileStem(name) + ".toml", data, nil
}

// ImportPreset adds a user preset from a file (POST /presets/import).
// With Path set, the server reads the file itself (REQ-API-002).
func (s *Session) ImportPreset(req api.PresetImport) ([]api.Preset, error) {
	if s.cfg.Presets == nil {
		return nil, errorf(409, "CFG-E-PRESET-SAVE", "presets cannot be imported in this session")
	}
	if p := strings.TrimSpace(req.Path); p != "" {
		content, err := readPresetFile(p)
		if err != nil {
			return nil, err
		}
		req.FileName, req.Content = filepath.Base(p), content
	}
	if len(req.Content) > 1<<20 {
		return nil, errorf(400, "CFG-E-PRESET-FILE", "a preset file is at most 1 MiB")
	}
	fileName := filepath.Base(strings.TrimSpace(req.FileName))
	if fileName == "" || fileName == "." || fileName == "/" {
		fileName = "preset.toml"
	}
	s.presetMu.Lock()
	_, err := s.cfg.Presets.Import(fileName, []byte(req.Content), req.Overwrite)
	s.presetMu.Unlock()
	switch {
	case errors.Is(err, config.ErrExists):
		return nil, errorf(409, "CFG-E-PRESET-EXISTS", "a preset of that name already exists")
	case err != nil:
		return nil, errorf(400, "CFG-E-PRESET-FILE", "%v", err)
	}
	return s.Presets(), nil
}

// readPresetFile reads a preset file named by its path on the host.
func readPresetFile(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", errorf(400, "CFG-E-PRESET-FILE", "give an absolute path")
	}
	f, err := os.Open(filepath.Clean(p))
	if err != nil {
		return "", errorf(400, "CFG-E-PRESET-FILE", "cannot read %s: %v", p, unwrapPath(err))
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return "", errorf(400, "CFG-E-PRESET-FILE", "%s is not a regular file", p)
	}
	data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil {
		return "", errorf(400, "CFG-E-PRESET-FILE", "cannot read %s: %v", p, unwrapPath(err))
	}
	if len(data) > 1<<20 {
		return "", errorf(400, "CFG-E-PRESET-FILE", "a preset file is at most 1 MiB")
	}
	return string(data), nil
}

// ExportPresetTo writes the file of a user preset at a path on the host
// (POST /presets/{name}/export, REQ-API-002): an absolute file path, or
// a folder where the file gets its default name.
func (s *Session) ExportPresetTo(name string, req api.PresetExportRequest) (api.WrittenFile, error) {
	file, data, err := s.ExportPreset(name)
	if err != nil {
		return api.WrittenFile{}, err
	}
	p, err := writeChosen(req.Path, req.Overwrite, file, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
	if err != nil {
		return api.WrittenFile{}, err
	}
	return api.WrittenFile{Path: p}, nil
}

// userPreset returns the name of a user preset as stored.
func (s *Session) userPreset(name string) (string, error) {
	if s.cfg.Presets == nil {
		return "", errorf(409, "CFG-E-PRESET-SAVE", "presets cannot be changed in this session")
	}
	for _, x := range s.presetList() {
		if strings.EqualFold(x.Name, name) {
			if !x.User {
				return "", errorf(400, "CFG-E-PRESET-NAME", "%q is a built-in preset: it cannot be changed", x.Name)
			}
			return x.Name, nil
		}
	}
	return "", errorf(404, "API-E-NOT-FOUND", "no preset %q", name)
}

// followDefault keeps default_preset on a renamed preset, or removes it
// when the preset was deleted (to = "").
func (s *Session) followDefault(from, to string) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	f, err := s.loadConfig()
	if err != nil || f == nil || !strings.EqualFold(f.DefaultPreset, from) {
		return
	}
	v := ""
	if to != "" {
		v = toml.Quote(to)
	}
	_ = s.editConfig(map[string]string{"default_preset": v}, nil)
}
