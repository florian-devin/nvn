package main

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
)

// Covers: REQ-CLI-016
func TestPolicy(t *testing.T) {
	p := Policy{Origin: "http://127.0.0.1:43127", CrashPage: "data:text/html,crash"}
	for target, want := range map[string]bool{
		"http://127.0.0.1:43127/":                        true,
		"http://127.0.0.1:43127/docs/index.html?x=1#y":   true,
		"http://127.0.0.1:43127/api/v1/runs/r1/export":   true,
		"http://127.0.0.1:43128/":                        false,
		"http://localhost:43127/":                        false,
		"https://127.0.0.1:43127/":                       false,
		"http://user@127.0.0.1:43127/":                   false,
		"http://127.0.0.1:43127.evil.example/":           false,
		"https://example.com/":                           false,
		"file:///etc/passwd":                             false,
		"data:text/html,<script>alert(1)</script>":       false,
		"data:text/html,crash":                           true,
		"javascript:alert(1)":                            false,
		"devtools://devtools/bundled/inspector.html":     false,
		"chrome://settings":                              false,
		"blob:http://127.0.0.1:43127/0b7c0a6e-0000-uuid": false,
	} {
		if got := p.Allow(target); got != want {
			t.Errorf("Allow(%q) = %v, want %v", target, got, want)
		}
	}
	p.DevTools = true
	if !p.Allow("devtools://devtools/bundled/inspector.html") {
		t.Error("devtools refused with NVN_WINDOW_DEVTOOLS=1")
	}
}

// Covers: REQ-CLI-015
func TestParseLaunchURL(t *testing.T) {
	u, origin, err := ParseLaunchURL("http://127.0.0.1:43127/?t=abc&client=window\n")
	if err != nil || origin != "http://127.0.0.1:43127" || u != "http://127.0.0.1:43127/?t=abc&client=window" {
		t.Fatalf("%q %q %v", u, origin, err)
	}
	for _, bad := range []string{"", "https://127.0.0.1:1/", "http://10.0.0.1:80/", "http://127.0.0.1/", "file:///x", "http://a@127.0.0.1:1/"} {
		if _, _, err := ParseLaunchURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Covers: REQ-CLI-017, REQ-CLI-018 (golden switch list)
// Covers: REQ-CLI-017 (the resolver rule lets the session's own host through)
func TestResolverRule(t *testing.T) {
	for _, c := range []struct{ origin, want string }{
		{"http://127.0.0.1:4312", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"},
		{"http://[::1]:4312", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE ::1, EXCLUDE [::1]"},
		{"http://localhost:4312", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"},
	} {
		got := ""
		for _, s := range Switches(Options{Host: launchHost(c.origin)}) {
			if strings.HasPrefix(s, "--host-resolver-rules=") {
				got = s
			}
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.origin, got, c.want)
		}
	}
}

func TestSwitches(t *testing.T) {
	got := strings.Join(Switches(Options{}), "\n") + "\n"
	want, err := os.ReadFile("testdata/switches.txt")
	if os.Getenv("UPDATE") == "1" {
		_ = os.WriteFile("testdata/switches.txt", []byte(got), 0o644)
		return
	}
	if err != nil || string(want) != got {
		t.Errorf("switches differ from testdata/switches.txt (UPDATE=1 to regenerate):\n%s", got)
	}
	gpu := strings.Join(Switches(Options{GPU: true, Wayland: true}), " ")
	if strings.Contains(gpu, "--disable-gpu") || !strings.Contains(gpu, "--ozone-platform=wayland") {
		t.Errorf("GPU and Wayland: %s", gpu)
	}
}

// Covers: REQ-CLI-019
func TestDetectSandbox(t *testing.T) {
	files := func(m map[string]string) func(string) ([]byte, error) {
		return func(p string) ([]byte, error) {
			if v, ok := m[p]; ok {
				return []byte(v), nil
			}
			return nil, errors.New("absent")
		}
	}
	allowed := files(map[string]string{"/proc/sys/user/max_user_namespaces": "63000\n"})
	if mode, _ := DetectSandbox(allowed, nil); mode != SandboxNamespace {
		t.Errorf("allowed: %s", mode)
	}
	if mode, _ := DetectSandbox(allowed, func() bool { return true }); mode != SandboxNamespace {
		t.Errorf("allowed, probe works: %s", mode)
	}
	// A container's seccomp profile can refuse what the sysctls allow.
	if mode, reason := DetectSandbox(allowed, func() bool { return false }); mode != SandboxOff || reason == "" {
		t.Errorf("probe fails: %s %q", mode, reason)
	}
	for _, m := range []map[string]string{
		{"/proc/sys/user/max_user_namespaces": "0\n"},
		{"/proc/sys/kernel/unprivileged_userns_clone": "0"},
		{"/proc/sys/kernel/apparmor_restrict_unprivileged_userns": "1\n"},
	} {
		if mode, reason := DetectSandbox(files(m), func() bool { return true }); mode != SandboxOff || reason == "" {
			t.Errorf("%v: %s %q", m, mode, reason)
		}
	}
}

func TestWindowSize(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{2560, 1440, 1440, 900}, {1280, 800, 1152, 720}, {1024, 600, 1024, 640}, {0, 0, 1440, 900},
	} {
		if w, h := WindowSize(c.w, c.h); w != c.ww || h != c.wh {
			t.Errorf("%dx%d: %dx%d, want %dx%d", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
}

// Covers: REQ-CLI-016
func TestCrashPageAllowed(t *testing.T) {
	origin := "http://127.0.0.1:43127"
	page := crashPage(origin)
	p := Policy{Origin: origin, CrashPage: page}
	if !p.Allow(page) {
		t.Fatal("the crash page is refused")
	}
	// Chromium may escape characters that url.PathEscape kept.
	other := strings.ReplaceAll(page, "!", "%21")
	other = strings.ReplaceAll(other, "=", "%3D")
	if !p.Allow(other) {
		t.Error("the crash page, escaped differently, is refused")
	}
	if p.Allow(page + "%3Cscript%3E") {
		t.Error("a changed crash page is allowed")
	}
	if html, err := url.PathUnescape(page); err != nil || !strings.Contains(html, `href="`+origin+`/"`) {
		t.Errorf("the crash page does not link back to the session: %s", page)
	}
}
