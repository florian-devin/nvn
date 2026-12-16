package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/florian-devin/nvn/internal/window"
)

// windowSettings resolves the window mode (REQ-CLI-011) and the start-up
// timeout (REQ-CLI-012): options, then NVN_WINDOW and NVN_WINDOW_TIMEOUT,
// then the user config, then the defaults.
func windowSettings(o options, getenv func(string) string, cfgMode string, cfgTimeout *time.Duration) (window.Mode, time.Duration, error) {
	mode := window.Auto
	switch {
	case o.window:
		mode = window.Always
	case o.noWindow:
		mode = window.Never
	case strings.TrimSpace(getenv("NVN_WINDOW")) != "":
		m, err := window.ParseMode(getenv("NVN_WINDOW"))
		if err != nil {
			return "", 0, usagef("invalid NVN_WINDOW: %v", err)
		}
		mode = m
	case cfgMode != "":
		mode = window.Mode(cfgMode)
	}
	timeout := window.DefaultTimeout
	if cfgTimeout != nil {
		timeout = *cfgTimeout
	}
	if v := strings.TrimSpace(getenv("NVN_WINDOW_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return "", 0, usagef("invalid NVN_WINDOW_TIMEOUT %q (expected a duration such as 30s)", v)
		}
		timeout = d
	}
	return mode, timeout, nil
}

// helper is a running window helper (specs/cli/embedded-window.md#protocol-between-nvn-and-the-helper).
type helper struct {
	cmd    *exec.Cmd
	stdin  *os.File // nvn's end of the helper's stdin; nil once closed
	events chan window.Message
	done   chan struct{} // closed once the helper has exited and been reaped
	err    error         // the helper's exit error, set before done is closed
	swept  bool          // its process group was emptied: never signal it again
	ready  window.Message
	log    string // the helper's stdout and stderr
}

// startWindow checks the runtime, starts the helper with the launch URL on
// stdin and waits for its first message. It returns a *window.Unavailable
// with the reason when the window cannot be used (REQ-CLI-012). A signal
// received while waiting stops the helper and is returned as sig.
func startWindow(env Env, url, tmp string, timeout time.Duration, signals <-chan os.Signal) (h *helper, sig os.Signal, err error) {
	// The helper resolves no host but the session's own (REQ-CLI-017), and
	// only on these two addresses.
	if !strings.HasPrefix(url, "http://127.0.0.1:") && !strings.HasPrefix(url, "http://[::1]:") {
		return nil, nil, &window.Unavailable{Reason: windowHostReason}
	}
	exe, _ := env.Executable()
	dir, err := window.Find(env.Getenv("NVN_RUNTIME"), exe)
	if err != nil {
		return nil, nil, err
	}
	if _, err := window.Check(dir, env.Version); err != nil {
		return nil, nil, err
	}
	priv := filepath.Join(tmp, "window")
	if err := os.MkdirAll(priv, 0o700); err != nil {
		return nil, nil, &window.Unavailable{Reason: "cannot start the window helper: " + err.Error()}
	}
	envv, err := window.Env(env.Environ(), priv, dir, func(p string) bool { _, err := os.Stat(p); return err == nil })
	if err != nil {
		return nil, nil, &window.Unavailable{Reason: "cannot start the window helper: " + err.Error()}
	}
	h, err = spawnHelper(filepath.Join(dir, window.Helper), priv, envv, filepath.Join(tmp, "window.log"))
	if err != nil {
		return nil, nil, &window.Unavailable{Reason: "cannot start the window helper: " + unwrapPathError(err).Error()}
	}
	// REQ-CLI-015: the URL, with its token, only on stdin.
	if _, err := h.stdin.WriteString(url + "\n"); err != nil {
		// The helper is already gone (the dynamic loader failed, for
		// example): its exit says why better than the broken pipe.
		if h.waitDone(2 * time.Second) {
			return nil, nil, h.exitReason()
		}
		h.stop()
		return nil, nil, &window.Unavailable{Reason: "cannot start the window helper: " + err.Error()}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	events := h.events
	for {
		select {
		case m, ok := <-events:
			switch {
			case !ok:
				// The event pipe closed: wait for the exit below.
				events = nil
			case m.Event == window.EventReady:
				h.ready = m
				return h, nil, nil
			case m.Event == window.EventUnavailable || m.Event == window.EventFailed:
				h.stop()
				return nil, nil, &window.Unavailable{Reason: m.Reason}
			default:
				h.stop()
				return nil, nil, &window.Unavailable{Reason: "the window helper reported " + m.Event + " before it was ready"}
			}
		case <-h.done:
			return nil, nil, h.exitReason()
		case <-timer.C:
			h.stop()
			return nil, nil, &window.Unavailable{Reason: fmt.Sprintf("the window did not open within %s; see NVN_WINDOW_TIMEOUT", durationText(timeout))}
		case s := <-signals:
			h.stop()
			return nil, s, nil
		}
	}
}

// spawnHelper starts the helper in its own process group, with stdin and
// file descriptor 3 as pipes and stdout and stderr in logPath.
func spawnHelper(path, priv string, envv []string, logPath string) (*helper, error) {
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer logFile.Close()
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	evR, evW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	cmd := &exec.Cmd{
		Path:        path,
		Args:        []string{path, priv},
		Env:         envv,
		Dir:         priv,
		Stdin:       inR,
		Stdout:      logFile,
		Stderr:      logFile,
		ExtraFiles:  []*os.File{evW},
		SysProcAttr: &syscall.SysProcAttr{Setpgid: true},
	}
	err = cmd.Start()
	inR.Close()
	evW.Close()
	if err != nil {
		inW.Close()
		evR.Close()
		return nil, err
	}
	h := &helper{cmd: cmd, stdin: inW, events: make(chan window.Message, 8), done: make(chan struct{}), log: logPath}
	go func() {
		defer close(h.events)
		defer evR.Close()
		sc := bufio.NewScanner(evR)
		for sc.Scan() {
			m, err := window.ParseMessage(sc.Bytes())
			if err != nil {
				continue // Chromium noise is on stdout, not here; ignore a bad line
			}
			h.events <- m
		}
	}()
	go func() { h.err = cmd.Wait(); close(h.done) }()
	return h, nil
}

// exitReason is the reason after an early exit: the helper's own
// "unavailable" or "failed" message when it wrote one before exiting
// (the exit can be seen before the message is read), else the exit.
// What is left of its process group is killed.
func (h *helper) exitReason() *window.Unavailable {
	h.stop()
	timeout := time.After(time.Second)
	for {
		select {
		case m, ok := <-h.events:
			if !ok {
				return &window.Unavailable{Reason: "cannot start the window helper: " + h.exitText()}
			}
			if (m.Event == window.EventUnavailable || m.Event == window.EventFailed) && m.Reason != "" {
				return &window.Unavailable{Reason: m.Reason}
			}
		case <-timeout:
			return &window.Unavailable{Reason: "cannot start the window helper: " + h.exitText()}
		}
	}
}

// exitText describes an early exit, with the first line of the helper's
// output (the dynamic loader's error, for example).
func (h *helper) exitText() string {
	text := "exited"
	if h.err != nil {
		text = describeExit(h.err)
	}
	if head := strings.TrimSpace(firstLine(readHead(h.log, 2048))); head != "" {
		text += ": " + head
	}
	return text
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// closeStdin asks the helper to close its windows and exit at once.
func (h *helper) closeStdin() {
	if h.stdin != nil {
		h.stdin.Close()
		h.stdin = nil
	}
}

// stop is REQ-CLI-021: stdin closed, SIGTERM to the process group after
// 1 s, SIGKILL after 3 s, so that neither the helper nor a CEF
// sub-process outlives nvn. It is safe to call more than once, and after
// the helper has exited.
func (h *helper) stop() {
	h.closeStdin()
	pgid := h.cmd.Process.Pid
	if !h.waitDone(1 * time.Second) {
		// The helper has not been reaped, so its pid is still the group's.
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		if !h.waitDone(2 * time.Second) {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			<-h.done
		}
	}
	h.sweep()
}

// waitDone waits up to d for the helper to exit.
func (h *helper) waitDone(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-h.done:
		return true
	case <-t.C:
		return false
	}
}

// sweep kills what is left of the helper's process group once the helper
// has exited: CEF sub-processes get 1 s to follow it, then SIGKILL. The
// group id cannot be reused while a member is alive; once the group is
// seen empty it is never signalled again, so a later process that gets
// the same pid is never hit.
func (h *helper) sweep() {
	if h.swept {
		return
	}
	<-h.done
	pgid := h.cmd.Process.Pid
	alive := func() bool { return syscall.Kill(-pgid, 0) == nil }
	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) && alive() {
		time.Sleep(20 * time.Millisecond)
	}
	if alive() {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	h.swept = true
}

// logTail is the end of the helper's output, at most n lines, for a crash
// report: window.log is deleted with the private temporary directory.
func (h *helper) logTail(n int) []string {
	f, err := os.Open(h.log)
	if err != nil {
		return nil
	}
	defer f.Close()
	const max = 16 << 10
	if st, err := f.Stat(); err == nil && st.Size() > max {
		_, _ = f.Seek(st.Size()-max, io.SeekStart)
	}
	data, _ := io.ReadAll(io.LimitReader(f, max))
	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimRight(l, " \r\t"); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// windowHostReason is the fallback reason when nvn listens elsewhere than
// 127.0.0.1 or ::1 (--host 127.0.0.2, --allow-remote).
const windowHostReason = "the window opens only an nvn listening on 127.0.0.1 or ::1 (see --host)"

// windowExitWait bounds the wait for the helper's exit after its last
// window closed (REQ-CLI-020).
const windowExitWait = 5 * time.Second

// drainClosed reads the events the helper wrote before it exited and
// reports whether one of them is "closed": a non-zero exit after the last
// window closed is not a crash.
func drainClosed(events <-chan window.Message) bool {
	if events == nil {
		return false
	}
	timeout := time.After(500 * time.Millisecond)
	for {
		select {
		case m, ok := <-events:
			if !ok {
				return false
			}
			if m.Event == window.EventClosed {
				return true
			}
		case <-timeout:
			return false
		}
	}
}

// sandboxNote is the terminal line when the window runs without the
// renderer sandbox (REQ-CLI-019).
func sandboxNote(reason string) string {
	if reason == "" {
		reason = "unknown reason"
	}
	return "Note: the nvn window runs without Chromium's sandbox (" + reason + "); see the troubleshooting guide."
}

// durationText writes 15s as "15 s".
func durationText(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return d.String()
}

// windowExit describes how the helper ended after it was ready: "" for a
// clean exit.
func windowExit(err error) string {
	if err == nil {
		return ""
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
			return "signal " + signalName(st.Signal())
		}
		return fmt.Sprintf("exit code %d", ee.ExitCode())
	}
	return err.Error()
}

func signalName(s syscall.Signal) string {
	switch s {
	case syscall.SIGSEGV:
		return "SIGSEGV"
	case syscall.SIGABRT:
		return "SIGABRT"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGBUS:
		return "SIGBUS"
	case syscall.SIGTRAP:
		return "SIGTRAP"
	}
	return s.String()
}
