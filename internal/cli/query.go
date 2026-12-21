package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/resources"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/session"
)

// queryViews are the views of nvn query (specs/cli/nvn-command.md#query-mode-nvn-query).
var queryViews = []string{"devices", "nets", "caps", "subckts", "settings", "library", "diagnostics"}

// defaultQueryLimit is the number of rows nvn query prints by default:
// enough to act on, little for an agent to read (REQ-CLI-025).
const defaultQueryLimit = 20

func queryUsage() string {
	var b strings.Builder
	b.WriteString(`Usage: nvn query [OPTIONS] RESULT [VIEW [QUERY]]

Read rows of a result written by 'nvn compare --json', without comparing
again. VIEW is devices (default; library for a library comparison),
nets, caps, subckts, settings, library or diagnostics. QUERY uses the query
language of the view ('nvn help fields'); without a status clause, only
differences are listed. Rows are paged: 20 by default.

Examples:
  nvn query result.json
  nvn query result.json devices 'type:nmos delta>5%' --sort delta:desc
  nvn query result.json devices --id 123
  nvn query result.json nets 'net:BL*' --limit 50 --offset 50
  nvn query result.json settings 'kind:option'
  nvn query result.json diagnostics INC-E

Options:
`)
	for _, opt := range optionTable {
		if opt.validIn("query") && !opt.hidden {
			b.WriteString(formatOption(opt))
		}
	}
	b.WriteString(`
Exit codes: 0 success, 2 usage error (bad view, query, sort key or id),
3 input error (RESULT missing or not a result document).
`)
	return b.String()
}

// queryOptions are the options of nvn query.
var queryOptions = []option{
	{long: "sort", arg: "KEY", command: "query", help: "Sort key, with :desc for descending order (e.g. delta:desc).",
		set: func(o *options, v string) error { o.qSort = v; return nil }},
	{long: "limit", arg: "N", command: "query", help: "Print at most N rows (default 20, at most 1000).",
		set: func(o *options, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1000 {
				return fmt.Errorf("invalid --limit %q (expected 1 to 1000)", v)
			}
			o.qLimit = n
			return nil
		}},
	{long: "offset", arg: "N", command: "query", help: "Skip the first N rows.",
		set: func(o *options, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return fmt.Errorf("invalid --offset %q (expected a number, 0 or more)", v)
			}
			o.qOffset = n
			return nil
		}},
	{long: "id", arg: "ID", command: "query", help: "Print one row in full, with every field of the result document.",
		set: func(o *options, v string) error { o.qID = v; return nil }},
	{long: "format", arg: "FORMAT", command: "query,presets,version,estimate", help: "Output format: text (default) or json (nvn query, nvn estimate, nvn presets list, nvn version).",
		set: func(o *options, v string) error {
			if v != "text" && v != "json" {
				return fmt.Errorf("invalid --format %q (expected text or json)", v)
			}
			o.qFormat = v
			return nil
		}},
}

func init() { optionTable = append(optionTable, queryOptions...) }

// loadResult reads a result document (nvn.result/1).
func loadResult(path string) (*compare.Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s: cannot read: %v [IN-E-NOT-FOUND]", path, unwrapPathError(err))
	}
	defer f.Close()
	var res compare.Result
	if err := json.NewDecoder(bufio.NewReaderSize(f, 1<<20)).Decode(&res); err != nil {
		return nil, fmt.Errorf("%s: not a result document of nvn compare --json: %v [IN-E-RESULT]", path, err)
	}
	if !strings.HasPrefix(res.Schema, "nvn.result/") {
		return nil, fmt.Errorf("%s: not a result document of nvn compare --json (schema %q) [IN-E-RESULT]", path, res.Schema)
	}
	return &res, nil
}

// queryFail reports a usage error of nvn query and points to its help.
func queryFail(env Env, err error) int {
	var ue usageError
	if errors.As(err, &ue) {
		msg := ue.msg
		if !codeRe.MatchString(msg) {
			msg += " [" + ue.Code() + "]"
		}
		fmt.Fprintf(env.Stderr, "nvn: %s\nRun 'nvn help query' for usage.\n", msg)
		return ExitUsage
	}
	return usageFail(env, err)
}

// runQuery implements nvn query (REQ-CLI-025).
func runQuery(env Env, o options) int {
	if len(o.args) == 0 {
		return queryFail(env, usagef("nvn query needs a RESULT file (written by nvn compare --json)"))
	}
	if len(o.args) > 3 {
		return queryFail(env, usagef("nvn query takes RESULT [VIEW [QUERY]]; quote a query that has spaces"))
	}
	res, err := loadResult(o.args[0])
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: %v\n", err)
		return ExitInput
	}
	if res.Detail == compare.DetailSummary {
		fmt.Fprintf(env.Stderr, "nvn: %s: written with --json-detail summary, it has no rows; compare again with --json-detail differences [IN-E-RESULT]\n", o.args[0])
		return ExitInput
	}
	view := "devices"
	if res.Library != nil {
		view = "library"
	}
	if len(o.args) > 1 {
		view = o.args[1]
	}
	known := false
	for _, v := range queryViews {
		known = known || v == view
	}
	if !known {
		return queryFail(env, usagef("unknown view %q (expected %s)", view, strings.Join(queryViews, ", ")))
	}
	q := ""
	if len(o.args) > 2 {
		q = o.args[2]
	}
	l, err := loadLayers(env, o)
	if err != nil {
		return queryFail(env, err)
	}
	ro, err := resolveResources(env, o, l)
	if err != nil {
		return queryFail(env, err)
	}
	host := resources.SystemHost()
	if env.Host != nil {
		host = *env.Host
	}
	alloc := resources.Detect(host, ro)
	if !env.NoApply {
		alloc.Apply()
	}
	s := session.OpenSaved(res, parallel.New(alloc.CPU.Workers))
	if (view == "library") != s.Library() && view != "nets" && view != "caps" && view != "subckts" && view != "diagnostics" && view != "settings" {
		if s.Library() {
			return queryFail(env, usagef("this result is a library comparison: use the library view"))
		}
		return queryFail(env, usagef("this result is not a library comparison: use the devices view"))
	}
	if msg, sug := s.QueryError(view, q); msg != "" {
		if sug != "" && !strings.Contains(strings.ToLower(msg), "did you mean") {
			msg += " (did you mean " + sug + "?)"
		}
		return queryFail(env, usageCodef("FLT-E-QUERY", "query %q: %s", q, strings.TrimSuffix(msg, ".")))
	}
	sortKey, desc := o.qSort, false
	if k, ok := strings.CutSuffix(sortKey, ":desc"); ok {
		sortKey, desc = k, true
	} else {
		sortKey = strings.TrimSuffix(sortKey, ":asc")
	}
	limit := o.qLimit
	if limit == 0 {
		limit = defaultQueryLimit
	}
	out := &queryOut{w: env.Stdout, json: o.qFormat == "json", view: view, query: q, omitted: omittedRows(res, view, q)}
	if o.qID != "" {
		return queryOne(env, s, view, o.qID, out)
	}
	var page any
	var total, offset int
	var lines []string
	switch view {
	case "devices":
		p, err := s.Devices(session.DeviceQuery{Q: q, Sort: sortKey, Desc: desc, Offset: o.qOffset, Limit: limit})
		if err != nil {
			return queryFail(env, usageError{msg: apiMessage(err)})
		}
		page, total, offset = p.Rows, p.Total, p.Offset
		for _, r := range p.Rows {
			lines = append(lines, fmt.Sprintf("%d\t%s\t%s\t%s\t%s\t%s", r.ID, r.Status, r.Type, endPath(r.A), endPath(r.B), r.Summary))
		}
	case "nets":
		p, err := s.Nets(session.NetQuery{Q: q, Sort: sortKey, Desc: desc, Offset: o.qOffset, Limit: limit})
		if err != nil {
			return queryFail(env, usageError{msg: apiMessage(err)})
		}
		page, total, offset = p.Rows, p.Total, p.Offset
		for _, r := range p.Rows {
			l := fmt.Sprintf("%d\t%s\t%s\t%s\tpins %d/%d\tC %s/%s", r.ID, orDash(r.A), orDash(r.B), r.Method, r.PinsA, r.PinsB,
				eng(r.CTotalA, "F"), eng(r.CTotalB, "F"))
			if r.RCountA+r.RCountB > 0 {
				l += fmt.Sprintf("\tR %s/%s", eng(r.RTotalA, "Ω"), eng(r.RTotalB, "Ω"))
			}
			if r.ROutside {
				l += "\tR outside tolerance"
			}
			lines = append(lines, l)
		}
	case "caps":
		p, err := s.Caps(session.CapQuery{Q: q, Sort: sortKey, Desc: desc, Offset: o.qOffset, Limit: limit})
		if err != nil {
			return queryFail(env, usageError{msg: apiMessage(err)})
		}
		page, total, offset = p.Rows, p.Total, p.Offset
		for _, r := range p.Rows {
			flag := ""
			if r.Outside {
				flag = "\toutside"
			}
			unit := "F"
			if r.Factor != "" {
				unit = " × " + r.Factor
			}
			delta := fmt.Sprintf("%+.2f%%", r.Delta*100)
			switch {
			case r.New:
				delta = "new"
			case r.Removed:
				delta = "removed"
			}
			lines = append(lines, fmt.Sprintf("%d\t%s\t%s\t%s → %s\t%s%s", r.ID, pair(r.NetsA), pair(r.NetsB),
				eng(r.CA, unit), eng(r.CB, unit), delta, flag))
		}
	case "subckts":
		p, err := s.Subckts(session.SavedSubcktQuery{Q: q, Sort: sortKey, Desc: desc, Offset: o.qOffset, Limit: limit})
		if err != nil {
			return queryFail(env, usageError{msg: apiMessage(err)})
		}
		page, total, offset = p.Rows, p.Total, p.Offset
		for k, r := range p.Rows {
			lines = append(lines, fmt.Sprintf("%d\t%s\t%s\t%d differences\tdevices %d/%d", p.IDs[k], orDash(r.Path), r.Cell, r.Differences, r.DevicesA, r.DevicesB))
		}
	case "settings":
		p, err := s.Settings(session.SettingsQuery{Q: q, Sort: sortKey, Desc: desc, Offset: o.qOffset, Limit: limit})
		if err != nil {
			return queryFail(env, usageError{msg: apiMessage(err)})
		}
		page, total, offset = p.Rows, p.Total, p.Offset
		for _, r := range p.Rows {
			l := fmt.Sprintf("%d\t%s\t%s\t%s\t%s → %s", r.ID, r.Status, r.Kind, rowName(&r),
				rowValue(r.ValueA, r.FlagA, r.NameA), rowValue(r.ValueB, r.FlagB, r.NameB))
			if r.Library {
				l += "\tlibrary"
			}
			if r.Ignored {
				l += "\tignored"
			}
			lines = append(lines, l)
		}
	case "library":
		p, err := s.LibraryRows(session.LibraryQuery{Q: q, Group: "none", Parent: -1, Sort: sortKey, Desc: desc, Offset: o.qOffset, Limit: limit})
		if err != nil {
			return queryFail(env, usageError{msg: apiMessage(err)})
		}
		page, total, offset = p.Rows, p.Total, p.Offset
		for _, r := range p.Rows {
			lines = append(lines, fmt.Sprintf("%s\t%s\t%s\t%s\t%s", r.ID, r.Status, r.Kind, r.Label, r.Summary))
		}
	case "diagnostics":
		if o.qSort != "" {
			return queryFail(env, usagef("the diagnostics view cannot be sorted: it keeps the order of the result"))
		}
		idx := filterDiags(res.Diagnostics, q)
		total, offset = len(idx), min(o.qOffset, len(idx))
		idx = idx[offset:min(offset+limit, len(idx))]
		ds := make([]ir.Diagnostic, len(idx))
		for k, i := range idx {
			ds[k] = res.Diagnostics[i]
			lines = append(lines, fmt.Sprintf("%d\t%s", i, diagLine(res, res.Diagnostics[i])))
		}
		page = ds
	}
	return out.page(page, total, offset, lines, limit)
}

// queryOne prints one row in full: a device by its id, a net, capacitance
// pair or subcircuit by its index in the document, a library row by its id.
func queryOne(env Env, s *session.Saved, view, id string, out *queryOut) int {
	res := s.Res
	index := func(n int) (int, bool) {
		i, err := strconv.Atoi(id)
		return i, err == nil && i >= 0 && i < n
	}
	var row any
	switch view {
	case "devices":
		n, err := strconv.Atoi(id)
		if err == nil {
			for i := range res.Devices {
				if res.Devices[i].ID == n {
					row = &res.Devices[i]
					break
				}
			}
		}
	case "nets":
		if i, ok := index(len(res.Nets)); ok {
			row = &res.Nets[i]
		}
	case "caps":
		if i, ok := index(len(res.Capacitance)); ok {
			row = &res.Capacitance[i]
		}
	case "subckts":
		if i, ok := index(len(res.Subcircuits)); ok {
			row = &res.Subcircuits[i]
		}
	case "settings":
		if i, ok := index(len(res.Settings)); ok {
			row = &res.Settings[i]
		}
	case "library":
		if res.Library != nil {
			for i := range res.Library.Rows {
				if res.Library.Rows[i].ID == id {
					row = &res.Library.Rows[i]
					break
				}
			}
		}
	case "diagnostics":
		if i, ok := index(len(res.Diagnostics)); ok {
			row = &res.Diagnostics[i]
		}
	}
	if row == nil {
		if res.Detail == compare.DetailDifferences && omittedRows(res, view, "status") > 0 {
			return queryFail(env, usagef("no %s row with id %q in this result: identical rows were left out (--json-detail differences); compare again with --json-detail all to read them", view, id))
		}
		return queryFail(env, usagef("no %s row with id %q in this result", view, id))
	}
	enc := json.NewEncoder(out.w)
	enc.SetEscapeHTML(false)
	if !out.json {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(row); err != nil {
		fmt.Fprintf(env.Stderr, "nvn: %v\n", err)
		return ExitInternal
	}
	return ExitOK
}

// queryOut prints a page of rows: one tab-separated line per row in text,
// one JSON document otherwise.
type queryOut struct {
	w     io.Writer
	json  bool
	view  string
	query string
	// omitted is the number of rows of the view left out of the
	// document by --json-detail differences, when they may match.
	omitted int
}

// queryColumns name the columns of the text output of each view.
var queryColumns = map[string]string{
	"devices":     "id\tstatus\ttype\tA\tB\tsummary",
	"nets":        "index\tA\tB\tmethod\tpins A/B\tC A/B\t[R A/B]",
	"caps":        "index\tnets A\tnets B\tC A → B\tdelta\t[outside]",
	"subckts":     "index\tpath\tcell\tdifferences\tdevices A/B",
	"settings":    "id\tstatus\tkind\tname\tvalue A → B\t[library]\t[ignored]",
	"library":     "id\tstatus\tkind\tname\tsummary",
	"diagnostics": "index\tlocation: severity: message [code]",
}

// omittedRows is the number of rows of view that --json-detail
// differences left out and that q may select: identical rows, which the
// devices, subckts and library views list only with a status clause.
func omittedRows(res *compare.Result, view, q string) int {
	if res.Omitted == nil {
		return 0
	}
	o := res.Omitted
	statusClause := strings.Contains(q, "status")
	switch view {
	case "devices":
		if statusClause {
			return o.Devices
		}
	case "subckts":
		if statusClause {
			return o.Subcircuits
		}
	case "library":
		if statusClause {
			return o.LibraryRows
		}
	case "settings":
		if statusClause {
			return o.Settings
		}
	case "nets":
		return o.Nets
	case "caps":
		return o.Capacitance
	case "diagnostics":
		return o.Diagnostics
	}
	return 0
}

func (q *queryOut) page(rows any, total, offset int, lines []string, limit int) int {
	if q.json {
		enc := json.NewEncoder(q.w)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(struct {
			View    string `json:"view"`
			Query   string `json:"query"`
			Total   int    `json:"total"`
			Offset  int    `json:"offset"`
			Rows    any    `json:"rows"`
			Omitted int    `json:"omitted,omitempty"`
		}{q.view, q.query, total, offset, rows, q.omitted})
		return ExitOK
	}
	what := "rows match"
	if total == 1 {
		what = "row matches"
	}
	if q.query != "" {
		what += fmt.Sprintf(" %q", q.query)
	}
	note := ""
	if q.omitted > 0 {
		note = fmt.Sprintf(" (%d left out: --json-detail %s)", q.omitted, compare.DetailDifferences)
	}
	if len(lines) == 0 {
		fmt.Fprintf(q.w, "%s: %d %s%s\n", q.view, total, what, note)
		return ExitOK
	}
	fmt.Fprintf(q.w, "%s: %d %s%s; %d to %d:\n%s\n", q.view, total, what, note, offset+1, offset+len(lines), queryColumns[q.view])
	for _, l := range lines {
		fmt.Fprintln(q.w, l)
	}
	if rest := total - offset - len(lines); rest > 0 {
		fmt.Fprintf(q.w, "… %d more (--offset %d)\n", rest, offset+len(lines))
	}
	return ExitOK
}

func apiMessage(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i >= 0 && strings.Contains(msg[:i], "-E-") {
		return msg[i+2:]
	}
	return msg
}

func endPath(e *api.DeviceEnd) string {
	if e == nil {
		return "—"
	}
	return e.Path
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func pair(n [2]string) string {
	switch {
	case n[0] == "" && n[1] == "":
		return "—"
	case n[1] == "":
		return n[0]
	}
	return n[0] + "," + n[1]
}

// eng writes a value with an SI prefix and 3 significant digits.
func eng(v float64, unit string) string {
	if v == 0 {
		return "0" + unit
	}
	prefixes := []struct {
		f float64
		p string
	}{{1e12, "T"}, {1e9, "G"}, {1e6, "M"}, {1e3, "k"}, {1, ""}, {1e-3, "m"}, {1e-6, "µ"}, {1e-9, "n"}, {1e-12, "p"}, {1e-15, "f"}, {1e-18, "a"}}
	a := math.Abs(v)
	for _, p := range prefixes {
		if a >= p.f {
			return strconv.FormatFloat(v/p.f, 'g', 3, 64) + p.p + unit
		}
	}
	return strconv.FormatFloat(v, 'g', 3, 64) + unit
}

// filterDiags returns the indexes of the diagnostics whose code or
// message contains q (case ignored).
func filterDiags(ds []ir.Diagnostic, q string) []int {
	q = strings.ToLower(q)
	var out []int
	for i, d := range ds {
		if q == "" || strings.Contains(strings.ToLower(d.Code), q) || strings.Contains(strings.ToLower(d.Message), q) {
			out = append(out, i)
		}
	}
	return out
}

// diagLine writes a diagnostic as file:line:col: severity: message [CODE],
// the file named from the inputs of its side.
func diagLine(res *compare.Result, d ir.Diagnostic) string {
	where := "-"
	if d.Loc != nil && d.Loc.Valid() {
		file := strconv.Itoa(int(d.Loc.File))
		if in, ok := res.Inputs[strings.ToLower(d.Side.String())]; ok && int(d.Loc.File) < len(in.Files) {
			file = in.Files[d.Loc.File].Path
		}
		where = fmt.Sprintf("%s:%d:%d", file, d.Loc.Line, d.Loc.Col)
	}
	return fmt.Sprintf("%s: %s: %s [%s]", where, d.Severity, d.Message, d.Code)
}
