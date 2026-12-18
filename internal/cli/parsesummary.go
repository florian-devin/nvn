package cli

import (
	"encoding/json"
	"io"

	"github.com/florian-devin/nvn/internal/ir"
)

// ParseSummarySchema names the document of nvn parse --json-detail
// summary (specs/cli/nvn-command.md#inspect-mode-nvn-parse, REQ-CLI-024).
const ParseSummarySchema = "nvn.parse-summary/1"

// parseSummary is what nvn parse reports, without the parsed elements:
// a few kilobytes whatever the size of the netlist.
type parseSummary struct {
	Schema string     `json:"schema"`
	Side   ir.Side    `json:"side"`
	Files  []*ir.File `json:"files"`
	// Includes counts the include statements by status; Unresolved
	// lists those whose status is not ok.
	Includes   map[ir.IncludeStatus]int `json:"includes"`
	Unresolved []ir.Include             `json:"unresolved_includes,omitempty"`
	Subckts    int                      `json:"subckts"`
	// Elements are counted by kind as written, before flattening.
	Elements    map[ir.DeviceKind]int `json:"elements"`
	TopElements int                   `json:"top_elements"`
	Nets        int                   `json:"nets"`
	Models      int                   `json:"models"`
	Params      int                   `json:"params"`
	Stats       ir.Stats              `json:"stats"`
	// DiagnosticCounts counts the diagnostics by severity; Diagnostics
	// lists the first ones (--max-diagnostics) and OmittedDiagnostics
	// counts the others.
	DiagnosticCounts   map[ir.Severity]int `json:"diagnostic_counts"`
	Diagnostics        []ir.Diagnostic     `json:"diagnostics"`
	OmittedDiagnostics int                 `json:"omitted_diagnostics,omitempty"`
	DiagOverflow       map[string]int      `json:"diagnostics_not_stored,omitempty"`
}

// writeParseSummary writes the summary of a parsed netlist as compact
// JSON, with at most maxDiags diagnostics (0: all).
func writeParseSummary(w io.Writer, nl *ir.Netlist, maxDiags int) error {
	subs, kinds, nets := netlistCounts(nl)
	s := parseSummary{
		Schema: ParseSummarySchema, Side: nl.Side, Files: nl.Files,
		Includes: map[ir.IncludeStatus]int{}, Subckts: len(subs), Elements: kinds, Nets: nets,
		Models: len(nl.Models), Params: len(nl.Params), Stats: nl.Stats,
		DiagnosticCounts: nl.Counts(), Diagnostics: nl.Diags, DiagOverflow: nl.DiagOverflow,
	}
	if s.Files == nil {
		s.Files = []*ir.File{}
	}
	if nl.Top != nil {
		s.TopElements = len(nl.Top.Elements)
	}
	for _, inc := range nl.Includes {
		s.Includes[inc.Status]++
		if inc.Status != ir.IncOK {
			s.Unresolved = append(s.Unresolved, inc)
		}
	}
	if maxDiags > 0 && len(s.Diagnostics) > maxDiags {
		s.OmittedDiagnostics = len(s.Diagnostics) - maxDiags
		s.Diagnostics = s.Diagnostics[:maxDiags]
	}
	if s.Diagnostics == nil {
		s.Diagnostics = []ir.Diagnostic{}
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(s)
}
