// Command nvn-window is the embedded window's helper: CEF's browser
// process, driven by nvn (specs/cli/embedded-window.md). The CEF part
// builds only with the cef build tag; this file and the others without it
// hold the decisions that are tested without CEF: navigation policy,
// Chromium switches, sandbox detection and window size.
package main

import (
	"errors"
	"net/url"
	"strings"
)

// Policy decides which URLs the window may load (REQ-CLI-016).
type Policy struct {
	// Origin is the session origin, http://127.0.0.1:<port>.
	Origin string
	// DevTools allows the developer tools' own pages (NVN_WINDOW_DEVTOOLS=1).
	DevTools bool
	// CrashPage is the data: URL of the page shown after a renderer crash.
	CrashPage string
}

// ParseLaunchURL checks the first line read on stdin (REQ-CLI-015) and
// returns the URL and its origin. Only a loopback http origin is accepted.
func ParseLaunchURL(line string) (string, string, error) {
	line = strings.TrimSpace(line)
	u, err := url.Parse(line)
	if err != nil || u.Scheme != "http" || u.Host == "" || u.User != nil || u.Port() == "" {
		return "", "", errors.New("the launch URL is not an http URL with a port")
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
	default:
		return "", "", errors.New("the launch URL is not on the loopback interface")
	}
	return line, "http://" + u.Host, nil
}

// Allow reports whether a navigation to target may proceed: same origin
// as the session (scheme, host and port), the crash page, or the
// developer tools when they are allowed.
func (p Policy) Allow(target string) bool {
	if p.CrashPage != "" && target == p.CrashPage {
		return true
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	if p.DevTools && u.Scheme == "devtools" {
		return true
	}
	if u.Scheme != "http" || u.User != nil {
		return false
	}
	return "http://"+u.Host == p.Origin
}
