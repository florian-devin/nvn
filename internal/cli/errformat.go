package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/ir"
)

// errorFormat returns the error format asked for by --error-format or
// NVN_ERROR_FORMAT (REQ-CLI-026): "json" or "text". The arguments are
// scanned before they are parsed, so that a usage error is written in
// that format too.
func errorFormat(env Env) string {
	f := env.Getenv("NVN_ERROR_FORMAT")
	for i, a := range env.Args {
		if a == "--" {
			break
		}
		if v, ok := strings.CutPrefix(a, "--error-format="); ok {
			f = v
		} else if a == "--error-format" && i+1 < len(env.Args) {
			f = env.Args[i+1]
		}
	}
	if f == "json" {
		return "json"
	}
	return "text"
}

// jsonErrors turns the lines nvn writes on standard error into one JSON
// object per line: {"severity", "code", "message", "location"}. Lines
// are "nvn: [warning: ]MESSAGE [CODE]", "Warning: MESSAGE" or
// diagnostics "file:line:col: severity: MESSAGE [CODE]"; JSON lines pass
// through, and other lines (the start-up report, the "Run 'nvn help'"
// hint) are dropped. A line is written once it is complete.
type jsonErrors struct {
	mu  sync.Mutex
	w   io.Writer
	buf []byte
}

var (
	codeRe = regexp.MustCompile(`\s*\[([A-Z]+-[EWI]-[A-Z0-9-]+)\]$`)
	// bannerRe matches the start-up banner of the reports ("nvn 1.5.0",
	// "  CPU     8 workers…"), written on standard error when standard
	// output is not a terminal.
	bannerRe = regexp.MustCompile(`^(nvn \d\S*|  (CPU|Memory) .*)$`)
	diagRe   = regexp.MustCompile(`^(\S+:\d+:\d+|-): (error|warning|info): (.*)$`)
)

type jsonError struct {
	Severity string `json:"severity"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message"`
	Location string `json:"location,omitempty"`
	Hint     string `json:"hint,omitempty"`
}

func (j *jsonErrors) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.buf = append(j.buf, p...)
	for {
		i := bytes.IndexByte(j.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := string(j.buf[:i])
		j.buf = j.buf[i+1:]
		if err := j.line(line); err != nil {
			return len(p), err
		}
	}
}

func (j *jsonErrors) line(line string) error {
	line = strings.TrimRight(line, " \r")
	if line == "" || strings.HasPrefix(line, "Run 'nvn help") || bannerRe.MatchString(line) {
		// Hints and the start-up banner are for people.
		return nil
	}
	if strings.HasPrefix(line, "{") {
		// Already JSON (--progress json).
		_, err := io.WriteString(j.w, line+"\n")
		return err
	}
	e := jsonError{Severity: "info"}
	rest := strings.TrimSpace(line)
	if w, ok := strings.CutPrefix(rest, "Warning: "); ok {
		rest = "nvn: warning: " + w
	}
	nvnLine := strings.HasPrefix(rest, "nvn: ")
	switch m := diagRe.FindStringSubmatch(strings.TrimPrefix(rest, "nvn: ")); {
	case m != nil:
		e.Location, e.Severity, rest = m[1], m[2], m[3]
		if e.Location == "-" {
			e.Location = ""
		}
	case nvnLine:
		// "nvn: MESSAGE": an error, unless it says it is a warning.
		e.Severity, rest = "error", strings.TrimPrefix(rest, "nvn: ")
		if r, ok := strings.CutPrefix(rest, "warning: "); ok {
			e.Severity, rest = "warning", r
		}
	default:
		if lvl, msg, ok := slogLine(rest); ok {
			e.Severity, rest = lvl, msg
		}
		// Any other line (a note such as "Using options from
		// ./nvn.toml") is information.
	}
	if m := codeRe.FindStringSubmatchIndex(rest); m != nil {
		e.Code = rest[m[2]:m[3]]
		e.Hint = ir.Hints[e.Code]
		rest = rest[:m[0]]
	}
	e.Message = rest
	enc := json.NewEncoder(j.w)
	enc.SetEscapeHTML(false)
	return enc.Encode(e)
}

// slogLine reads a log line of the text handler of log/slog
// ("time=… level=WARN msg=… k=v"): its severity and the rest after the
// time and level.
func slogLine(line string) (severity, msg string, ok bool) {
	if !strings.HasPrefix(line, "time=") {
		return "", "", false
	}
	_, after, found := strings.Cut(line, " level=")
	if !found {
		return "", "", false
	}
	level, rest, _ := strings.Cut(after, " ")
	switch level {
	case "ERROR":
		severity = "error"
	case "WARN":
		severity = "warning"
	case "DEBUG":
		severity = "debug"
	default:
		severity = "info"
	}
	return severity, rest, true
}

// flush writes a last line without newline.
func (j *jsonErrors) flush() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.buf) > 0 {
		_ = j.line(string(j.buf))
		j.buf = nil
	}
}
