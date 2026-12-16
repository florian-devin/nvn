package api

// SavedFilter is a named query of a view (specs/filtering/overview.md).
type SavedFilter struct {
	// View is devices, capacitance, nets or subcircuits.
	View  string `json:"view"`
	Name  string `json:"name"`
	Query string `json:"query"`
	// Builtin marks the filters shipped with nvn.
	Builtin bool `json:"builtin"`
}

// Settings are the settings of the user config edited in the Settings
// dialog (GET /config, specs/ui/screens/settings.md).
type Settings struct {
	// ConfigFile is the user config file the settings are saved to; ""
	// when there is no config directory (Editable is then false).
	ConfigFile    string        `json:"config_file"`
	Editable      bool          `json:"editable"`
	DefaultPreset string        `json:"default_preset"`
	PageSize      int           `json:"page_size"`
	IdleTimeout   string        `json:"idle_timeout"`
	Filters       []SavedFilter `json:"filters"`
	IncludePaths  IncludePaths  `json:"include_paths"`
	NetlistRules  NetlistRules  `json:"netlist_rules"`
	// Error is set when the config file could not be read.
	Error string `json:"error"`
}

// IncludePaths are the include search directories of the user config:
// common ([netlist] include_paths) and per side ([netlist.a],
// [netlist.b]), searched after those of the command line
// (REQ-INC-004).
type IncludePaths struct {
	Common []string `json:"common"`
	A      []string `json:"a"`
	B      []string `json:"b"`
}

// NetlistRules are netlist reading rules of the user config ([netlist]),
// and the ground aliases ([options]).
type NetlistRules struct {
	BlackboxCells         []string `json:"blackbox_cells"`
	PinSwap               []string `json:"pin_swap"`
	NMOSCells             []string `json:"nmos_cells"`
	PMOSCells             []string `json:"pmos_cells"`
	NotMOSCells           []string `json:"not_mos_cells"`
	DuplicateSubckt       string   `json:"duplicate_subckt"`
	TitleLine             string   `json:"title_line"`
	ModelLibraries        string   `json:"model_libraries"`
	ModelLibraryGlobs     []string `json:"model_library_globs"`
	ParasiticNamePatterns []string `json:"parasitic_name_patterns"`
	SubnodePattern        string   `json:"subnode_pattern"`
	GroundAliases         []string `json:"ground_aliases"`
}

// SettingsPatch is the body of PUT /config: the settings to change.
// Include paths and netlist rules are replaced as a whole; empty values
// remove the keys (the defaults apply again).
type SettingsPatch struct {
	DefaultPreset *string       `json:"default_preset,omitempty"`
	PageSize      *int          `json:"page_size,omitempty"`
	IdleTimeout   *string       `json:"idle_timeout,omitempty"`
	IncludePaths  *IncludePaths `json:"include_paths,omitempty"`
	NetlistRules  *NetlistRules `json:"netlist_rules,omitempty"`
}

// SavedFilterRequest is the body of PUT /saved-filters/{view}/{name}.
type SavedFilterRequest struct {
	Query string `json:"query"`
	// Rename, when set, is the name the filter had: it is replaced.
	Rename string `json:"rename"`
	// Overwrite replaces a filter of that name; without it the request
	// answers 409 FLT-E-FILTER-EXISTS.
	Overwrite bool `json:"overwrite"`
}

// PresetImport is the body of POST /presets/import: a preset file,
// given by its content (an upload) or, when Path is set, by its path on
// the host, read by the server (REQ-API-002).
type PresetImport struct {
	FileName  string `json:"file_name"`
	Content   string `json:"content"`
	Path      string `json:"path"`
	Overwrite bool   `json:"overwrite"`
}

// PresetExportRequest is the body of POST /presets/{name}/export: write
// the preset file at a path on the host (REQ-API-002).
type PresetExportRequest struct {
	// Path is an absolute file path, or a folder where the file gets its
	// default name (<preset>.toml).
	Path      string `json:"path"`
	Overwrite bool   `json:"overwrite"`
}

// ExportToPath is the body of POST /runs/{run}/export: write an export
// at a path on the host (specs/reports/exports.md).
type ExportToPath struct {
	// Format is json (default), html or csv; View and Q are those of
	// GET /runs/{run}/export.
	Format string `json:"format"`
	View   string `json:"view"`
	Q      string `json:"q"`
	// Path is an absolute file path, or a folder where the file gets the
	// default name of the export.
	Path      string `json:"path"`
	Overwrite bool   `json:"overwrite"`
}

// WrittenFile answers a server-side write: the absolute path written.
type WrittenFile struct {
	Path string `json:"path"`
}

// PresetPatch is the body of PATCH /presets/{name}: rename a user preset.
type PresetPatch struct {
	Name string `json:"name"`
}
