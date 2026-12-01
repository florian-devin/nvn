package api

// LoadRequest is the body of PUT /sides/{a|b}.
type LoadRequest struct {
	// Paths are files or folders on the server's file system.
	Paths []string `json:"paths"`
	// Dialect forces the dialect of the entry files ("" or "auto" detects it).
	Dialect string `json:"dialect"`
	// Top is the top cell ("" chooses it automatically).
	Top string `json:"top"`
	// IncludePaths are extra include search directories of this side.
	IncludePaths []string `json:"include_paths"`
	// Recursive scans folders recursively.
	Recursive bool `json:"recursive"`
}

// PasteRequest is the body of POST /sides/{a|b}/paste.
type PasteRequest struct {
	Text    string `json:"text"`
	Dialect string `json:"dialect"`
}

// SidePatch is the body of PATCH /sides/{a|b}; null fields are unchanged.
type SidePatch struct {
	Dialect      *string   `json:"dialect"`
	Top          *string   `json:"top"`
	IncludePaths *[]string `json:"include_paths"`
	// EntryFiles selects the entry files of a folder with several roots.
	EntryFiles *[]string `json:"entry_files"`
	// IgnoreIncludes marks missing includes (as written) as ignored.
	IgnoreIncludes *[]string `json:"ignore_includes"`
	// Prelude is the Parameters text of this side, read before its netlist
	// (specs/input/sources.md#parameters).
	Prelude *string `json:"prelude"`
}

// PreludeRequest is the body of PUT /prelude: the Parameters text for both
// sides.
type PreludeRequest struct {
	Text string `json:"text"`
}

// PreludeStarted lists the jobs that read the loaded sides again.
type PreludeStarted struct {
	Jobs []string `json:"jobs"`
}

// JobStarted is the answer of a request that starts a job.
type JobStarted struct {
	Job string `json:"job"`
}

// SideSummary describes a loaded side (specs/input/sources.md#side-summary).
type SideSummary struct {
	// Entry is the main entry file (full path) and EntryName its base name.
	Entry     string `json:"entry"`
	EntryName string `json:"entry_name"`
	// EntryFiles are the entry files read; Roots are all the roots found
	// in the folders (for deselection).
	EntryFiles []string `json:"entry_files"`
	Roots      []string `json:"roots"`
	Files      int      `json:"files"`
	Size       int64    `json:"size"`
	LoadedAt   string   `json:"loaded_at"`
	// Dialect of the main entry file, with its confidence (detected,
	// assumed, forced).
	Dialect    string `json:"dialect"`
	Confidence string `json:"confidence"`
	// Dialects lists the dialects of all files.
	Dialects []string `json:"dialects"`
	Devices  int      `json:"devices"`
	Nets     int      `json:"nets"`
	Subckts  int      `json:"subckts"`
	Flat     bool     `json:"flat"`
	// NoTop is set when the side has no top cell; RootCells are then its
	// subcircuits that nothing instantiates, and a comparison compares
	// every cell with the one of the same name (REQ-CMP-022).
	NoTop     bool     `json:"no_top"`
	RootCells []string `json:"root_cells"`
	// Top is the elaborated top cell ("" for the top level), TopReason the
	// rule that chose it, TopCandidates the subcircuits that can be chosen.
	Top           string   `json:"top"`
	TopReason     string   `json:"top_reason"`
	TopCandidates []string `json:"top_candidates"`
	Includes      int      `json:"includes"`
	// MissingIncludes counts unresolved includes that are not ignored.
	MissingIncludes int `json:"missing_includes"`
	Errors          int `json:"errors"`
	Warnings        int `json:"warnings"`
	Infos           int `json:"infos"`
	// Parasitics counts the parasitic elements per rule (REQ-PAR-035).
	Parasitics Parasitics `json:"parasitics"`
	// Memory is the memory pre-check warning, "" when there is none
	// (REQ-GEN-035).
	Memory string `json:"memory"`
	// LoadMillis is the loading time.
	LoadMillis int64 `json:"load_ms"`
}

// Parasitics counts what parasitic reduction did while reading.
type Parasitics struct {
	FoldedResistors int64 `json:"folded_resistors"`
	DroppedCaps     int64 `json:"dropped_caps"`
	BySection       int64 `json:"by_section"`
	ByNaming        int64 `json:"by_naming"`
	ByNetwork       int64 `json:"by_network"`
}

// IncludeNode is one node of the include tree (REQ-INC-008).
type IncludeNode struct {
	// Path is the resolved file path, or the path as written when the
	// include was not resolved.
	Path    string `json:"path"`
	Written string `json:"written"`
	Section string `json:"section"`
	Dialect string `json:"dialect"`
	Size    int64  `json:"size"`
	// Status is "entry", "ok" or the status of an include that failed
	// (not-found, cycle, …); "ignored" for a missing include the user
	// ignored.
	Status string `json:"status"`
	Mode   string `json:"mode"`
	// At is where the include statement is ("file:line").
	At       string        `json:"at"`
	Children []IncludeNode `json:"children"`
}

// IncludeTree is the answer of GET /sides/{a|b}/includes.
type IncludeTree struct {
	Roots []IncludeNode `json:"roots"`
	// Ignored are folder files that were not read, with their reason.
	Ignored []IgnoredFile `json:"ignored"`
}

// IgnoredFile is a folder file that was not read.
type IgnoredFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Diagnostic is a diagnostic with its location as "file:line:col".
type Diagnostic struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Location string   `json:"location"`
	// File and Line locate it for the source links (File is the full path).
	File string `json:"file"`
	Line int    `json:"line"`
}

// DiagnosticPage is the answer of GET /sides/{a|b}/diagnostics.
type DiagnosticPage struct {
	Total int          `json:"total"`
	Rows  []Diagnostic `json:"rows"`
}

// JobState is the state of a job.
type JobState string

// Values lists the allowed values (used by the TypeScript generator).
func (JobState) Values() []string { return []string{"running", "done", "failed", "cancelled"} }

// Job is a long operation (loading a side, comparing).
type Job struct {
	ID string `json:"id"`
	// Kind is "load-a", "load-b" or "compare".
	Kind  string   `json:"kind"`
	State JobState `json:"state"`
	// Stage is the current stage: loading, elaborating, normalising,
	// scope, reducing, matching, diffing.
	Stage     string `json:"stage"`
	Files     int64  `json:"files"`
	FilesDone int64  `json:"files_done"`
	Bytes     int64  `json:"bytes"`
	BytesDone int64  `json:"bytes_done"`
	// ElapsedMillis since the job started.
	ElapsedMillis int64 `json:"elapsed_ms"`
	// Run is the run ID of a compare job.
	Run   string       `json:"run"`
	Error *ErrorDetail `json:"error"`
}

// FsEntry is one entry of a directory listing.
type FsEntry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mtime"`
	// Hint is the dialect guessed from the extension, "" when unknown.
	Hint string `json:"hint"`
}

// FsList is the answer of GET /fs/list.
type FsList struct {
	Path    string    `json:"path"`
	Parent  string    `json:"parent"`
	Entries []FsEntry `json:"entries"`
	// Recent are the last paths loaded in this session.
	Recent []string `json:"recent"`
}

// FsComplete is the answer of GET /fs/complete.
type FsComplete struct {
	Completions []string `json:"completions"`
}

// SideEvent is the data of the "side.changed" event.
type SideEvent struct {
	Side  string    `json:"side"`
	State SideState `json:"state"`
}

// RunEvent is the data of the "run.updated" event.
type RunEvent struct {
	Run     string `json:"run"`
	Version int    `json:"version"`
}
