package api

// CompareOptions are the comparison options edited on the Load screen
// (specs/ui/screens/load-and-configure.md#comparison-options). Options
// without a field of their own are in Values.
type CompareOptions struct {
	Preset              string `json:"preset"`
	IgnoreInstanceNames bool   `json:"ignore_instance_names"`
	// MatchModel keeps the model name in the device label, so that
	// devices of different models never pair; when absent, the preset's
	// value.
	MatchModel *bool `json:"match_model,omitempty"`
	// PathSeparators are the characters that separate hierarchy levels
	// in device and net names; each is read as "." on both sides, so
	// XI1.M0 and XI1_M0 pair by name when "_" is listed. When absent, the
	// preset's value; an empty list maps no separator.
	PathSeparators []string `json:"path_separators"`
	// NetNames is exact, ports or auto.
	NetNames string `json:"net_names"`
	// Hierarchy is flatten or per_subckt.
	Hierarchy string `json:"hierarchy"`
	// AllCells is set in the options of a run that compared every cell
	// because a side has no top cell (REQ-CMP-022); it is ignored in a
	// request.
	AllCells bool `json:"all_cells,omitempty"`
	// FoldParasitics is parasitic_resistors = fold.
	FoldParasitics   bool    `json:"fold_parasitics"`
	MergeCaps        bool    `json:"merge_caps"`
	MergeParallelMOS bool    `json:"merge_parallel_mos"`
	MergeSeriesR     bool    `json:"merge_series_r"`
	MergeSeriesMOS   bool    `json:"merge_series_mos"`
	MinCap           float64 `json:"min_cap"`
	// Tolerance is relative (0.005 = 0.5 %).
	Tolerance       float64       `json:"tolerance"`
	IgnoreParams    []string      `json:"ignore_params"`
	IgnoreParamsFor []ModelIgnore `json:"ignore_params_for"`
	// Exclude are the scope filter queries.
	Exclude []string `json:"exclude"`
	// Values are the comparison options without a field in this type, by
	// key, in the --set text form (controls of the Advanced section). An
	// absent key keeps the preset's value.
	Values map[string]string `json:"values"`
	// Extra are other options as KEY=VALUE lines (the --set syntax),
	// applied last.
	Extra []string `json:"extra"`
	// CompareMode is auto, netlists or libraries (REQ-CMP-080); "" is
	// the preset's value.
	CompareMode string `json:"compare_mode,omitempty"`
	// Sections limits a library comparison to these A sections (empty =
	// all); SectionMap pairs A sections with B sections, ModelMap A
	// model or family names with B names.
	Sections   []string          `json:"sections"`
	SectionMap map[string]string `json:"section_map"`
	ModelMap   map[string]string `json:"model_map"`
	// BinRangeParams are the bin range parameters; empty is the
	// preset's value.
	BinRangeParams []string `json:"bin_range_params,omitempty"`
	// CompareSectionParams compares section parameters; absent is the
	// preset's value.
	CompareSectionParams *bool `json:"compare_section_params,omitempty"`
	// DeviceMap are the manual device pairs (device_map); absent keeps the
	// value of the preset and option files.
	DeviceMap []DevicePair `json:"device_map,omitempty"`
}

// DevicePair is a manual device pair: the A and B paths as the Devices
// view shows them.
type DevicePair struct {
	A string `json:"a"`
	B string `json:"b"`
}

// ModelIgnore ignores parameters for the models matching a glob.
type ModelIgnore struct {
	Model  string   `json:"model"`
	Params []string `json:"params"`
}

// Preset is a built-in or user preset and its options.
type Preset struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	User        bool           `json:"user"`
	Options     CompareOptions `json:"options"`
}

// SavePresetRequest is the body of PUT /presets/{name}: the options of
// the Load screen, saved as a user preset.
type SavePresetRequest struct {
	Description string         `json:"description"`
	Options     CompareOptions `json:"options"`
	// Overwrite replaces an existing user preset of that name; without
	// it the request answers 409 CFG-E-PRESET-EXISTS.
	Overwrite bool `json:"overwrite"`
}

// SavePresetResponse answers PUT /presets/{name}.
type SavePresetResponse struct {
	Preset  Preset   `json:"preset"`
	Path    string   `json:"path"`
	Presets []Preset `json:"presets"`
}

// RunRequest is the body of POST /runs.
type RunRequest struct {
	Options CompareOptions `json:"options"`
}

// RunStarted is the answer of POST /runs.
type RunStarted struct {
	Job string `json:"job"`
	Run string `json:"run"`
}

// RunInput describes one side as compared.
type RunInput struct {
	Entry      string `json:"entry"`
	EntryName  string `json:"entry_name"`
	Dialect    string `json:"dialect"`
	Top        string `json:"top"`
	Generation int    `json:"generation"`
	Devices    int    `json:"devices"`
	Nets       int    `json:"nets"`
	// Files are the files read, in reading order (entry file first).
	Files []RunFile `json:"files"`
}

// RunFile is one file of a compared side (Side-by-side source tab).
type RunFile struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Dialect string `json:"dialect"`
	Lines   int64  `json:"lines"`
	Entry   bool   `json:"entry"`
	// Unused are the subcircuit definitions of the file that the top
	// cell does not reach, in line order; the side-by-side source folds
	// them. Empty when every cell is compared (no top cell).
	Unused []LineRange `json:"unused"`
}

// LineRange is a range of lines of a file (both ends included) holding
// the definitions of Cells cells that only blank or comment lines
// separate; Cell names the first and the last ("a … z").
type LineRange struct {
	From  int64  `json:"from"`
	To    int64  `json:"to"`
	Cell  string `json:"cell"`
	Cells int    `json:"cells"`
}

// ScopeRule is what one exclusion query removed (REQ-FLT-001).
type ScopeRule struct {
	Query     string   `json:"query"`
	ExcludedA int      `json:"excluded_a"`
	ExcludedB int      `json:"excluded_b"`
	Examples  []string `json:"examples"`
}

// Reduction counts what reduction did on one side.
type Reduction struct {
	MergedCaps     int   `json:"merged_caps"`
	MergedMOS      int   `json:"merged_mos"`
	MergedSeriesR  int   `json:"merged_series_r"`
	MergedStacks   int   `json:"merged_mos_stacks"`
	DroppedShorted int   `json:"dropped_shorted"`
	FoldedR        int64 `json:"folded_resistors"`
	DroppedCaps    int64 `json:"dropped_caps"`
}

// RunSummary is the answer of GET /runs/{run}
// (specs/comparison/pipeline.md#result-summary).
type RunSummary struct {
	ID string `json:"id"`
	// Version increases with every reclassification.
	Version int `json:"version"`
	// State is running, done, failed or cancelled.
	State   JobState     `json:"state"`
	Error   *ErrorDetail `json:"error"`
	Created string       `json:"created"`
	// ElapsedMillis is the comparison time; Workers the worker count.
	ElapsedMillis int64          `json:"elapsed_ms"`
	Workers       int            `json:"workers"`
	Options       CompareOptions `json:"options"`
	A             RunInput       `json:"a"`
	B             RunInput       `json:"b"`
	// Topology is matches, differs or error.
	Topology    string `json:"topology"`
	Differences int    `json:"differences"`
	// ByStatus counts device rows per status.
	ByStatus map[string]int `json:"by_status"`
	Matched  int            `json:"matched"`
	Total    int            `json:"total"`
	// Cap* summarise the capacitance comparison.
	// Waivers counts the waivers of the run's waiver file by state.
	Waivers    map[string]int `json:"waivers"`
	CapPairs   int            `json:"cap_pairs"`
	CapOutside int            `json:"cap_outside"`
	CapsA      int            `json:"caps_a"`
	CapsB      int            `json:"caps_b"`
	// Net counts.
	NetsPaired    int `json:"nets_paired"`
	NetsUnpairedA int `json:"nets_unpaired_a"`
	NetsUnpairedB int `json:"nets_unpaired_b"`
	// Interchangeable counts the rows that nothing tells apart from
	// others (REQ-CMP-058).
	Interchangeable GroupCounts `json:"interchangeable"`
	// SettingsCompared is set when simulator options and global
	// parameters were compared; SettingsDiffer counts the settings rows
	// that fail --fail-on any.
	SettingsCompared bool `json:"settings_compared"`
	SettingsDiffer   int  `json:"settings_differ"`
	// Params are the parameter names present in the device rows.
	Params      []string    `json:"params"`
	Scope       []ScopeRule `json:"scope"`
	ReductionA  Reduction   `json:"reduction_a"`
	ReductionB  Reduction   `json:"reduction_b"`
	Errors      int         `json:"errors"`
	Warnings    int         `json:"warnings"`
	Diagnostics []string    `json:"diagnostics"`
	// CaseSensitive is set when names compare with case (name_case).
	CaseSensitive bool `json:"case_sensitive"`
	// Mode is the comparison that ran: netlists or libraries.
	Mode string `json:"mode"`
	// Library summarises a library comparison (nil for netlists).
	Library *LibrarySummary `json:"library"`
}

// ClassificationPatch is the body of PATCH /runs/{run}/classification;
// null fields are unchanged.
type ClassificationPatch struct {
	Tolerance       *float64       `json:"tolerance"`
	IgnoreParams    *[]string      `json:"ignore_params"`
	IgnoreParamsFor *[]ModelIgnore `json:"ignore_params_for"`
	// ModelCards is ignore, flag or mismatch (REQ-CMP-090).
	ModelCards *string `json:"model_cards"`
	// IgnoreOptions and IgnoreGlobalParams re-classify settings rows.
	IgnoreOptions      *[]string `json:"ignore_options"`
	IgnoreGlobalParams *[]string `json:"ignore_global_params"`
}

// DeviceEnd is one side of a device row.
type DeviceEnd struct {
	Path  string `json:"path"`
	Model string `json:"model"`
	// Roles and Nets are the pins in canonical order.
	Roles  []string `json:"roles"`
	Nets   []string `json:"nets"`
	Merged int      `json:"merged"`
}

// DeviceRow is one row of the Devices view.
type DeviceRow struct {
	ID               int    `json:"id"`
	Status           string `json:"status"`
	UnderlyingStatus string `json:"underlying_status"`
	// Type is the value of the type field (nmos, res, blackbox, …).
	Type     string     `json:"type"`
	A        *DeviceEnd `json:"a"`
	B        *DeviceEnd `json:"b"`
	Summary  string     `json:"summary"`
	DeltaMax float64    `json:"delta_max"`
	// Delta is the signed relative difference of the parameter with the
	// largest difference (0 when none).
	Delta   float64  `json:"delta"`
	Changed []string `json:"changed"`
	Method  string   `json:"method"`
	Waived  bool     `json:"waived"`
	// BadRoles are the pin roles whose nets do not correspond.
	BadRoles []string `json:"bad_roles"`
	// ModelChanged is set when the model cards of the pair differ
	// (REQ-CMP-090).
	ModelChanged bool `json:"model_changed"`
	// Group is the interchangeable group of the row, from 1; 0 for none
	// (REQ-CMP-058).
	Group int `json:"group"`
	// DeviceMap is the device_map entry, as written, that made a manual
	// pair; Unpair removes this entry.
	DeviceMap *DevicePair `json:"device_map,omitempty"`
}

// GroupCounts counts the interchangeable groups, and the device and net
// rows in them.
type GroupCounts struct {
	Groups  int `json:"groups"`
	Devices int `json:"devices"`
	Nets    int `json:"nets"`
}

// FacetValue is a value of a facet with its count.
type FacetValue struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// QueryError is a query error with its range in UTF-16 code units.
type QueryError struct {
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

// DevicePage is the answer of GET /runs/{run}/devices.
type DevicePage struct {
	Version int         `json:"version"`
	Total   int         `json:"total"`
	Offset  int         `json:"offset"`
	Rows    []DeviceRow `json:"rows"`
	// Facets are counted with the facet's own clause removed
	// (REQ-FLT-003).
	Facets map[string][]FacetValue `json:"facets"`
	// DefaultStatus is set when the query has no status clause and only
	// unwaived differences are shown.
	DefaultStatus bool `json:"default_status"`
	// Error is the query error; the rows are then those of the empty
	// query.
	Error *QueryError `json:"error"`
	// ElapsedMicros is the server time of the request.
	ElapsedMicros int64 `json:"elapsed_us"`
}

// Terminal is one pin of a device pair.
type Terminal struct {
	Role   string `json:"role"`
	A      string `json:"a"`
	B      string `json:"b"`
	Paired bool   `json:"paired"`
	// AutoMapped is set when the net pair was not made by name.
	AutoMapped bool `json:"auto_mapped"`
}

// Param is one parameter of a device pair; values are display strings,
// numbers also in SI units.
type Param struct {
	Name    string   `json:"name"`
	A       string   `json:"a"`
	B       string   `json:"b"`
	ANum    *float64 `json:"a_num"`
	BNum    *float64 `json:"b_num"`
	Equal   bool     `json:"equal"`
	Ignored bool     `json:"ignored"`
	Default bool     `json:"default"`
	Delta   *float64 `json:"delta"`
	New     bool     `json:"new"`
}

// Origin is an element a device comes from.
type Origin struct {
	Path string `json:"path"`
	// File is the full path, Line the line ("" and 0 when unknown);
	// Location is "name:line".
	File     string `json:"file"`
	Line     int    `json:"line"`
	Location string `json:"location"`
	// Text is the source line as written (first line of the statement).
	Text string `json:"text"`
}

// DeviceDetail is the answer of GET /runs/{run}/devices/{id}.
type DeviceDetail struct {
	Row         DeviceRow `json:"row"`
	Explanation string    `json:"explanation"`
	Closest     string    `json:"closest"`
	ClosestID   int       `json:"closest_id"`
	// WaivedBy are the waivers that cover the row or one of its
	// parameters.
	WaivedBy  []string   `json:"waived_by"`
	Terminals []Terminal `json:"terminals"`
	Params    []Param    `json:"params"`
	OriginsA  []Origin   `json:"origins_a"`
	OriginsB  []Origin   `json:"origins_b"`
	Score     float64    `json:"score"`
	// ModelCard is the comparison of the model cards of the pair, nil
	// when they were not compared (REQ-CMP-090).
	ModelCard *ModelCard `json:"model_card"`
}

// ModelCard is the comparison of the model cards of a device pair
// (REQ-CMP-090).
type ModelCard struct {
	// CardA and CardB name the compared cards (the selected bins), set
	// when they differ.
	CardA string `json:"card_a"`
	CardB string `json:"card_b"`
	// Changed lists the differing card fields and parameters; Summary
	// describes them.
	Changed []string `json:"changed"`
	Summary string   `json:"summary"`
	// Reason says why the cards were not compared ("no bin in B", …).
	Reason string `json:"reason"`
}

// QueryRequest is the body of POST /query/validate.
type QueryRequest struct {
	// View is "devices" or "scope".
	View string `json:"view"`
	Q    string `json:"q"`
	// Run gives the parameter names of a result ("" for none).
	Run string `json:"run"`
}

// QueryValidation is the answer of POST /query/validate.
type QueryValidation struct {
	OK     bool         `json:"ok"`
	Errors []QueryError `json:"errors"`
}

// QueryCandidate is a completion candidate.
type QueryCandidate struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
	Doc  string `json:"doc"`
}

// QueryCompletion is the answer of GET /query/complete; candidates
// replace the UTF-16 range Start..End of the query.
type QueryCompletion struct {
	Start      int              `json:"start"`
	End        int              `json:"end"`
	Candidates []QueryCandidate `json:"candidates"`
}

// SourceLines is the answer of GET /source/{a|b}/{file}.
type SourceLines struct {
	File  string   `json:"file"`
	From  int      `json:"from"`
	Lines []string `json:"lines"`
	Total int64    `json:"total"`
}

// CapRow is one row of the Capacitance view (GET /runs/{run}/caps).
type CapRow struct {
	ID int `json:"id"`
	// NetsA and NetsB are the net names of the pair on each side ("" when
	// the side has no counterpart).
	NetsA  [2]string `json:"nets_a"`
	NetsB  [2]string `json:"nets_b"`
	CA     float64   `json:"c_a"`
	CB     float64   `json:"c_b"`
	CountA int64     `json:"count_a"`
	CountB int64     `json:"count_b"`
	// Delta is (ΣB − ΣA) / ΣA, or ΣB when ΣA = 0 (New).
	Delta     float64 `json:"delta"`
	AbsDelta  float64 `json:"absdelta"`
	New       bool    `json:"new"`
	Removed   bool    `json:"removed"`
	Outside   bool    `json:"outside"`
	Unmatched bool    `json:"unmatched"`
	Ground    bool    `json:"ground"`
	// Factor is the factor common to the values of the pair when they
	// cannot be evaluated: the capacitances are then multiples of it, not
	// farads (REQ-CMP-066).
	Factor string `json:"factor"`
}

// CapSummary are the summary cards of the Capacitance view, for the
// current view settings (ground merge).
type CapSummary struct {
	Pairs   int     `json:"pairs"`
	Outside int     `json:"outside"`
	CapsA   int64   `json:"caps_a"`
	CapsB   int64   `json:"caps_b"`
	TotalA  float64 `json:"total_a"`
	TotalB  float64 `json:"total_b"`
	// Tolerance and AbsTolerance are cap_tolerance and cap_abs_tolerance.
	Tolerance    float64 `json:"tolerance"`
	AbsTolerance float64 `json:"abs_tolerance"`
}

// CapPage is the answer of GET /runs/{run}/caps.
type CapPage struct {
	Version       int                     `json:"version"`
	Total         int                     `json:"total"`
	Offset        int                     `json:"offset"`
	Rows          []CapRow                `json:"rows"`
	Facets        map[string][]FacetValue `json:"facets"`
	Summary       CapSummary              `json:"summary"`
	Error         *QueryError             `json:"error"`
	ElapsedMicros int64                   `json:"elapsed_us"`
}

// CapElement is one capacitor of a net pair.
type CapElement struct {
	Name     string  `json:"name"`
	Value    float64 `json:"value"`
	File     string  `json:"file"`
	Line     int     `json:"line"`
	Location string  `json:"location"`
	// DeviceID is the row of the Devices view of a designed capacitor,
	// -1 for a parasitic one.
	DeviceID int `json:"device_id"`
}

// CapElements is the answer of GET /runs/{run}/caps/{pair}/elements.
type CapElements struct {
	Side  string    `json:"side"`
	Nets  [2]string `json:"nets"`
	Sum   float64   `json:"sum"`
	Count int64     `json:"count"`
	// Complete is false when the pair has more capacitors than the
	// top_contributors kept (REQ-CMP-061).
	Complete bool `json:"complete"`
	// Rescanned is set when the list comes from a finished re-scan; Job is
	// the re-scan job of the pair ("" when none was started) and
	// RescanError its error.
	Rescanned   bool   `json:"rescanned"`
	Job         string `json:"job"`
	RescanError string `json:"rescan_error"`
	// Total is the number of capacitors listed; Elements is the page
	// from Offset.
	Total    int          `json:"total"`
	Offset   int          `json:"offset"`
	Elements []CapElement `json:"elements"`
}

// NetRow is one row of the Net mapping view (GET /runs/{run}/nets).
type NetRow struct {
	ID     int    `json:"id"`
	A      string `json:"a"`
	B      string `json:"b"`
	Method string `json:"method"`
	Port   bool   `json:"port"`
	Global bool   `json:"global"`
	Ground bool   `json:"ground"`
	PinsA  int    `json:"pins_a"`
	PinsB  int    `json:"pins_b"`
	// AliasesA and AliasesB count the names merged into the net on each
	// side (aliases and folded sub-nodes).
	AliasesA int     `json:"aliases_a"`
	AliasesB int     `json:"aliases_b"`
	CTotalA  float64 `json:"ctotal_a"`
	CTotalB  float64 `json:"ctotal_b"`
	// Delta is the relative change of the total capacitance (0 when ΣA = 0).
	Delta float64 `json:"delta"`
	// RTotalA and RTotalB are the total parasitic resistance of the net
	// in ohms, RCountA and RCountB the number of resistors
	// (specs/comparison/resistance.md). RDelta is the relative change
	// (0 when ΣR_A = 0, RNew then tells whether side B has some);
	// ROutside is set when it is outside tolerance, RWaived when a
	// waiver covers it.
	RTotalA float64 `json:"rtotal_a"`
	RTotalB float64 `json:"rtotal_b"`
	RCountA int64   `json:"rcount_a"`
	RCountB int64   `json:"rcount_b"`
	// Group is the interchangeable group of the row, from 1; 0 for none
	// (REQ-CMP-058).
	Group    int     `json:"group"`
	RDelta   float64 `json:"rdelta"`
	RNew     bool    `json:"rnew"`
	ROutside bool    `json:"routside"`
	RWaived  bool    `json:"rwaived"`
	// RWaivedBy lists the waivers covering the net's resistance.
	RWaivedBy []string `json:"rwaived_by"`
}

// NetSummary are the summary cards of the Net mapping view.
type NetSummary struct {
	NetsA     int `json:"nets_a"`
	NetsB     int `json:"nets_b"`
	Paired    int `json:"paired"`
	Anchored  int `json:"anchored"`
	Auto      int `json:"auto"`
	UnpairedA int `json:"unpaired_a"`
	UnpairedB int `json:"unpaired_b"`
	// Resistance is the resistance summary of the run
	// (specs/comparison/resistance.md#reporting).
	Resistance NetResSummary `json:"resistance"`
}

// NetResSummary is the resistance card of the Net mapping view.
type NetResSummary struct {
	// Compared is set when both sides have parasitic resistance;
	// otherwise Reason says why not.
	Compared bool   `json:"compared"`
	Reason   string `json:"reason"`
	// Nets counts the paired nets with resistance on a side; Outside
	// those outside tolerance.
	Nets    int `json:"nets"`
	Outside int `json:"outside"`
	// Tolerance and AbsTolerance are res_tolerance and res_abs_tolerance.
	Tolerance    float64 `json:"tolerance"`
	AbsTolerance float64 `json:"abs_tolerance"`
	TotalA       float64 `json:"total_a"`
	TotalB       float64 `json:"total_b"`
}

// NetPage is the answer of GET /runs/{run}/nets.
type NetPage struct {
	Version       int                     `json:"version"`
	Total         int                     `json:"total"`
	Offset        int                     `json:"offset"`
	Rows          []NetRow                `json:"rows"`
	Facets        map[string][]FacetValue `json:"facets"`
	Summary       NetSummary              `json:"summary"`
	Error         *QueryError             `json:"error"`
	ElapsedMicros int64                   `json:"elapsed_us"`
}

// NetDevice is a device pair connected to a net.
type NetDevice struct {
	ID     int    `json:"id"`
	Role   string `json:"role"`
	Status string `json:"status"`
	A      string `json:"a"`
	B      string `json:"b"`
}

// NetCap is a capacitance pair involving a net.
type NetCap struct {
	ID    int     `json:"id"`
	Other string  `json:"other"`
	CA    float64 `json:"c_a"`
	CB    float64 `json:"c_b"`
	Delta float64 `json:"delta"`
	// Factor is the factor common to the values of the pair when they
	// cannot be evaluated: the capacitances are then multiples of it, not
	// farads (REQ-CMP-066).
	Factor string `json:"factor"`
}

// NetDetail is the answer of GET /runs/{run}/nets/{id}.
type NetDetail struct {
	Row         NetRow `json:"row"`
	Explanation string `json:"explanation"`
	// Aliases are the first 20 names merged into the net; AliasCount
	// counts them all.
	Aliases    []string    `json:"aliases"`
	AliasCount int         `json:"alias_count"`
	Devices    []NetDevice `json:"devices"`
	// DeviceCount counts the connected device pairs; Devices lists the
	// first 50.
	DeviceCount int      `json:"device_count"`
	Caps        []NetCap `json:"caps"`
}

// SubcktRow is one row of the Subcircuits view (GET /runs/{run}/subckts).
type SubcktRow struct {
	ID int `json:"id"`
	// Path is the instance path (flatten mode, "" for the top level);
	// Depth its number of components; Children the rows below it.
	Path     string `json:"path"`
	Depth    int    `json:"depth"`
	Children int    `json:"children"`
	CellA    string `json:"cell_a"`
	CellB    string `json:"cell_b"`
	// Status is identical, differs, a-only, b-only or unused.
	Status      string `json:"status"`
	Worst       string `json:"worst"`
	Differences int    `json:"differences"`
	DevicesA    int    `json:"devices_a"`
	DevicesB    int    `json:"devices_b"`
	InstancesA  int    `json:"instances_a"`
	InstancesB  int    `json:"instances_b"`
	// Virtual marks a group built from name prefixes of a flat side.
	Virtual bool `json:"virtual"`
	// Expanded is set when the rows below it are listed.
	Expanded bool `json:"expanded"`
	// Query is the Devices view query that selects the row's devices.
	Query string `json:"query"`
	// Mapped marks a cell pair made by cell_map or by pairing the top
	// cells under different names (per-subcircuit mode).
	Mapped bool `json:"mapped"`
}

// SubcktPage is the answer of GET /runs/{run}/subckts.
type SubcktPage struct {
	Version int `json:"version"`
	// Mode is flatten or per_subckt.
	Mode          string                  `json:"mode"`
	Total         int                     `json:"total"`
	Offset        int                     `json:"offset"`
	Rows          []SubcktRow             `json:"rows"`
	Facets        map[string][]FacetValue `json:"facets"`
	WithDiffs     int                     `json:"with_differences"`
	Error         *QueryError             `json:"error"`
	ElapsedMicros int64                   `json:"elapsed_us"`
}

// SourceFind is the answer of GET /source/{a|b}/{file}/find.
type SourceFind struct {
	// Line is the first line at or after from that contains the text
	// (case-insensitive), searching to the end and then from the start;
	// 0 when there is none.
	Line    int  `json:"line"`
	Wrapped bool `json:"wrapped"`
}
