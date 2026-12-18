package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
	"github.com/florian-devin/nvn/internal/server"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/session"
	"github.com/florian-devin/nvn/internal/window"
	"github.com/florian-devin/nvn/web"
)

func originText(origins map[string]config.Origin) map[string]string {
	out := map[string]string{}
	for k, v := range origins {
		out[k] = v.String()
	}
	return out
}

// userConfigFile is the config file the Settings dialog saves to.
func userConfigFile(o options, l *layers) string {
	if o.configFile != "" {
		p, _ := filepath.Abs(o.configFile)
		return p
	}
	if l.configDir == "" {
		return ""
	}
	return filepath.Join(l.configDir, "config.toml")
}

func memLimit(a resources.Allocation) uint64 {
	if a.Memory.Limit > 0 && a.Memory.Limit < 1<<62 {
		return a.Memory.Limit
	}
	return 0
}

// resolveResources applies -j/--memory-limit, their environment
// defaults, then the jobs and memory_limit of the user config.
func resolveResources(env Env, o options, l *layers) (resources.Options, error) {
	var ro resources.Options
	cfg := l.general()
	switch {
	case o.jobsSet:
		ro.Jobs = resources.Override[int]{Value: o.jobs, Label: "-j " + strconv.Itoa(o.jobs)}
	case env.Getenv("NVN_JOBS") != "":
		v := strings.TrimSpace(env.Getenv("NVN_JOBS"))
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return ro, usagef("invalid NVN_JOBS %q", v)
		}
		ro.Jobs = resources.Override[int]{Value: n, Label: "NVN_JOBS=" + v}
	case cfg.Jobs != nil && *cfg.Jobs > 0:
		ro.Jobs = resources.Override[int]{Value: *cfg.Jobs, Label: "jobs = " + strconv.Itoa(*cfg.Jobs) + " in " + cfg.Path}
	}
	label, v := "--memory-limit", o.memoryLimit
	if v == "" {
		label, v = "NVN_MEMORY_LIMIT", strings.TrimSpace(env.Getenv("NVN_MEMORY_LIMIT"))
	}
	if v == "" && cfg.MemoryLimit != "" {
		label, v = "memory_limit in "+cfg.Path+":", cfg.MemoryLimit
	}
	if v != "" && v != "auto" {
		n, err := resources.ParseSize(v)
		if err != nil {
			return ro, usagef("%s: %v", label, err)
		}
		ro.MemoryLimit = resources.Override[uint64]{Value: n, Label: label + " " + v}
	}
	return ro, nil
}

// sides collects the input paths of A and B (positional A is -a A,
// positional B is -b B).
func sides(o options) (a, b []string, err error) {
	a, b = append([]string{}, o.a...), append([]string{}, o.b...)
	switch len(o.args) {
	case 0:
	case 1:
		a = append(a, o.args[0])
	case 2:
		a = append(a, o.args[0])
		b = append(b, o.args[1])
	default:
		return nil, nil, usagef("too many arguments: expected at most two netlists (A and B)")
	}
	return a, b, nil
}

func listenAddress(o options) (string, error) {
	host := o.host
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return "", usagef("--host must be an IP address, got %q", o.host)
	}
	if !ip.IsLoopback() && !o.allowRemote {
		return "", usagef("--host %s is not a loopback address: add --allow-remote to bind it", o.host)
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(o.port)), nil
}

func newLogger(env Env, o options) (*slog.Logger, io.Closer, error) {
	var level slog.Level
	_ = level.UnmarshalText([]byte(o.logLevel))
	w := io.Writer(env.Stderr)
	var closer io.Closer
	if o.logFile != "" {
		f, err := os.OpenFile(o.logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, nil, err
		}
		w, closer = io.MultiWriter(env.Stderr, f), f
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})), closer, nil
}

// runInteractive implements REQ-CLI-001: start the server, print the session
// URL, open it in Firefox and run until stopped.
// nonInteractive names the environment variable that says nvn runs in a
// script, CI or an AI agent (REQ-CLI-027): NVN_NONINTERACTIVE (1, or 0
// to start the interface anyway), CI or CLAUDECODE. The interface would
// then wait for a person until the idle timeout; an interactive-only
// option (--no-browser, --run, --window…) says it is wanted.
func nonInteractive(env Env) string {
	switch env.Getenv("NVN_NONINTERACTIVE") {
	case "0", "false", "no":
		return ""
	case "":
	default:
		return "NVN_NONINTERACTIVE"
	}
	for _, v := range []string{"CI", "CLAUDECODE"} {
		if x := env.Getenv(v); x != "" && x != "0" && x != "false" {
			return v
		}
	}
	return ""
}

func runInteractive(env Env, o options) int {
	if why := nonInteractive(env); why != "" && !o.interactiveFlags {
		return usageFail(env, usageCodef("CLI-E-NONINTERACTIVE",
			"nvn without a command starts the interface, which waits for a person; %s says this is a script or an agent. "+
				"Use 'nvn compare A B --json - --json-detail summary', or set NVN_NONINTERACTIVE=0 to start the interface", why))
	}
	lay, err := loadLayers(env, o)
	if err != nil {
		return usageFail(env, err)
	}
	if c := lay.general(); !o.idleSet && c.IdleTimeout != nil {
		o.idleTimeout = *c.IdleTimeout
	}
	ro, err := resolveResources(env, o, lay)
	if err != nil {
		return usageFail(env, err)
	}
	pathsA, pathsB, err := sides(o)
	if err != nil {
		return usageFail(env, err)
	}
	addr, err := listenAddress(o)
	if err != nil {
		return usageFail(env, err)
	}
	for _, p := range append(append([]string{}, pathsA...), pathsB...) {
		if _, err := os.Stat(p); err != nil {
			fmt.Fprintf(env.Stderr, "nvn: %s: cannot read: %v [IN-E-NOT-FOUND]\n", p, unwrapPathError(err))
			return ExitInput
		}
	}
	var browser browserChoice
	if !o.noBrowser {
		if browser, err = chooseBrowser(o.browser, o.browserSet, env.Getenv, env.LookPath); err != nil {
			return usageFail(env, err)
		}
	}
	cfg := lay.general()
	winMode, winTimeout, err := windowSettings(o, env.Getenv, cfg.Window, cfg.WindowTimeout)
	if err != nil {
		return usageFail(env, err)
	}
	// REQ-CLI-010: --browser and NVN_BROWSER come before the window in auto.
	browserAsked := o.browserSet || strings.TrimSpace(env.Getenv("NVN_BROWSER")) != ""

	log, logCloser, err := newLogger(env, o)
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: cannot open log file: %v\n", err)
		return ExitInput
	}
	if logCloser != nil {
		defer logCloser.Close()
	}

	host := resources.SystemHost()
	if env.Host != nil {
		host = *env.Host
	}
	alloc := resources.Detect(host, ro)
	if !env.NoApply {
		alloc.Apply()
	}

	token, err := server.NewToken()
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: cannot generate the session token: %v\n", err)
		return ExitInternal
	}
	sessionID, err := server.NewSessionID()
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: %v\n", err)
		return ExitInternal
	}

	// Private temporary directory, mode 0700, removed on exit (REQ-GEN-014).
	tmp, err := os.MkdirTemp("", "nvn-")
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: cannot create a temporary directory: %v\n", err)
		return ExitInternal
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			log.Warn("cannot remove the temporary directory", "path", tmp, "error", err)
		}
	}()

	state, err := config.LoadState(config.StateFile(env.Getenv))
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: warning: state file: %v\n", err)
	}
	lay.lastPreset = state.LastPreset
	co, netlist, origins, err := compareOptionsFrom(&o, lay)
	if err != nil {
		return usageFail(env, err)
	}
	pool := parallel.New(alloc.CPU.Workers)
	var base [2]parse.Options
	for i, side := range []ir.Side{ir.SideA, ir.SideB} {
		po, err := sideOptions(env, o, &co, netlist, side, pool)
		if err != nil {
			return usageFail(env, err)
		}
		if alloc.Memory.Limit > 0 && alloc.Memory.Limit < 1<<62 {
			po.MemoryLimit, po.MemoryLimitSource = int64(alloc.Memory.Limit), alloc.Memory.Source
		}
		base[i] = po
	}
	waiversFile := ""
	if o.waivers != "" {
		if _, code := loadWaivers(env, o.waivers, false); code != ExitOK {
			return code
		}
		waiversFile, _ = filepath.Abs(o.waivers)
	}
	waiversDir := ""
	if h := env.Getenv("HOME"); h != "" {
		waiversDir = filepath.Join(h, ".local", "nvn", "waivers")
	}
	app := session.New(session.Config{
		Version: env.Version, Pool: pool, TmpDir: tmp, Options: co, Presets: newPresetStore(env, lay),
		ConfigFile: userConfigFile(o, lay), State: state,
		WaiversFile: waiversFile, WaiversDir: waiversDir, WorkersSource: alloc.CPU.Source,
		MemoryLimit: memLimit(alloc), MemorySource: alloc.Memory.Source,
		BaseParse: func(side ir.Side) parse.Options {
			if side == ir.SideB {
				return base[1]
			}
			return base[0]
		},
	})
	defer app.Close()

	l, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(env.Stderr, "nvn: cannot listen on %s: %v\n", addr, err)
		return ExitInput
	}

	res := apiResources(alloc)
	cfgDir := lay.configDir
	srv := server.New(server.Config{
		Token:       token,
		SessionID:   sessionID,
		AllowRemote: o.allowRemote,
		Assets:      web.Dist(),
		Session: func() api.Session {
			return api.Session{Version: env.Version, SessionID: sessionID, Resources: res, Sides: app.Sides(),
				LatestRun: app.LatestRun(), ConfigDir: cfgDir, Options: app.InitialOptions(), AutoRun: o.run, Prelude: app.Prelude(),
				OptionOrigins: originText(origins)}
		},
		IdleTimeout: o.idleTimeout,
		Logger:      log,
		App:         app,
	})
	// Inputs start loading at once, so that the UI shows their progress
	// when it opens (REQ-CLI-002); --run compares them when both are
	// loaded.
	app.SetAutoRun(o.run && len(pathsA) > 0 && len(pathsB) > 0)
	for _, s := range []struct {
		letter string
		paths  []string
		base   parse.Options
		top    string
	}{{"a", pathsA, base[0], o.topA}, {"b", pathsB, base[1], o.topB}} {
		if len(s.paths) == 0 {
			continue
		}
		if _, err := app.Load(s.letter, api.LoadRequest{Paths: s.paths, Top: s.top, Recursive: o.recursive,
			Dialect: string(s.base.Dialect)}); err != nil {
			log.Warn("cannot load", "side", s.letter, "error", err)
		}
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(l) }()

	port := l.Addr().(*net.TCPAddr).Port
	urlHost := l.Addr().(*net.TCPAddr).IP.String()
	if strings.Contains(urlHost, ":") {
		urlHost = "[" + urlHost + "]"
	}
	url := fmt.Sprintf("http://%s:%d/?t=%s", urlHost, port, token)

	t := newTerm(env)
	t.banner(env.Version, alloc, pathsA, pathsB, url)
	if o.allowRemote {
		t.warn("--allow-remote: the session token protects the data, but traffic is not encrypted.")
	}
	if env.OnListen != nil {
		env.OnListen(url)
	}

	signals := env.Signals
	if signals == nil {
		ch := make(chan os.Signal, 2)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(ch)
		signals = ch
	}

	// The embedded window (REQ-CLI-010…012).
	var win *helper
	useWindow := !o.noBrowser && hasDisplay(env.Getenv) &&
		(winMode == window.Always || (winMode == window.Auto && !browserAsked))
	if useWindow {
		if winMode == window.Always && o.browserSet {
			log.Info("--browser is ignored: window = always")
		} else if winMode == window.Always && strings.TrimSpace(env.Getenv("NVN_BROWSER")) != "" {
			log.Info("NVN_BROWSER is ignored: window = always")
		}
		// REQ-UI-023: the window marks its session with client=window.
		h, sig, err := startWindow(env, url+"&client=window", tmp, winTimeout, signals)
		switch {
		case sig != nil:
			log.Info("stopping", "signal", sig.String())
			shutdown(srv, log)
			return ExitInterrupted
		case err != nil:
			reason := err.Error()
			if winMode == window.Always {
				t.warn("The nvn window cannot open: " + reason + ".")
				t.line("Open the URL above. Use --no-window to open a browser instead.")
				t.line("Press Ctrl+C to stop.")
			} else if strings.HasPrefix(browser.source, "firefox") {
				t.warn("Window unavailable: " + reason + "; opening Firefox.")
			} else {
				t.warn("Window unavailable: " + reason + ".")
			}
		default:
			win = h
			if h.ready.Sandbox == window.SandboxOff {
				log.Info("window", "cef", h.ready.CEF, "chromium", h.ready.Chromium, "sandbox", h.ready.Sandbox, "reason", h.ready.Reason)
				// REQ-CLI-019: say why the renderer runs unsandboxed.
				t.line(sandboxNote(h.ready.Reason))
			} else {
				log.Info("window", "cef", h.ready.CEF, "chromium", h.ready.Chromium, "sandbox", h.ready.Sandbox)
			}
			t.line("Opening the nvn window… press Ctrl+C to stop.")
		}
	}

	var browserDone <-chan error
	switch {
	case win != nil:
	case useWindow && winMode == window.Always:
	case o.noBrowser:
		t.line("Open the URL above in Firefox. Press Ctrl+C to stop.")
	case !hasDisplay(env.Getenv):
		hostname, _ := env.Hostname()
		if hostname == "" {
			hostname = "<this-host>"
		}
		t.line("No display found. From your desktop, run:")
		t.line(fmt.Sprintf("  ssh -L 8765:127.0.0.1:%d %s", port, hostname))
		t.line(fmt.Sprintf("then open http://localhost:8765/?t=%s", token))
		t.line("Press Ctrl+C to stop.")
	case browser.argv == nil:
		t.line("No browser found (install Firefox or set NVN_BROWSER). Open the URL above.")
		t.line("Press Ctrl+C to stop.")
	default:
		if browser.warning != "" {
			t.warn(browser.warning)
		}
		argv := browserArgv(browser.argv, url)
		done, err := env.StartBrowser(argv, filepath.Join(tmp, "browser-stderr.log"))
		if err != nil {
			t.warn(fmt.Sprintf("Could not start %s: %v. Open the URL above.", argv[0], unwrapPathError(err)))
		} else {
			browserDone = done
			if strings.HasPrefix(browser.source, "firefox") {
				t.line("Opening Firefox… press Ctrl+C to stop.")
			} else {
				t.line(fmt.Sprintf("Opening %s… press Ctrl+C to stop.", filepath.Base(argv[0])))
			}
		}
	}

	var winEvents <-chan window.Message
	var winDone <-chan struct{}
	var winClosed <-chan time.Time
	closedSeen := false
	if win != nil {
		winEvents, winDone = win.events, win.done
	}

	grace := time.After(browserFailureGrace)
	code := ExitOK
loop:
	for {
		select {
		case err := <-browserDone:
			browserDone = nil
			select {
			case <-grace:
				// Late exit: the browser was closed by the user; ignore.
			default:
				if err != nil {
					stderr := readHead(filepath.Join(tmp, "browser-stderr.log"), 4096)
					t.warn(fmt.Sprintf("The browser exited with an error (%s). Open the URL above.", describeExit(err)))
					if lockedProfile(stderr) {
						t.line(`The Firefox profile seems locked by another host; try --browser "firefox --no-remote -P nvn %u"`)
					}
				}
			}
		case m, ok := <-winEvents:
			if !ok {
				winEvents = nil
				continue
			}
			if m.Event == window.EventClosed && !closedSeen {
				// REQ-CLI-020: the window's own event stream closes when
				// its renderer is gone, so wait for the helper's exit,
				// then 1 s; give up waiting for the exit after 5 s.
				closedSeen = true
				winClosed = time.After(windowExitWait)
			}
		case <-winClosed:
			winClosed = nil
			if srv.Streams() == 0 {
				t.line("The nvn window was closed.")
				break loop
			}
			t.line("The nvn window was closed; another tab is still connected.")
		case <-winDone:
			winDone = nil
			win.sweep()
			if !closedSeen {
				// The exit can be seen before the closed event is read.
				closedSeen = drainClosed(winEvents)
				winEvents = nil
				if closedSeen {
					winClosed = time.After(time.Second)
					continue
				}
			} else if winClosed != nil {
				winClosed = time.After(time.Second)
				continue
			}
			if !closedSeen && win.err != nil {
				t.warn(fmt.Sprintf("The nvn window closed unexpectedly (%s). The session is still running: open %s", windowExit(win.err), url))
				if tail := win.logTail(5); len(tail) > 0 {
					t.line("Last lines of the window's log:")
					for _, l := range tail {
						t.line("  " + l)
					}
				}
			}
		case sig := <-signals:
			log.Info("stopping", "signal", sig.String())
			code = ExitInterrupted
			break loop
		case reason := <-srv.Stopped():
			switch reason {
			case server.StopQuit:
				t.line("Quit requested from the user interface.")
			case server.StopIdle:
				t.line(fmt.Sprintf("No browser tab connected for %s: stopping.", o.idleTimeout))
			}
			break loop
		case err := <-serveErr:
			if err != nil {
				fmt.Fprintf(env.Stderr, "nvn: server error: %v\n", err)
				code = ExitInternal
			}
			break loop
		}
	}

	// REQ-CLI-021: the window goes first, so that it closes instead of
	// showing that nvn has stopped.
	if win != nil {
		win.stop()
	}
	shutdown(srv, log)
	return code
}

func shutdown(srv *server.Server, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Debug("shutdown", "error", err)
	}
}

func apiResources(a resources.Allocation) api.Resources {
	r := api.Resources{
		Workers:       a.CPU.Workers,
		WorkersSource: a.CPU.Source,
		CPUSummary:    a.CPULine(),
		MemoryLimit:   a.Memory.Limit,
		MemorySource:  a.Memory.Source,
		MemorySummary: a.MemoryLine(),
		Notes:         []api.Note{},
	}
	for _, n := range a.Notes {
		r.Notes = append(r.Notes, api.Note{Code: n.Code, Severity: api.Severity(n.Severity), Message: n.Message})
	}
	return r
}

func unwrapPathError(err error) error {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err
	}
	return err
}

func readHead(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, n)
	k, _ := io.ReadFull(f, buf)
	return string(buf[:k])
}
