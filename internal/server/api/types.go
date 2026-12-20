// Package api declares the JSON types of the local HTTP API
// (specs/api/http-api.md). TypeScript types are generated from this package
// into web/src/api/types.gen.ts by tools/gentypes (REQ-API-001); do not
// hand-write response shapes in the front end.
package api

// Prefix is the API path prefix.
const Prefix = "/api/v1"

// Session is the response of GET /api/v1/session.
type Session struct {
	// Version of nvn.
	Version string `json:"version"`
	// SessionID identifies this nvn process (not a secret).
	SessionID string `json:"session_id"`
	// Resources in use and where they come from (REQ-GEN-036).
	Resources Resources `json:"resources"`
	// Sides holds the state of netlists A and B.
	Sides Sides `json:"sides"`
	// LatestRun is the ID of the most recent comparison, null when none.
	LatestRun *string `json:"latest_run"`
	// ConfigDir is the user configuration directory.
	ConfigDir string `json:"config_dir"`
	// Options are the comparison options the session started with
	// (preset and --set of the command line).
	Options CompareOptions `json:"options"`
	// OptionOrigins names, per option key (specs/config/presets-and-config.md),
	// the layer that set the initial value, e.g. "preset \"Cross-simulator\""
	// or "options file /d/nvn.toml:4" (REQ-CFG-001); options left at their
	// built-in default are absent.
	OptionOrigins map[string]string `json:"option_origins"`
	// AutoRun is set when nvn was started with --run.
	AutoRun bool `json:"auto_run"`
	// Prelude is the Parameters text for both sides.
	Prelude string `json:"prelude"`
	// Client is what shows the page that asked: "window" for nvn's
	// embedded window, which has no file chooser, download or external
	// drop (REQ-UI-023), else "browser".
	Client Client `json:"client"`
}

// Client is the kind of program that shows the UI.
type Client string

// Clients.
const (
	ClientBrowser Client = "browser"
	ClientWindow  Client = "window"
)

// Values lists the allowed values (used by the TypeScript generator).
func (Client) Values() []string { return []string{string(ClientBrowser), string(ClientWindow)} }

// Resources describes the CPU and memory allocation in use.
type Resources struct {
	// Workers is the number of workers.
	Workers int `json:"workers"`
	// WorkersSource explains the worker count, e.g.
	// "LSF job 812345: 16 slots on cmp042".
	WorkersSource string `json:"workers_source"`
	// CPUSummary is the one-line summary, e.g. "16 workers (LSF job …)".
	CPUSummary string `json:"cpu_summary"`
	// MemoryLimit in bytes; 0 when no limit was found.
	MemoryLimit uint64 `json:"memory_limit"`
	// MemorySource names where the limit comes from, e.g. "cgroup memory.max".
	MemorySource string `json:"memory_source"`
	// MemorySummary is the one-line summary, e.g. "limit 120 GiB (cgroup memory.max)".
	MemorySummary string `json:"memory_summary"`
	// Notes are the RES-… diagnostics raised by detection.
	Notes []Note `json:"notes"`
}

// Note is a diagnostic without a source location.
type Note struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

// Severity of a diagnostic.
type Severity string

// Values lists the allowed values (used by the TypeScript generator).
func (Severity) Values() []string { return []string{"error", "warning", "info"} }

// Sides holds both sides.
type Sides struct {
	A Side `json:"a"`
	B Side `json:"b"`
}

// Side is the state of one netlist side.
type Side struct {
	State SideState `json:"state"`
	// Paths given for this side, as typed by the user (uploads and pasted
	// text are written to the private temporary directory).
	Paths []string `json:"paths"`
	// Source says how the side was given: "path", "upload" or "paste".
	Source       string   `json:"source"`
	Dialect      string   `json:"dialect"`
	Top          string   `json:"top"`
	IncludePaths []string `json:"include_paths"`
	Recursive    bool     `json:"recursive"`
	// Prelude is the Parameters text of this side alone.
	Prelude string `json:"prelude"`
	// Generation increases every time the side is (re)loaded; a run
	// records the generations it compared.
	Generation int `json:"generation"`
	// Job is the loading job, "" when none runs.
	Job     string       `json:"job"`
	Summary *SideSummary `json:"summary"`
	Error   *ErrorDetail `json:"error"`
}

// SideState is the loading state of a side.
type SideState string

// Side states. "pending" means paths were given but are not loaded yet.
const (
	SideEmpty   SideState = "empty"
	SidePending SideState = "pending"
	SideLoading SideState = "loading"
	SideLoaded  SideState = "loaded"
	SideError   SideState = "error"
)

// Values lists the allowed values (used by the TypeScript generator).
func (SideState) Values() []string {
	return []string{string(SideEmpty), string(SidePending), string(SideLoading), string(SideLoaded), string(SideError)}
}

// Heartbeat is the data of the "heartbeat" server-sent event.
type Heartbeat struct {
	SessionID string `json:"session_id"`
}

// Error is the body of every error response.
type Error struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail describes an API error.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Details add machine-readable fields to some errors, e.g. "path"
	// of 409 API-E-EXISTS.
	Details map[string]string `json:"details,omitempty"`
}

// QuitResponse is the response of POST /api/v1/quit.
type QuitResponse struct {
	Stopping bool `json:"stopping"`
}

// All lists the types exported to TypeScript, in output order.
var All = []any{
	Session{}, Resources{}, Note{}, Sides{}, Side{}, Heartbeat{},
	Error{}, ErrorDetail{}, QuitResponse{},
	LoadRequest{}, PasteRequest{}, SidePatch{}, PreludeRequest{}, PreludeStarted{}, JobStarted{}, IncludeTree{}, DiagnosticPage{},
	Job{}, FsList{}, FsComplete{}, SideEvent{}, RunEvent{},
	Preset{}, SidePin{}, SideParam{}, SideDevice{}, SideDevicePage{}, SavedFilter{}, Settings{}, IncludePaths{}, NetlistRules{}, SettingsPatch{}, SavedFilterRequest{}, PresetPatch{}, PresetImport{}, PresetExportRequest{}, ExportToPath{}, WrittenFile{}, Waiver{}, WaiverList{}, MarkExpectedRequest{}, WaiverPatch{}, WaiverFileRequest{}, SavePresetRequest{}, SavePresetResponse{}, RunRequest{}, RunStarted{}, RunSummary{}, ClassificationPatch{},
	DevicePage{}, DeviceDetail{}, QueryRequest{}, QueryValidation{}, QueryCompletion{},
	SourceLines{}, SourceFind{}, CapPage{}, CapElements{}, NetPage{}, NetDetail{}, SubcktPage{},
	SideSections{}, LibraryPage{}, LibraryDetail{}, LibraryMatrix{},
	SettingsPage{}, SettingDetail{},
}
