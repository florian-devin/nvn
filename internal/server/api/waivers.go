package api

// WaiverTarget is the target of a waiver: one device pair (by A and/or B
// path), one capacitance pair or one net pair (by net names).
type WaiverTarget struct {
	Kind string   `json:"kind"`
	A    []string `json:"a"`
	B    []string `json:"b"`
	// Section, Name, Range ("lmin=1u lmax=5u") and Ordinal name a
	// library row.
	Section string `json:"section,omitempty"`
	Name    string `json:"name,omitempty"`
	Range   string `json:"range,omitempty"`
	Ordinal int    `json:"ordinal,omitempty"`
}

// WaiverExpect are the expected values of a value-locked waiver.
type WaiverExpect struct {
	A string `json:"a"`
	B string `json:"b"`
}

// Waiver is one waiver of the waiver file with its state for a run
// (specs/comparison/waivers.md).
type Waiver struct {
	ID      string        `json:"id"`
	Target  *WaiverTarget `json:"target"`
	Query   string        `json:"query"`
	Param   string        `json:"param"`
	Expect  *WaiverExpect `json:"expect"`
	Reason  string        `json:"reason"`
	Created string        `json:"created"`
	Line    int           `json:"line"`
	// Status is applied, unused, stale or invalid; "" without a result.
	Status  string `json:"status"`
	Message string `json:"message"`
	// Rows is the number of rows the waiver covers.
	Rows int `json:"rows"`
}

// WaiverList answers GET /waivers: the waiver file in use and its
// waivers, with their state for the run.
type WaiverList struct {
	File string `json:"file"`
	// Default is set when the file is the default one of the sides
	// (~/.local/nvn/waivers/<A>-vs-<B>.toml, REQ-CMP-071).
	Default bool `json:"default"`
	// Exists is false until the first waiver is saved.
	Exists bool `json:"exists"`
	// Error is set when the file cannot be read; its waivers are then
	// not applied.
	Error    string   `json:"error"`
	Warnings []string `json:"warnings"`
	// Run is the run the states are for ("" when there is none).
	Run     string         `json:"run"`
	Waivers []Waiver       `json:"waivers"`
	Counts  map[string]int `json:"counts"`
}

// MarkExpectedRequest is the body of POST /waivers: Mark as expected on
// a device row of a run.
type MarkExpectedRequest struct {
	Run    string `json:"run"`
	Row    int    `json:"row"`
	Reason string `json:"reason"`
	// Library marks a library row (Row is its index); Param limits the
	// waiver to one card or section parameter.
	Library bool   `json:"library,omitempty"`
	Param   string `json:"param,omitempty"`
	// Setting marks a settings row of a netlist run (Row is its id).
	Setting bool `json:"setting,omitempty"`
}

// WaiverPatch is the body of PATCH /waivers/{id}.
type WaiverPatch struct {
	Reason string `json:"reason"`
}

// WaiverFileRequest is the body of PUT /waivers/file: the waiver file
// to use ("" returns to the default file).
type WaiverFileRequest struct {
	Path string `json:"path"`
}
