package api

// SettingValue is an effective value of a setting: the text as written
// and its number when known.
type SettingValue struct {
	Raw string   `json:"raw"`
	Num *float64 `json:"num"`
}

// SettingRow is one row of the Options view (GET /runs/{run}/settings,
// specs/ui/screens/options.md).
type SettingRow struct {
	ID int `json:"id"`
	// Kind is option or param.
	Kind  string `json:"kind"`
	NameA string `json:"name_a"`
	NameB string `json:"name_b"`
	// ValueA and ValueB are nil for a flag and on the side that does not
	// define the setting.
	ValueA           *SettingValue `json:"value_a"`
	ValueB           *SettingValue `json:"value_b"`
	FlagA            bool          `json:"flag_a"`
	FlagB            bool          `json:"flag_b"`
	Delta            *float64      `json:"delta"`
	Status           string        `json:"status"`
	UnderlyingStatus string        `json:"underlying_status"`
	Waived           bool          `json:"waived"`
	WaivedBy         []string      `json:"waived_by"`
	// Ignored is set when IgnoredBy (ignore_options or
	// ignore_global_params) removes the setting from the comparison.
	Ignored   bool   `json:"ignored"`
	IgnoredBy string `json:"ignored_by"`
	// SourceA and SourceB are the effective definitions: the file (full
	// path) and line, Location ("name:line", "-D" or "--set …").
	SourceA     Origin `json:"source_a"`
	SourceB     Origin `json:"source_b"`
	OverriddenA int    `json:"overridden_a"`
	OverriddenB int    `json:"overridden_b"`
	DialectA    string `json:"dialect_a"`
	DialectB    string `json:"dialect_b"`
	StatementA  string `json:"statement_a"`
	StatementB  string `json:"statement_b"`
	Library     bool   `json:"library"`
}

// SettingsPage is the answer of GET /runs/{run}/settings.
type SettingsPage struct {
	Version int `json:"version"`
	// Compared is false when settings were not compared; Reason says
	// why.
	Compared bool   `json:"compared"`
	Reason   string `json:"reason"`
	// Rows counts every settings row; Differences those that fail
	// --fail-on any, split into Options and Params.
	Rows        int          `json:"rows"`
	Differences int          `json:"differences"`
	Options     int          `json:"options"`
	Params      int          `json:"params"`
	Total       int          `json:"total"`
	Offset      int          `json:"offset"`
	Items       []SettingRow `json:"items"`
	Error       *QueryError  `json:"error"`
}

// SettingDef is one definition of a setting on one side, in reading
// order.
type SettingDef struct {
	Value     *SettingValue `json:"value"`
	Flag      bool          `json:"flag"`
	Source    Origin        `json:"source"`
	Statement string        `json:"statement"`
	Dialect   string        `json:"dialect"`
	Subckt    string        `json:"subckt"`
	Library   bool          `json:"library"`
	Section   string        `json:"section"`
	// Effective marks the definition in effect (the last one).
	Effective bool `json:"effective"`
}

// SettingDetail is the answer of GET /runs/{run}/settings/{row}: the
// row and every definition of each side.
type SettingDetail struct {
	Row   SettingRow   `json:"row"`
	DefsA []SettingDef `json:"defs_a"`
	DefsB []SettingDef `json:"defs_b"`
}
