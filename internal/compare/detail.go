package compare

import (
	"fmt"
	"unicode/utf8"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/ir"
)

// JSON detail levels of the result document
// (specs/reports/exports.md#json-detail, REQ-CLI-024).
const (
	DetailAll         = "all"
	DetailDifferences = "differences"
	DetailSummary     = "summary"
)

// ParseDetail checks a --json-detail value.
func ParseDetail(v string) (string, error) {
	switch v {
	case DetailAll, DetailDifferences, DetailSummary:
		return v, nil
	}
	return "", fmt.Errorf("invalid --json-detail %q (expected summary, differences or all)", v)
}

// Omitted counts what a reduced result document leaves out
// (REQ-CLI-024): rows of each list and diagnostics.
type Omitted struct {
	Devices     int `json:"devices,omitempty"`
	Nets        int `json:"nets,omitempty"`
	Capacitance int `json:"capacitance,omitempty"`
	Subcircuits int `json:"subcircuits,omitempty"`
	Cells       int `json:"cells,omitempty"`
	Settings    int `json:"settings,omitempty"`
	LibraryRows int `json:"library_rows,omitempty"`
	Diagnostics int `json:"diagnostics,omitempty"`
	// Files counts the input files other than the entry files, left out
	// by the summary level.
	Files int `json:"files,omitempty"`
}

// Reduce returns the result document written at a JSON detail level
// (REQ-CLI-024); r is not changed. keep, when not nil, selects the
// device rows (library mode: the library rows) by index, as --view does.
// maxDiags limits the diagnostics of the summary level (0: no limit).
//
//   - all: every row (those keep selects), as before.
//   - differences: only the rows that are not identical: devices and
//     library rows whose status is not identical (waived rows included),
//     unpaired nets and nets whose resistance is outside tolerance or
//     waived, capacitance pairs that are outside tolerance, new, removed,
//     unmatched or waived, subcircuits with differences and cells that
//     are not identical, settings rows that are not identical (waived
//     and ignored rows included).
//   - summary: no rows, no options and run record, at most maxDiags
//     entry files per side (no other input file) and at most maxDiags
//     diagnostics, their messages cut to MaxSummaryMessage bytes.
//
// Rows keep their id, so that a reduced document still addresses the
// rows of the full one. Omitted counts what was left out.
func (r *Result) Reduce(detail string, keep func(int) bool, maxDiags int) *Result {
	if detail == "" {
		detail = DetailAll
	}
	if detail == DetailAll && keep == nil {
		return r
	}
	out := *r
	if detail != DetailAll {
		out.Detail = detail
	}
	om := &Omitted{}
	diffs := detail == DetailDifferences
	none := detail == DetailSummary

	out.Devices = filterRows(r.Devices, &om.Devices, func(i int, d *DeviceRow) bool {
		return !none && (keep == nil || keep(i)) && (!diffs || d.Status != diff.Identical)
	})
	out.Nets = filterRows(r.Nets, &om.Nets, func(_ int, n *NetRow) bool {
		return !none && (!diffs || n.A == "" || n.B == "" || n.ROutside || n.RWaived)
	})
	out.Capacitance = filterRows(r.Capacitance, &om.Capacitance, func(_ int, c *CapRow) bool {
		return !none && (!diffs || c.Outside || c.New || c.Removed || c.Unmatched || c.Waived)
	})
	out.Subcircuits = filterRows(r.Subcircuits, &om.Subcircuits, func(_ int, s *SubcktRow) bool {
		return !none && (!diffs || s.Differences > 0 || s.DevicesA != s.DevicesB)
	})
	if r.Settings != nil {
		out.Settings = filterRows(r.Settings, &om.Settings, func(_ int, s *SettingRow) bool {
			return !none && (!diffs || s.Status != diff.Identical)
		})
	}
	if r.Cells != nil {
		out.Cells = filterRows(r.Cells, &om.Cells, func(_ int, c *CellRow) bool {
			return !none && (!diffs || c.Status != diff.Identical)
		})
	}
	if r.Library != nil {
		lib := *r.Library
		lib.Rows = filterRows(r.Library.Rows, &om.LibraryRows, func(i int, row *library.Row) bool {
			return !none && (keep == nil || keep(i)) && (!diffs || row.Status != diff.Identical)
		})
		out.Library = &lib
	}
	if none {
		// The caller knows the options it gave; the summary stays small.
		out.Options, out.Run = Options{}, nil
		// Only the first entry files: a side may include, or be a folder
		// of, thousands of files.
		out.Inputs = make(map[string]SideInfo, len(r.Inputs))
		for k, si := range r.Inputs {
			files := []FileInfo{}
			for _, f := range si.Files {
				if f.Entry && (maxDiags <= 0 || len(files) < maxDiags) {
					files = append(files, f)
				} else {
					om.Files++
				}
			}
			si.Files = files
			out.Inputs[k] = si
		}
	}
	if none {
		n := len(r.Diagnostics)
		if maxDiags > 0 && n > maxDiags {
			n, om.Diagnostics = maxDiags, n-maxDiags
		}
		out.Diagnostics = ShortDiagnostics(r.Diagnostics[:n])
	}
	if *om != (Omitted{}) {
		out.Omitted = om
	}
	return &out
}

// MaxSummaryMessage is the longest diagnostic message of a summary
// document: a few messages list names (IN-W-MULTI-ROOT lists the entry
// files of a folder) and would grow with the inputs.
const MaxSummaryMessage = 200

// ShortDiagnostics returns the diagnostics with their messages cut to
// MaxSummaryMessage bytes, ending with "…" when cut.
func ShortDiagnostics(ds []ir.Diagnostic) []ir.Diagnostic {
	out := make([]ir.Diagnostic, len(ds))
	for i, d := range ds {
		if len(d.Message) > MaxSummaryMessage {
			cut := MaxSummaryMessage
			for cut > 0 && !utf8.RuneStart(d.Message[cut]) {
				cut--
			}
			d.Message = d.Message[:cut] + "…"
		}
		out[i] = d
	}
	return out
}

// filterRows returns the rows ok selects, never nil (the lists are
// required members of the document), and adds the others to *omitted.
func filterRows[T any](rows []T, omitted *int, ok func(int, *T) bool) []T {
	out := []T{}
	for i := range rows {
		if ok(i, &rows[i]) {
			out = append(out, rows[i])
		} else {
			*omitted++
		}
	}
	return out
}
