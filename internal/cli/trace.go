package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
	"github.com/florian-devin/nvn/internal/trace"
	"github.com/florian-devin/nvn/internal/units"
)

const (
	// defaultMaxStages is the number of stages per node when --max-stages
	// is not given.
	defaultMaxStages = 50
	// maxTraceDrivers and maxTraceNames bound the drivers and the names
	// printed for a stage (REQ-CLI-040).
	maxTraceDrivers = 8
	maxTraceNames   = 16
)

func traceUsage() string {
	var b strings.Builder
	b.WriteString(`Usage: nvn trace [OPTIONS] PATH... --node NET [--node NET]...

Find what drives a net of one netlist, from the way its transistors are
connected: the gate and its inputs (custom gates included), the pass gates
with their controls and the net on their other side, or the other devices.
--depth walks back through the inputs. nvn does not simulate: it says what
can drive the net, not its value at a given time.

Examples:
  nvn trace top.cdl --node XI3.out
  nvn trace pex.dspf --node "ctl<3>" --depth 3 --devices
  nvn trace top.sp --node bl --node blb --supply vrefp --ground vrefn

Options:
`)
	for _, opt := range optionTable {
		if opt.validIn("trace") && !opt.hidden {
			b.WriteString(formatOption(opt))
		}
	}
	b.WriteString(`
Exit codes: 0 success, 2 usage error, 3 input error (a file that cannot be
read, an unknown net), 4 internal error.
`)
	return b.String()
}

// traceTop is the top cell of nvn trace: --top, else netlist.top.
func traceTop(o options, l *layers) (string, error) {
	if o.top != "" {
		return o.top, nil
	}
	top := ""
	take := func(ss []config.Setting) {
		for _, s := range ss {
			if s.Key == "netlist.top" || s.Key == "netlist.a.top" {
				top = s.Value
			}
		}
	}
	for _, f := range []*config.File{l.cfg, l.opts} {
		if f != nil {
			take(f.Settings)
		}
	}
	flags, err := flagSettings(o)
	take(flags)
	return top, err
}

// runTrace implements nvn trace (specs/cli/trace.md).
func runTrace(env Env, o options) (code int) {
	if o.keep {
		if env.kept != nil || len(o.nodes)+len(o.a)+len(o.args) > 0 {
			return usageFail(env, usagef("--keep is for nvn mcp"))
		}
		return serveTrace(env)
	}
	if len(o.nodes) == 0 {
		return usageFail(env, usagef("nvn trace needs at least one --node NET"))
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
	top, err := traceTop(o, l)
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
	po.NetsOnly = true // the values of parasitics are not used
	prog := newProgress(env, o)
	defer func() { prog.Stop(code) }()
	pool := parallel.New(alloc.CPU.Workers)
	key := keepKey(po, top)
	nl, b := env.kept.get(key)
	if b == nil {
		env.kept.start(&po)
		po.Progress = &parse.Progress{}
		prog.Stage("read", po.Progress)
		if nl, b = readTrace(env, po, top, pool, prog); b == nil {
			return ExitInput
		}
		env.kept.put(key, nl, b)
	} else {
		prog.Stage("trace", nil)
	}
	r := trace.Run(b.Design, o.nodes, trace.Options{
		Depth: o.depth, MaxStages: o.maxStages, Supply: o.supplies, Ground: o.grounds, NotSupply: o.notSupplies,
		Devices: o.traceDevices, Norm: b.Name, File: trace.FileIn(workDir(env.Cwd)), Pool: pool,
	})

	counts := nl.Counts()
	if n := counts[ir.SevError] + counts[ir.SevWarning]; n > 0 {
		fmt.Fprintf(env.Stderr, "nvn: warning: %d errors and warnings while reading; nvn parse --brief lists them\n", n)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(env.Stderr, "nvn: warning: %s [%s]\n", w.Message, w.Code)
	}
	for _, x := range r.Unknown {
		fmt.Fprintf(env.Stderr, "nvn: no net named %s in %s, given as a supply option [TRC-E-NODE]\n", x, topName(r.Top))
		code = ExitInput
	}
	for _, n := range r.Nodes {
		if n.Error != "" {
			hint := ""
			if len(n.Closest) > 0 {
				hint = " (closest: " + strings.Join(n.Closest, ", ") + ")"
			}
			fmt.Fprintf(env.Stderr, "nvn: no net named %s in %s%s [%s]\n", n.Asked, topName(r.Top), hint, n.Error)
			code = ExitInput
		}
	}
	if o.jsonOut != "" {
		if err := writeTrace(env, o.jsonOut, r); err != nil {
			fmt.Fprintf(env.Stderr, "nvn: cannot write %s: %v\n", o.jsonOut, err)
			return ExitInput
		}
	}
	if o.jsonOut != "-" {
		printTrace(env.Stdout, r, o.traceDevices)
	}
	if o.strict && counts[ir.SevError]+counts[ir.SevWarning] > 0 {
		fmt.Fprintf(env.Stderr, "nvn: --strict: %d errors and warnings in the inputs [IN-E-STRICT]\n", counts[ir.SevError]+counts[ir.SevWarning])
		return ExitInput
	}
	return code
}

// readTrace reads and elaborates the netlist of nvn trace; the Browse is
// nil after an error, printed.
func readTrace(env Env, po parse.Options, top string, pool *parallel.Pool, prog *progressReporter) (*ir.Netlist, *compare.Browse) {
	nl := parse.Load(po)
	for _, d := range nl.Diags {
		if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
			fmt.Fprintf(env.Stderr, "nvn: %s [%s]\n", d.Message, d.Code)
			return nil, nil
		}
	}
	if len(nl.Files) == 0 {
		fmt.Fprintf(env.Stderr, "nvn: no netlist found in %s [IN-E-NOT-FOUND]\n", strings.Join(po.Entries, ", "))
		return nil, nil
	}

	prog.Stage("trace", nil)
	co := compare.Defaults()
	co.ExcludeSources = false // a source is a driver (REQ-CLI-033)
	b := compare.BrowseSide(nl, co, pool, top, &po, 0)
	if b.Design.Fatal {
		msg := "no top cell could be chosen"
		for _, d := range b.Design.Diags.List {
			if d.Severity == ir.SevError {
				msg = d.Message
			}
		}
		fmt.Fprintf(env.Stderr, "nvn: %s; name it with --top CELL [ELAB-E-NO-TOP]\n", msg)
		return nil, nil
	}
	return nl, b
}

func topName(top string) string {
	if top == "" {
		return "the top level"
	}
	return "top cell " + top
}

func writeTrace(env Env, path string, r *trace.Result) error {
	w, done := env.Stdout, func() error { return nil }
	if path != "-" {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		w, done = f, f.Close
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	err := enc.Encode(r)
	if cerr := done(); err == nil {
		err = cerr
	}
	return err
}

// some joins at most maxTraceNames names.
func some(l []string) string {
	if len(l) > maxTraceNames {
		return strings.Join(l[:maxTraceNames], ", ") + fmt.Sprintf(", … %d more", len(l)-maxTraceNames)
	}
	return strings.Join(l, ", ")
}

func printTrace(w io.Writer, r *trace.Result, devices bool) {
	fmt.Fprintf(w, "supplies: %s | %s\n", orNone(r.High), orNone(r.Low))
	for _, n := range r.Nodes {
		if n.Error != "" {
			continue
		}
		fmt.Fprintln(w)
		for _, s := range n.Stages {
			printStage(w, s, devices)
		}
		if len(n.NotExpanded) > 0 {
			fmt.Fprintf(w, "not expanded: %s\n", some(n.NotExpanded))
		}
	}
}

func orNone(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return some(l)
}

// printStage prints a stage: a net driven by one gate on one line, then
// one line per other driver, pass path and note.
func printStage(w io.Writer, s *trace.Stage, devices bool) {
	line := func(format string, a ...any) { fmt.Fprintf(w, "  "+format+"\n", a...) }
	ds := s.Drivers
	switch {
	case s.Supply != "":
		fmt.Fprintf(w, "%s is a %s supply\n", s.Net, s.Supply)
		return
	case len(ds) > 0 && ds[0].Kind == trace.KindGate:
		fmt.Fprintf(w, "%s = %s\n", s.Net, gateText(ds[0]))
	case len(ds) == 0 && len(s.Passes) == 0 && !s.Large:
		fmt.Fprintf(w, "%s: undriven\n", s.Net)
	default:
		fmt.Fprintf(w, "%s:\n", s.Net)
	}
	devs := func(l []trace.Device) {
		if !devices {
			return
		}
		for _, d := range l {
			line("    %s %s %s", d.Path, d.Model, d.Loc)
		}
	}
	left := maxTraceDrivers
	for i, d := range ds {
		if left == 0 {
			break
		}
		left--
		if i > 0 || d.Kind != trace.KindGate {
			if d.Kind == trace.KindPort && len(ds)+len(s.Passes) > 1 {
				line("port of the top cell")
				continue
			}
			for _, l := range driverText(d) {
				line("%s", l)
			}
		}
		if d.Kind != trace.KindDevice && d.Kind != trace.KindBlackBox {
			devs(d.Devices)
		}
	}
	for _, p := range s.Passes {
		if left == 0 {
			break
		}
		left--
		line("pass <-> %s %s", p.Net, controls(p))
		devs(p.Devices)
	}
	if n := len(ds) + len(s.Passes); n > maxTraceDrivers {
		line("… %d more drivers (--json - lists them)", n-maxTraceDrivers)
	}
	if n := len(s.Loads); n > 0 {
		if devices {
			var l []string
			for _, p := range s.Loads {
				l = append(l, p.Net)
			}
			line("loads through pass gates: %s", some(l))
		} else {
			line("%s through pass gates", plural(n, "load"))
		}
	}
	if len(s.Coupled) > 0 {
		var l []string
		for _, c := range s.Coupled {
			x := c.Net
			if c.C > 0 {
				x += " (" + units.Format(c.C) + ")"
			}
			l = append(l, x)
		}
		line("coupled by designed capacitors to %s", some(l))
	}
	if s.Off > 0 {
		line("%s always off", plural(s.Off, "transistor"))
	}
	if s.Large {
		line("search cut: too many paths; some drivers may be missing")
	}
	if len(s.Loops) > 0 {
		line("loop to %s", some(s.Loops))
	}
	if len(s.See) > 0 {
		line("see %s", some(s.See))
	}
}

func gateText(d trace.Driver) string {
	eq, name := d.Equation, d.Name
	if eq == "" {
		eq = "(long equation) of " + some(d.Inputs)
	}
	if name == "" {
		name = fmt.Sprintf("complex gate, %d inputs", len(d.Inputs))
	}
	s := eq + "    " + name
	if len(d.Assuming) > 0 {
		s += ", assuming " + some(d.Assuming)
	}
	if len(d.Rails) > 0 {
		s += ", through switched rail " + some(d.Rails)
	}
	return s
}

// driverText describes a driver in one or a few lines.
func driverText(d trace.Driver) []string {
	conds := func(what string, l []trace.Condition) (out []string) {
		for _, c := range l {
			when := c.When
			if when == "" {
				when = "(long condition)"
			}
			if when != "always" {
				when = "when " + when
			}
			out = append(out, fmt.Sprintf("  %s to %s %s", what, c.Supply, when))
		}
		return out
	}
	assuming := ""
	if len(d.Assuming) > 0 {
		assuming = ", assuming " + some(d.Assuming)
	}
	switch d.Kind {
	case trace.KindGate:
		return []string{"also driven by a gate: " + gateText(d)}
	case trace.KindReleased, trace.KindRatioed, trace.KindOneSided:
		head := d.Kind + assuming
		if d.Kind == trace.KindReleased && d.Released != "" {
			head = "released when " + d.Released + assuming
		} else if d.Released != "" {
			head += ", released when " + d.Released
		}
		if d.Conflict != "" {
			head += ", up and down both conduct when " + d.Conflict
			if d.Conflict == "always" {
				head = strings.TrimSuffix(head, "when always") + "always"
			}
		}
		return append([]string{head}, append(conds("up", d.Up), conds("down", d.Down)...)...)
	case trace.KindLarge:
		return []string{"large: function not computed, inputs " + some(d.Inputs)}
	case trace.KindUnknown:
		return []string{fmt.Sprintf("unknown: transistors of unknown polarity, gates %s, to %s", some(d.Inputs), some(d.Nets))}
	case trace.KindPort:
		return []string{"port of the top cell: driven from outside"}
	}
	x := d.Devices[0]
	if d.Kind == trace.KindBlackBox {
		dir := d.Direction
		if dir == "" {
			dir = "direction unknown"
		}
		return []string{fmt.Sprintf("blackbox %s %s, pin %s (%s), other nets %s", x.Model, x.Path, d.Pin, dir, orNone(d.Nets))}
	}
	model := ""
	if x.Model != "" {
		model = " " + x.Model
	}
	return []string{fmt.Sprintf("device %s %s%s, to %s", x.Kind, x.Path, model, orNone(d.Nets))}
}

// controls describes when a pass path conducts.
func controls(p trace.Pass) string {
	if len(p.Controls) == 0 {
		return "always"
	}
	var l []string
	for i, c := range p.Controls {
		if i == maxTraceNames {
			l = append(l, fmt.Sprintf("… %d more", len(p.Controls)-i))
			break
		}
		l = append(l, fmt.Sprintf("%s=%d (%s)", c.Net, c.Level, strings.ToUpper(c.Type[:1])))
	}
	if p.Transmission {
		return "when " + strings.Join(l, " or ")
	}
	return "when " + strings.Join(l, " and ")
}
