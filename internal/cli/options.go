package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// option describes one command-line option. Help text, completion scripts
// and the man page are meant to be generated from this table.
type option struct {
	long    string // without "--"
	short   byte   // 0 when none
	arg     string // metavariable; "" for a flag without value
	help    string
	set     func(o *options, v string) error
	command string // "" = all modes; "interactive" = interactive only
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
	browser     string
	browserSet  bool
	port        int
	host        string
	allowRemote bool
	idleTimeout time.Duration
	help        bool
	version     bool
}

func defaultOptions() options {
	return options{logLevel: "warn", host: "127.0.0.1", idleTimeout: 15 * time.Minute}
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
	{long: "log-file", arg: "FILE", help: "Also write logs to FILE.",
		set: func(o *options, v string) error { o.logFile = v; return nil }},
	{long: "no-browser", command: "interactive", help: "Do not open a browser; print the URL.",
		set: func(o *options, _ string) error { o.noBrowser = true; return nil }},
	{long: "browser", arg: "CMD", command: "interactive", help: "Browser command; %u is replaced by the URL.",
		set: func(o *options, v string) error { o.browser, o.browserSet = v, true; return nil }},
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
			o.idleTimeout = d
			return nil
		}},
}

// commands known to the parser. Commands of later milestones are listed so
// that they get a clear message instead of being taken as input paths.
var commands = map[string]bool{
	"version": true, "help": true, "compare": true, "parse": true, "presets": true,
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return usageError{fmt.Sprintf(format, a...)} }

// parseArgs parses GNU-style options: "--name value", "--name=value", "-j 4",
// "-j4", "-a PATH", grouped short flags ("-vq"), options anywhere, and "--"
// to end options.
func parseArgs(args []string) (options, error) {
	o := defaultOptions()
	var operands []string
	interactiveOnly := []string{}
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
			if i+1 >= len(args) {
				return "", usagef("option %s needs a value (%s)", name, opt.arg)
			}
			i++
			return args[i], nil
		}
		if strings.HasPrefix(arg, "--") {
			name, inline, hasInline := strings.Cut(arg[2:], "=")
			opt := findLong(name)
			if opt == nil {
				return o, usagef("unknown option --%s", name)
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
				return o, usageError{err.Error()}
			}
			if opt.command == "interactive" {
				interactiveOnly = append(interactiveOnly, "--"+name)
			}
			continue
		}
		// Short options, possibly grouped.
		for j := 1; j < len(arg); j++ {
			opt := findShort(arg[j])
			if opt == nil {
				return o, usagef("unknown option -%c", arg[j])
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
				return o, usageError{err.Error()}
			}
		}
	}
	if len(operands) > 0 && commands[operands[0]] {
		o.command, o.args = operands[0], operands[1:]
	} else {
		o.args = operands
	}
	if o.command != "" && len(interactiveOnly) > 0 {
		return o, usagef("option %s is only valid in interactive mode", interactiveOnly[0])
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
