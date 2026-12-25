package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
)

// The man page and the completion scripts are generated from optionTable,
// like the help (specs/cli/nvn-command.md#help-completion-and-man-page);
// tools/gendocs writes them for the release archive.

// subcommands are the sub-subcommands, and the help topics.
var (
	subcommands = []string{"compare", "parse", "presets", "query", "trace", "estimate", "mcp", "schema", "version", "help"}
	helpTopics  = []string{"compare", "parse", "presets", "query", "trace", "estimate", "mcp", "version", "resources", "fields", "codes", "agents"}
	dialects    = []string{"auto", "spice", "hspice", "eldo", "cdl", "spectre", "dspf", "spef"}
)

// argValues returns the fixed values of an option argument, nil when the
// value is free.
func argValues(opt option) []string {
	switch opt.arg {
	case "D":
		return dialects
	case "LEVEL":
		return []string{"error", "warn", "info", "debug"}
	case "WHAT":
		return []string{"any", "topology", "never"}
	case "FORMAT":
		return []string{"text", "json"}
	case "DETAIL":
		return []string{"summary", "differences", "all"}
	}
	return nil
}

// argIsFile reports whether an option argument is a path.
func argIsFile(opt option) bool {
	switch opt.arg {
	case "FILE", "PATH", "NAME|FILE":
		return true
	}
	return false
}

func argIsDir(opt option) bool { return opt.arg == "DIR" }

func visible() []option {
	var out []option
	for _, o := range optionTable {
		if !o.hidden {
			out = append(out, o)
		}
	}
	return out
}

// spellings returns the option's names: "-j", "--jobs".
func spellings(o option) []string {
	var s []string
	if o.short != 0 {
		s = append(s, "-"+string(o.short))
	}
	if o.long != "" {
		s = append(s, "--"+o.long)
	}
	return s
}

// roff escapes text for a man page.
func roff(s string) string {
	s = strings.ReplaceAll(s, `\`, `\e`)
	s = strings.ReplaceAll(s, "-", `\-`)
	if strings.HasPrefix(s, ".") || strings.HasPrefix(s, "'") {
		s = `\&` + s
	}
	return s
}

// ManPage returns the nvn(1) man page.
func ManPage(version, date string) string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	p(`.TH NVN 1 "%s" "nvn %s" "User Commands"`, date, roff(version))
	p(".SH NAME")
	p(`nvn \- compare two SPICE netlists`)
	p(".SH SYNOPSIS")
	for _, l := range []string{
		`\fBnvn\fR [\fIOPTIONS\fR] [\fIA\fR [\fIB\fR]]`,
		`\fBnvn compare\fR [\fIOPTIONS\fR] \fIA\fR \fIB\fR`,
		`\fBnvn parse\fR [\fIOPTIONS\fR] \fIPATH\fR...`,
		`\fBnvn trace\fR [\fIOPTIONS\fR] \fIPATH\fR... \fB\-\-node\fR \fINET\fR`,
		`\fBnvn presets\fR [\fBlist\fR | \fBshow\fR \fINAME\fR]`,
		`\fBnvn version\fR`,
		`\fBnvn help\fR [\fICOMMAND\fR | \fBresources\fR]`,
	} {
		p(l)
		p(".br")
	}
	p(".SH DESCRIPTION")
	p(`\fBnvn\fR compares two netlists \(em typically a schematic netlist and its post\-layout extraction \(em and shows the differences in Firefox. It reads the SPICE, HSPICE, Eldo, CDL, Spectre and DSPF dialects and SPEF parasitics, pairs devices and nets by connectivity, and reports missing and extra devices, connection differences, parameter differences beyond a tolerance, and parasitic capacitance per net pair.`)
	p(".PP")
	p(`\fIA\fR and \fIB\fR are each a file or a folder. nvn never uses the network: the interface is served on 127.0.0.1 behind a secret token, and every asset, including the user guide (\fB/docs\fR), is part of the executable.`)
	p(".SH COMMANDS")
	for _, c := range [][2]string{
		{"(none)", "Start the interface: load A and B, print the session URL and open it in Firefox. Runs until Ctrl+C, Quit in the interface, or the idle timeout."},
		{"compare", "Compare A with B without a browser, print a summary and write reports (batch mode)."},
		{"parse", "Read the netlist of one side and print its files, dialects, include tree, subcircuits, device counts and diagnostics."},
		{"presets", "List the built-in and user presets, or print one with every option it sets."},
		{"query", "Read paged rows of a result written by nvn compare --json (devices, nets, caps, subckts, settings, library, diagnostics), filtered by a query, without comparing again."},
		{"trace", "Find what drives a net of one netlist: the gate and its inputs, the pass gates and their controls, or other devices, and walk back stage by stage."},
		{"estimate", "Estimate the cores, memory and read time of a job on A [and B] from file sizes and sampled heads, without parsing, and print an LSF job line."},
		{"mcp", "Serve nvn to an AI agent: a Model Context Protocol server on standard input and output, with the tools compare, query, parse, trace, estimate and help, each run in a child nvn process."},
		{"schema", "Print the JSON Schema of the result document written by nvn compare --json."},
		{"version", "Print the version."},
		{"help", "Print the usage of nvn or of a command; help resources explains how CPU cores and memory are chosen."},
	} {
		p(".TP")
		p(`\fB%s\fR`, c[0])
		p("%s", roff(c[1]))
	}
	section := func(title string, keep func(option) bool) {
		p(".SH %s", title)
		for _, o := range visible() {
			if !keep(o) {
				continue
			}
			var names []string
			for _, s := range spellings(o) {
				names = append(names, `\fB`+roff(s)+`\fR`)
			}
			head := strings.Join(names, ", ")
			if o.arg != "" {
				head += ` \fI` + roff(o.arg) + `\fR`
			}
			p(".TP")
			p("%s", head)
			p("%s", roff(o.help))
		}
	}
	section("OPTIONS", func(o option) bool { return o.command == "" })
	section("INTERACTIVE OPTIONS", func(o option) bool { return o.command == "interactive" })
	section("NETLIST AND COMPARISON OPTIONS", func(o option) bool {
		return o.command != "" && o.command != "interactive" && (o.validIn("interactive") || o.validIn("compare") && o.validIn("parse"))
	})
	section("COMPARE OPTIONS", func(o option) bool { return o.command == "compare" })
	section("PARSE OPTIONS", func(o option) bool { return o.command == "parse" || o.command == "parse,trace" })
	section("TRACE OPTIONS", func(o option) bool { return o.command == "trace" })
	section("QUERY, ESTIMATE, PRESETS AND VERSION OPTIONS", func(o option) bool { return o.validIn("query") && !o.validIn("compare") })
	p(".PP")
	p("%s", roff("Comparison options for --set KEY=VALUE: "+strings.Join(compare.Keys(), ", ")+"."))
	p(".PP")
	p("%s", roff("Built-in presets: "+strings.Join(compare.Presets, ", ")+"."))
	p(".SH ENVIRONMENT")
	for _, e := range [][2]string{
		{"NVN_BROWSER", "Browser command, used before the nvn window in auto mode (default: the nvn window, then firefox, then firefox-esr, then xdg-open)."},
		{"NVN_INCLUDE_PATH", "Colon-separated extra include directories, searched after -I."},
		{"NVN_JOBS", "Default for --jobs."},
		{"NVN_MEMORY_LIMIT", "Default for --memory-limit."},
		{"NVN_RUNTIME", "Directory of the window runtime, when it is not next to nvn (../libexec/nvn/ or nvn-runtime/)."},
		{"NVN_WINDOW", "auto (default), always or never: whether the UI opens in the nvn window."},
		{"NVN_WINDOW_DEVTOOLS", "1: allow the developer tools in the nvn window."},
		{"NVN_WINDOW_GPU", "1: let the nvn window use the GPU (software rendering by default)."},
		{"NVN_WINDOW_TIMEOUT", "Start-up timeout of the nvn window (default 15s)."},
		{"LSB_JOBID, LSB_MCPU_HOSTS, LSB_DJOB_HOSTFILE, LSB_HOSTS", "Read to find the cores LSF allocated on this host."},
		{"XDG_CONFIG_HOME", "Base of the config directory (default ~/.config)."},
		{"XDG_STATE_HOME", "Base of the state directory (default ~/.local/state)."},
		{"NO_COLOR", "Disable coloured terminal output."},
	} {
		p(".TP")
		p(`\fB%s\fR`, roff(e[0]))
		p("%s", roff(e[1]))
	}
	p(".SH FILES")
	for _, f := range [][2]string{
		{"$XDG_CONFIG_HOME/nvn/config.toml", "User configuration: defaults, include paths, saved filters (default ~/.config/nvn/config.toml)."},
		{"$XDG_CONFIG_HOME/nvn/presets/*.toml", "User presets."},
		{"./nvn.toml", "Project options, read when present (or --options FILE)."},
		{"$XDG_STATE_HOME/nvn/state.toml", "Recent paths and the last preset (default ~/.local/state/nvn/state.toml)."},
		{"~/.local/nvn/waivers/", "Default waiver files of the interface."},
	} {
		p(".TP")
		p(`\fI%s\fR`, roff(f[0]))
		p("%s", roff(f[1]))
	}
	p(".SH EXIT STATUS")
	for _, e := range [][2]string{
		{"0", "Success; nvn compare: no unwaived difference selected by --fail-on."},
		{"1", "nvn compare: differences found."},
		{"2", "Usage error."},
		{"3", "Input error (file not found, fatal parse error, --strict warning)."},
		{"4", "Internal error."},
		{"130", "Interrupted."},
	} {
		p(".TP")
		p(`\fB%s\fR`, e[0])
		p("%s", roff(e[1]))
	}
	p(".SH EXAMPLES")
	for _, e := range [][2]string{
		{"Open the interface on a schematic and its extraction:", "nvn schematic.cir layout_pex.dspf"},
		{"Batch comparison with waivers and an HTML report:", `nvn compare sch.cdl pex.dspf --waivers waivers.toml --report report.html`},
		{"Inside an LSF job with 64 cores on one host:", `bsub -Is -n 64 -R "span[hosts=1]" nvn schematic.cdl pex/`},
		{"Check include paths and dialect detection:", "nvn parse --tree top.sp"},
	} {
		p(".PP")
		p("%s", roff(e[0]))
		p(".PP")
		p(".RS 4")
		p(`\fB%s\fR`, roff(e[1]))
		p(".RE")
	}
	p(".SH SEE ALSO")
	p(`The user guide, served by nvn at \fB/docs\fR (the \fIDocs\fR link of the interface), and \fBnvn help resources\fR.`)
	return b.String()
}

// Completion returns the completion script of a shell: bash, zsh or tcsh.
func Completion(shell string) (string, error) {
	switch shell {
	case "bash":
		return "# bash completion for nvn (generated by tools/gendocs)\n" + bashFunction(), nil
	case "zsh":
		return "#compdef nvn\n# zsh completion for nvn (generated by tools/gendocs): the bash function,\n" +
			"# loaded through bashcompinit.\nautoload -U +X bashcompinit && bashcompinit\n" + bashFunction(), nil
	case "tcsh":
		return tcshScript(), nil
	}
	return "", fmt.Errorf("unknown shell %q (expected bash, zsh or tcsh)", shell)
}

func bashFunction() string {
	var b strings.Builder
	optsFor := func(mode string) string {
		var s []string
		for _, o := range visible() {
			if o.validIn(mode) {
				s = append(s, spellings(o)...)
			}
		}
		return strings.Join(s, " ")
	}
	var files, dirs []string
	values := map[string][]string{}
	for _, o := range visible() {
		for _, s := range spellings(o) {
			switch {
			case argIsFile(o):
				files = append(files, s)
			case argIsDir(o):
				dirs = append(dirs, s)
			case argValues(o) != nil:
				values[strings.Join(argValues(o), " ")] = append(values[strings.Join(argValues(o), " ")], s)
			case o.arg != "":
				values[""] = append(values[""], s)
			}
		}
	}
	b.WriteString(`_nvn() {
    local cur prev cmd i
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    cmd=""
    for ((i = 1; i < COMP_CWORD; i++)); do
        case "${COMP_WORDS[i]}" in
        ` + strings.Join(subcommands, "|") + `) cmd="${COMP_WORDS[i]}"; break ;;
        esac
    done
    case "$prev" in
`)
	fmt.Fprintf(&b, "    %s)\n        COMPREPLY=($(compgen -f -- \"$cur\")); return ;;\n", strings.Join(files, "|"))
	fmt.Fprintf(&b, "    %s)\n        COMPREPLY=($(compgen -d -- \"$cur\")); return ;;\n", strings.Join(dirs, "|"))
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "" {
			fmt.Fprintf(&b, "    %s)\n        COMPREPLY=(); return ;;\n", strings.Join(values[k], "|"))
			continue
		}
		fmt.Fprintf(&b, "    %s)\n        COMPREPLY=($(compgen -W \"%s\" -- \"$cur\")); return ;;\n", strings.Join(values[k], "|"), k)
	}
	fmt.Fprintf(&b, `    esac
    case "$cmd" in
    compare) opts="%s" ;;
    parse) opts="%s" ;;
    trace) opts="%s" ;;
    query) opts="%s" ;;
    estimate) opts="%s" ;;
    presets)
        COMPREPLY=($(compgen -W "list show" -- "$cur")); return ;;
    help)
        COMPREPLY=($(compgen -W "%s" -- "$cur")); return ;;
    version) return ;;
    *) opts="%s" ;;
    esac
    if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "$opts" -- "$cur"))
    elif [[ -z "$cmd" ]]; then
        COMPREPLY=($(compgen -W "%s" -- "$cur") $(compgen -f -- "$cur"))
    else
        COMPREPLY=($(compgen -f -- "$cur"))
    fi
}
complete -o filenames -F _nvn nvn
`, optsFor("compare"), optsFor("parse"), optsFor("trace"), optsFor("query"), optsFor("estimate"), strings.Join(helpTopics, " "), optsFor("interactive"), strings.Join(subcommands, " "))
	return b.String()
}

func tcshScript() string {
	var b strings.Builder
	b.WriteString("# tcsh completion for nvn (generated by tools/gendocs)\n# Usage: source nvn.tcsh\n")
	var longs []string
	var rules []string
	for _, o := range visible() {
		if o.long != "" {
			longs = append(longs, o.long)
		}
		for _, s := range spellings(o) {
			switch {
			case argIsFile(o):
				rules = append(rules, fmt.Sprintf("'n/%s/f/'", s))
			case argIsDir(o):
				rules = append(rules, fmt.Sprintf("'n/%s/d/'", s))
			case argValues(o) != nil:
				rules = append(rules, fmt.Sprintf("'n/%s/(%s)/'", s, strings.Join(argValues(o), " ")))
			}
		}
	}
	sort.Strings(longs)
	// The first argument is a netlist path or a sub-command, and tcsh
	// offers one list per position: paths are completed there, like every
	// operand (sub-commands are short to type).
	fmt.Fprintf(&b, "complete nvn \\\n    'n/help/(%s)/' \\\n    'n/presets/(list show)/' \\\n",
		strings.Join(helpTopics, " "))
	for _, r := range rules {
		fmt.Fprintf(&b, "    %s \\\n", r)
	}
	fmt.Fprintf(&b, "    'c/--/(%s)/' \\\n    'n/*/f/'\n", strings.Join(longs, " "))
	return b.String()
}
