package export

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/units"
	"github.com/florian-devin/nvn/web"
)

// MaxReportRows caps every table of the HTML report; the report says so
// and points to the CSV and JSON exports for the full data.
const MaxReportRows = 50000

// maxRows is MaxReportRows; tests lower it.
var maxRows = MaxReportRows

//go:embed report.tmpl
var reportTemplate string

//go:embed report.js
var reportScript string

//go:embed report.css
var reportStyle string

var tmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"count": func(n int) string { return groupDigits(int64(n)) },
	"pct":   func(f float64) string { return pct(f) },
}).Parse(reportTemplate))

// ReportOptions control the HTML report.
type ReportOptions struct {
	// Keep filters the device rows (the view query), or the library rows
	// of a library comparison; nil keeps all.
	Keep func(int) bool
	// Diags are the netlists of the sides, to locate diagnostics; nil
	// prints them without a location.
	Netlists [2]*ir.Netlist
}

type reportSide struct {
	// Stats replaces the netlist statistics (library mode).
	Letter, Entry, Dialects, Top, Stats string
	Devices, Nets, Files                int
}

type reportCard struct {
	Label, Value, Sub, Tone string
}

type reportTable struct {
	ID, Title, Empty string
	Open             bool
	Head             []reportCol
	Rows             []reportRow
	// Hidden is the number of rows left out by the cap.
	Hidden int
	// Toggle names a class of rows hidden by default with a checkbox.
	Toggle, ToggleLabel string
	Note                string
}

type reportCol struct {
	Label   string
	Numeric bool
}

type reportRow struct {
	Class string
	Cells []reportCell
}

type reportCell struct {
	Text  string
	Sort  string // sort key when it differs from the text
	Class string
}

type reportData struct {
	Title, Version, Date, Pill, PillTone, Meta, View string
	Style                                            template.CSS
	ScriptJS                                         template.JS
	FontFaces                                        template.CSS
	Sides                                            []reportSide
	Cards                                            []reportCard
	Diagnostics                                      []string
	DiagCounts                                       string
	Tables                                           []reportTable
	MaxRows                                          int
}

func groupDigits(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func pct(f float64) string {
	return strconv.FormatFloat(f*100, 'g', 4, 64) + " %"
}

func signedPct(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "new"
	}
	s := strconv.FormatFloat(f*100, 'f', 1, 64) + " %"
	if f > 0 {
		s = "+" + s
	}
	return s
}

// WriteHTML writes the self-contained HTML report of a result
// (REQ-EXP-001): inline CSS, JavaScript and fonts, no external URL.
func WriteHTML(w io.Writer, r *compare.Result, o ReportOptions) error {
	d := reportData{Version: r.Version, MaxRows: maxRows, ScriptJS: template.JS(reportScript)}
	d.Style = template.CSS(web.ReportTokens() + "\n" + reportStyle)
	var faces strings.Builder
	for _, f := range web.ReportFonts() {
		fmt.Fprintf(&faces, "@font-face{font-family:%q;font-weight:%d;font-style:normal;font-display:swap;src:url(data:font/woff2;base64,%s) format(\"woff2\")}\n",
			f.Family, f.Weight, base64.StdEncoding.EncodeToString(f.WOFF2))
	}
	d.FontFaces = template.CSS(faces.String())
	if r.Run != nil {
		d.Date, d.View = r.Run.Date, r.Run.View
	}
	d.Title = fmt.Sprintf("%s vs %s — nvn report", Stem(r, "a"), Stem(r, "b"))
	sum := r.Summary
	switch {
	case sum.Topology == "error":
		d.Pill, d.PillTone = "The comparison failed", "danger"
	case sum.Topology == "matches" && sum.Differences == 0 && sum.Capacitance.Outside == 0:
		d.Pill, d.PillTone = "Identical · "+groupDigits(int64(sum.Devices.Total))+" devices", "ok"
	case sum.Topology == "matches":
		d.Pill, d.PillTone = "Topology matches · "+groupDigits(int64(sum.Differences))+" differences", "warn"
	default:
		d.Pill, d.PillTone = "Topology differs · "+groupDigits(int64(sum.Differences))+" differences", "danger"
	}
	d.Meta = fmt.Sprintf("tolerance %s · preset “%s”", pct(r.Options.Tolerance), r.Options.Preset)
	for i, side := range []string{"a", "b"} {
		in := r.Inputs[side]
		s := reportSide{Letter: strings.ToUpper(side), Top: in.Top, Files: len(in.Files)}
		dialects := map[string]bool{}
		for _, f := range in.Files {
			dialects[string(f.Dialect)] = true
			if f.Entry && s.Entry == "" {
				s.Entry = f.Path
			}
		}
		s.Dialects = strings.Join(sortedKeys(dialects), ", ")
		if i == 0 {
			s.Devices, s.Nets = sum.Devices.DevicesA, sum.Nets.NetsA
		} else {
			s.Devices, s.Nets = sum.Devices.DevicesB, sum.Nets.NetsB
		}
		d.Sides = append(d.Sides, s)
	}
	by := sum.Devices.ByStatus
	d.Cards = []reportCard{
		{"Matched devices", groupDigits(int64(sum.Devices.Matched)) + " / " + groupDigits(int64(sum.Devices.Total)), "", "ok"},
		{"Parameter mismatches", groupDigits(int64(by[diff.Mismatch])), "outside ±" + pct(r.Options.Tolerance), "mismatch"},
		{"Connection mismatches", groupDigits(int64(by[diff.Conn])), "terminals on other nets", "warn"},
		{"Only in A", groupDigits(int64(by[diff.AOnly])), "missing from candidate", "a"},
		{"Only in B", groupDigits(int64(by[diff.BOnly])), "added in candidate", "b"},
		{"Waived", groupDigits(int64(by[diff.Waived])), "marked as expected", "muted"},
		{"Net-pair caps differing", groupDigits(int64(sum.Capacitance.Outside)) + " / " + groupDigits(int64(sum.Capacitance.Pairs)), "outside ±" + pct(r.Options.CapTolerance), "mismatch"},
		{"Unmatched nets", groupDigits(int64(sum.Nets.UnpairedA)) + " / " + groupDigits(int64(sum.Nets.UnpairedB)), "in A / in B", "warn"},
	}
	if ss := sum.Settings; ss != nil && ss.Compared {
		d.Cards = append(d.Cards, reportCard{"Settings differing", groupDigits(int64(ss.Differences)) + " / " + groupDigits(int64(ss.Rows-ss.Ignored)), "options and global parameters", "mismatch"})
	}
	if rs := sum.Resistance; rs.Compared {
		d.Cards = append(d.Cards, reportCard{"Net resistance differing", groupDigits(int64(rs.Outside)) + " / " + groupDigits(int64(rs.Nets)), "outside ±" + pct(r.Options.ResTolerance), "mismatch"})
	}
	if g := sum.Interchangeable; g.Groups > 0 {
		d.Cards = append(d.Cards, reportCard{"Interchangeable", groupDigits(int64(g.Devices)) + " devices, " + groupDigits(int64(g.Nets)) + " nets", "pairs that are arbitrary inside " + groupDigits(int64(g.Groups)) + " groups", ""})
	}
	var errs, warns int
	for _, dg := range r.Diagnostics {
		switch dg.Severity {
		case ir.SevError:
			errs++
		case ir.SevWarning:
			warns++
		default:
			continue
		}
		if len(d.Diagnostics) < 200 {
			where := ""
			if dg.Loc != nil {
				nl := o.Netlists[0]
				if dg.Side == ir.SideB {
					nl = o.Netlists[1]
				}
				if nl != nil {
					where = nl.FormatLoc(*dg.Loc) + ": "
				}
			}
			d.Diagnostics = append(d.Diagnostics, fmt.Sprintf("%s%s%s: %s [%s]", strings.ToUpper(string(dg.Side))+" ", where, dg.Severity, dg.Message, dg.Code))
		}
	}
	d.DiagCounts = fmt.Sprintf("%d errors, %d warnings", errs, warns)
	// In library mode Keep indexes library rows: the device tables are
	// not built (libraryReport sets the tables).
	if r.Library != nil {
		libraryReport(&d, r, o)
	} else {
		d.Tables = []reportTable{deviceTable(r, o.Keep), capTable(r), netTable(r), resTable(r), subcktTable(r), settingsTable(r), waiverTable(r), scopeTable(r), inputTable(r), optionTable(r)}
	}
	return tmpl.Execute(w, d)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func text(s string) reportCell { return reportCell{Text: s} }

func numCell(v float64, shown string) reportCell {
	return reportCell{Text: shown, Sort: strconv.FormatFloat(v, 'g', -1, 64)}
}

var statusLabel = map[string]string{
	diff.Identical: "Identical", diff.Mismatch: "≠ Param", diff.Conn: "≠ Nets",
	diff.AOnly: "A only", diff.BOnly: "B only", diff.Waived: "Waived",
}

// deviceTable lists the differences (and waived rows), then identical
// rows hidden behind a checkbox, within the cap.
func deviceTable(r *compare.Result, keep func(int) bool) reportTable {
	t := reportTable{ID: "devices", Title: "Devices", Open: true, Empty: "No device rows.",
		Toggle: "identical", ToggleLabel: "Include identical pairs",
		Head: []reportCol{{"Status", false}, {"Type", false}, {"Instance A", false}, {"Instance B", false},
			{"Model", false}, {"Difference", false}, {"Δ max", true}, {"Waived by", false}}}
	if r.Run != nil && r.Run.View != "" {
		t.Note = "Rows matching the view query: " + r.Run.View
	}
	add := func(i int, d *compare.DeviceRow) {
		if len(t.Rows) >= maxRows {
			t.Hidden++
			return
		}
		pa, pb, model := "—", "—", ""
		if d.A != nil {
			pa, model = d.A.Path, d.A.Model
		}
		if d.B != nil {
			pb = d.B.Path
			if model == "" {
				model = d.B.Model
			} else if d.B.Model != "" && d.B.Model != model {
				model += " → " + d.B.Model
			}
		}
		delta := ""
		if d.DeltaMax != 0 {
			delta = signedPct(d.DeltaMax)
		}
		label := statusLabel[d.Status]
		if d.Status == diff.Waived {
			label += " (" + statusLabel[d.UnderlyingStatus] + ")"
		}
		class := ""
		if d.Status == diff.Identical && !d.ModelChanged {
			class = "identical"
		}
		summary := d.Summary
		if d.ModelChanged && !strings.Contains(summary, "model card: ") {
			// model_cards = flag: the status is unchanged, the card
			// difference is shown (REQ-CMP-090).
			if summary != "" {
				summary += ", "
			}
			summary += "model card: " + d.ModelCardSummary
		}
		t.Rows = append(t.Rows, reportRow{Class: class, Cells: []reportCell{
			{Text: label, Class: "st-" + d.Status}, text(string(d.Kind)), {Text: pa, Class: "mono a"}, {Text: pb, Class: "mono b"},
			{Text: model, Class: "mono"}, text(summary), numCell(math.Abs(d.DeltaMax), delta), {Text: strings.Join(d.WaivedBy, ", "), Class: "mono"}}})
	}
	differences := 0
	for pass := 0; pass < 2; pass++ {
		for i := range r.Devices {
			d := &r.Devices[i]
			// Identical pairs whose model cards differ are listed with the
			// differences, shown but not counted as differences.
			first := d.Status != diff.Identical || d.ModelChanged
			if first != (pass == 0) || keep != nil && !keep(i) {
				continue
			}
			if pass == 0 && d.Status != diff.Identical {
				differences++
			}
			add(i, d)
		}
	}
	if differences == 0 && len(t.Rows) > 0 {
		note := "No difference: tick “Include identical pairs” to list the pairs."
		if t.Note != "" {
			note = t.Note + ". " + note
		}
		t.Note = note
	}
	return t
}

func capTable(r *compare.Result) reportTable {
	t := reportTable{ID: "capacitance", Title: "Capacitance", Open: true, Empty: "No net pair outside tolerance.",
		Note: fmt.Sprintf("Net pairs outside ±%s (and waived ones), of %s compared.", pct(r.Options.CapTolerance), groupDigits(int64(r.Summary.Capacitance.Pairs))),
		Head: []reportCol{{"Nets A", false}, {"Nets B", false}, {"C A", true}, {"C B", true}, {"Δ", true}, {"Waived by", false}}}
	nets := func(s *compare.CapSide) string {
		if s == nil {
			return "—"
		}
		return s.Nets[0] + " – " + s.Nets[1]
	}
	for i := range r.Capacitance {
		c := &r.Capacitance[i]
		unit := "F"
		if c.Factor != "" {
			unit = " × " + c.Factor
		}
		if !c.Outside && !c.Waived {
			continue
		}
		if len(t.Rows) >= maxRows {
			t.Hidden++
			continue
		}
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{{Text: nets(c.A), Class: "mono a"}, {Text: nets(c.B), Class: "mono b"},
			numCell(c.CA, units.Format(c.CA)+unit), numCell(c.CB, units.Format(c.CB)+unit), numCell(math.Abs(c.Delta), signedPct(c.Delta)),
			{Text: strings.Join(c.WaivedBy, ", "), Class: "mono"}}})
	}
	return t
}

func netTable(r *compare.Result) reportTable {
	n := r.Summary.Nets
	var methods []string
	for _, k := range sortedKeys(boolKeys(n.ByMethod)) {
		methods = append(methods, fmt.Sprintf("%s %s", groupDigits(int64(n.ByMethod[k])), k))
	}
	t := reportTable{ID: "nets", Title: "Net mapping", Empty: "Every net is paired.",
		Note: fmt.Sprintf("%s paired (%s); unmatched: %s in A, %s in B.", groupDigits(int64(n.Paired)), strings.Join(methods, ", "),
			groupDigits(int64(n.UnpairedA)), groupDigits(int64(n.UnpairedB))),
		Head: []reportCol{{"Net A", false}, {"Net B", false}, {"Pins A", true}, {"Pins B", true}}}
	for i := range r.Nets {
		x := &r.Nets[i]
		if x.A != "" && x.B != "" {
			continue
		}
		if len(t.Rows) >= maxRows {
			t.Hidden++
			continue
		}
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{{Text: orDash(x.A), Class: "mono a"}, {Text: orDash(x.B), Class: "mono b"},
			numCell(float64(x.PinsA), strconv.Itoa(x.PinsA)), numCell(float64(x.PinsB), strconv.Itoa(x.PinsB))}})
	}
	return t
}

// resTable lists the nets whose total resistance is outside tolerance,
// and the waived ones (specs/comparison/resistance.md#reporting).
func resTable(r *compare.Result) reportTable {
	rs := r.Summary.Resistance
	note := "Not compared: " + rs.Reason + "."
	if rs.Compared {
		note = fmt.Sprintf("Nets whose total parasitic resistance is outside ±%s or %sΩ (and waived ones), of %s compared; total %sΩ → %sΩ.",
			pct(r.Options.ResTolerance), units.Format(r.Options.ResAbsTolerance), groupDigits(int64(rs.Nets)), units.Format(rs.TotalA), units.Format(rs.TotalB))
	}
	t := reportTable{ID: "resistance", Title: "Net resistance", Empty: "No net outside tolerance.", Note: note,
		Head: []reportCol{{"Net A", false}, {"Net B", false}, {"R A", true}, {"R B", true}, {"Δ", true}, {"Resistors A", true}, {"Resistors B", true}, {"Waived by", false}}}
	for i := range r.Nets {
		x := &r.Nets[i]
		if !x.ROutside && !x.RWaived {
			continue
		}
		if len(t.Rows) >= maxRows {
			t.Hidden++
			continue
		}
		d := compare.ResDelta(x.RTotalA, x.RTotalB)
		shown := signedPct(d)
		if math.IsInf(d, 1) {
			shown = "new"
		}
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{{Text: x.A, Class: "mono a"}, {Text: x.B, Class: "mono b"},
			numCell(x.RTotalA, units.Format(x.RTotalA)+"Ω"), numCell(x.RTotalB, units.Format(x.RTotalB)+"Ω"), numCell(math.Abs(d), shown),
			numCell(float64(x.RCountA), strconv.FormatInt(x.RCountA, 10)), numCell(float64(x.RCountB), strconv.FormatInt(x.RCountB, 10)),
			{Text: strings.Join(x.RWaivedBy, ", "), Class: "mono"}}})
	}
	return t
}

func boolKeys(m map[string]int) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func subcktTable(r *compare.Result) reportTable {
	t := reportTable{ID: "subcircuits", Title: "Subcircuits", Empty: "No subcircuit.",
		Head: []reportCol{{"Cell A", false}, {"Cell B", false}, {"Path", false}, {"Status", false}, {"Devices A", true}, {"Devices B", true}, {"Differences", true}}}
	row := func(ca, cb, path, status string, da, db, diffs int) {
		if len(t.Rows) >= maxRows {
			t.Hidden++
			return
		}
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{{Text: ca, Class: "mono a"}, {Text: cb, Class: "mono b"}, {Text: path, Class: "mono"},
			text(status), numCell(float64(da), groupDigits(int64(da))), numCell(float64(db), groupDigits(int64(db))), numCell(float64(diffs), groupDigits(int64(diffs)))}})
	}
	if r.Cells != nil {
		for _, c := range r.Cells {
			row(orDash(c.CellA), orDash(c.CellB), "", c.Status, c.DevicesA, c.DevicesB, c.Differences)
		}
	} else {
		for _, s := range r.Subcircuits {
			status := "identical"
			if s.Differences > 0 {
				status = "differs"
			}
			row(s.Cell, "", s.Path, status, s.DevicesA, s.DevicesB, s.Differences)
		}
	}
	return t
}

// settingsTable lists the simulator options and global parameters: the
// differences, then ignored and identical rows behind a checkbox
// (specs/reports/exports.md#settings).
func settingsTable(r *compare.Result) reportTable {
	t := reportTable{ID: "settings", Title: "Settings", Empty: "No option or global parameter.",
		Toggle: "identical", ToggleLabel: "Include identical and ignored settings",
		Head: []reportCol{{"Status", false}, {"Kind", false}, {"Name A", false}, {"Name B", false}, {"Value A", false}, {"Value B", false},
			{"Δ", true}, {"Source A", false}, {"Source B", false}, {"Waived by", false}}}
	ss := r.Summary.Settings
	switch {
	case ss == nil:
		return t
	case !ss.Compared:
		t.Note = "Not compared: " + ss.Reason + "."
		return t
	}
	t.Open = ss.Differences > 0
	val := func(v *compare.SettingValue, flag bool, name string) string {
		switch {
		case name == "":
			return "—"
		case flag || v == nil:
			return "flag"
		}
		return v.Raw
	}
	src := func(side, loc, origin string) string {
		switch origin {
		case "define":
			return "-D"
		case "config":
			return "--set"
		}
		return sourceText(r, side, []string{loc})
	}
	for i := range r.Settings {
		x := &r.Settings[i]
		if len(t.Rows) >= maxRows {
			t.Hidden++
			continue
		}
		label := statusLabel[x.Status]
		if x.Status == diff.Mismatch {
			label = "≠ Value"
		}
		if x.Status == diff.Waived {
			label += " (" + x.UnderlyingStatus + ")"
		}
		class := ""
		if x.Status == diff.Identical || x.Ignored {
			class = "identical"
			if x.Ignored {
				label += " (ignored)"
			}
		}
		delta := ""
		var dv float64
		if x.Delta != nil {
			delta, dv = signedPct(*x.Delta), math.Abs(*x.Delta)
		}
		t.Rows = append(t.Rows, reportRow{Class: class, Cells: []reportCell{
			{Text: label, Class: "st-" + x.Status}, text(x.Kind), {Text: orDash(x.NameA), Class: "mono a"}, {Text: orDash(x.NameB), Class: "mono b"},
			{Text: val(x.ValueA, x.FlagA, x.NameA), Class: "mono a"}, {Text: val(x.ValueB, x.FlagB, x.NameB), Class: "mono b"},
			numCell(dv, delta), {Text: src("a", x.LocA, x.OriginA), Class: "mono"}, {Text: src("b", x.LocB, x.OriginB), Class: "mono"},
			{Text: strings.Join(x.WaivedBy, ", "), Class: "mono"}}})
	}
	return t
}

func waiverTable(r *compare.Result) reportTable {
	t := reportTable{ID: "waivers", Title: "Waivers", Empty: "No waiver file.",
		Head: []reportCol{{"Id", false}, {"Status", false}, {"Rows", true}, {"Line", true}, {"Message", false}}}
	if r.WaiversFile != "" {
		t.Note = "Waiver file: " + r.WaiversFile
		t.Empty = "The waiver file has no waiver."
		t.Open = true
	}
	for _, w := range r.Waivers {
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{{Text: w.ID, Class: "mono"}, {Text: w.Status, Class: "w-" + w.Status},
			numCell(float64(w.Rows), strconv.Itoa(w.Rows)), numCell(float64(w.Line), strconv.Itoa(w.Line)), text(w.Message)}})
	}
	return t
}

func scopeTable(r *compare.Result) reportTable {
	t := reportTable{ID: "scope", Title: "Scope exclusions", Empty: "Nothing was excluded from the comparison.",
		Head: []reportCol{{"Query", false}, {"Excluded in A", true}, {"Excluded in B", true}}}
	for _, s := range r.Summary.Scope {
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{{Text: s.Query, Class: "mono"},
			numCell(float64(s.ExcludedA), groupDigits(int64(s.ExcludedA))), numCell(float64(s.ExcludedB), groupDigits(int64(s.ExcludedB)))}})
	}
	return t
}

func inputTable(r *compare.Result) reportTable {
	t := reportTable{ID: "inputs", Title: "Input files", Empty: "No input file.",
		Head: []reportCol{{"Side", false}, {"Path", false}, {"Dialect", false}, {"Size", true}, {"Modified", false}, {"SHA-256", false}}}
	for _, side := range []string{"a", "b"} {
		in := r.Inputs[side]
		for _, f := range in.Files {
			t.Rows = append(t.Rows, reportRow{Cells: []reportCell{text(strings.ToUpper(side)), {Text: f.Path, Class: "mono " + side},
				text(string(f.Dialect)), numCell(float64(f.Size), groupDigits(f.Size)+" B"), text(f.Modified), {Text: f.SHA256, Class: "mono hash"}}})
		}
	}
	if r.Run != nil && r.Run.Resources != nil {
		res := r.Run.Resources
		t.Note = fmt.Sprintf("Resources: %d workers (%s)", res.Workers, res.WorkersSource)
		if res.MemoryLimit > 0 {
			t.Note += fmt.Sprintf(", memory limit %s (%s)", units.Format(float64(res.MemoryLimit))+"B", res.MemorySource)
		}
		t.Note += "."
	}
	return t
}

func optionTable(r *compare.Result) reportTable {
	t := reportTable{ID: "options", Title: "Options", Empty: "",
		Head: []reportCol{{"Option", false}, {"Value", false}, {"Set by", false}}}
	values := config.FormatOptions(r.Options)
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		// Without origins (a result made in the UI) the column is empty.
		origin := ""
		if r.Run != nil && r.Run.OptionOrigins != nil {
			origin = "built-in default"
			if o, ok := r.Run.OptionOrigins[k]; ok {
				origin = o
			}
		}
		t.Rows = append(t.Rows, reportRow{Cells: []reportCell{{Text: k, Class: "mono"}, {Text: values[k], Class: "mono"}, text(origin)}})
	}
	return t
}
