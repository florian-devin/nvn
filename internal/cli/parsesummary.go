package cli

import (
	"encoding/json"
	"io"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
)

// ParseSummarySchema names the document of nvn parse --json-detail
// summary (specs/cli/nvn-command.md#inspect-mode-nvn-parse, REQ-CLI-024).
const ParseSummarySchema = "nvn.parse-summary/1"

// parseSummary is what nvn parse reports, without the parsed elements:
// a few kilobytes whatever the size of the netlist.
type parseSummary struct {
	Schema string  `json:"schema"`
	Side   ir.Side `json:"side"`
	// Files are the first entry files (--max-diagnostics); OmittedFiles
	// counts the others.
	Files        []*ir.File `json:"files"`
	OmittedFiles int        `json:"omitted_files,omitempty"`
	// Includes counts the include statements by status; Unresolved
	// lists the first ones (--max-diagnostics) whose status is not ok,
	// and OmittedUnresolved counts the others.
	Includes          map[ir.IncludeStatus]int `json:"includes"`
	Unresolved        []ir.Include             `json:"unresolved_includes,omitempty"`
	OmittedUnresolved int                      `json:"omitted_unresolved_includes,omitempty"`
	Subckts           int                      `json:"subckts"`
	// Elements are counted by kind as written, before flattening.
	Elements    map[ir.DeviceKind]int `json:"elements"`
	TopElements int                   `json:"top_elements"`
	Nets        int                   `json:"nets"`
	Models      int                   `json:"models"`
	// Params counts the global parameters, LibraryParams those whose
	// effective definition is in a model library file, Options the
	// options (REQ-CLI-031).
	Params        int      `json:"params"`
	LibraryParams int      `json:"library_params"`
	Options       int      `json:"options"`
	Stats         ir.Stats `json:"stats"`
	// DiagnosticCounts counts the diagnostics by severity; Diagnostics
	// lists the first ones (--max-diagnostics) and OmittedDiagnostics
	// counts the others.
	DiagnosticCounts   map[ir.Severity]int `json:"diagnostic_counts"`
	Diagnostics        []ir.Diagnostic     `json:"diagnostics"`
	OmittedDiagnostics int                 `json:"omitted_diagnostics,omitempty"`
	DiagOverflow       map[string]int      `json:"diagnostics_not_stored,omitempty"`
}

// writeParseSummary writes the summary of a parsed netlist as compact
// JSON: at most maxDiags entry files, unresolved includes and
// diagnostics (0: all), so that its size does not grow with the inputs.
func writeParseSummary(w io.Writer, nl *ir.Netlist, maxDiags int) error {
	subs, kinds, nets := netlistCounts(nl)
	s := parseSummary{
		Schema: ParseSummarySchema, Side: nl.Side, Files: []*ir.File{},
		Includes: map[ir.IncludeStatus]int{}, Subckts: len(subs), Elements: kinds, Nets: nets,
		Models: len(nl.Models), Stats: nl.Stats,
		DiagnosticCounts: nl.Counts(), Diagnostics: nl.Diags, DiagOverflow: nl.DiagOverflow,
	}
	sc := nl.CountSettings()
	s.Params, s.LibraryParams, s.Options = sc.Params, sc.LibraryParams, sc.Options
	for _, f := range nl.Files {
		if f.IncludedAt == nil && (maxDiags <= 0 || len(s.Files) < maxDiags) {
			s.Files = append(s.Files, f)
		} else {
			s.OmittedFiles++
		}
	}
	if nl.Top != nil {
		s.TopElements = len(nl.Top.Elements)
	}
	for _, inc := range nl.Includes {
		s.Includes[inc.Status]++
		if inc.Status == ir.IncOK {
			continue
		}
		if maxDiags > 0 && len(s.Unresolved) == maxDiags {
			s.OmittedUnresolved++
		} else {
			s.Unresolved = append(s.Unresolved, inc)
		}
	}
	if maxDiags > 0 && len(s.Diagnostics) > maxDiags {
		s.OmittedDiagnostics = len(s.Diagnostics) - maxDiags
		s.Diagnostics = s.Diagnostics[:maxDiags]
	}
	s.Diagnostics = compare.ShortDiagnostics(s.Diagnostics)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(s)
}
