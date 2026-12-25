package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
)

// option describes one command-line option. Help text, completion scripts
// and the man page are meant to be generated from this table.
type option struct {
	long  string // without "--"
	short byte   // 0 when none
	arg   string // metavariable; "" for a flag without value
	help  string
	set   func(o *options, v string) error
	// command is "" for all modes, else the modes the option is valid
	// in: "interactive", "parse", "compare" or "parse,compare".
	command string
	hidden  bool // not listed in the help (test-only options)
	// choices, for an option whose value is optional (arg in brackets):
	// the next argument is its value only when it is one of them.
	choices []string
}

// options are the parsed command line.
type options struct {
	command     string
	args        []string // operands after the command
	a, b        []string
	jobs        int
	jobsSet     bool
	memoryLimit string
	logLevel    string
	logFile     string
	noBrowser   bool
	window      bool // --window
	noWindow    bool // --no-window
	browser     string
	browserSet  bool
	port        int
	host        string
	allowRemote bool
	idleTimeout time.Duration
	idleSet     bool
	configFile  string
	optionsFile string
	waivers     string
	csvDir      string
	csvParams   []string
	view        string
	timestamps  bool
	report      string
	help        bool
	version     bool

	// nvn query (REQ-CLI-025).
	qSort, qID, qFormat string
	qLimit, qOffset     int

	// nvn parse and nvn compare
	jsonOut    string
	jsonDetail string
	tree       bool
	sections   bool
	// nvn parse --settings (REQ-CLI-031): settings is "" when not asked,
	// else options, params or all; --brief prints the short report.
	settings      string
	maxSettings   int
	library       bool
	brief         bool
	dialect       string // parse, trace: --dialect
	dialectA      string
	dialectB      string
	includePaths  []string // both sides
	includePathsA []string
	includePathsB []string
	defines       []string // both sides
	definesA      []string
	definesB      []string
	sets          []string
	strict        bool
	chunkSize     int64
	recursive     bool
	// nvn trace (REQ-CLI-033).
	nodes, supplies, grounds, notSupplies []string
	depth, maxStages                      int
	traceDevices, keep                    bool
	top                                   string
	// progress is the --progress format ("" or "json").
	progress string
	// interactiveFlags is set when an interactive-only option is given
	// (--run, --no-browser, --window…): the interface is wanted.
	interactiveFlags bool

	// nvn compare
	topA, topB string
	preset     string
	scope      []string
	run        bool
	noSummary  bool
	// Lines of the text summary; see summaryLimits.
	maxDifferences int
	maxDiagnostics int
	noDiagnostics  bool
	failOn         string
	// compareMode is set by --libraries and --netlists; sectionNames by
	// --section and sectionMap by --section-map.
	compareMode  string
	sectionNames []string
	sectionMap   []string
}

func defaultOptions() options {
	return options{logLevel: "warn", host: "127.0.0.1", idleTimeout: 15 * time.Minute,
		maxDifferences: defaultSummaryLimit, maxDiagnostics: defaultSummaryLimit, maxSettings: defaultSettingsLimit,
		depth: 1, maxStages: defaultMaxStages}
}

var optionTable = []option{
	{long: "help", short: 'h', help: "Print usage and exit.",
		set: func(o *options, _ string) error { o.help = true; return nil }},
	{long: "version", help: "Print the version and exit.",
		set: func(o *options, _ string) error { o.version = true; return nil }},
	{short: 'a', arg: "PATH", help: "Add an input path to side A (repeatable).",
		set: func(o *options, v string) error { o.a = append(o.a, v); return nil }},
	{short: 'b', arg: "PATH", help: "Add an input path to side B (repeatable).",
		set: func(o *options, v string) error { o.b = append(o.b, v); return nil }},
	{long: "jobs", short: 'j', arg: "N", help: "Number of workers; 0 (default) = all cores allocated to the job.",
		set: func(o *options, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return fmt.Errorf("invalid number of jobs %q", v)
			}
			o.jobs, o.jobsSet = n, true
			return nil
		}},
	{long: "memory-limit", arg: "SIZE", help: "Memory limit (120G, 512M); auto (default) detects it.",
		set: func(o *options, v string) error { o.memoryLimit = v; return nil }},
	{short: 'v', help: "More output (info level logs).",
		set: func(o *options, _ string) error { o.logLevel = "info"; return nil }},
	{short: 'q', help: "Less output (errors only).",
		set: func(o *options, _ string) error { o.logLevel = "error"; return nil }},
	{long: "log-level", arg: "LEVEL", help: "Log level: error, warn, info or debug.",
		set: func(o *options, v string) error {
			switch v {
			case "error", "warn", "info", "debug":
				o.logLevel = v
				return nil
			}
			return fmt.Errorf("invalid log level %q (expected error, warn, info or debug)", v)
		}},
	{long: "config", arg: "FILE", help: "Use this config file instead of ~/.config/nvn/config.toml.",
		set: func(o *options, v string) error { o.configFile = v; return nil }},
	{long: "log-file", arg: "FILE", help: "Also write logs to FILE.",
		set: func(o *options, v string) error { o.logFile = v; return nil }},
	{long: "no-browser", command: "interactive", help: "Do not open a browser; print the URL.",
		set: func(o *options, _ string) error { o.noBrowser = true; return nil }},
	{long: "window", command: "interactive", help: "Open the UI only in nvn's own window (window = always).",
		set: func(o *options, _ string) error { o.window = true; return nil }},
	{long: "no-window", command: "interactive", help: "Never use nvn's own window (window = never).",
		set: func(o *options, _ string) error { o.noWindow = true; return nil }},
	{long: "browser", arg: "CMD", command: "interactive", help: "Browser command; %u is replaced by the URL.",
		set: func(o *options, v string) error { o.browser, o.browserSet = v, true; return nil }},
	{long: "run", command: "interactive", help: "Compare as soon as both sides are loaded and open the results.",
		set: func(o *options, _ string) error { o.run = true; return nil }},
	{long: "port", arg: "N", command: "interactive", help: "Listen on port N (default: chosen by the system).",
		set: func(o *options, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 65535 {
				return fmt.Errorf("invalid port %q", v)
			}
			o.port = n
			return nil
		}},
	{long: "host", arg: "ADDR", command: "interactive", help: "Listen on IP address ADDR (default 127.0.0.1; needs --allow-remote).",
		set: func(o *options, v string) error { o.host = v; return nil }},
	{long: "allow-remote", command: "interactive", help: "Allow a non-loopback --host and any Host header.",
		set: func(o *options, _ string) error { o.allowRemote = true; return nil }},
	{long: "idle-timeout", arg: "DURATION", command: "interactive", help: "Stop when no tab is connected for DURATION (default 15m; 0 disables).",
		set: func(o *options, v string) error {
			d, err := time.ParseDuration(v)
			if err != nil || d < 0 {
				return fmt.Errorf("invalid duration %q (expected e.g. 15m, 1h or 0)", v)
			}
			o.idleTimeout, o.idleSet = d, true
			return nil
		}},
}

// parseOptions are the options of nvn parse
// (specs/cli/nvn-command.md#inspect-mode-nvn-parse).
var parseOptions = []option{
	{long: "error-format", arg: "FORMAT", help: "Write errors and warnings on standard error as text (default) or json, one object per line (also NVN_ERROR_FORMAT).",
		set: func(o *options, v string) error {
			if v != "text" && v != "json" {
				return fmt.Errorf("invalid --error-format %q (expected text or json)", v)
			}
			return nil
		}},
	{long: "json", arg: "FILE", command: "parse,trace,compare", help: "Write the parsed netlist (parse), the drivers (trace) or the comparison result (compare) as JSON to FILE (- for standard output).",
		set: func(o *options, v string) error { o.jsonOut = v; return nil }},
	{long: "json-detail", arg: "DETAIL", command: "parse,compare", help: "What --json writes: all (default), differences (compare: only the rows that differ) or summary (counts, no rows).",
		set: func(o *options, v string) error {
			d, err := compare.ParseDetail(v)
			o.jsonDetail = d
			return err
		}},
	{long: "progress", arg: "FORMAT", command: "parse,trace,compare", help: "Report progress on standard error: json (one line per stage and every 5 s).",
		set: func(o *options, v string) error {
			if v != "json" {
				return fmt.Errorf("invalid --progress %q (expected json)", v)
			}
			o.progress = v
			return nil
		}},
	{long: "tree", command: "parse", help: "Print only the include tree.",
		set: func(o *options, _ string) error { o.tree = true; return nil }},
	{long: "sections", command: "parse", help: "List the library sections of the entry files, each read as in a library comparison, with their counts (with --json, write them as JSON).",
		set: func(o *options, _ string) error { o.sections = true; return nil }},
	{long: "settings", arg: "[KIND]", command: "parse", choices: []string{"options", "params", "all"},
		help: "Print the simulator options and global parameters instead of the report: options, params or all (default); with --json, write them as JSON.",
		set: func(o *options, v string) error {
			switch v {
			case "":
				o.settings = "all"
			case "options", "params", "all":
				o.settings = v
			default:
				return fmt.Errorf("invalid --settings %q (expected options, params or all)", v)
			}
			return nil
		}},
	{long: "max-settings", arg: "N", command: "parse", help: "List at most N settings per list with --settings (default 50; 0 lists them all).",
		set: func(o *options, v string) error {
			n, err := parseLimit("--max-settings", v)
			o.maxSettings = n
			return err
		}},
	{long: "library", command: "parse", help: "With --settings, also list the parameters defined in model library files.",
		set: func(o *options, _ string) error { o.library = true; return nil }},
	{long: "brief", command: "parse", help: "Print a short report whose size does not grow with the inputs.",
		set: func(o *options, _ string) error { o.brief = true; return nil }},
	{long: "node", arg: "NET", command: "trace", help: "Net to explain, by its hierarchical name (repeatable).",
		set: func(o *options, v string) error { o.nodes = append(o.nodes, v); return nil }},
	{long: "depth", arg: "N", command: "trace", help: "Stages to walk back (default 1).",
		set: func(o *options, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return fmt.Errorf("invalid --depth %q (expected a number >= 1)", v)
			}
			o.depth = n
			return nil
		}},
	{long: "max-stages", arg: "N", command: "trace", help: "Print at most N stages for each node (default 50; 0 prints them all).",
		set: func(o *options, v string) error {
			n, err := parseLimit("--max-stages", v)
			o.maxStages = n
			return err
		}},
	{long: "supply", arg: "NET", command: "trace", help: "This net is a high supply (repeatable).",
		set: func(o *options, v string) error { o.supplies = append(o.supplies, v); return nil }},
	{long: "ground", arg: "NET", command: "trace", help: "This net is a low supply (repeatable).",
		set: func(o *options, v string) error { o.grounds = append(o.grounds, v); return nil }},
	{long: "not-supply", arg: "NET", command: "trace", help: "This net is a signal, whatever its name (repeatable).",
		set: func(o *options, v string) error { o.notSupplies = append(o.notSupplies, v); return nil }},
	{long: "devices", command: "trace", help: "List the transistors of each stage with file:line, and the loads.",
		set: func(o *options, _ string) error { o.traceDevices = true; return nil }},
	{long: "top", arg: "CELL", command: "trace", help: "Top cell (default: automatic).",
		set: func(o *options, v string) error { o.top = v; return nil }},
	{long: "dialect", arg: "D", command: "parse,trace", help: "Force the dialect: auto, spice, hspice, eldo, cdl, spectre, dspf, spef.",
		set: func(o *options, v string) error { o.dialect = v; return nil }},
	{long: "dialect-a", arg: "D", command: "parse,trace,compare,interactive,estimate", help: "Force the dialect of side A (nvn parse: same as --dialect).",
		set: func(o *options, v string) error { o.dialectA = v; return nil }},
	{long: "dialect-b", arg: "D", command: "compare,interactive,estimate", help: "Force the dialect of side B.",
		set: func(o *options, v string) error { o.dialectB = v; return nil }},
	{long: "top-a", arg: "CELL", command: "compare,interactive", help: "Top cell of side A (default: automatic).",
		set: func(o *options, v string) error { o.topA = v; return nil }},
	{long: "top-b", arg: "CELL", command: "compare,interactive", help: "Top cell of side B (default: automatic).",
		set: func(o *options, v string) error { o.topB = v; return nil }},
	{long: "include-path", short: 'I', arg: "DIR", command: "parse,trace,compare,interactive,estimate", help: "Extra include search directory, for both sides (repeatable).",
		set: func(o *options, v string) error { o.includePaths = append(o.includePaths, v); return nil }},
	{long: "include-path-a", arg: "DIR", command: "parse,trace,compare,interactive,estimate", help: "Extra include search directory for side A.",
		set: func(o *options, v string) error { o.includePathsA = append(o.includePathsA, v); return nil }},
	{long: "include-path-b", arg: "DIR", command: "compare,interactive,estimate", help: "Extra include search directory for side B.",
		set: func(o *options, v string) error { o.includePathsB = append(o.includePathsB, v); return nil }},
	{long: "define", short: 'D', arg: "NAME=VALUE", command: "parse,trace,compare,interactive,estimate", help: "Override a top-level parameter, on both sides (repeatable).",
		set: func(o *options, v string) error { return addDefine(&o.defines, v) }},
	{long: "define-a", arg: "NAME=VALUE", command: "parse,trace,compare,interactive,estimate", help: "Override a top-level parameter of side A.",
		set: func(o *options, v string) error { return addDefine(&o.definesA, v) }},
	{long: "define-b", arg: "NAME=VALUE", command: "compare,interactive,estimate", help: "Override a top-level parameter of side B.",
		set: func(o *options, v string) error { return addDefine(&o.definesB, v) }},
	{long: "set", arg: "KEY=VALUE", command: "parse,trace,compare,interactive,estimate", help: "Override an option, e.g. --set netlist.scale=1e-6 or --set tolerance=1% (repeatable).",
		set: func(o *options, v string) error { o.sets = append(o.sets, v); return nil }},
	{long: "scope", arg: "QUERY", command: "compare,interactive", help: "Exclude what QUERY matches from the comparison (repeatable).",
		set: func(o *options, v string) error { o.scope = append(o.scope, v); return nil }},
	{long: "options", arg: "FILE", command: "parse,trace,compare,interactive,estimate", help: "Read options from this TOML file instead of ./nvn.toml.",
		set: func(o *options, v string) error { o.optionsFile = v; return nil }},
	{long: "waivers", arg: "FILE", command: "compare,interactive", help: "Waiver file: differences marked as expected (interactive default: ~/.local/nvn/waivers/<A>-vs-<B>.toml).",
		set: func(o *options, v string) error { o.waivers = v; return nil }},
	{long: "preset", short: 'p', arg: "NAME|FILE", command: "compare,interactive", help: "Start from a built-in or user preset, or a preset file (default: Schematic vs post-layout).",
		set: func(o *options, v string) error { o.preset = v; return nil }},
	{long: "report", arg: "FILE", command: "compare", help: "Write a self-contained HTML report to FILE.",
		set: func(o *options, v string) error { o.report = v; return nil }},
	{long: "csv", arg: "DIR", command: "compare", help: "Write devices.csv, capacitance.csv, nets.csv, subcircuits.csv and settings.csv into DIR.",
		set: func(o *options, v string) error { o.csvDir = v; return nil }},
	{long: "csv-params", arg: "LIST", command: "compare", help: "Add <param>_a and <param>_b columns to devices.csv, e.g. w,l,nf.",
		set: func(o *options, v string) error {
			for _, p := range strings.Split(v, ",") {
				if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
					o.csvParams = append(o.csvParams, p)
				}
			}
			return nil
		}},
	{long: "view", arg: "QUERY", command: "compare", help: "Export only the device rows (library mode: the library rows) QUERY matches (CSV and HTML report).",
		set: func(o *options, v string) error { o.view = v; return nil }},
	{long: "timestamps", command: "compare", help: "Record the date, file times and resources in the exports (not reproducible).",
		set: func(o *options, _ string) error { o.timestamps = true; return nil }},
	{long: "summary", command: "compare", help: "Print a text summary (default).",
		set: func(o *options, _ string) error { o.noSummary = false; return nil }},
	{long: "no-summary", command: "compare", help: "Do not print the text summary.",
		set: func(o *options, _ string) error { o.noSummary = true; return nil }},
	{long: "max-differences", arg: "N", command: "compare", help: "List at most N differences in the text summary (default 20; 0 lists them all).",
		set: func(o *options, v string) error {
			n, err := parseLimit("--max-differences", v)
			o.maxDifferences = n
			return err
		}},
	{long: "max-diagnostics", arg: "N", command: "parse,compare", help: "List at most N errors and warnings in the text summary and with --json-detail summary (default 20; 0 lists them all).",
		set: func(o *options, v string) error {
			n, err := parseLimit("--max-diagnostics", v)
			o.maxDiagnostics = n
			return err
		}},
	{long: "no-diagnostics", command: "compare", help: "Do not list the errors and warnings in the text summary (one line counts them).",
		set: func(o *options, _ string) error { o.noDiagnostics = true; return nil }},
	{long: "fail-on", arg: "WHAT", command: "compare", help: "Differences that give exit code 1: any (default; settings included), topology or never.",
		set: func(o *options, v string) error {
			if v != "any" && v != "topology" && v != "never" {
				return fmt.Errorf("invalid --fail-on %q (expected any, topology or never)", v)
			}
			o.failOn = v
			return nil
		}},
	{long: "libraries", command: "compare,interactive", help: "Compare two model libraries (compare_mode = libraries); by default the mode is chosen automatically.",
		set: func(o *options, _ string) error { o.compareMode = "libraries"; return nil }},
	{long: "netlists", command: "compare,interactive", help: "Compare two netlists, even when both sides are model libraries (compare_mode = netlists).",
		set: func(o *options, _ string) error { o.compareMode = "netlists"; return nil }},
	{long: "section", arg: "NAME", command: "compare,interactive", help: "Library mode: compare only this A section and its counterpart (repeatable).",
		set: func(o *options, v string) error { o.sectionNames = append(o.sectionNames, v); return nil }},
	{long: "section-map", arg: "A=B", command: "compare,interactive", help: "Library mode: pair A section A with B section B (repeatable; (file) names a side without sections).",
		set: func(o *options, v string) error {
			if a, b, ok := strings.Cut(v, "="); !ok || strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
				return fmt.Errorf("invalid --section-map %q (expected A=B)", v)
			}
			o.sectionMap = append(o.sectionMap, v)
			return nil
		}},
	{long: "recursive", short: 'r', command: "parse,trace,compare,interactive,estimate", help: "Scan folder paths recursively.",
		set: func(o *options, _ string) error { o.recursive = true; return nil }},
	{long: "strict", command: "parse,trace,compare", help: "Treat warnings as input errors (exit code 3).",
		set: func(o *options, _ string) error { o.strict = true; return nil }},
	{long: "keep", command: "trace", hidden: true, help: "Answer the requests of nvn mcp on standard input, keeping the netlist.",
		set: func(o *options, _ string) error { o.keep = true; return nil }},
	{long: "chunk-size", arg: "BYTES", command: "parse,trace,compare", hidden: true, help: "Nominal chunk size (tests only).",
		set: func(o *options, v string) error {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 1 {
				return fmt.Errorf("invalid chunk size %q", v)
			}
			o.chunkSize = n
			return nil
		}},
}

// parseLimit reads the value of a --max-… option: a count >= 0.
func parseLimit(name, v string) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid %s %q (expected a number >= 0; 0 means no limit)", name, v)
	}
	return n, nil
}

// defaultSettingsLimit is the number of settings per list that nvn parse
// --settings prints when --max-settings is not given.
const defaultSettingsLimit = 50

// defaultSummaryLimit is the number of differences and of diagnostics
// the text summary lists when no --max-… option is given.
const defaultSummaryLimit = 20

// summaryLimits are the list lengths of the nvn compare text summary.
type summaryLimits struct {
	differences   int // 0: no limit
	diagnostics   int // 0: no limit
	noDiagnostics bool
}

func (o *options) summaryLimits() summaryLimits {
	return summaryLimits{differences: o.maxDifferences, diagnostics: o.maxDiagnostics, noDiagnostics: o.noDiagnostics}
}

// reached reports whether a list limited to max lines (0: no limit) is
// full after shown lines.
func reached(shown, max int) bool { return max > 0 && shown == max }

func addDefine(list *[]string, v string) error {
	if n, _, ok := strings.Cut(v, "="); !ok || strings.TrimSpace(n) == "" {
		return fmt.Errorf("invalid define %q (expected NAME=VALUE)", v)
	}
	*list = append(*list, v)
	return nil
}

// validIn reports whether an option is valid with a command.
func (opt *option) validIn(cmd string) bool {
	if opt.command == "" {
		return true
	}
	for _, c := range strings.Split(opt.command, ",") {
		if c == cmd {
			return true
		}
	}
	return false
}

func init() { optionTable = append(optionTable, parseOptions...) }

// commands known to the parser. Commands of later milestones are listed so
// that they get a clear message instead of being taken as input paths.
var commands = map[string]bool{
	"version": true, "help": true, "compare": true, "parse": true, "presets": true, "query": true, "schema": true, "estimate": true, "mcp": true, "trace": true,
}

// usageError is a usage error (exit code 2) with its code
// (specs/cli/nvn-command.md#errors, REQ-CLI-026); code is CLI-E-USAGE
// when empty.
type usageError struct {
	msg  string
	code string
}

func (e usageError) Error() string { return e.msg }

// Code returns the code of the error.
func (e usageError) Code() string {
	if e.code == "" {
		return "CLI-E-USAGE"
	}
	return e.code
}

func usagef(format string, a ...any) error { return usageError{msg: fmt.Sprintf(format, a...)} }

// usageCodef is usagef with a code.
func usageCodef(code, format string, a ...any) error {
	return usageError{msg: fmt.Sprintf(format, a...), code: code}
}

// suggestOption returns " (did you mean --NAME?)" for the option closest
// to an unknown long option name, or "".
func suggestOption(name string) string {
	best, bestD := "", 3
	for _, opt := range optionTable {
		if opt.long == "" || opt.hidden {
			continue
		}
		d := editDistance(name, opt.long)
		if strings.HasPrefix(opt.long, name) && len(name) >= 3 {
			d = min(d, 1)
		}
		if d < bestD {
			best, bestD = opt.long, d
		}
	}
	if best == "" {
		return ""
	}
	return " (did you mean --" + best + "?)"
}

// editDistance is the Levenshtein distance of two short strings.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// parseArgs parses GNU-style options: "--name value", "--name=value", "-j 4",
// "-j4", "-a PATH", grouped short flags ("-vq"), options anywhere, and "--"
// to end options.
func parseArgs(args []string) (options, error) {
	o := defaultOptions()
	var operands []string
	interactiveOnly := []string{}
	type used struct {
		opt  *option
		name string
	}
	var restricted []used
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			operands = append(operands, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			operands = append(operands, arg)
			continue
		}
		takeValue := func(opt *option, inline string, hasInline bool, name string) (string, error) {
			if hasInline {
				return inline, nil
			}
			if opt.choices != nil {
				if i+1 < len(args) && slices.Contains(opt.choices, args[i+1]) {
					i++
					return args[i], nil
				}
				return "", nil
			}
			if i+1 >= len(args) {
				return "", usageCodef("CLI-E-MISSING-VALUE", "option %s needs a value (%s)", name, opt.arg)
			}
			i++
			return args[i], nil
		}
		if strings.HasPrefix(arg, "--") {
			name, inline, hasInline := strings.Cut(arg[2:], "=")
			opt := findLong(name)
			if opt == nil {
				return o, usageCodef("CLI-E-UNKNOWN-OPTION", "unknown option --%s%s", name, suggestOption(name))
			}
			v := ""
			if opt.arg != "" {
				var err error
				if v, err = takeValue(opt, inline, hasInline, "--"+name); err != nil {
					return o, err
				}
			} else if hasInline {
				return o, usagef("option --%s takes no value", name)
			}
			if err := opt.set(&o, v); err != nil {
				return o, usageError{msg: err.Error(), code: "CLI-E-VALUE"}
			}
			switch opt.command {
			case "":
			case "interactive":
				interactiveOnly = append(interactiveOnly, "--"+name)
			default:
				restricted = append(restricted, used{opt, "--" + name})
			}
			continue
		}
		// Short options, possibly grouped.
		for j := 1; j < len(arg); j++ {
			opt := findShort(arg[j])
			if opt == nil {
				return o, usageCodef("CLI-E-UNKNOWN-OPTION", "unknown option -%c", arg[j])
			}
			v := ""
			if opt.arg != "" {
				rest := arg[j+1:]
				var err error
				if v, err = takeValue(opt, rest, rest != "", "-"+string(arg[j])); err != nil {
					return o, err
				}
				j = len(arg)
			}
			if err := opt.set(&o, v); err != nil {
				return o, usageError{msg: err.Error(), code: "CLI-E-VALUE"}
			}
			if opt.command != "" && opt.command != "interactive" {
				restricted = append(restricted, used{opt, "-" + string(opt.short)})
			}
		}
	}
	o.interactiveFlags = len(interactiveOnly) > 0
	if len(operands) > 0 && commands[operands[0]] {
		o.command, o.args = operands[0], operands[1:]
	} else {
		o.args = operands
	}
	if o.command != "" && len(interactiveOnly) > 0 {
		return o, usagef("option %s is only valid in interactive mode", interactiveOnly[0])
	}
	// REQ-CLI-011: --window excludes every other way of opening the UI.
	if o.window {
		switch {
		case o.browserSet:
			return o, usagef("--window and --browser cannot be used together")
		case o.noBrowser:
			return o, usagef("--window and --no-browser cannot be used together")
		case o.noWindow:
			return o, usagef("--window and --no-window cannot be used together")
		}
	}
	mode := o.command
	if mode == "" {
		mode = "interactive" // nvn without a command
	}
	for _, u := range restricted {
		if !u.opt.validIn(mode) && !o.help {
			return o, usagef("option %s is only valid with nvn %s", u.name, strings.ReplaceAll(u.opt.command, ",", " and nvn "))
		}
	}
	return o, nil
}

func findLong(name string) *option {
	for i := range optionTable {
		if optionTable[i].long == name && name != "" {
			return &optionTable[i]
		}
	}
	return nil
}

func findShort(c byte) *option {
	for i := range optionTable {
		if optionTable[i].short == c {
			return &optionTable[i]
		}
	}
	return nil
}
