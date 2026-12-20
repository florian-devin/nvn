package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
)

func parseUsage() string {
	var b strings.Builder
	b.WriteString(`Usage: nvn parse [OPTIONS] PATH...

Parse the netlist of one side (the PATHs are its entry files, read in
order) and print its files, include tree, subcircuits, device counts and
diagnostics. With --sections, list the library sections of the entry
files instead, each read as in a library comparison. With --settings,
list the simulator options and global parameters (effective value,
location, overridden definitions). --brief prints a short report.

Examples:
  nvn parse top.sp -I models/ --tree
  nvn parse pex/ --json - --json-detail summary
  nvn parse --sections models.lib
  nvn parse top.cir --settings options
  nvn parse top.scs --brief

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
duplicate_subckt, blackbox_cells, pin_swap, nmos_cells, pmos_cells,
not_mos_cells, cdl_bang_is_global, scale, parasitic_resistors, min_cap,
top_contributors, subnode_pattern, parasitic_name_patterns.

Exit codes: 0 success, 2 usage error, 3 input error (entry file not
readable, or any warning or error with --strict), 4 internal error.
`)
	return b.String()
}

// parseOptionsFrom builds the reading options of nvn parse: the
// [netlist] settings of the user config and the options file, then the
// command line (side A only).
func parseOptionsFrom(env Env, o options, workers int, l *layers) (parse.Options, error) {
	o.a = append(append([]string{}, o.a...), o.args...)
	if len(o.a) == 0 {
		return parse.Options{}, usagef("nvn parse needs at least one netlist path")
	}
	if len(o.b) > 0 {
		return parse.Options{}, usagef("nvn parse reads one side: use PATH or -a PATH, not -b")
	}
	if o.dialectA == "" {
		o.dialectA = o.dialect
	}
	var netlist []config.Setting
	for _, f := range []*config.File{l.cfg, l.opts} {
		if f == nil {
			continue
		}
		for _, s := range f.Settings {
			if strings.HasPrefix(s.Key, "netlist.") {
				netlist = append(netlist, s)
			}
		}
	}
	flags, err := flagSettings(o)
	if err != nil {
		return parse.Options{}, err
	}
	for _, s := range flags {
		if strings.HasPrefix(s.Key, "netlist.b.") {
			return parse.Options{}, usagef("--set %s: nvn parse accepts netlist.KEY and netlist.a.KEY options", s.Key)
		}
		netlist = append(netlist, s)
	}
	return sideOptions(env, o, nil, netlist, ir.SideA, parallel.New(workers))
}

func setDialect(po *parse.Options, dialect string) error {
	if dialect != "" && dialect != "auto" {
		d, ok := ir.ParseDialect(dialect)
		if !ok {
			return usagef("unknown dialect %q (expected auto, spice, hspice, eldo, cdl, spectre, dspf or spef)", dialect)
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

// applySetting applies one netlist setting (netlist.KEY, netlist.a.KEY
// or netlist.b.KEY, from --set or a configuration file) to the reading
// options of side A, or of side B when sideB is set.
func applySetting(po *parse.Options, s config.Setting, sideB bool) error {
	where := "--set " + s.Key
	if s.Origin.File != "" {
		where = fmt.Sprintf("%s:%d: %s", s.Origin.File, s.Origin.Line, s.Key)
	}
	key, ok := netlistKey(s.Key, sideB)
	if !ok {
		return nil // the other side's option
	}
	if key == "" {
		return fmt.Errorf("%s: unknown netlist option (expected netlist.KEY, netlist.a.KEY or netlist.b.KEY)", where)
	}
	if key == "top" {
		return nil // read by the caller (compare.Env)
	}
	var err error
	if s.List != nil && parse.IsListKey(key) {
		err = po.SetList(key, s.List)
	} else {
		err = po.Set(key, s.Value)
	}
	if err != nil {
		return fmt.Errorf("%s: %v", where, err)
	}
	return nil
}

// netlistKey strips the netlist., netlist.a. or netlist.b. prefix of a
// key. ok is false for the other side's key; key is "" when k is not a
// netlist key.
func netlistKey(k string, sideB bool) (key string, ok bool) {
	own, other := "netlist.a.", "netlist.b."
	if sideB {
		own, other = other, own
	}
	if strings.HasPrefix(k, other) {
		return "", false
	}
	if key, ok := strings.CutPrefix(k, own); ok {
		return key, true
	}
	if key, ok := strings.CutPrefix(k, "netlist."); ok {
		return key, true
	}
	return "", true
}

// runParse implements nvn parse (specs/cli/nvn-command.md#inspect-mode-nvn-parse).
func runParse(env Env, o options) (code int) {
	if o.jsonDetail != "" && o.jsonOut == "" {
		return usageFail(env, usagef("--json-detail needs --json FILE"))
	}
	if o.settings != "" && (o.tree || o.sections || o.brief) {
		return usageFail(env, usagef("--settings cannot be used with --tree, --sections or --brief"))
	}
	if o.brief && (o.tree || o.sections) {
		return usageFail(env, usagef("--brief cannot be used with --tree or --sections"))
	}
	l, err := loadLayers(env, o)
	if err != nil {
		return usageFail(env, err)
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
	po, err := parseOptionsFrom(env, o, alloc.CPU.Workers, l)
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
	if o.sections {
		if o.tree {
			return usageFail(env, usagef("--sections and --tree cannot be used together"))
		}
		return runSections(env, o, alloc, po)
	}
	if o.jsonDetail == compare.DetailDifferences {
		return usageFail(env, usagef("invalid --json-detail differences for nvn parse (expected summary or all)"))
	}
	prog := newProgress(env, o)
	po.Progress = &parse.Progress{}
	prog.Stage("read", po.Progress)
	defer func() { prog.Stop(code) }()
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
		switch {
		case o.settings != "":
			doc := nl.Settings(o.settingsQuery())
			cwd := workDir(env.Cwd)
			for i, f := range doc.Files {
				if f != "" {
					doc.Files[i] = shortPath(f, cwd)
				}
			}
			err = writeSettings(w, doc)
		case o.jsonDetail == compare.DetailSummary:
			err = writeParseSummary(w, nl, o.maxDiagnostics)
		default:
			err = ir.WriteJSON(w, nl)
		}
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
	switch {
	case toStdout:
	case o.settings != "":
		printSettings(t, nl, nl.Settings(o.settingsQuery()), o.settings, env.Cwd)
	case o.tree:
		printTree(t, nl)
	case o.brief:
		printBrief(t, nl, o.maxDiagnostics, workDir(env.Cwd))
	default:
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
		fmt.Fprintf(env.Stderr, "nvn: --strict: %d errors and warnings in the inputs [IN-E-STRICT]\n", counts[ir.SevError]+counts[ir.SevWarning])
		return ExitInput
	}
	return ExitOK
}

// runSections implements nvn parse --sections: the library sections of
// the entry files, each read as in a library comparison
// (specs/comparison/model-libraries.md#reading-a-library-side).
func runSections(env Env, o options, alloc resources.Allocation, po parse.Options) int {
	lib := parse.LoadLibrary(po)
	toStdout := o.jsonOut == "-"
	if o.jsonOut != "" {
		w := env.Stdout
		var f *os.File
		var err error
		if !toStdout {
			if f, err = os.Create(o.jsonOut); err != nil {
				fmt.Fprintf(env.Stderr, "nvn: cannot write %s: %v\n", o.jsonOut, err)
				return ExitInput
			}
			w = f
		}
		err = lib.Summary().WriteJSON(w)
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
	if !toStdout {
		printSections(newTerm(env), env.Version, alloc, lib)
	}
	errs, warns := 0, 0
	count := func(ds []ir.Diagnostic) {
		for _, d := range ds {
			switch d.Severity {
			case ir.SevError:
				errs++
			case ir.SevWarning:
				warns++
			}
		}
	}
	count(lib.Diags)
	for _, d := range lib.Diags {
		if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
			return ExitInput
		}
	}
	for _, s := range lib.Sections {
		count(s.Netlist.Diags)
		for _, d := range s.Netlist.Diags {
			if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
				return ExitInput
			}
		}
	}
	if len(lib.Files) == 0 {
		return ExitInput // no entry file (an empty folder)
	}
	if o.strict && errs+warns > 0 {
		fmt.Fprintf(env.Stderr, "nvn: --strict: %d errors and warnings in the inputs [IN-E-STRICT]\n", errs+warns)
		return ExitInput
	}
	return ExitOK
}

func printSections(t term, version string, a resources.Allocation, lib *parse.Library) {
	t.header(version, a)
	t.line("")
	det := lib.Detect()
	verdict := "no"
	if det.Library {
		verdict = "yes"
	}
	t.line(t.style("1", "Library: "+verdict) + " (" + det.Reason + ")")
	t.line("")
	path := func(id ir.FileID) string {
		if id >= 0 && int(id) < len(lib.Files) {
			return lib.Files[id].Path
		}
		return "-"
	}
	t.line(t.style("1", fmt.Sprintf("Sections (%d)", len(lib.Sections))))
	if len(lib.Sections) > 0 {
		t.line(fmt.Sprintf("  %-20s %7s %7s %6s %9s %8s %10s %10s  %s", "Section", "Params", "Models", "Bins", "Families", "Subckts", "Encrypted", "Verilog-A", "Defined at"))
	}
	for _, s := range lib.Sections {
		c := s.Counts()
		where := "entry files without sections"
		if s.Loc != nil {
			where = fmt.Sprintf("%s:%d", path(s.Loc.File), s.Loc.Line)
		}
		t.line(fmt.Sprintf("  %-20s %7d %7d %6d %9d %8d %10d %10d  %s", s.Name, c.Params, c.Models, c.Bins, c.Families, c.Subckts, c.Encrypted, c.AHDL, where))
	}
	t.line("")
	t.line(t.style("1", fmt.Sprintf("Files (%d)", len(lib.Files))))
	for _, f := range lib.Files {
		extra := ""
		if len(f.Sections) > 0 {
			extra = ", section " + strings.Join(f.Sections, ", ")
		}
		t.line(fmt.Sprintf("  %s", f.Path))
		t.line(fmt.Sprintf("      %s · %s · %d lines · %s%s", f.Dialect, byteSize(f.Size), f.Lines, f.Resolution, extra))
	}
	t.line("")
	type sectionDiag struct {
		section string
		d       ir.Diagnostic
	}
	var all []sectionDiag
	overflow := map[string]int{}
	for _, d := range lib.Diags {
		all = append(all, sectionDiag{"", d})
	}
	for c, n := range lib.DiagOverflow {
		overflow[c] += n
	}
	for _, s := range lib.Sections {
		for _, d := range s.Netlist.Diags {
			all = append(all, sectionDiag{s.Name, d})
		}
		for c, n := range s.Netlist.DiagOverflow {
			overflow[c] += n
		}
	}
	c := map[ir.Severity]int{}
	for _, x := range all {
		c[x.d.Severity]++
	}
	t.line(t.style("1", fmt.Sprintf("Diagnostics: %d errors, %d warnings, %d info", c[ir.SevError], c[ir.SevWarning], c[ir.SevInfo])))
	for _, x := range all {
		where := "-"
		if x.d.Loc != nil {
			where = fmt.Sprintf("%s:%d:%d", path(x.d.Loc.File), x.d.Loc.Line, x.d.Loc.Col)
		}
		sev := string(x.d.Severity)
		switch x.d.Severity {
		case ir.SevError:
			sev = t.style("31", sev)
		case ir.SevWarning:
			sev = t.style("33", sev)
		}
		prefix := ""
		if x.section != "" {
			prefix = "section " + x.section + ": "
		}
		t.line(fmt.Sprintf("%s%s: %s: %s [%s]", prefix, where, sev, x.d.Message, x.d.Code))
	}
	for _, code := range sortedKeys(overflow) {
		t.line(fmt.Sprintf("... and %d more [%s]", overflow[code], code))
	}
}

func printReport(t term, version string, a resources.Allocation, nl *ir.Netlist) {
	t.header(version, a)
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
	subs, kinds, nets := netlistCounts(nl)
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
	sc := nl.CountSettings()
	t.line(fmt.Sprintf("  models: %d, statements: %d", len(nl.Models), nl.Stats.Statements))
	t.line(fmt.Sprintf("  options: %d, global parameters: %d, library parameters: %d (Settings: nvn parse --settings)", sc.Options, sc.Params, sc.LibraryParams))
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

// netlistCounts returns the subcircuit definitions (nested ones after
// their parent, by name), the elements by kind as written (before
// flattening) and the distinct node names per subcircuit, summed.
func netlistCounts(nl *ir.Netlist) (subs []*ir.Subckt, kinds map[ir.DeviceKind]int, nets int) {
	kinds = map[ir.DeviceKind]int{}
	var walk func(m map[string]*ir.Subckt)
	walk = func(m map[string]*ir.Subckt) {
		for _, k := range sortedKeys(m) {
			subs = append(subs, m[k])
			walk(m[k].Subckts)
		}
	}
	walk(nl.Subckts)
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
	return subs, kinds, nets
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
