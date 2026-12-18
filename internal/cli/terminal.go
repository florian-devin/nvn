package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/florian-devin/nvn/internal/resources"
)

// term writes the start-up report. Colour is used only on a terminal and
// never when NO_COLOR is set.
type term struct {
	w     io.Writer
	color bool
	// hw receives the version, CPU and memory lines that open a report:
	// standard output on a terminal, standard error otherwise, so that a
	// script or an AI agent reading standard output gets the data alone
	// (REQ-CLI-027).
	hw io.Writer
}

func newTerm(env Env) term {
	color := false
	if f, ok := env.Stdout.(*os.File); ok && env.Getenv("NO_COLOR") == "" && env.Getenv("TERM") != "dumb" {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			color = true
		}
	}
	hw := env.Stderr
	if color || isTerminal(env.Stdout) {
		hw = env.Stdout
	}
	return term{w: env.Stdout, color: color, hw: hw}
}

// isTerminal reports whether w is a terminal.
func isTerminal(w any) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// header prints the version, CPU and memory lines of a report on hw.
func (t term) header(version string, a resources.Allocation) {
	h := t
	if t.hw != nil {
		h.w = t.hw
	}
	h.line(h.style("1", "nvn "+version))
	h.field("CPU", a.CPULine())
	h.field("Memory", a.MemoryLine())
}

func (t term) style(code, s string) string {
	if !t.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (t term) line(s string) { fmt.Fprintln(t.w, s) }

func (t term) warn(s string) { fmt.Fprintln(t.w, t.style("33", "Warning: ")+s) }

func (t term) field(label, value string) {
	fmt.Fprintf(t.w, "  %s %s\n", t.style("2", fmt.Sprintf("%-7s", label)), value)
}

// banner prints the report of specs/cli/nvn-command.md#interactive-mode.
func (t term) banner(version string, a resources.Allocation, pathsA, pathsB []string, url string) {
	fmt.Fprintln(t.w, t.style("1", "nvn "+version))
	t.field("CPU", a.CPULine())
	t.field("Memory", a.MemoryLine())
	t.field("A", sideSummary(pathsA))
	t.field("B", sideSummary(pathsB))
	t.field("UI", t.style("1", url))
	for _, n := range a.Notes {
		msg := fmt.Sprintf("%s [%s]", n.Message, n.Code)
		if n.Severity == resources.SeverityWarning || n.Severity == resources.SeverityError {
			t.warn(msg)
		} else {
			t.line("Note: " + msg)
		}
	}
}

func sideSummary(paths []string) string {
	switch len(paths) {
	case 0:
		return "(none)"
	case 1:
		return filepath.Base(paths[0])
	}
	return fmt.Sprintf("%s (+%d more)", filepath.Base(paths[0]), len(paths)-1)
}
