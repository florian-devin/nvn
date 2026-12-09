package cli

import (
	"encoding/json"

	"bytes"
	"errors"
	"github.com/florian-devin/nvn/internal/server/api"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/resources"
)

// syncBuffer is a goroutine-safe bytes.Buffer.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func fakeHost(t *testing.T) *resources.Host {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "proc"), 0o755)
	os.WriteFile(filepath.Join(root, "proc/meminfo"), []byte("MemTotal: 16777216 kB\n"), 0o644)
	return &resources.Host{
		Root: root,
		Getenv: func(k string) string {
			return map[string]string{"LSB_JOBID": "812345", "LSB_MCPU_HOSTS": "cmp042 16"}[k]
		},
		Hostname: func() (string, error) { return "cmp042", nil },
		Affinity: func() (int, error) { return 64, nil },
		Rlimit:   func(int) (uint64, error) { return resources.Unlimited, nil },
	}
}

func env(args []string, vars map[string]string) (Env, *syncBuffer, *syncBuffer) {
	out, errb := &syncBuffer{}, &syncBuffer{}
	return Env{
		Args: args, Version: "1.0.0", Stdout: out, Stderr: errb,
		Getenv:   func(k string) string { return vars[k] },
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		NoApply:  true,
	}, out, errb
}

// Covers: REQ-CLI-007
func TestExitCodes(t *testing.T) {
	cases := []struct {
		args []string
		code int
	}{
		{[]string{"version"}, ExitOK},
		{[]string{"--version"}, ExitOK},
		{[]string{"help"}, ExitOK},
		{[]string{"--help"}, ExitOK},
		{[]string{"help", "resources"}, ExitOK},
		{[]string{"--bogus"}, ExitUsage},
		{[]string{"-j", "x"}, ExitUsage},
		{[]string{"-j"}, ExitUsage},
		{[]string{"--port", "70000"}, ExitUsage},
		{[]string{"--idle-timeout", "soon"}, ExitUsage},
		{[]string{"--memory-limit", "lots"}, ExitUsage},
		{[]string{"a", "b", "c"}, ExitUsage},
		{[]string{"--host", "0.0.0.0"}, ExitUsage},
		{[]string{"--host", "example.com", "--allow-remote"}, ExitUsage},
		{[]string{"compare", "/does/not/a", "/does/not/b"}, ExitInput},
		{[]string{"compare", "a"}, ExitUsage},
		{[]string{"compare", "a", "b", "c"}, ExitUsage},
		{[]string{"compare", "--set", "tolerance=lots", "a", "b"}, ExitUsage},
		{[]string{"compare", "--tree", "a", "b"}, ExitUsage},
		{[]string{"parse", "--top-a", "x", "a"}, ExitUsage},
		{[]string{"presets", "show"}, ExitUsage},
		{[]string{"presets", "show", "nope"}, ExitUsage},
		{[]string{"version", "--no-browser"}, ExitUsage},
		{[]string{"help", "nothing"}, ExitUsage},
		{[]string{"/does/not/exist.cir"}, ExitInput},
		{[]string{"-b", "/does/not/exist.scs"}, ExitInput},
	}
	for _, c := range cases {
		e, _, _ := env(c.args, nil)
		if got := Main(e); got != c.code {
			t.Errorf("nvn %s: exit %d, want %d", strings.Join(c.args, " "), got, c.code)
		}
	}
}

func TestVersionAndHelp(t *testing.T) {
	e, out, _ := env([]string{"version"}, nil)
	Main(e)
	if out.String() != "nvn 1.0.0\n" {
		t.Errorf("version: %q", out.String())
	}
	e, out, _ = env([]string{"help"}, nil)
	Main(e)
	for _, want := range []string{"Usage:", "--jobs N", "--no-browser", "NVN_BROWSER", "Exit codes"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help lacks %q", want)
		}
	}
	e, out, _ = env([]string{"help", "resources"}, nil)
	Main(e)
	if !strings.Contains(out.String(), `bsub -Is -n 64 -R "span[hosts=1] rusage[mem=500G]"`) {
		t.Errorf("help resources: %s", out.String())
	}
}

func TestParseArgsForms(t *testing.T) {
	o, err := parseArgs([]string{"-a", "top.cir", "-aextra.inc", "--jobs=8", "-vb", "pex/", "A.cir", "--no-browser", "--idle-timeout", "0", "--", "-weird"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(o.a, []string{"top.cir", "extra.inc"}) || !reflect.DeepEqual(o.b, []string{"pex/"}) {
		t.Errorf("a=%v b=%v", o.a, o.b)
	}
	if o.jobs != 8 || !o.jobsSet || o.logLevel != "info" || !o.noBrowser || o.idleTimeout != 0 {
		t.Errorf("options %+v", o)
	}
	if !reflect.DeepEqual(o.args, []string{"A.cir", "-weird"}) || o.command != "" {
		t.Errorf("args %v command %q", o.args, o.command)
	}
	if o, _ := parseArgs([]string{"-j4"}); o.jobs != 4 {
		t.Errorf("-j4: %d", o.jobs)
	}
	if _, err := parseArgs([]string{"--no-browser=yes"}); err == nil {
		t.Error("--no-browser=yes accepted")
	}
	// Comparison options are valid in interactive mode (nvn without a
	// command), not with nvn parse.
	if _, err := parseArgs([]string{"--set", "tolerance=1%", "--preset", "Exact", "a", "b"}); err != nil {
		t.Errorf("interactive --set: %v", err)
	}
	if _, err := parseArgs([]string{"parse", "--preset", "Exact", "a"}); err == nil {
		t.Error("nvn parse --preset accepted")
	}
}

func TestSplitWords(t *testing.T) {
	cases := map[string][]string{
		`firefox --new-tab`:                    {"firefox", "--new-tab"},
		`firefox --no-remote -P nvn %u`:        {"firefox", "--no-remote", "-P", "nvn", "%u"},
		`"/opt/my browser/ff" -P 'my profile'`: {"/opt/my browser/ff", "-P", "my profile"},
		`ff "a \"q\" \$x" b\ c`:                {"ff", `a "q" $x`, "b c"},
		`  spaced   out  `:                     {"spaced", "out"},
		`ff ''`:                                {"ff", ""},
		`ff $(rm -rf ~) ; echo pwned`:          {"ff", "$(rm", "-rf", "~)", ";", "echo", "pwned"},
	}
	for in, want := range cases {
		got, err := splitWords(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("splitWords(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`ff 'open`, `ff "open`, `ff \`} {
		if _, err := splitWords(bad); err == nil {
			t.Errorf("splitWords(%q) should fail", bad)
		}
	}
}

// Covers: REQ-CLI-003
func TestChooseBrowser(t *testing.T) {
	look := func(have ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			for _, h := range have {
				if h == n {
					return "/usr/bin/" + n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	envWith := func(v string) func(string) string {
		return func(k string) string {
			if k == "NVN_BROWSER" {
				return v
			}
			return ""
		}
	}
	cases := []struct {
		flag    string
		flagSet bool
		envVar  string
		have    []string
		want    []string
		warn    bool
	}{
		{"chromium %u --x", true, "nv", []string{"firefox"}, []string{"chromium", "%u", "--x"}, false},
		{"", false, "my-ff -P nvn", []string{"firefox"}, []string{"my-ff", "-P", "nvn"}, false},
		{"", false, "", []string{"firefox", "firefox-esr", "xdg-open"}, []string{"firefox", "--new-tab"}, false},
		{"", false, "", []string{"firefox-esr", "xdg-open"}, []string{"firefox-esr", "--new-tab"}, false},
		{"", false, "", []string{"xdg-open"}, []string{"xdg-open"}, true},
		{"", false, "", nil, nil, false},
	}
	for _, c := range cases {
		got, err := chooseBrowser(c.flag, c.flagSet, envWith(c.envVar), look(c.have...))
		if err != nil || !reflect.DeepEqual(got.argv, c.want) || (got.warning != "") != c.warn {
			t.Errorf("%+v: got %+v, %v", c, got, err)
		}
	}
	if got := browserArgv([]string{"ff", "%u", "--x"}, "U"); !reflect.DeepEqual(got, []string{"ff", "U", "--x"}) {
		t.Errorf("replace: %v", got)
	}
	if got := browserArgv([]string{"firefox", "--new-tab"}, "U"); !reflect.DeepEqual(got, []string{"firefox", "--new-tab", "U"}) {
		t.Errorf("append: %v", got)
	}
}

func TestResolveResources(t *testing.T) {
	e, _, _ := env(nil, map[string]string{"NVN_JOBS": "6", "NVN_MEMORY_LIMIT": "64G"})
	ro, err := resolveResources(e, defaultOptions(), nil)
	if err != nil || ro.Jobs.Value != 6 || ro.Jobs.Label != "NVN_JOBS=6" || ro.MemoryLimit.Value != 64<<30 {
		t.Fatalf("%+v %v", ro, err)
	}
	o := defaultOptions()
	o.jobs, o.jobsSet, o.memoryLimit = 3, true, "auto"
	ro, err = resolveResources(e, o, nil)
	if err != nil || ro.Jobs.Label != "-j 3" || ro.MemoryLimit.Value != 0 {
		t.Fatalf("%+v %v", ro, err)
	}
	e, _, _ = env(nil, map[string]string{"NVN_JOBS": "many"})
	if _, err := resolveResources(e, defaultOptions(), nil); err == nil {
		t.Fatal("NVN_JOBS=many accepted")
	}
}

// interactive starts nvn in the background and returns its URL.
type running struct {
	url    string
	out    *syncBuffer
	code   chan int
	sig    chan os.Signal
	starts chan []string
}

func startInteractive(t *testing.T, args []string, vars map[string]string, mod func(*Env)) *running {
	t.Helper()
	e, out, _ := env(args, vars)
	r := &running{out: out, code: make(chan int, 1), sig: make(chan os.Signal, 1), starts: make(chan []string, 1)}
	urls := make(chan string, 1)
	e.Signals = r.sig
	e.Host = fakeHost(t)
	e.OnListen = func(u string) { urls <- u }
	e.StartBrowser = func(argv []string, _ string) (<-chan error, error) {
		r.starts <- argv
		return make(chan error), nil
	}
	if mod != nil {
		mod(&e)
	}
	go func() { r.code <- Main(e) }()
	select {
	case r.url = <-urls:
	case c := <-r.code:
		t.Fatalf("exited early with %d: %s", c, out.String())
	case <-time.After(5 * time.Second):
		t.Fatal("server did not start")
	}
	return r
}

func (r *running) wait(t *testing.T) int {
	t.Helper()
	select {
	case c := <-r.code:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("nvn did not stop")
		return -1
	}
}

// Covers: REQ-CLI-001, REQ-GEN-010, REQ-GEN-036, REQ-CLI-005, REQ-CLI-007
func TestInteractiveQuit(t *testing.T) {
	r := startInteractive(t, []string{"--no-browser"}, nil, nil)
	if !strings.HasPrefix(r.url, "http://127.0.0.1:") || !strings.Contains(r.url, "/?t=") {
		t.Fatalf("url %q", r.url)
	}
	// The URL is handed over before the last line is printed: wait for it.
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(r.out.String(), "Press Ctrl+C to stop.") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	out := r.out.String()
	for _, want := range []string{
		"nvn 1.0.0\n",
		"  CPU     16 workers (LSF job 812345: 16 slots on cmp042)\n",
		"  Memory  limit 16 GiB (physical memory)\n",
		"  UI      " + r.url + "\n",
		"Open the URL above in Firefox. Press Ctrl+C to stop.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	base := strings.SplitN(r.url, "/?t=", 2)
	token := base[1]
	// The session endpoint answers with the bearer token.
	req, _ := http.NewRequest(http.MethodGet, base[0]+"/api/v1/session", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"workers":16`) {
		t.Fatalf("session: %d %s", resp.StatusCode, body)
	}
	req, _ = http.NewRequest(http.MethodPost, base[0]+"/api/v1/quit", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("quit: %v", err)
	}
	if c := r.wait(t); c != ExitOK {
		t.Fatalf("exit %d", c)
	}
}

// Covers: REQ-CLI-005, REQ-CLI-007
func TestInteractiveSignal(t *testing.T) {
	r := startInteractive(t, []string{"--no-browser"}, nil, nil)
	r.sig <- syscall.SIGINT
	if c := r.wait(t); c != ExitInterrupted {
		t.Fatalf("exit %d", c)
	}
}

// Covers: REQ-CLI-005
func TestInteractiveIdle(t *testing.T) {
	r := startInteractive(t, []string{"--no-browser", "--idle-timeout", "100ms"}, nil, nil)
	if c := r.wait(t); c != ExitOK {
		t.Fatalf("exit %d", c)
	}
	if !strings.Contains(r.out.String(), "No browser tab connected for 100ms: stopping.") {
		t.Fatalf("output:\n%s", r.out.String())
	}
}

// Covers: REQ-CLI-004
func TestNoDisplay(t *testing.T) {
	r := startInteractive(t, nil, map[string]string{"NVN_BROWSER": "firefox"}, nil)
	defer func() { r.sig <- syscall.SIGTERM; r.wait(t) }()
	time.Sleep(50 * time.Millisecond)
	select {
	case argv := <-r.starts:
		t.Fatalf("browser started without a display: %v", argv)
	default:
	}
	port := strings.TrimPrefix(strings.SplitN(r.url, "/?t=", 2)[0], "http://127.0.0.1:")
	token := strings.SplitN(r.url, "/?t=", 2)[1]
	out := r.out.String()
	for _, want := range []string{
		"No display found. From your desktop, run:\n",
		"  ssh -L 8765:127.0.0.1:" + port + " ",
		"then open http://localhost:8765/?t=" + token + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// Covers: REQ-CLI-001, REQ-CLI-003
func TestBrowserLaunched(t *testing.T) {
	r := startInteractive(t, nil, map[string]string{"DISPLAY": ":1"}, func(e *Env) {
		e.LookPath = func(n string) (string, error) {
			if n == "firefox" {
				return "/usr/bin/firefox", nil
			}
			return "", errors.New("no")
		}
	})
	defer func() { r.sig <- syscall.SIGINT; r.wait(t) }()
	select {
	case argv := <-r.starts:
		if !reflect.DeepEqual(argv, []string{"firefox", "--new-tab", r.url}) {
			t.Fatalf("argv %v", argv)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("browser not started")
	}
	// The line is printed once the browser has started: wait for it.
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(r.out.String(), "Opening Firefox… press Ctrl+C to stop.") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(r.out.String(), "Opening Firefox… press Ctrl+C to stop.") {
		t.Fatalf("output:\n%s", r.out.String())
	}
}

func TestBrowserFailsQuickly(t *testing.T) {
	r := startInteractive(t, nil, map[string]string{"DISPLAY": ":1", "NVN_BROWSER": "firefox %u"}, func(e *Env) {
		e.StartBrowser = func(argv []string, stderrPath string) (<-chan error, error) {
			os.WriteFile(stderrPath, []byte("Firefox is already running, but is not responding."), 0o600)
			ch := make(chan error, 1)
			ch <- errors.New("exit status 1")
			return ch, nil
		}
	})
	defer func() { r.sig <- syscall.SIGINT; r.wait(t) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(r.out.String(), "--no-remote") {
		time.Sleep(10 * time.Millisecond)
	}
	out := r.out.String()
	if !strings.Contains(out, "The browser exited with an error") || !strings.Contains(out, `--browser "firefox --no-remote -P nvn %u"`) {
		t.Fatalf("output:\n%s", out)
	}
}

func TestInputsListed(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "sram_ctrl_rev12.cir")
	b := filepath.Join(dir, "pex")
	os.WriteFile(a, []byte("* x\n"), 0o644)
	os.Mkdir(b, 0o755)
	r := startInteractive(t, []string{"--no-browser", a, b, "-a", a}, nil, nil)
	defer func() { r.sig <- syscall.SIGINT; r.wait(t) }()
	out := r.out.String()
	if !strings.Contains(out, "  A       sram_ctrl_rev12.cir (+1 more)\n") || !strings.Contains(out, "  B       pex\n") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestTempDirRemoved(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	r := startInteractive(t, []string{"--no-browser"}, nil, nil)
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "nvn-") {
		t.Fatalf("temp entries %v", entries)
	}
	st, _ := os.Stat(filepath.Join(tmp, entries[0].Name()))
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", st.Mode())
	}
	r.sig <- syscall.SIGTERM
	r.wait(t)
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Fatalf("temp dir not removed: %v", entries)
	}
}

func TestLockedProfile(t *testing.T) {
	yes := []string{
		"Firefox is already running, but is not responding.",
		"Error: cannot open /home/u/.mozilla/firefox/x.default/.parentlock",
	}
	no := []string{"", "clock skew detected", "request blocked by policy", "Gtk-WARNING: cannot open display"}
	for _, s := range yes {
		if !lockedProfile(s) {
			t.Errorf("lockedProfile(%q) = false", s)
		}
	}
	for _, s := range no {
		if lockedProfile(s) {
			t.Errorf("lockedProfile(%q) = true", s)
		}
	}
}

// Covers: REQ-CLI-002
func TestInteractiveLoadsInputsAndRuns(t *testing.T) {
	fx := "../../testdata/compare/param-tolerance"
	r := startInteractive(t, []string{"--no-browser", "--run", fx + "/a/top.cir", fx + "/b/top.cir"}, nil, nil)
	base := strings.SplitN(r.url, "/?t=", 2)
	get := func() api.Session {
		req, _ := http.NewRequest(http.MethodGet, base[0]+"/api/v1/session", nil)
		req.Header.Set("Authorization", "Bearer "+base[1])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var s api.Session
		if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	deadline := time.Now().Add(10 * time.Second)
	var s api.Session
	for time.Now().Before(deadline) {
		s = get()
		if s.LatestRun != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s.LatestRun == nil || s.Sides.A.State != api.SideLoaded || s.Sides.B.State != api.SideLoaded || !s.AutoRun {
		t.Fatalf("session = %+v", s)
	}
	if s.Options.Preset != "Schematic vs post-layout" {
		t.Errorf("options = %+v", s.Options)
	}
	r.sig <- syscall.SIGINT
	r.wait(t)
}
