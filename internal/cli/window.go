package cli

import (
	"bufio"
	"errors"
	"fmt"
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
	exited chan error // receives the exit error once, then is closed
	ready  window.Message
	log    string // the helper's stdout and stderr
}

// startWindow checks the runtime, starts the helper with the launch URL on
// stdin and waits for its first message. It returns a *window.Unavailable
// with the reason when the window cannot be used (REQ-CLI-012). A signal
// received while waiting stops the helper and is returned as sig.
func startWindow(env Env, url, tmp string, timeout time.Duration, signals <-chan os.Signal) (h *helper, sig os.Signal, err error) {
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
		select {
		case exitErr := <-h.exited:
			return nil, nil, h.exitReason(exitErr)
		case <-time.After(2 * time.Second):
			h.stop()
			return nil, nil, &window.Unavailable{Reason: "cannot start the window helper: " + err.Error()}
		}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case m, ok := <-h.events:
		switch {
		case ok && m.Event == window.EventReady:
			h.ready = m
			return h, nil, nil
		case ok && (m.Event == window.EventUnavailable || m.Event == window.EventFailed):
			h.stop()
			return nil, nil, &window.Unavailable{Reason: m.Reason}
		case ok:
			h.stop()
			return nil, nil, &window.Unavailable{Reason: "the window helper reported " + m.Event + " before it was ready"}
		}
		// The event pipe closed: the helper exited without a message.
		err := <-h.exited
		return nil, nil, h.exitReason(err)
	case err := <-h.exited:
		return nil, nil, h.exitReason(err)
	case <-timer.C:
		h.stop()
		return nil, nil, &window.Unavailable{Reason: fmt.Sprintf("the window did not open within %s; see NVN_WINDOW_TIMEOUT", durationText(timeout))}
	case s := <-signals:
		h.stop()
		return nil, s, nil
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
	h := &helper{cmd: cmd, stdin: inW, events: make(chan window.Message, 8), exited: make(chan error, 1), log: logPath}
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
	go func() { h.exited <- cmd.Wait(); close(h.exited) }()
	return h, nil
}

// exitReason is the reason after an early exit: the helper's own
// "unavailable" or "failed" message when it wrote one before exiting
// (the exit can be seen before the message is read), else the exit.
func (h *helper) exitReason(err error) *window.Unavailable {
	timeout := time.After(time.Second)
	for {
		select {
		case m, ok := <-h.events:
			if !ok {
				return &window.Unavailable{Reason: "cannot start the window helper: " + h.exitText(err)}
			}
			if (m.Event == window.EventUnavailable || m.Event == window.EventFailed) && m.Reason != "" {
				return &window.Unavailable{Reason: m.Reason}
			}
		case <-timeout:
			return &window.Unavailable{Reason: "cannot start the window helper: " + h.exitText(err)}
		}
	}
}

// exitText describes an early exit, with the first line of the helper's
// output (the dynamic loader's error, for example).
func (h *helper) exitText(err error) string {
	text := "exited"
	if err != nil {
		text = describeExit(err)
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
// sub-process outlives nvn.
func (h *helper) stop() {
	h.closeStdin()
	pgid := h.cmd.Process.Pid
	alive := func() bool { return syscall.Kill(-pgid, 0) == nil }
	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) && alive() {
		time.Sleep(20 * time.Millisecond)
	}
	if alive() {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && alive() {
			time.Sleep(20 * time.Millisecond)
		}
		if alive() {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}
	// Reap the helper (its exit status goes to exited, read or not).
	for range h.exited {
	}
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
