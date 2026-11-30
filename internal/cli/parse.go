package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
	"github.com/florian-devin/nvn/internal/units"
)

func parseUsage() string {
	var b strings.Builder
	b.WriteString(`Usage: nvn parse [OPTIONS] PATH...

Parse the netlist of one side (the PATHs are its entry files, read in
order) and print its files, include tree, subcircuits, device counts and
diagnostics.

Options:
`)
	for _, opt := range optionTable {
		if opt.validIn("parse") && !opt.hidden {
			b.WriteString(formatOption(opt))
		}
	}
	b.WriteString(`
Netlist options for --set (netlist.KEY or netlist.a.KEY): title_line,
include_once, max_include_depth, model_libraries, model_library_globs,
duplicate_subckt, blackbox_cells, cdl_bang_is_global, scale,
parasitic_resistors, min_cap, top_contributors, subnode_pattern,
parasitic_name_patterns.

Exit codes: 0 success, 2 usage error, 3 input error (entry file not
readable, or any warning or error with --strict), 4 internal error.
`)
	return b.String()
}

// parseOptionsFrom builds the reading options of nvn parse.
func parseOptionsFrom(env Env, o options, workers int) (parse.Options, error) {
	po := parse.DefaultOptions()
	po.Side = ir.SideA
	po.Entries = append(append([]string{}, o.a...), o.args...)
	if len(po.Entries) == 0 {
		return po, usagef("nvn parse needs at least one netlist path")
	}
	if len(o.b) > 0 {
		return po, usagef("nvn parse reads one side: use PATH or -a PATH, not -b")
	}
	dialect := o.dialect
	if o.dialectA != "" {
		dialect = o.dialectA
	}
	if err := setDialect(&po, dialect); err != nil {
		return po, err
	}
	po.IncludePaths = append(append(po.IncludePaths, o.includePaths...), o.includePathsA...)
	if p := env.Getenv("NVN_INCLUDE_PATH"); p != "" {
		for _, d := range filepath.SplitList(p) {
			if d != "" {
				po.IncludePaths = append(po.IncludePaths, d)
			}
		}
	}
	addDefines(&po, o.defines, o.definesA)
	for _, s := range o.sets {
		if strings.HasPrefix(s, "netlist.b.") {
			return po, usagef("--set %s: nvn parse accepts netlist.KEY and netlist.a.KEY options", s)
		}
		if err := applySet(&po, s, false); err != nil {
			return po, usageError{err.Error()}
		}
	}
	if o.chunkSize > 0 {
		po.ChunkSize = o.chunkSize
	}
	po.Pool = parallel.New(workers)
	po.Recursive = o.recursive
	if err := po.Validate(); err != nil {
		return po, usageError{err.Error()}
	}
	return po, nil
}

func setDialect(po *parse.Options, dialect string) error {
	if dialect != "" && dialect != "auto" {
		d, ok := ir.ParseDialect(dialect)
		if !ok {
			return usagef("unknown dialect %q (expected auto, spice, hspice, eldo, cdl, spectre or dspf)", dialect)
		}
		po.Dialect = d
	}
	return nil
}

func addDefines(po *parse.Options, lists ...[]string) {
	for _, l := range lists {
		for _, d := range l {
			n, v, _ := strings.Cut(d, "=")
			po.Defines = append(po.Defines, parse.Define{Name: strings.TrimSpace(n), Value: strings.TrimSpace(v)})
		}
	}
}

// applySet applies one --set netlist.KEY=VALUE (or netlist.a.KEY) to the
// reading options of side A, or of side B when sideB is set.
func applySet(po *parse.Options, s string, sideB bool) error {
	k, v, ok := strings.Cut(s, "=")
	if !ok {
		return fmt.Errorf("invalid --set %q (expected KEY=VALUE)", s)
	}
	k, v = strings.TrimSpace(k), strings.TrimSpace(v)
	own, other := "netlist.a.", "netlist.b."
	if sideB {
		own, other = other, own
	}
	if strings.HasPrefix(k, other) {
		return nil // the other side's option
	}
	key, ok := strings.CutPrefix(k, own)
	if !ok {
		if key, ok = strings.CutPrefix(k, "netlist."); !ok {
			return fmt.Errorf("--set %s: unknown netlist option (expected netlist.KEY, netlist.a.KEY or netlist.b.KEY)", k)
		}
	}
	list := func() []string {
		var out []string
		for _, x := range strings.Split(v, ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
		return out
	}
	boolean := func() (bool, error) {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return false, fmt.Errorf("--set %s: expected true or false", k)
		}
		return b, nil
	}
	var err error
	switch key {
	case "title_line":
		if v != "auto" && v != "always" && v != "never" {
			return fmt.Errorf("--set %s: expected auto, always or never", k)
		}
		po.TitleLine = v
	case "include_once":
		po.IncludeOnce, err = boolean()
	case "cdl_bang_is_global":
		po.CDLBangIsGlobal, err = boolean()
	case "max_include_depth":
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 {
			return fmt.Errorf("--set %s: expected a positive integer", k)
		}
		po.MaxIncludeDepth = n
	case "model_libraries":
		switch v {
		case "declarations", "full":
			po.ModelLibraries = ir.ReadMode(v)
		case "skip", "skipped":
			po.ModelLibraries = ir.ReadSkipped
		default:
			return fmt.Errorf("--set %s: expected declarations, full or skip", k)
		}
	case "model_library_globs":
		po.ModelLibraryGlobs = list()
	case "blackbox_cells":
		po.BlackboxCells = list()
	case "duplicate_subckt":
		if v != "last" && v != "first" && v != "error" {
			return fmt.Errorf("--set %s: expected last, first or error", k)
		}
		po.DuplicateSubckt = v
	case "scale":
		n, ok := units.Parse(v, units.SPICE)
		if !ok || n <= 0 {
			return fmt.Errorf("--set %s: expected a positive number", k)
		}
		po.Scale = n
	case "parasitic_resistors":
		if v != "fold" && v != "keep" {
			return fmt.Errorf("--set %s: expected fold or keep", k)
		}
		po.ParasiticResistors = v
	case "min_cap":
		n, ok := units.Parse(v, units.SPICE)
		if !ok || n < 0 {
			return fmt.Errorf("--set %s: expected a capacitance", k)
		}
		po.MinCap = n
	case "top_contributors":
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 {
			return fmt.Errorf("--set %s: expected a positive integer", k)
		}
		po.TopContributors = n
	case "subnode_pattern":
		po.SubnodePattern = v
	case "parasitic_name_patterns":
		po.ParasiticNamePatterns = list()
		if po.ParasiticNamePatterns == nil {
			po.ParasiticNamePatterns = []string{}
		}
	default:
		return fmt.Errorf("--set %s: unknown netlist option", k)
	}
	return err
}

// runParse implements nvn parse (specs/cli/nvn-command.md#inspect-mode-nvn-parse).
func runParse(env Env, o options) int {
	ro, err := resolveResources(env, o)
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
	po, err := parseOptionsFrom(env, o, alloc.CPU.Workers)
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
	nl := parse.Load(po)

	toStdout := o.jsonOut == "-"
	if o.jsonOut != "" {
		w := env.Stdout
		var f *os.File
		if !toStdout {
			if f, err = os.Create(o.jsonOut); err != nil {
				fmt.Fprintf(env.Stderr, "nvn: cannot write %s: %v\n", o.jsonOut, err)
				return ExitInput
			}
			w = f
		}
		err = ir.WriteJSON(w, nl)
		if f != nil {
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			fmt.Fprintf(env.Stderr, "nvn: cannot write %s: %v\n", o.jsonOut, err)
			return ExitInput
		}
	}
	t := newTerm(env)
	if toStdout {
		t.w = env.Stderr
	}
	if o.tree {
		printTree(t, nl)
	} else if !toStdout {
		printReport(t, env.Version, alloc, nl)
	}
	counts := nl.Counts()
	for _, d := range nl.Diags {
		if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
			return ExitInput
		}
	}
	if len(nl.Files) == 0 {
		return ExitInput // no entry file (an empty folder)
	}
	if o.strict && counts[ir.SevError]+counts[ir.SevWarning] > 0 {
		return ExitInput
	}
	return ExitOK
}

func printReport(t term, version string, a resources.Allocation, nl *ir.Netlist) {
	t.line(t.style("1", "nvn "+version))
	t.field("CPU", a.CPULine())
	t.field("Memory", a.MemoryLine())
	t.line("")
	t.line(t.style("1", "Files"))
	for _, f := range nl.Files {
		scores := []string{}
		for i, s := range f.Scores {
			if i == 3 {
				break
			}
			scores = append(scores, fmt.Sprintf("%s %d", s.Dialect, s.Score))
		}
		extra := ""
		if len(f.Sections) > 0 {
			extra = ", section " + strings.Join(f.Sections, ", ")
		}
		t.line(fmt.Sprintf("  %s", f.Path))
		t.line(fmt.Sprintf("      %s · %s (scores: %s) · %s · %d lines · %s%s",
			f.Dialect, f.Confidence, strings.Join(scores, ", "), byteSize(f.Size), f.Lines, f.Mode, extra))
	}
	t.line("")
	printTree(t, nl)

	t.line("")
	kinds := map[ir.DeviceKind]int{}
	var subs []*ir.Subckt
	var walk func(m map[string]*ir.Subckt)
	walk = func(m map[string]*ir.Subckt) {
		for _, k := range sortedKeys(m) {
			subs = append(subs, m[k])
			walk(m[k].Subckts)
		}
	}
	walk(nl.Subckts)
	nets := 0
	for _, s := range append([]*ir.Subckt{nl.Top}, subs...) {
		seen := map[string]bool{}
		for _, p := range s.Ports {
			seen[ir.Key(p)] = true
		}
		for _, e := range s.Elements {
			kinds[e.Kind]++
			if e.Kind == ir.KindMutual {
				continue
			}
			for _, n := range e.Nodes {
				seen[ir.Key(n)] = true
			}
		}
		nets += len(seen)
	}
	t.line(t.style("1", fmt.Sprintf("Subcircuits (%d)", len(subs))))
	for _, s := range subs {
		state := ""
		if s.Body != ir.BodyFull {
			state = " (" + string(s.Body) + ")"
		}
		t.line(fmt.Sprintf("  %-32s %3d ports %6d elements%s", s.Name, len(s.Ports), len(s.Elements), state))
	}
	t.line(fmt.Sprintf("  top level: %d elements", len(nl.Top.Elements)))
	t.line("")
	t.line(t.style("1", "Elements by kind") + " (as written, before flattening)")
	var ks []string
	for k := range kinds {
		ks = append(ks, string(k))
	}
	sort.Strings(ks)
	for _, k := range ks {
		t.line(fmt.Sprintf("  %-10s %d", k, kinds[ir.DeviceKind(k)]))
	}
	t.line(fmt.Sprintf("  nets: %d (distinct node names per subcircuit, summed)", nets))
	t.line(fmt.Sprintf("  models: %d, parameters: %d, statements: %d", len(nl.Models), len(nl.Params), nl.Stats.Statements))
	if len(nl.Stats.Ignored) > 0 {
		var ig []string
		for _, k := range sortedKeys(nl.Stats.Ignored) {
			ig = append(ig, fmt.Sprintf("%s %d", k, nl.Stats.Ignored[k]))
		}
		t.line("  ignored analysis and output statements: " + strings.Join(ig, ", "))
	}
	t.line("")
	c := nl.Counts()
	t.line(t.style("1", fmt.Sprintf("Diagnostics: %d errors, %d warnings, %d info", c[ir.SevError], c[ir.SevWarning], c[ir.SevInfo])))
	for _, d := range nl.Diags {
		where := "-"
		if d.Loc != nil {
			where = fmt.Sprintf("%s:%d:%d", nl.FilePath(d.Loc.File), d.Loc.Line, d.Loc.Col)
		}
		sev := string(d.Severity)
		switch d.Severity {
		case ir.SevError:
			sev = t.style("31", sev)
		case ir.SevWarning:
			sev = t.style("33", sev)
		}
		t.line(fmt.Sprintf("%s: %s: %s [%s]", where, sev, d.Message, d.Code))
	}
	for _, code := range sortedKeys(nl.DiagOverflow) {
		t.line(fmt.Sprintf("... and %d more [%s]", nl.DiagOverflow[code], code))
	}
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func byteSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// printTree prints the include tree (specs/input/includes-and-libraries.md#the-include-tree).
func printTree(t term, nl *ir.Netlist) {
	for _, fo := range nl.Folders {
		t.line(t.style("1", "Folder "+fo.Path))
		for _, f := range fo.Files {
			role := f.Role
			if f.Reason != "" {
				role += " (" + f.Reason + ")"
			}
			name := f.Path
			if r, err := filepath.Rel(fo.Path, f.Path); err == nil {
				name = r
			}
			t.line(fmt.Sprintf("  %-44s %s", name, role))
		}
		t.line("")
	}
	t.line(t.style("1", "Include tree"))
	children := map[ir.FileID][]ir.Include{}
	for _, inc := range nl.Includes {
		children[inc.At.File] = append(children[inc.At.File], inc)
	}
	var walk func(id ir.FileID, prefix string, depth int)
	walk = func(id ir.FileID, prefix string, depth int) {
		kids := children[id]
		for i, inc := range kids {
			branch, next := "├── ", "│   "
			if i == len(kids)-1 {
				branch, next = "└── ", "    "
			}
			name := inc.Path
			if inc.Section != "" {
				name += " (section " + inc.Section + ")"
			}
			status := ""
			switch inc.Status {
			case ir.IncOK:
				f := nl.Files[inc.File]
				status = fmt.Sprintf("%s  %s  %s", f.Dialect, byteSize(f.Size), f.Mode)
				if f.Resolution != "" {
					status += " (" + f.Resolution + ")"
				}
			case ir.IncNotFound:
				status = t.style("31", "NOT FOUND")
			default:
				status = strings.ToUpper(string(inc.Status))
			}
			t.line(fmt.Sprintf("  %s%s%-40s %s", prefix, branch, name, status))
			if inc.Status == ir.IncOK && depth < 64 {
				walk(inc.File, prefix+next, depth+1)
			}
		}
	}
	for _, f := range nl.Files {
		if f.IncludedAt != nil {
			continue
		}
		t.line(fmt.Sprintf("  %-44s %s  %s  entry", f.Path, f.Dialect, byteSize(f.Size)))
		walk(f.ID, "", 0)
	}
}
