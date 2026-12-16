package cli

import (
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeRuntime writes a window runtime for version 1.0.0 whose helper is
// the shell script body. The script runs with the private environment;
// $1 is the private temporary directory.
func fakeRuntime(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "nvn-window"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "nvn-window-runtime 1\nversion 1.0.0\narch amd64\ncef 1.2.3\nchromium 4.5.6\n" +
		"file " + strconv.Itoa(len(script)) + " nvn-window\n"
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const ready = `echo '{"event":"ready","cef":"1.2.3","chromium":"4.5.6","sandbox":"namespace"}' >&3`

// windowEnv is the environment of the window tests: a display, the fake
// runtime, Firefox in PATH, and an outer environment with a secret.
func windowEnv(rt string, extra map[string]string) (map[string]string, func(*Env)) {
	vars := map[string]string{"DISPLAY": ":7", "NVN_RUNTIME": rt}
	for k, v := range extra {
		vars[k] = v
	}
	return vars, func(e *Env) {
		e.LookPath = func(name string) (string, error) {
			if name == "firefox" {
				return "/usr/bin/firefox", nil
			}
			return "", os.ErrNotExist
		}
		e.Environ = func() []string {
			return []string{"DISPLAY=:7", "HOME=/nonexistent", "SECRET=x", "DBUS_SESSION_BUS_ADDRESS=unix:path=/x", "LANG=C"}
		}
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Covers: REQ-CLI-010, REQ-CLI-015, REQ-CLI-021, REQ-CLI-023
func TestWindowOpensAndStops(t *testing.T) {
	marks := t.TempDir()
	rt := fakeRuntime(t, `read url
printf '%s\n' "$url" > "$1/../url.txt"
printf '%s\n' "$@" > "$1/../argv.txt"
env > "$1/../env.txt"
`+ready+`
cat >/dev/null
echo stdin-closed > `+marks+`/end.txt`)
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	waitFor(t, "the window line", func() bool { return strings.Contains(r.out.String(), "Opening the nvn window") })
	select {
	case argv := <-r.starts:
		t.Fatalf("a browser was started too: %v", argv)
	default:
	}
	tmp := ""
	waitFor(t, "the helper's files", func() bool {
		m, _ := filepath.Glob(filepath.Join(os.TempDir(), "*", "url.txt"))
		for _, f := range m {
			b, _ := os.ReadFile(f)
			if strings.TrimSpace(string(b)) == r.url+"&client=window" {
				tmp = filepath.Dir(f)
				return true
			}
		}
		return false
	})
	argv, _ := os.ReadFile(filepath.Join(tmp, "argv.txt"))
	envText, _ := os.ReadFile(filepath.Join(tmp, "env.txt"))
	token := r.url[strings.Index(r.url, "t=")+2:]
	if strings.Contains(string(argv), token) || strings.Contains(string(envText), token) {
		t.Errorf("the token is in the helper's argv or environment")
	}
	if strings.TrimSpace(string(argv)) != filepath.Join(tmp, "window") {
		t.Errorf("argv: %q", argv)
	}
	for _, bad := range []string{"SECRET=", "DBUS_SESSION_BUS_ADDRESS=", "NVN_RUNTIME="} {
		if strings.Contains(string(envText), bad) {
			t.Errorf("the helper's environment has %s", bad)
		}
	}
	if !strings.Contains(string(envText), "HOME="+filepath.Join(tmp, "window", "home")) {
		t.Errorf("HOME is not private:\n%s", envText)
	}
	r.sig <- syscall.SIGTERM
	if c := r.wait(t); c != ExitInterrupted {
		t.Errorf("exit %d", c)
	}
	if b, _ := os.ReadFile(filepath.Join(marks, "end.txt")); strings.TrimSpace(string(b)) != "stdin-closed" {
		t.Errorf("the helper's stdin was not closed")
	}
	// REQ-CLI-023: the private temporary directory is gone.
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("the private temporary directory is still there: %v", err)
	}
}

// Covers: REQ-CLI-020
func TestWindowClosedStopsNvn(t *testing.T) {
	rt := fakeRuntime(t, "read url\n"+ready+"\nsleep 0.3\necho '{\"event\":\"closed\"}' >&3")
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	if c := r.wait(t); c != ExitOK {
		t.Errorf("exit %d: %s", c, r.out.String())
	}
	if !strings.Contains(r.out.String(), "The nvn window was closed.") {
		t.Errorf("output:\n%s", r.out.String())
	}
}

// Covers: REQ-CLI-020 (a non-zero exit after the last window closed is
// not a crash; nvn still stops)
func TestWindowClosedThenExitNonZero(t *testing.T) {
	rt := fakeRuntime(t, "read url\n"+ready+"\nsleep 0.3\necho '{\"event\":\"closed\"}' >&3\nexit 3")
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	if c := r.wait(t); c != ExitOK {
		t.Errorf("exit %d: %s", c, r.out.String())
	}
	if out := r.out.String(); strings.Contains(out, "unexpectedly") || !strings.Contains(out, "The nvn window was closed.") {
		t.Errorf("output:\n%s", out)
	}
}

// Covers: REQ-CLI-020 (the closed event alone: nvn waits for the helper's
// exit at most 5 s)
func TestWindowClosedHelperStaysUp(t *testing.T) {
	rt := fakeRuntime(t, "read url\n"+ready+"\necho '{\"event\":\"closed\"}' >&3\ncat >/dev/null")
	vars, mod := windowEnv(rt, nil)
	start := time.Now()
	r := startInteractive(t, nil, vars, mod)
	var c int
	select {
	case c = <-r.code:
	case <-time.After(12 * time.Second):
		t.Fatal("nvn did not stop")
	}
	if c != ExitOK {
		t.Errorf("exit %d: %s", c, r.out.String())
	}
	if d := time.Since(start); d < 4500*time.Millisecond || d > 10*time.Second {
		t.Errorf("stopped after %s, want about 5 s", d)
	}
}

// Covers: REQ-CLI-019 (the reason for no sandbox reaches the user)
func TestWindowSandboxOffNote(t *testing.T) {
	rt := fakeRuntime(t, `read url
echo '{"event":"ready","cef":"1.2.3","chromium":"4.5.6","sandbox":"off","reason":"user namespaces restricted by AppArmor"}' >&3
cat >/dev/null`)
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	waitFor(t, "the window line", func() bool { return strings.Contains(r.out.String(), "Opening the nvn window") })
	if !strings.Contains(r.out.String(), "without Chromium's sandbox (user namespaces restricted by AppArmor)") {
		t.Errorf("output:\n%s", r.out.String())
	}
	r.sig <- syscall.SIGTERM
	r.wait(t)
}

// Covers: REQ-CLI-021 (a helper that dies at start-up leaves no process
// of its group behind)
func TestWindowEarlyExitSweepsGroup(t *testing.T) {
	marks := t.TempDir()
	rt := fakeRuntime(t, `read url
sh -c 'trap "" TERM; echo $$ > `+marks+`/child.txt; while :; do sleep 0.1; done' &
while [ ! -s `+marks+`/child.txt ]; do sleep 0.05; done
exit 1`)
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	waitFor(t, "the fallback", func() bool { return strings.Contains(r.out.String(), "Window unavailable") })
	b, _ := os.ReadFile(filepath.Join(marks, "child.txt"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 {
		t.Fatalf("no child pid")
	}
	waitFor(t, "the child's end", func() bool { return syscall.Kill(pid, 0) != nil })
	r.sig <- syscall.SIGTERM
	r.wait(t)
}

// Covers: REQ-CLI-012
func TestWindowFallsBackToFirefox(t *testing.T) {
	for name, c := range map[string]struct {
		body   string
		vars   map[string]string
		reason string
	}{
		"unavailable": {"read url\necho '{\"event\":\"unavailable\",\"reason\":\"the window engine cannot open display :7: no\"}' >&3\nexit 10", nil,
			"the window engine cannot open display :7: no"},
		"failed": {"read url\necho '{\"event\":\"failed\",\"reason\":\"cannot load x: HTTP status 401\"}' >&3\ncat >/dev/null", nil,
			"cannot load x: HTTP status 401"},
		"silent exit": {"echo 'error while loading shared libraries: libcef.so' >&2\nexit 127", nil,
			"cannot start the window helper: exit status 127: error while loading shared libraries: libcef.so"},
		"timeout": {"read url\nsleep 5", map[string]string{"NVN_WINDOW_TIMEOUT": "300ms"},
			"the window did not open within 300ms; see NVN_WINDOW_TIMEOUT"},
	} {
		t.Run(name, func(t *testing.T) {
			vars, mod := windowEnv(fakeRuntime(t, c.body), c.vars)
			r := startInteractive(t, nil, vars, mod)
			select {
			case argv := <-r.starts:
				if argv[0] != "firefox" {
					t.Errorf("started %v", argv)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("no browser started:\n%s", r.out.String())
			}
			want := "Window unavailable: " + c.reason + "; opening Firefox."
			if !strings.Contains(r.out.String(), want) {
				t.Errorf("want %q in:\n%s", want, r.out.String())
			}
			r.sig <- syscall.SIGTERM
			r.wait(t)
		})
	}
}

// Covers: REQ-CLI-012, REQ-CLI-017 (the window only on 127.0.0.1 or ::1)
func TestWindowOtherAddressFallsBack(t *testing.T) {
	marks := t.TempDir()
	vars, mod := windowEnv(fakeRuntime(t, "touch "+marks+"/started\nread url\n"+ready+"\ncat >/dev/null"), nil)
	r := startInteractive(t, []string{"--host", "127.0.0.2"}, vars, mod)
	select {
	case <-r.starts:
	case <-time.After(5 * time.Second):
		t.Fatalf("no browser started:\n%s", r.out.String())
	}
	if want := "Window unavailable: " + windowHostReason + "; opening Firefox."; !strings.Contains(r.out.String(), want) {
		t.Errorf("want %q in:\n%s", want, r.out.String())
	}
	if _, err := os.Stat(filepath.Join(marks, "started")); err == nil {
		t.Errorf("the helper was started")
	}
	r.sig <- syscall.SIGTERM
	r.wait(t)
}

// Covers: REQ-CLI-011, REQ-CLI-012
func TestWindowModes(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")

	// always: the reason and the URL, no browser.
	vars, mod := windowEnv(missing, map[string]string{"NVN_BROWSER": "chromium"})
	r := startInteractive(t, []string{"--window"}, vars, mod)
	waitFor(t, "the reason", func() bool { return strings.Contains(r.out.String(), "Use --no-window") })
	if !strings.Contains(r.out.String(), "The nvn window cannot open: no window runtime in NVN_RUNTIME="+missing) {
		t.Errorf("output:\n%s", r.out.String())
	}
	select {
	case argv := <-r.starts:
		t.Errorf("a browser was started: %v", argv)
	case <-time.After(200 * time.Millisecond):
	}
	r.sig <- syscall.SIGTERM
	r.wait(t)

	// never (config key, NVN_WINDOW, --no-window) and --browser/NVN_BROWSER in
	// auto: Firefox or the browser asked for, no warning.
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("version = 1\nwindow = \"never\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args  []string
		extra map[string]string
		want  string
	}{
		{[]string{"--no-window"}, nil, "firefox"},
		{nil, map[string]string{"NVN_WINDOW": "never"}, "firefox"},
		{[]string{"--config", cfg}, nil, "firefox"},
		{[]string{"--browser", "chromium"}, nil, "chromium"},
		{nil, map[string]string{"NVN_BROWSER": "chromium"}, "chromium"},
	} {
		vars, mod := windowEnv(missing, c.extra)
		r := startInteractive(t, c.args, vars, mod)
		select {
		case argv := <-r.starts:
			if argv[0] != c.want {
				t.Errorf("%v %v: started %v", c.args, c.extra, argv)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%v %v: no browser started", c.args, c.extra)
		}
		if strings.Contains(r.out.String(), "Window unavailable") {
			t.Errorf("%v %v: the window was tried:\n%s", c.args, c.extra, r.out.String())
		}
		r.sig <- syscall.SIGTERM
		r.wait(t)
	}
}

// Covers: REQ-CLI-011
func TestWindowUsageErrors(t *testing.T) {
	for _, c := range []struct {
		args []string
		vars map[string]string
		want string
	}{
		{[]string{"--window", "--browser", "x"}, nil, "--window and --browser"},
		{[]string{"--window", "--no-browser"}, nil, "--window and --no-browser"},
		{[]string{"--window", "--no-window"}, nil, "--window and --no-window"},
		{[]string{"compare", "--window", "a", "b"}, nil, "only valid in interactive mode"},
		{[]string{"compare", "--no-window", "a", "b"}, nil, "only valid in interactive mode"},
		{nil, map[string]string{"NVN_WINDOW": "sometimes"}, "invalid NVN_WINDOW"},
		{nil, map[string]string{"NVN_WINDOW_TIMEOUT": "soon"}, "invalid NVN_WINDOW_TIMEOUT"},
	} {
		e, _, errb := env(c.args, c.vars)
		if code := Main(e); code != ExitUsage || !strings.Contains(errb.String(), c.want) {
			t.Errorf("%v %v: exit %d, %q", c.args, c.vars, code, errb.String())
		}
	}
}

// Covers: REQ-CLI-021
func TestWindowStopKillsAStubbornHelper(t *testing.T) {
	rt := fakeRuntime(t, `trap '' TERM
read url
echo $$ > "$1/../pid.txt"
`+ready+`
while :; do sleep 0.1; done`)
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	waitFor(t, "the window line", func() bool { return strings.Contains(r.out.String(), "Opening the nvn window") })
	start := time.Now()
	r.sig <- syscall.SIGTERM
	r.wait(t)
	if d := time.Since(start); d < 2500*time.Millisecond || d > 4500*time.Millisecond {
		t.Errorf("stopped in %s, want about 3 s (SIGKILL)", d)
	}
}

// Covers: REQ-CLI-021 (a crash after ready is reported, nvn keeps running)
func TestWindowCrashAfterReady(t *testing.T) {
	rt := fakeRuntime(t, "read url\n"+ready+"\necho 'FATAL: renderer went away'\nsleep 0.2\nkill -SEGV $$")
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	waitFor(t, "the warning", func() bool {
		return strings.Contains(r.out.String(), "The nvn window closed unexpectedly (signal SIGSEGV). The session is still running: open "+r.url)
	})
	waitFor(t, "the log tail", func() bool { return strings.Contains(r.out.String(), "  FATAL: renderer went away") })
	r.sig <- syscall.SIGTERM
	r.wait(t)
}

// Covers: REQ-CLI-020 (another tab keeps nvn running)
func TestWindowClosedWithAnotherTab(t *testing.T) {
	rt := fakeRuntime(t, "read url\n"+ready+"\nsleep 0.5\necho '{\"event\":\"closed\"}' >&3")
	vars, mod := windowEnv(rt, nil)
	r := startInteractive(t, nil, vars, mod)
	u, _ := neturl.Parse(r.url)
	req, _ := http.NewRequest(http.MethodGet, "http://"+u.Host+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+u.Query().Get("t"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	waitFor(t, "the closed line", func() bool {
		return strings.Contains(r.out.String(), "The nvn window was closed; another tab is still connected.")
	})
	select {
	case c := <-r.code:
		t.Fatalf("nvn stopped (%d) with another tab connected", c)
	case <-time.After(300 * time.Millisecond):
	}
	r.sig <- syscall.SIGTERM
	r.wait(t)
}
