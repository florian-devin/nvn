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
	// Error is set when the config file could not be read.
	Error string `json:"error"`
}

// SettingsPatch is the body of PUT /config: the settings to change.
type SettingsPatch struct {
	DefaultPreset *string `json:"default_preset,omitempty"`
	PageSize      *int    `json:"page_size,omitempty"`
	IdleTimeout   *string `json:"idle_timeout,omitempty"`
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

// PresetPatch is the body of PATCH /presets/{name}: rename a user preset.
type PresetPatch struct {
	Name string `json:"name"`
}
