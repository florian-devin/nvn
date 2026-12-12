package export

import (
	"fmt"
	"math"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
)

// HTML report of a library comparison (specs/reports/exports.md#library-mode):
// run header and summary, changed section parameters per section, the
// Sections matrix, library rows that are not identical grouped by item
// (identical ones behind a checkbox), macro-model subcircuits, encrypted
// and Verilog-A digests, waivers and diagnostics.

// libraryStatusLabel are the status labels of library rows.
var libraryStatusLabel = map[string]string{
	diff.Identical: "Identical", diff.Mismatch: "≠ Changed", diff.AOnly: "A only", diff.BOnly: "B only", diff.Waived: "Waived",
}

// MatrixGlyph is the glyph of a status in the Sections matrix
// (specs/ui/screens/models.md#sections-tab).
func MatrixGlyph(status string) string {
	switch status {
	case diff.Identical:
		return "="
	case diff.Mismatch:
		return "≠"
	case diff.AOnly:
		return "A"
	case diff.BOnly:
		return "B"
	case diff.Waived:
		return "~"
	}
	return ""
}

// SectionLabel is the label of a section pair: "tt", "tt ↔ typical"
// when mapped to another name, "ss (A)" for a section of one side.
func SectionLabel(a, b string) string {
	switch {
	case b == "":
		return a + " (A)"
	case a == "":
		return b + " (B)"
	case a == b:
		return a
	}
	return a + " ↔ " + b
}

// ItemName is the name of a library row as the Models tab shows it: a
// bin shows its family and range.
func ItemName(kind, name, rng string) string {
	if kind == library.KindModel && rng != "" {
		return name + " " + rng
	}
	return name
}

func libraryReport(d *reportData, r *compare.Result, o ReportOptions) {
	lib := r.Library
	s := lib.Summary
	switch {
	case s.Differences == 0:
		d.Pill, d.PillTone = "Libraries match", "ok"
	case s.Topology == 0:
		d.Pill, d.PillTone = "Libraries differ · "+groupDigits(int64(s.Differences))+" differences", "warn"
	default:
		d.Pill, d.PillTone = "Libraries differ · "+groupDigits(int64(s.Differences))+" differences", "danger"
	}
	d.Meta = fmt.Sprintf("model libraries · tolerance %s · preset “%s”", pct(r.Options.Tolerance), r.Options.Preset)
	for i := range d.Sides {
		secs := lib.SectionsA
		if i == 1 {
			secs = lib.SectionsB
		}
		models := 0
		for k := range lib.Rows {
			row := &lib.Rows[k]
			if row.Kind == library.KindSection && row.Counts != nil {
				if i == 0 {
					models = max(models, row.Counts.ModelsA)
				} else {
					models = max(models, row.Counts.ModelsB)
				}
			}
		}
		d.Sides[i].Stats = fmt.Sprintf("%s · %d files · %s · up to %s per section", d.Sides[i].Dialects, d.Sides[i].Files,
			plural(len(secs), "section"), plural(models, "model"))
	}
	m := s.Models
	pairedModels := m.Identical + m.Mismatch + m.Waived
	d.Cards = []reportCard{
		{"Identical models", groupDigits(int64(m.Identical)) + " / " + groupDigits(int64(pairedModels+m.AOnly+m.BOnly)), "", "ok"},
		{"Parameter changes", groupDigits(int64(m.Mismatch - s.Structural)), "outside ±" + pct(r.Options.Tolerance), "mismatch"},
		{"Structural changes", groupDigits(int64(s.Structural)), "type, level or version", "warn"},
		{"Only in A", groupDigits(int64(m.AOnly + s.Subckts.AOnly + s.Families.AOnly)), "models, bins or cells", "a"},
		{"Only in B", groupDigits(int64(m.BOnly + s.Subckts.BOnly + s.Families.BOnly)), "models, bins or cells", "b"},
		{"Sections", fmt.Sprintf("%s / %s paired", groupDigits(int64(s.Sections.Identical+s.Sections.Mismatch+s.Sections.Waived)),
			groupDigits(int64(s.Sections.Identical+s.Sections.Mismatch+s.Sections.Waived+s.Sections.AOnly+s.Sections.BOnly))),
			plural(s.Params.Mismatch, "corner parameter") + " changed", "muted"},
		{"Families", groupDigits(int64(s.ReBinned)) + " re-binned", plural(s.Coverage, "coverage change"), "warn"},
		{"Waived", groupDigits(int64(m.Waived + s.Params.Waived + s.Families.Waived + s.Subckts.Waived)), "marked as expected", "muted"},
	}
	d.Tables = []reportTable{sectionParamTable(r), matrixTable(r), libraryRowTable(r, o.Keep), libraryKindTable(r, library.KindSubckt),
		digestTable(r), waiverTable(r), inputTable(r), optionTable(r)}
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%s %ss", groupDigits(int64(n)), what)
}

// sectionColumns are the section pairs of a library result, in row
// order, with the index of their section row.
func sectionColumns(lib *library.Result) []int {
	var out []int
	for k := range lib.Rows {
		if lib.Rows[k].Kind == library.KindSection {
			out = append(out, k)
		}
	}
	return out
}

func sectionParamTable(r *compare.Result) reportTable {
	t := reportTable{ID: "section-params", Title: "Section parameters changed", Open: true, Empty: "No section parameter changed.",
		Head: []reportCol{{"Section", false}, {"Parameter", false}, {"A", false}, {"B", false}, {"Δ", true}, {"Status", false}}}
	for k := range r.Library.Rows {
		row := &r.Library.Rows[k]
		if row.Kind != library.KindParam || row.Status == diff.Identical {
			continue
		}
		var a, b any
		var expA, expB string
		if len(row.Params) > 0 {
			a, b, expA, expB = row.Params[0].A, row.Params[0].B, row.Params[0].ExprA, row.Params[0].ExprB
		}
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{text(SectionLabel(row.SectionA, row.SectionB)), {Text: row.Name, Class: "mono"},
			{Text: withExpr(a, expA), Class: "mono a"}, {Text: withExpr(b, expB), Class: "mono b"},
			numCell(math.Abs(row.DeltaMax), deltaText(row.DeltaMax)), {Text: statusText(row), Class: "st-" + row.Status}}})
	}
	return t
}

func withExpr(v any, expr string) string {
	s := value(v)
	if s == "" {
		s = "—"
	}
	if expr != "" && expr != s {
		s += " (" + expr + ")"
	}
	return s
}

func deltaText(d float64) string {
	if d == 0 {
		return ""
	}
	return signedPct(d)
}

func statusText(row *library.Row) string {
	label := libraryStatusLabel[row.Status]
	if row.Status == diff.Waived {
		label += " (" + libraryStatusLabel[row.UnderlyingStatus] + ")"
	}
	return label
}

// matrixTable is the Sections matrix: one row per item that differs in
// at least one section, one column per section pair.
func matrixTable(r *compare.Result) reportTable {
	lib := r.Library
	cols := sectionColumns(lib)
	t := reportTable{ID: "sections", Title: "Sections", Open: true, Empty: "No item differs in any section.",
		Note: "= identical · ≠ changed · A only in A · B only in B · ~ waived · blank: not in that section.",
		Head: []reportCol{{"Kind", false}, {"Item", false}}}
	colOf := map[int]int{}
	for c, k := range cols {
		row := &lib.Rows[k]
		label := SectionLabel(row.SectionA, row.SectionB)
		if row.Status != diff.Identical {
			label += " · " + MatrixGlyph(row.Status)
		}
		t.Head = append(t.Head, reportCol{Label: label})
		colOf[row.Pair()] = c
	}
	for _, g := range lib.Group() {
		if len(g.Sections) == 0 {
			continue
		}
		if len(t.Rows) >= maxRows {
			t.Hidden++
			continue
		}
		cells := make([]reportCell, 2+len(cols))
		cells[0], cells[1] = text(g.Kind), reportCell{Text: ItemName(g.Kind, g.Name, g.Range), Class: "mono"}
		for c := range cols {
			cells[2+c] = text("")
		}
		for _, k := range g.Rows {
			row := &lib.Rows[k]
			c, ok := colOf[row.Pair()]
			if !ok {
				continue
			}
			cells[2+c] = reportCell{Text: MatrixGlyph(row.Status), Class: "st-" + row.Status}
		}
		t.Rows = append(t.Rows, reportRow{Cells: cells})
	}
	return t
}

// libraryRowTable lists the items grouped across sections: those that
// differ, then the identical ones behind a checkbox. keep filters the
// per-section rows (nil keeps all).
func libraryRowTable(r *compare.Result, keep func(int) bool) reportTable {
	lib := r.Library
	t := reportTable{ID: "models", Title: "Models", Open: true, Empty: "No library row.",
		Toggle: "identical", ToggleLabel: "Include identical items",
		Head: []reportCol{{"Status", false}, {"Kind", false}, {"Name", false}, {"Sections", false}, {"Type", false},
			{"Summary", false}, {"Δ max", true}, {"Waived by", false}}}
	if r.Run != nil && r.Run.View != "" {
		t.Note = "Rows matching the view query: " + r.Run.View
	}
	groups := lib.Group()
	differences := 0
	for pass := 0; pass < 2; pass++ {
		for _, g := range groups {
			if g.Kind == library.KindSubckt || g.Kind == library.KindEncrypted || g.Kind == library.KindAHDL {
				continue // tables of their own
			}
			rows := g.Rows
			if keep != nil {
				rows = nil
				for _, k := range g.Rows {
					if keep(k) {
						rows = append(rows, k)
					}
				}
				if len(rows) == 0 {
					continue
				}
			}
			if (g.Status == diff.Identical) != (pass == 1) {
				continue
			}
			if pass == 0 {
				differences++
			}
			if len(t.Rows) >= maxRows {
				t.Hidden++
				continue
			}
			// The summary and Δ of the worst per-section row.
			var best *library.Row
			var waivedBy []string
			typ := ""
			for _, k := range rows {
				row := &lib.Rows[k]
				if typ == "" {
					typ = orText(row.TypeA, row.TypeB)
				}
				waivedBy = append(waivedBy, row.WaivedBy...)
				if best == nil || row.Status != diff.Identical && math.Abs(row.DeltaMax) >= math.Abs(best.DeltaMax) ||
					best.Status == diff.Identical && row.Status != diff.Identical {
					best = row
				}
			}
			label := libraryStatusLabel[g.Status]
			class := ""
			if g.Status == diff.Identical {
				class = "identical"
			}
			secs := strings.Join(g.Sections, ", ")
			if n := len(g.Rows); n > 1 && len(g.Sections) > 0 {
				secs += fmt.Sprintf(" (%d of %d)", len(g.Sections), n)
			}
			t.Rows = append(t.Rows, reportRow{Class: class, Cells: []reportCell{{Text: label, Class: "st-" + g.Status}, text(g.Kind),
				{Text: ItemName(g.Kind, g.Name, g.Range), Class: "mono"}, text(secs), {Text: typ, Class: "mono"}, text(best.Summary),
				numCell(math.Abs(best.DeltaMax), deltaText(best.DeltaMax)), {Text: strings.Join(uniqueStrings(waivedBy), ", "), Class: "mono"}}})
		}
	}
	if differences == 0 && len(t.Rows) > 0 {
		t.Note = strings.TrimSpace(t.Note + " No difference: tick “Include identical items” to list them.")
	}
	return t
}

func orText(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "" || strings.EqualFold(a, b):
		return a
	}
	return a + " → " + b
}

func uniqueStrings(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// libraryKindTable lists the per-section rows of one kind (macro-model
// subcircuits).
func libraryKindTable(r *compare.Result, kind string) reportTable {
	t := reportTable{ID: "subcircuits", Title: "Macro-model subcircuits", Empty: "No macro-model subcircuit.",
		Head: []reportCol{{"Section", false}, {"Cell A", false}, {"Cell B", false}, {"Status", false}, {"Devices A", true},
			{"Devices B", true}, {"Differences", true}, {"Summary", false}}}
	for k := range r.Library.Rows {
		row := &r.Library.Rows[k]
		if row.Kind != kind {
			continue
		}
		if len(t.Rows) >= maxRows {
			t.Hidden++
			continue
		}
		var da, db, n int
		if row.Cell != nil {
			da, db, n = row.Cell.DevicesA, row.Cell.DevicesB, row.Cell.Differences
		}
		t.Open = t.Open || row.Status != diff.Identical
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{text(SectionLabel(row.SectionA, row.SectionB)), {Text: orDash(row.NameA), Class: "mono a"},
			{Text: orDash(row.NameB), Class: "mono b"}, {Text: statusText(row), Class: "st-" + row.Status},
			numCell(float64(da), groupDigits(int64(da))), numCell(float64(db), groupDigits(int64(db))), numCell(float64(n), groupDigits(int64(n))),
			text(row.Summary)}})
	}
	return t
}

// digestTable lists the encrypted blocks and Verilog-A files with their
// digests.
func digestTable(r *compare.Result) reportTable {
	t := reportTable{ID: "digests", Title: "Encrypted blocks and Verilog-A", Empty: "No encrypted block or Verilog-A file.",
		Head: []reportCol{{"Section", false}, {"Kind", false}, {"Library path", false}, {"Status", false}, {"SHA-256 A", false},
			{"SHA-256 B", false}, {"Summary", false}}}
	for k := range r.Library.Rows {
		row := &r.Library.Rows[k]
		if row.Kind != library.KindEncrypted && row.Kind != library.KindAHDL {
			continue
		}
		if len(t.Rows) >= maxRows {
			t.Hidden++
			continue
		}
		name := row.Name
		if row.Kind == library.KindEncrypted && row.Ordinal > 0 {
			name += fmt.Sprintf(" #%d", row.Ordinal)
		}
		t.Open = t.Open || row.Status != diff.Identical
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{text(SectionLabel(row.SectionA, row.SectionB)), text(row.Kind),
			{Text: name, Class: "mono"}, {Text: statusText(row), Class: "st-" + row.Status}, {Text: orDash(row.SHA256A), Class: "mono hash"},
			{Text: orDash(row.SHA256B), Class: "mono hash"}, text(row.Summary)}})
	}
	return t
}
