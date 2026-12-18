package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/export"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
	"github.com/florian-devin/nvn/internal/session"
	"github.com/florian-devin/nvn/internal/waiver"
)

// runLibraries runs a library comparison in batch mode
// (specs/comparison/model-libraries.md): libs are both sides read in
// library mode, or nil to read them; reason, when set, is why the mode
// was chosen automatically (LIB-I-MODE).
func runLibraries(env Env, o options, co compare.Options, sides [2]parse.Options, libs [2]*parse.Library, reason string,
	wf *waiver.File, origins map[string]config.Origin, alloc resources.Allocation, pool *parallel.Pool) int {
	for i := range libs {
		if libs[i] == nil {
			libs[i] = parse.LoadLibrary(sides[i])
		}
		lib := libs[i]
		for _, d := range lib.Diags {
			if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
				nl := &ir.Netlist{Files: lib.Files}
				printDiags(env.Stderr, nl, lib.Diags)
				return ExitInput
			}
		}
		if len(lib.Files) == 0 {
			fmt.Fprintf(env.Stderr, "nvn: side %s: no library found\n", lib.Side)
			return ExitInput
		}
	}
	lc := compare.RunLibrariesEnv(libs[0], libs[1], co, compare.Env{Pool: pool, ParseA: &sides[0], ParseB: &sides[1]})
	if reason != "" {
		lc.Diags.Addf("LIB-I-MODE", nil, "%s", reason)
	}
	res := lc.Classify(env.Version)
	if wf != nil {
		waiver.Apply(res, wf, nil, pool)
	}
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
	if o.jsonOut != "" || o.csvDir != "" || o.report != "" {
		export.HashInputs(res, pool, o.timestamps, nil)
	}
	var keep func(int) bool
	if o.view != "" {
		var err error
		if keep, err = session.LibraryMatcher(res, pool)(o.view); err != nil {
			return usageFail(env, usagef("--view: %v", err))
		}
	}
	if o.csvDir != "" {
		if err := export.WriteCSVDir(o.csvDir, res, keep, nil); err != nil {
			fmt.Fprintf(env.Stderr, "nvn: cannot write the CSV files: %v\n", err)
			return ExitInput
		}
	}
	if o.report != "" {
		nls := [2]*ir.Netlist{{Side: ir.SideA, Files: libs[0].Files}, {Side: ir.SideB, Files: libs[1].Files}}
		if err := writeReport(o.report, res, export.ReportOptions{Keep: keep, Netlists: nls}); err != nil {
			fmt.Fprintf(env.Stderr, "nvn: cannot write the report: %v\n", err)
			return ExitInput
		}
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
	if !o.noSummary && !toStdout {
		printLibrarySummary(t, env.Version, alloc, libs, res, o.summaryLimits())
	}
	if strictFailure(env, o, res.Diagnostics) {
		return ExitInput
	}
	return exitFor(o.failOn, res)
}

func printLibrarySummary(t term, version string, a resources.Allocation, libs [2]*parse.Library, r *compare.Result, lim summaryLimits) {
	t.line(t.style("1", "nvn "+version))
	t.field("CPU", a.CPULine())
	t.field("Memory", a.MemoryLine())
	for i, lib := range libs {
		dialects := map[ir.Dialect]bool{}
		entry := ""
		for _, f := range lib.Files {
			dialects[f.Dialect] = true
			if entry == "" && f.IsEntry() {
				entry = f.Path
			}
		}
		var ds []string
		for _, d := range ir.Dialects {
			if dialects[d] {
				ds = append(ds, string(d))
			}
		}
		t.field("AB"[i:i+1], fmt.Sprintf("%s  %s  %d files  %d sections", entry, strings.Join(ds, ","), len(lib.Files), len(lib.Sections)))
	}
	t.line("")
	s := r.Library.Summary
	verdict := t.style("32", "Libraries match")
	if s.Differences > 0 {
		verdict = t.style("31", "Libraries differ")
	}
	t.line(fmt.Sprintf("%s · %d differences · preset %s", verdict, s.Differences, r.Options.Preset))
	counts := func(c library.Counts) string {
		out := fmt.Sprintf("%d identical, %d mismatch, %d A only, %d B only", c.Identical, c.Mismatch, c.AOnly, c.BOnly)
		if c.Waived > 0 {
			out += fmt.Sprintf(", %d waived", c.Waived)
		}
		return out
	}
	t.line("Sections     " + counts(s.Sections))
	t.line("Parameters   " + counts(s.Params))
	t.line(fmt.Sprintf("Models       %s; %d structural", counts(s.Models), s.Structural))
	t.line(fmt.Sprintf("Families     %s; %d re-binned, %d coverage changes", counts(s.Families), s.ReBinned, s.Coverage))
	for _, x := range []struct {
		label string
		c     library.Counts
	}{{"Subcircuits  ", s.Subckts}, {"Encrypted    ", s.Encrypted}, {"Verilog-A    ", s.AHDL}} {
		if x.c != (library.Counts{}) {
			t.line(x.label + counts(x.c))
		}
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
	// Differences grouped by item across sections.
	shown, total := 0, 0
	groups := r.Library.Group()
	for _, g := range groups {
		if g.Status != diff.Identical && g.Status != diff.Waived {
			total++
		}
	}
	for _, g := range groups {
		if g.Status == diff.Identical || g.Status == diff.Waived {
			continue
		}
		if shown == 0 {
			t.line("")
			t.line(t.style("1", "Differences (by item)"))
		}
		if reached(shown, lim.differences) {
			t.line(fmt.Sprintf("  … %d more (--max-differences 0 lists them all; see also --json)", total-shown))
			break
		}
		shown++
		name := g.Name
		if g.Range != "" {
			name += " " + g.Range
		}
		summary := ""
		for _, k := range g.Rows {
			if row := &r.Library.Rows[k]; row.Status != diff.Identical && row.Status != diff.Waived {
				summary = row.Summary
				break
			}
		}
		t.line(fmt.Sprintf("  %-9s %-7s %-32s %-20s %s", g.Status, g.Kind, name, strings.Join(g.Sections, ","), summary))
	}
	for _, row := range r.Library.Rows {
		if row.Kind == library.KindSection && (row.Status == diff.AOnly || row.Status == diff.BOnly) {
			t.line(fmt.Sprintf("  %-9s %-7s %-32s %s", row.Status, row.Kind, row.Name, row.Summary))
		}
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
			lib := libs[0]
			if d.Side == ir.SideB {
				lib = libs[1]
			}
			where := "-"
			if d.Loc != nil {
				where = (&ir.Netlist{Files: lib.Files}).FormatLoc(*d.Loc)
			}
			t.line(fmt.Sprintf("  %s: %s: %s [%s]", where, d.Severity, d.Message, d.Code))
		}
	}
}
