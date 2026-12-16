//go:build cef

package main

/*
#cgo CFLAGS: -std=gnu11 -Wall -Wno-unused-parameter
#cgo LDFLAGS: -lcef
#include <stdlib.h>
#include "glue.h"
*/
import "C"

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/florian-devin/nvn/internal/window"
)

// CEF's browser process must run on the thread that called cef_initialize,
// and that thread must be the main one.
func init() { runtime.LockOSThread() }

// helper is the state shared with the C callbacks.
type helper struct {
	policy   Policy
	events   *os.File
	mu       sync.Mutex
	cef      string
	chromium string
	sandbox  string
	test     testOptions
}

var h helper

func main() { os.Exit(run(os.Args)) }

func run(args []string) int {
	h.events = os.NewFile(3, "events")
	if h.events == nil {
		fmt.Fprintln(os.Stderr, "nvn-window: file descriptor 3 is not open")
		return 2
	}
	if len(args) < 2 || !filepath.IsAbs(args[1]) {
		return unavailable("usage: nvn-window PRIVATE_TMP_DIR")
	}
	tmp := args[1]
	if fi, err := os.Stat(tmp); err != nil || !fi.IsDir() {
		return unavailable("the private temporary directory is missing: " + tmp)
	}
	h.test = parseTestOptions(args[2:])

	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return unavailable("cannot find the runtime directory: " + err.Error())
	}
	rt := filepath.Dir(exe)
	if f, err := os.Open(filepath.Join(rt, "MANIFEST")); err == nil {
		m, err := window.ParseManifest(f)
		f.Close()
		if err == nil {
			h.cef, h.chromium = m.CEF, m.Chromium
		}
	}

	// REQ-CLI-015: the launch URL is the first line of stdin.
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return unavailable("no launch URL on stdin")
	}
	launch, origin, err := ParseLaunchURL(line)
	if err != nil {
		return unavailable(err.Error())
	}
	devtools := os.Getenv("NVN_WINDOW_DEVTOOLS") == "1"
	h.policy = Policy{Origin: origin, DevTools: devtools, CrashPage: crashPage(origin)}

	mode, reason := DetectSandbox(os.ReadFile, userNamespacesWork)
	h.sandbox = mode
	if mode == SandboxOff {
		fmt.Fprintf(os.Stderr, "nvn-window: sandbox: off (%s)\n", reason)
	}

	opts := Options{
		GPU:     os.Getenv("NVN_WINDOW_GPU") == "1",
		Wayland: os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") != "",
	}
	switches := Switches(opts)

	var cfg C.nvn_config
	cstr := func(s string) *C.char {
		p := C.CString(s)
		return p
	}
	cfg.runtime_dir = cstr(rt)
	cfg.tmp_dir = cstr(tmp)
	cfg.url = cstr(launch)
	cfg.crash_page = cstr(h.policy.CrashPage)
	list := C.malloc(C.size_t(len(switches)+1) * C.size_t(unsafe.Sizeof(uintptr(0))))
	items := unsafe.Slice((**C.char)(list), len(switches)+1)
	for i, s := range switches {
		items[i] = cstr(s)
	}
	items[len(switches)] = nil
	cfg.switches = (**C.char)(list)
	if mode == SandboxOff {
		cfg.no_sandbox = 1
	}
	if devtools {
		cfg.devtools = 1
	}
	cfg.remote_debugging_port = C.int(h.test.debugPort)

	argv0 := cstr(args[0])
	argv := [2]*C.char{argv0, nil}
	if C.nvn_init(&cfg, 1, &argv[0]) == 0 {
		name := os.Getenv("DISPLAY")
		if opts.Wayland {
			name = os.Getenv("WAYLAND_DISPLAY")
		}
		return unavailable(fmt.Sprintf("the window engine cannot open display %s: CEF initialisation failed (see %s)",
			name, filepath.Join(tmp, "cef.log")))
	}

	// Closing stdin closes every window without asking the page.
	go func() {
		_, _ = io.Copy(io.Discard, in)
		C.nvn_close_all(1)
	}()

	C.nvn_run()
	return 0
}

// unavailable reports a failed availability check and returns exit code 10.
func unavailable(reason string) int {
	send(window.Message{Event: window.EventUnavailable, Reason: reason})
	fmt.Fprintln(os.Stderr, "nvn-window: "+reason)
	return window.ExitUnavailable
}

func send(m window.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := m.Write(h.events); err != nil {
		fmt.Fprintln(os.Stderr, "nvn-window: cannot write an event:", err)
	}
}

// crashPage is the page shown after a renderer crash: a link back to the
// session, which the navigation policy allows.
func crashPage(origin string) string {
	html := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>nvn</title>` +
		`<style>body{background:#0E1014;color:#E6E8EC;font:15px/1.5 system-ui,sans-serif;padding:56px 32px}` +
		`a{color:#8AB4F8}</style></head><body><h1>The nvn page stopped</h1>` +
		`<p>The window's page process ended. The nvn session is still running.</p>` +
		`<p><a href="` + origin + `/">Reload</a></p></body></html>`
	return "data:text/html;charset=utf-8," + url.PathEscape(html)
}

//export goAllow
func goAllow(target *C.char, newWindow C.int) C.int {
	u := C.GoString(target)
	if h.policy.Allow(u) {
		return 1
	}
	kind := "navigation"
	if newWindow != 0 {
		kind = "new window"
	}
	fmt.Fprintf(os.Stderr, "nvn-window: refused %s to %s\n", kind, redact(u))
	return 0
}

//export goReady
func goReady() {
	send(window.Message{Event: window.EventReady, CEF: h.cef, Chromium: h.chromium, Sandbox: h.sandbox})
	if h.test.closeAfterLoad {
		C.nvn_close_all(0)
	}
}

//export goClosed
func goClosed() { send(window.Message{Event: window.EventClosed}) }

//export goLoadError
func goLoadError(text, failed *C.char, ready C.int) {
	reason := fmt.Sprintf("cannot load %s: %s", redact(C.GoString(failed)), C.GoString(text))
	fmt.Fprintln(os.Stderr, "nvn-window: "+reason)
	if ready == 0 {
		send(window.Message{Event: window.EventFailed, Reason: reason})
		C.nvn_close_all(1)
	}
}

//export goRendererGone
func goRendererGone(text *C.char, ready C.int) {
	reason := "the page process ended: " + C.GoString(text)
	fmt.Fprintln(os.Stderr, "nvn-window: "+reason)
	if ready == 0 {
		send(window.Message{Event: window.EventFailed, Reason: reason})
		C.nvn_close_all(1)
	}
}

//export goRefused
func goRefused(kind, target *C.char) {
	fmt.Fprintf(os.Stderr, "nvn-window: refused %s %s\n", C.GoString(kind), redact(C.GoString(target)))
}

//export goWindowSize
func goWindowSize(workW, workH C.int, w, hgt *C.int) {
	a, b := WindowSize(int(workW), int(workH))
	*w, *hgt = C.int(a), C.int(b)
}

// userNamespacesWork tries to create a user namespace in a child process.
func userNamespacesWork() bool { return C.nvn_userns_works() == 1 }

// redact drops the query of a URL written to the error file: the launch
// URL's query holds the session token.
func redact(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 && !strings.HasPrefix(u, "data:") {
		return u[:i]
	}
	if strings.HasPrefix(u, "data:") && len(u) > 40 {
		return u[:40] + "…"
	}
	return u
}
