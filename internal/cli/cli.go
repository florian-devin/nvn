// Package cli implements the nvn command line (specs/cli/nvn-command.md).
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/resources"
)

// Exit codes (REQ-CLI-007).
const (
	ExitOK          = 0
	ExitDifferences = 1
	ExitUsage       = 2
	ExitInput       = 3
	ExitInternal    = 4
	ExitInterrupted = 130
)

// Env is everything the command needs from the process environment, so that
// tests can run it in isolation. Zero fields get the real implementation.
type Env struct {
	Args    []string
	Version string
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
	// Stdin is read by nvn mcp; nil reads nothing.
	Stdin io.Reader

	// Signals delivers SIGINT/SIGTERM; nil subscribes to the real signals.
	Signals <-chan os.Signal
	// Host is used for resource detection; nil means the real system.
	Host *resources.Host
	// LookPath finds a program in PATH.
	LookPath func(string) (string, error)
	// StartBrowser starts the browser detached (see startDetached).
	StartBrowser func(argv []string, stderrPath string) (<-chan error, error)
	// Hostname names this host in the SSH hint.
	Hostname func() (string, error)
	// OnListen is called with the session URL once the server listens.
	OnListen func(url string)
	// Cwd is the directory where ./nvn.toml is looked for; "" is the
	// process working directory.
	Cwd string
	// NoApply skips changing GOMAXPROCS and the GC limit (tests).
	NoApply bool
	// Executable is the path of the nvn executable (the window runtime is
	// looked up next to it); Environ the environment the window helper's
	// private environment is made from.
	Executable func() (string, error)
	Environ    func() []string

	// traceIdle is how long nvn mcp keeps an unused netlist (0:
	// defaultTraceIdle; tests).
	traceIdle time.Duration
	// kept is the netlist of nvn trace --keep.
	kept *keptNetlist
}

func (e *Env) defaults() {
	if e.Stdout == nil {
		e.Stdout = io.Discard
	}
	if e.Stderr == nil {
		e.Stderr = io.Discard
	}
	if e.Getenv == nil {
		e.Getenv = func(string) string { return "" }
	}
	if e.Stdin == nil {
		e.Stdin = strings.NewReader("")
	}
	if e.LookPath == nil {
		e.LookPath = exec.LookPath
	}
	if e.Executable == nil {
		e.Executable = os.Executable
	}
	if e.Environ == nil {
		e.Environ = os.Environ
	}
	if e.StartBrowser == nil {
		e.StartBrowser = startDetached
	}
	if e.Cwd == "" {
		e.Cwd, _ = os.Getwd()
	}
	if e.Hostname == nil {
		e.Hostname = os.Hostname
	}
}

// Main runs the command and returns the process exit code.
func Main(env Env) (code int) {
	env.defaults()
	if errorFormat(env) == "json" {
		je := &jsonErrors{w: env.Stderr}
		env.Stderr = je
		defer je.flush()
	}
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(env.Stderr, "nvn: internal error: %v\n", r)
			code = ExitInternal
		}
	}()

	o, err := parseArgs(env.Args)
	if err != nil {
		return usageFail(env, err)
	}
	switch {
	case o.version:
		return printVersion(env, o)
	case o.help:
		return printHelp(env, append([]string{o.command}, o.args...))
	}
	switch o.command {
	case "":
		return runInteractive(env, o)
	case "version":
		if len(o.args) > 0 {
			return usageFail(env, usagef("version takes no argument"))
		}
		return printVersion(env, o)
	case "help":
		return printHelp(env, o.args)
	case "parse":
		return runParse(env, o)
	case "trace":
		return runTrace(env, o)
	case "compare":
		return runCompare(env, o)
	case "presets":
		return runPresets(env, o)
	case "query":
		return runQuery(env, o)
	case "schema":
		return runSchema(env, o)
	case "estimate":
		return runEstimate(env, o)
	case "mcp":
		return runMCP(env, o)
	default:
		fmt.Fprintf(env.Stderr, "nvn: the %s command is not available yet in nvn %s (see specs/roadmap.md)\n", o.command, env.Version)
		return ExitUsage
	}
}

// printVersion prints "nvn VERSION", or {"version": VERSION} with
// --format json.
func printVersion(env Env, o options) int {
	if o.qFormat == "json" {
		writeJSONLine(env.Stdout, map[string]string{"version": env.Version})
		return ExitOK
	}
	fmt.Fprintf(env.Stdout, "nvn %s\n", env.Version)
	return ExitOK
}

func usageFail(env Env, err error) int {
	var ue usageError
	if errors.As(err, &ue) {
		msg := ue.msg
		if !codeRe.MatchString(msg) {
			msg += " [" + ue.Code() + "]"
		}
		fmt.Fprintf(env.Stderr, "nvn: %s\nRun 'nvn help' for usage.\n", msg)
		return ExitUsage
	}
	fmt.Fprintf(env.Stderr, "nvn: %v\n", err)
	return ExitInternal
}

func printHelp(env Env, topic []string) int {
	t, arg := "", ""
	for i, s := range topic {
		if s != "" {
			t = s
			if i+1 < len(topic) {
				arg = topic[i+1]
			}
			break
		}
	}
	switch t {
	case "fields":
		return printQueryHelp(env.Stdout, arg)
	case "codes":
		return printCodesHelp(env.Stdout, arg)
	case "agents":
		return printAgentsHelp(env, arg)
	case "", "help":
		fmt.Fprint(env.Stdout, usageText())
	case "resources":
		fmt.Fprint(env.Stdout, resourcesHelp)
	case "version":
		fmt.Fprint(env.Stdout, "Usage: nvn version\n\nPrint the version of nvn.\n")
	case "parse":
		fmt.Fprint(env.Stdout, parseUsage())
	case "trace":
		fmt.Fprint(env.Stdout, traceUsage())
	case "compare":
		fmt.Fprint(env.Stdout, compareUsage())
	case "presets":
		fmt.Fprint(env.Stdout, presetsUsage)
	case "query":
		fmt.Fprint(env.Stdout, queryUsage())
	case "estimate":
		fmt.Fprint(env.Stdout, estimateUsage())
	case "mcp":
		fmt.Fprint(env.Stdout, mcpUsage)
	default:
		return usageFail(env, usagef("no help for %q", t))
	}
	return ExitOK
}

const presetsUsage = `Usage: nvn presets [list | show NAME]

  list        list the built-in presets and the user presets
              (~/.config/nvn/presets/*.toml); the default is marked
  show NAME   print a preset with every comparison option it sets, as a
              preset file (NAME may also be a preset file path)
`

func usageText() string {
	var b strings.Builder
	b.WriteString(`Usage:
  nvn [OPTIONS] [A [B]]       start the user interface in Firefox
  nvn compare [OPTIONS] A B   compare two netlists and write the result
  nvn parse [OPTIONS] PATH... parse one netlist and print what was read
  nvn query [OPTIONS] RESULT [VIEW [QUERY]]  read rows of a saved result
  nvn trace [OPTIONS] PATH... --node NET  find what drives a net
  nvn estimate [OPTIONS] A [B]  cores, memory and LSF line for a job
  nvn mcp                     serve nvn to an AI agent (MCP over stdio)
  nvn presets [list | show NAME]  list presets, or print one as TOML
  nvn version                 print the version
  nvn schema                  print the JSON Schema of the result of --json
  nvn help [TOPIC]            print this help, or a topic: a command,
                              resources (CPU and memory), fields [VIEW]
                              (query language), codes [PREFIX] (error codes),
                              agents (instructions for AI agents)

A and B are the netlists to compare (a file or a folder each).
`)
	b.WriteString("AI agents: read 'nvn help agents'" + skillPathNote() + ".\n")
	b.WriteString(`
Options:
`)
	for _, opt := range optionTable {
		if opt.command != "" || opt.hidden {
			continue
		}
		b.WriteString(formatOption(opt))
	}
	b.WriteString("\nInteractive options:\n")
	for _, opt := range optionTable {
		if opt.validIn("interactive") && opt.command != "" {
			b.WriteString(formatOption(opt))
		}
	}
	b.WriteString(`
Environment:
  NVN_INCLUDE_PATH   colon-separated extra include directories (nvn parse)
  NVN_BROWSER        browser command (default: firefox, then firefox-esr, then xdg-open)
  NVN_JOBS           default for --jobs
  NVN_MEMORY_LIMIT   default for --memory-limit
  XDG_CONFIG_HOME    base of the config directory (default ~/.config)
  NO_COLOR           disable coloured output

Configuration: ~/.config/nvn/config.toml, user presets in
~/.config/nvn/presets/, project options in ./nvn.toml (or --options).

Run 'nvn help compare' and 'nvn help parse' for the options of these commands.

Exit codes: 0 success, 1 differences found (nvn compare), 2 usage error,
3 input error, 4 internal error, 130 interrupted.
`)
	return b.String()
}

func formatOption(opt option) string {
	var names []string
	if opt.short != 0 {
		names = append(names, "-"+string(opt.short))
	}
	if opt.long != "" {
		names = append(names, "--"+opt.long)
	}
	spec := strings.Join(names, ", ")
	if opt.arg != "" {
		spec += " " + opt.arg
	}
	if len(spec) < 24 {
		return fmt.Sprintf("  %-24s %s\n", spec, opt.help)
	}
	return fmt.Sprintf("  %s\n  %-24s %s\n", spec, "", opt.help)
}

const resourcesHelp = `How nvn chooses its CPU and memory

nvn uses every CPU core allocated to the job, and no more:

  workers = -j N, NVN_JOBS                         when given and > 0
          = min(CPU affinity, cgroup CPU quota, scheduler slots on this host)

Scheduler slots come from LSF (LSB_MCPU_HOSTS, LSB_DJOB_HOSTFILE, LSB_HOSTS,
LSB_DJOB_NUMPROC, LSB_MAX_NUM_PROCESSORS), and on a best-effort basis from
Slurm, Grid Engine and PBS. nvn is a single process: when an LSF job spans
several hosts, only the slots on this host are used.

The memory limit is --memory-limit or NVN_MEMORY_LIMIT when given, otherwise
the smallest of the cgroup memory limit, RLIMIT_AS, RLIMIT_RSS and physical
memory. nvn keeps its heap below 90 % of it.

Examples with LSF:

  # Small netlists: one core (plain bsub gives one slot)
  bsub -Is nvn schematic.cdl layout.cdl

  # Large netlists: 64 cores and 500 GB on a single host
  bsub -Is -n 64 -R "span[hosts=1] rusage[mem=500G]" nvn schematic.cdl pex/

Firefox is opened on the execution host with the display the job inherited.
Without a display, nvn prints the URL and an SSH port-forwarding command.
`
