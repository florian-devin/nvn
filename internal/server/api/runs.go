package api

// CompareOptions are the comparison options edited on the Load screen
// (specs/ui/screens/load-and-configure.md#comparison-options). Options
// without a control are set through Extra.
type CompareOptions struct {
	Preset              string `json:"preset"`
	IgnoreInstanceNames bool   `json:"ignore_instance_names"`
	// NetNames is exact, ports or auto.
	NetNames string `json:"net_names"`
	// Hierarchy is flatten or per_subckt.
	Hierarchy string `json:"hierarchy"`
	// FoldParasitics is parasitic_resistors = fold.
	FoldParasitics   bool    `json:"fold_parasitics"`
	MergeCaps        bool    `json:"merge_caps"`
	MergeParallelMOS bool    `json:"merge_parallel_mos"`
	MergeSeriesR     bool    `json:"merge_series_r"`
	MinCap           float64 `json:"min_cap"`
	// Tolerance is relative (0.005 = 0.5 %).
	Tolerance       float64       `json:"tolerance"`
	IgnoreParams    []string      `json:"ignore_params"`
	IgnoreParamsFor []ModelIgnore `json:"ignore_params_for"`
	// Exclude are the scope filter queries.
	Exclude []string `json:"exclude"`
	// Extra are other options as KEY=VALUE lines (the --set syntax).
	Extra []string `json:"extra"`
}

// ModelIgnore ignores parameters for the models matching a glob.
type ModelIgnore struct {
	Model  string   `json:"model"`
	Params []string `json:"params"`
}

// Preset is a built-in preset and its options.
type Preset struct {
	Name    string         `json:"name"`
	Options CompareOptions `json:"options"`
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
	CapPairs   int `json:"cap_pairs"`
	CapOutside int `json:"cap_outside"`
	CapsA      int `json:"caps_a"`
	CapsB      int `json:"caps_b"`
	// Net counts.
	NetsPaired    int `json:"nets_paired"`
	NetsUnpairedA int `json:"nets_unpaired_a"`
	NetsUnpairedB int `json:"nets_unpaired_b"`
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
}

// ClassificationPatch is the body of PATCH /runs/{run}/classification;
// null fields are unchanged.
type ClassificationPatch struct {
	Tolerance       *float64       `json:"tolerance"`
	IgnoreParams    *[]string      `json:"ignore_params"`
	IgnoreParamsFor *[]ModelIgnore `json:"ignore_params_for"`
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
	Row         DeviceRow  `json:"row"`
	Explanation string     `json:"explanation"`
	Closest     string     `json:"closest"`
	ClosestID   int        `json:"closest_id"`
	Terminals   []Terminal `json:"terminals"`
	Params      []Param    `json:"params"`
	OriginsA    []Origin   `json:"origins_a"`
	OriginsB    []Origin   `json:"origins_b"`
	Score       float64    `json:"score"`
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
