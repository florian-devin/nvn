package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/export"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
	"github.com/florian-devin/nvn/internal/session"
	"github.com/florian-devin/nvn/internal/units"
	"github.com/florian-devin/nvn/internal/waiver"
)

func compareUsage() string {
	var b strings.Builder
	b.WriteString(`Usage: nvn compare [OPTIONS] A B

Compare netlist A with netlist B (a file or a folder each; more paths per
side with -a and -b), print a summary and write the result.

Examples:
  nvn compare sch.cdl pex.dspf --json result.json --json-detail differences
  nvn compare sch.cdl pex.dspf --json - --json-detail summary --no-summary
  nvn compare a.sp b.sp -p "Schematic vs schematic" --set tolerance=1% --report out.html
Then read rows with 'nvn query result.json'.

Options:
`)
	for _, opt := range optionTable {
		if opt.validIn("compare") && !opt.hidden {
			b.WriteString(formatOption(opt))
		}
	}
	b.WriteString("\n" + wrap("Comparison options for --set KEY=VALUE: "+strings.Join(compare.Keys(), ", ")+".", 72))
	b.WriteString(`Netlist options: --set netlist.KEY=VALUE (both sides), netlist.a.KEY or
netlist.b.KEY (see 'nvn help parse').

` + wrap("Presets: "+strings.Join(compare.Presets, ", ")+".", 72) + `
Exit codes: 0 no difference selected by --fail-on, 1 differences found,
2 usage error, 3 input error, 4 internal error.
`)
	return b.String()
}

// compareOptionsFrom builds the comparison options from the layers of
// REQ-CFG-001: built-in defaults, user config, preset, options file and
// --set, then --scope. It returns the netlist settings (netlist.KEY=VALUE,
// in order) for sideOptions, and fills o.topA/o.topB from netlist.top
// when --top-a/--top-b are not given.
func compareOptionsFrom(o *options, l *layers) (compare.Options, []config.Setting, map[string]config.Origin, error) {
	eff, err := l.resolve(*o)
	if err != nil {
		return compare.Options{}, nil, nil, err
	}
	co, origins, err := eff.Apply()
	if err != nil {
		return co, nil, nil, configError(err)
	}
	netlist := eff.Netlist()
	ta, tb := eff.TopCells()
	if o.topA == "" {
		o.topA = ta
	}
	if o.topB == "" {
		o.topB = tb
	}
	if o.compareMode != "" {
		co.CompareMode = o.compareMode
		origins["compare_mode"] = config.Origin{Layer: config.LayerFlags}
	}
	if len(o.sectionNames) > 0 {
		co.Sections = append([]string{}, o.sectionNames...)
		origins["sections"] = config.Origin{Layer: config.LayerFlags}
	}
	if len(o.sectionMap) > 0 {
		co.SectionMap = map[string]string{}
		for _, m := range o.sectionMap {
			a, b, _ := strings.Cut(m, "=")
			co.SectionMap[strings.TrimSpace(a)] = strings.TrimSpace(b)
		}
		origins["section_map"] = config.Origin{Layer: config.LayerFlags}
	}
	co.Exclude = append(co.Exclude, o.scope...)
	if len(o.scope) > 0 {
		origins["exclude"] = config.Origin{Layer: config.LayerFlags}
	}
	if err := compare.CheckScope(co.Exclude, nil); err != nil {
		return co, nil, nil, usageError{msg: "--scope: " + err.Error()}
	}
	return co, netlist, origins, nil
}

// sideOptions builds the reading options of one side: the netlist
// settings of every layer in order, then the command-line dialect,
// include paths and defines. Include search directories come in the
// order of REQ-INC-004: side-specific, common, NVN_INCLUDE_PATH, then
// the configuration files.
func sideOptions(env Env, o options, co *compare.Options, netlist []config.Setting, side ir.Side, pool *parallel.Pool) (parse.Options, error) {
	po := parse.DefaultOptions()
	po.Side = side
	dialect, inc, defs := o.dialectA, o.includePathsA, o.definesA
	po.Entries = append([]string{}, o.a...)
	if side == ir.SideB {
		dialect, inc, defs = o.dialectB, o.includePathsB, o.definesB
		po.Entries = append([]string{}, o.b...)
	}
	if co != nil {
		co.ApplyToParse(&po)
	}
	po.Recursive = o.recursive
	for _, s := range netlist {
		if err := applySetting(&po, s, side == ir.SideB); err != nil {
			return po, usageError{msg: err.Error()}
		}
	}
	if err := setDialect(&po, dialect); err != nil {
		return po, err
	}
	if o.recursive {
		po.Recursive = true
	}
	fromFiles := po.IncludePaths
	po.IncludePaths = append(append([]string{}, inc...), o.includePaths...)
	if p := env.Getenv("NVN_INCLUDE_PATH"); p != "" {
		for _, d := range filepath.SplitList(p) {
			if d != "" {
				po.IncludePaths = append(po.IncludePaths, d)
			}
		}
	}
	po.IncludePaths = append(po.IncludePaths, fromFiles...)
	addDefines(&po, o.defines, defs)
	if o.chunkSize > 0 {
		po.ChunkSize = o.chunkSize
	}
	po.Pool = pool
	if err := po.Validate(); err != nil {
		return po, usageError{msg: err.Error()}
	}
	return po, nil
}

// runCompare implements nvn compare (specs/cli/nvn-command.md#batch-mode-nvn-compare).
func runCompare(env Env, o options) (code int) {
	if o.jsonDetail != "" && o.jsonOut == "" {
		return usageFail(env, usagef("--json-detail needs --json FILE"))
	}
	switch len(o.args) {
	case 0:
	case 1:
		o.a = append(o.a, o.args[0])
	case 2:
		o.a = append(o.a, o.args[0])
		o.b = append(o.b, o.args[1])
	default:
		return usageFail(env, usagef("nvn compare takes two netlists, A and B (use -a and -b for more paths per side)"))
	}
	if len(o.a) == 0 || len(o.b) == 0 {
		return usageFail(env, usagef("nvn compare needs a netlist for each side: nvn compare A B"))
	}
	l, err := loadLayers(env, o)
	if err != nil {
		return usageFail(env, err)
	}
	co, netlist, origins, err := compareOptionsFrom(&o, l)
	if err != nil {
		return usageFail(env, err)
	}
	wf, code := loadWaivers(env, o.waivers, true)
	if code != ExitOK {
		return code
	}
	ro, err := resolveResources(env, o, l)
	if err != nil {
		return usageFail(env, err)
	}
	host := resources.SystemHost()
	if env.Host != nil {
		host = *env.Host
	}
	alloc := resources.Detect(host, ro)
	if !env.NoApply {
		alloc.Apply()
	}
	pool := parallel.New(alloc.CPU.Workers)
	var sides [2]parse.Options
	for i, side := range []ir.Side{ir.SideA, ir.SideB} {
		po, err := sideOptions(env, o, &co, netlist, side, pool)
		if err != nil {
			return usageFail(env, err)
		}
		if alloc.Memory.Limit > 0 && alloc.Memory.Limit < 1<<62 {
			po.MemoryLimit, po.MemoryLimitSource = int64(alloc.Memory.Limit), alloc.Memory.Source
		}
		for _, p := range po.Entries {
			if _, err := os.Stat(p); err != nil {
				fmt.Fprintf(env.Stderr, "nvn: %s: cannot read: %v [IN-E-NOT-FOUND]\n", p, unwrapPathError(err))
				return ExitInput
			}
		}
		sides[i] = po
	}
	if co.CompareMode == compare.ModeLibraries {
		return runLibraries(env, o, co, sides, [2]*parse.Library{}, "", wf, origins, alloc, pool)
	}
	prog := newProgress(env, o)
	defer func() { prog.Stop(code) }()
	sides[0].Progress, sides[1].Progress = &parse.Progress{}, &parse.Progress{}
	prog.Stage("read A", sides[0].Progress)
	nlA := parse.Load(sides[0])
	prog.Stage("read B", sides[1].Progress)
	nlB := parse.Load(sides[1])
	for _, nl := range []*ir.Netlist{nlA, nlB} {
		for _, d := range nl.Diags {
			if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
				printDiags(env.Stderr, nl, nl.Diags)
				return ExitInput
			}
		}
		if len(nl.Files) == 0 {
			fmt.Fprintf(env.Stderr, "nvn: side %s: no netlist found\n", nl.Side)
			return ExitInput
		}
	}
	// compare_mode = auto (REQ-CMP-080): a side with elements outside
	// subcircuits is no library; otherwise library detection decides,
	// on both sides read in library mode.
	modeReason := ""
	if co.CompareMode == compare.ModeAuto {
		modeReason = compare.TopElements(nlA, nlB)
		if modeReason == "" {
			libs := [2]*parse.Library{parse.LoadLibrary(sides[0]), parse.LoadLibrary(sides[1])}
			m := compare.ChooseMode(libs[0], libs[1])
			if m.Libraries {
				return runLibraries(env, o, co, sides, libs, m.Reason, wf, origins, alloc, pool)
			}
			modeReason = m.Reason
		}
	}
	cmp := compare.Run(nlA, nlB, co, compare.Env{Pool: pool, TopA: o.topA, TopB: o.topB, ParseA: &sides[0], ParseB: &sides[1],
		Progress: func(stage string) { prog.Stage(stage, nil) }})
	if modeReason != "" {
		cmp.Diags.Addf("LIB-I-MODE", nil, "%s", modeReason)
	}
	if len(co.Sections) > 0 || len(co.SectionMap) > 0 {
		cmp.Diags.Addf("LIB-W-SECTION", nil, "sections and section_map apply to library comparisons only; ignored in this netlist comparison")
	}
	prog.Stage("classify", nil)
	res := cmp.Classify(env.Version)
	session.ApplyWaivers(cmp, [2]*ir.Netlist{nlA, nlB}, res, wf, pool)
	prog.Stage("write", nil)
	keep, code := exportResult(env, o, cmp, [2]*ir.Netlist{nlA, nlB}, res, origins, alloc, pool)
	if code != ExitOK {
		return code
	}

	toStdout := o.jsonOut == "-"
	if o.jsonOut != "" {
		if code := writeResult(env, o.jsonOut, res.Reduce(o.jsonDetail, keep, o.maxDiagnostics)); code != ExitOK {
			return code
		}
	}
	t := newTerm(env)
	if toStdout {
		t.w = env.Stderr
	}
	if cmp.Fatal {
		usage := false
		for _, d := range res.Diagnostics {
			if d.Severity == ir.SevError {
				fmt.Fprintf(env.Stderr, "nvn: %s [%s]\n", d.Message, d.Code)
				// A flat side refuses the per-subcircuit mode (REQ-CMP-021).
				usage = usage || d.Code == "CMP-E-FLAT"
			}
		}
		if usage {
			return ExitUsage
		}
		return ExitInput
	}
	if !o.noSummary && !toStdout {
		printSummary(t, env.Version, alloc, cmp, res, o.summaryLimits())
	}
	if strictFailure(env, o, res.Diagnostics) {
		return ExitInput
	}
	return exitFor(o.failOn, res)
}

// exportResult records how the result was made and writes the CSV
// files and HTML report (specs/reports/exports.md); the JSON document is
// written by the caller, with the rows of the --view query (keep, nil
// for all).
func exportResult(env Env, o options, cmp *compare.Compare, nls [2]*ir.Netlist, res *compare.Result,
	origins map[string]config.Origin, alloc resources.Allocation, pool *parallel.Pool) (keep func(int) bool, code int) {
	info := &compare.RunInfo{OptionOrigins: map[string]string{}, View: o.view}
	for k, v := range origins {
		info.OptionOrigins[k] = v.String()
	}
	if o.timestamps {
		info.Date = time.Now().UTC().Format(time.RFC3339)
		info.Resources = &compare.RunResources{Workers: alloc.CPU.Workers, WorkersSource: alloc.CPU.Source}
		if alloc.Memory.Limit > 0 && alloc.Memory.Limit < 1<<62 {
			info.Resources.MemoryLimit, info.Resources.MemorySource = alloc.Memory.Limit, alloc.Memory.Source
		}
	}
	res.Run = info
	if cmp.Fatal || o.jsonOut == "" && o.csvDir == "" && o.report == "" {
		return nil, ExitOK
	}
	export.HashInputs(res, pool, o.timestamps, nil)
	if o.view != "" {
		var err error
		if keep, err = session.ViewMatcher(cmp, nls, res, pool)(o.view); err != nil {
			return nil, usageFail(env, usagef("--view: %v", err))
		}
	}
	if o.csvDir != "" {
		if err := export.WriteCSVDir(o.csvDir, res, keep, o.csvParams); err != nil {
			fmt.Fprintf(env.Stderr, "nvn: cannot write the CSV files: %v\n", err)
			return nil, ExitInput
		}
	}
	if o.report != "" {
		if err := writeReport(o.report, res, export.ReportOptions{Keep: keep, Netlists: nls}); err != nil {
			fmt.Fprintf(env.Stderr, "nvn: cannot write the report: %v\n", err)
			return nil, ExitInput
		}
	}
	return keep, ExitOK
}

func writeReport(path string, res *compare.Result, o export.ReportOptions) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 1<<20)
	if err := export.WriteHTML(bw, res, o); err != nil {
		f.Close()
		return err
	}
	if err := bw.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// loadWaivers reads the --waivers file. In batch mode (mustExist) a
// missing file is an input error; in a session it is created by the
// first Mark as expected. An invalid file is a usage error.
func loadWaivers(env Env, path string, mustExist bool) (*waiver.File, int) {
	if path == "" {
		return nil, ExitOK
	}
	f, err := waiver.Load(path)
	if err != nil {
		return nil, usageFail(env, usageError{msg: err.Error()})
	}
	if mustExist && !f.Exists {
		fmt.Fprintf(env.Stderr, "nvn: %s: cannot read: no such file [IN-E-NOT-FOUND]\n", path)
		return nil, ExitInput
	}
	for _, w := range f.Warnings {
		fmt.Fprintf(env.Stderr, "nvn: warning: %s\n", w)
	}
	return f, ExitOK
}

func exitFor(failOn string, r *compare.Result) int {
	switch failOn {
	case "never":
		return ExitOK
	case "topology":
		if r.Summary.Topology != "matches" {
			return ExitDifferences
		}
		return ExitOK
	}
	if r.Summary.Topology != "matches" || r.Summary.Differences > 0 || r.Summary.Capacitance.Outside > 0 || r.Summary.Resistance.Outside > 0 || r.SettingsDiffer() {
		return ExitDifferences
	}
	return ExitOK
}

// WriteResult writes the result document as compact JSON in a stable
// order (REQ-CLI-006).
func WriteResult(w io.Writer, r *compare.Result) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return err
	}
	return bw.Flush()
}

func writeResult(env Env, path string, r *compare.Result) int {
	w := env.Stdout
	var f *os.File
	var err error
	if path != "-" {
		if f, err = os.Create(path); err != nil {
			fmt.Fprintf(env.Stderr, "nvn: cannot write %s: %v\n", path, err)
			return ExitInput
		}
		w = f
	}
	err = WriteResult(w, r)
	if f != nil {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: cannot write %s: %v\n", path, err)
		return ExitInput
	}
	return ExitOK
}

func printDiags(w io.Writer, nl *ir.Netlist, ds []ir.Diagnostic) {
	for _, d := range ds {
		where := "-"
		if d.Loc != nil {
			where = nl.FormatLoc(*d.Loc)
		}
		fmt.Fprintf(w, "%s: %s: %s [%s]\n", where, d.Severity, d.Message, d.Code)
	}
}

// strictFailure reports whether --strict turns the diagnostics into an
// input error and, if so, says why on stderr: the summary may not show
// them (--no-summary, --no-diagnostics, --json -).
func strictFailure(env Env, o options, ds []ir.Diagnostic) bool {
	if !o.strict {
		return false
	}
	n := 0
	for _, d := range ds {
		if d.Severity != ir.SevInfo {
			n++
		}
	}
	if n == 0 {
		return false
	}
	fmt.Fprintf(env.Stderr, "nvn: --strict: %d errors and warnings in the inputs [IN-E-STRICT]\n", n)
	return true
}

// printHiddenDiagnostics prints the line that replaces the Diagnostics
// section under --no-diagnostics.
func printHiddenDiagnostics(t term, n int) {
	t.line("")
	t.line(fmt.Sprintf("Diagnostics  %d errors and warnings (hidden by --no-diagnostics)", n))
}

func printSummary(t term, version string, a resources.Allocation, c *compare.Compare, r *compare.Result, lim summaryLimits) {
	t.header(version, a)
	for _, s := range []struct {
		label string
		side  compare.Side
	}{{"A", c.A}, {"B", c.B}} {
		d := s.side.Design
		dialects := map[ir.Dialect]bool{}
		entry := ""
		for _, f := range d.Netlist.Files {
			dialects[f.Dialect] = true
			if entry == "" && f.IsEntry() {
				entry = f.Path
			}
		}
		var ds []string
		for k := range dialects {
			ds = append(ds, string(k))
		}
		sort.Strings(ds)
		top := d.Top
		if top == "" {
			top = "(top level)"
		}
		t.field(s.label, fmt.Sprintf("%s  %s  %d files  top %s  %d devices  %d nets", entry, strings.Join(ds, ","),
			len(d.Netlist.Files), top, len(d.Devices), len(d.Nets)))
	}
	t.line("")
	sum := r.Summary
	topo := sum.Topology
	if topo == "matches" {
		topo = t.style("32", "Topology matches")
	} else {
		topo = t.style("31", "Topology differs")
	}
	t.line(fmt.Sprintf("%s · %d differences · preset %s", topo, sum.Differences, r.Options.Preset))
	dc := sum.Devices
	waived := ""
	if n := dc.ByStatus[diff.Waived]; n > 0 {
		waived = fmt.Sprintf(", %d waived", n)
	}
	t.line(fmt.Sprintf("Devices      %d matched of %d rows: %d identical, %d mismatch, %d conn, %d A only, %d B only%s",
		dc.Matched, dc.Total, dc.ByStatus[diff.Identical], dc.ByStatus[diff.Mismatch], dc.ByStatus[diff.Conn],
		dc.ByStatus[diff.AOnly], dc.ByStatus[diff.BOnly], waived))
	nc := sum.Nets
	t.line(fmt.Sprintf("Nets         %d paired; unmatched: %d in A, %d in B", nc.Paired, nc.UnpairedA, nc.UnpairedB))
	if g := sum.Interchangeable; g.Groups > 0 {
		t.line(fmt.Sprintf("Ambiguous    %d devices and %d nets in %d interchangeable groups: the pairs inside a group are arbitrary", g.Devices, g.Nets, g.Groups))
	}
	cs := sum.Capacitance
	t.line(fmt.Sprintf("Capacitance  %d net pairs, %d outside ±%s; total %sF → %sF", cs.Pairs, cs.Outside,
		pct(r.Options.CapTolerance), units.Format(cs.TotalA), units.Format(cs.TotalB)))
	if rs := sum.Resistance; rs.Compared {
		t.line(fmt.Sprintf("Resistance   %d nets, %d outside ±%s; total %sΩ → %sΩ", rs.Nets, rs.Outside,
			pct(r.Options.ResTolerance), units.Format(rs.TotalA), units.Format(rs.TotalB)))
	} else if rs.ResistorsA+rs.ResistorsB > 0 {
		t.line("Resistance   not compared: " + rs.Reason)
	}
	printSettingsSummary(t, c, r, lim)
	for _, sr := range sum.Scope {
		t.line(fmt.Sprintf("Excluded     %d in A, %d in B by %s", sr.ExcludedA, sr.ExcludedB, sr.Query))
	}
	if r.WaiversFile != "" {
		by := map[string]int{}
		for _, w := range r.Waivers {
			by[w.Status]++
		}
		t.line(fmt.Sprintf("Waivers      %s: %d applied, %d unused, %d stale, %d invalid", r.WaiversFile,
			by[compare.WaiverApplied], by[compare.WaiverUnused], by[compare.WaiverStale], by[compare.WaiverInvalid]))
		for _, w := range r.Waivers {
			if w.Status == compare.WaiverStale || w.Status == compare.WaiverInvalid {
				t.line(fmt.Sprintf("  %s:%d: %s %s: %s", r.WaiversFile, w.Line, w.ID, w.Status, w.Message))
			}
		}
	}
	shown, full := 0, false
	// next starts the line of one more difference, false past the limit.
	next := func() bool {
		if full {
			return false
		}
		if shown == 0 {
			t.line("")
			t.line(t.style("1", "Differences"))
		}
		if reached(shown, lim.differences) {
			t.line(fmt.Sprintf("  … %d more (--max-differences 0 lists them all; see also --json)", sum.Differences-shown))
			full = true
			return false
		}
		shown++
		return true
	}
	for _, row := range r.Devices {
		if row.Status == diff.Identical || row.Status == diff.Waived {
			continue
		}
		if !next() {
			break
		}
		pa, pb := "—", "—"
		if row.A != nil {
			pa = row.A.Path
		}
		if row.B != nil {
			pb = row.B.Path
		}
		t.line(fmt.Sprintf("  %-9s %-6s %-24s %-24s %s", row.Status, row.Kind, pa, pb, row.Summary))
	}
	for i := range r.Cells {
		x := &r.Cells[i]
		if !x.ParasiticOnly() {
			continue
		}
		if !next() {
			break
		}
		other := "B"
		if x.Status == compare.CellBOnly {
			other = "A"
		}
		t.line(fmt.Sprintf("  %-9s %-6s %-24s %-24s Not found in %s (parasitics only)", x.Status, "cell", orDash(x.CellA), orDash(x.CellB), other))
	}
	var warn []ir.Diagnostic
	for _, d := range r.Diagnostics {
		if d.Severity != ir.SevInfo {
			warn = append(warn, d)
		}
	}
	if len(warn) > 0 && lim.noDiagnostics {
		printHiddenDiagnostics(t, len(warn))
	} else if len(warn) > 0 {
		t.line("")
		t.line(t.style("1", fmt.Sprintf("Diagnostics (%d errors and warnings)", len(warn))))
		for i, d := range warn {
			if reached(i, lim.diagnostics) {
				t.line(fmt.Sprintf("  … %d more (--max-diagnostics 0 lists them all; see also --json)", len(warn)-i))
				break
			}
			nl := c.A.Design.Netlist
			if d.Side == ir.SideB {
				nl = c.B.Design.Netlist
			}
			where := "-"
			if d.Loc != nil {
				where = nl.FormatLoc(*d.Loc)
			}
			t.line(fmt.Sprintf("  %s: %s: %s [%s]", where, d.Severity, d.Message, d.Code))
		}
	}
}

func pct(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.4f", f*100), "0"), ".") + "%"
}

// wrap breaks text into lines of at most width columns.
func wrap(s string, width int) string {
	var b strings.Builder
	n := 0
	for _, w := range strings.Fields(s) {
		if n > 0 && n+1+len(w) > width {
			b.WriteByte('\n')
			n = 0
		} else if n > 0 {
			b.WriteByte(' ')
			n++
		}
		b.WriteString(w)
		n += len(w)
	}
	b.WriteByte('\n')
	return b.String()
}
