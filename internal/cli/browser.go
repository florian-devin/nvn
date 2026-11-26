package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// browserChoice is the outcome of REQ-CLI-003.
type browserChoice struct {
	argv    []string // without the URL; nil when no browser was found
	source  string   // "--browser", "NVN_BROWSER", "firefox", …
	warning string
}

// chooseBrowser applies the selection order of REQ-CLI-003.
func chooseBrowser(flag string, flagSet bool, getenv func(string) string, lookPath func(string) (string, error)) (browserChoice, error) {
	if flagSet {
		w, err := splitWords(flag)
		if err != nil || len(w) == 0 {
			return browserChoice{}, usagef("invalid --browser command %q", flag)
		}
		return browserChoice{argv: w, source: "--browser"}, nil
	}
	if env := getenv("NVN_BROWSER"); strings.TrimSpace(env) != "" {
		w, err := splitWords(env)
		if err != nil || len(w) == 0 {
			return browserChoice{}, usagef("invalid NVN_BROWSER command %q", env)
		}
		return browserChoice{argv: w, source: "NVN_BROWSER"}, nil
	}
	for _, name := range []string{"firefox", "firefox-esr"} {
		if _, err := lookPath(name); err == nil {
			return browserChoice{argv: []string{name, "--new-tab"}, source: name}, nil
		}
	}
	if _, err := lookPath("xdg-open"); err == nil {
		return browserChoice{argv: []string{"xdg-open"}, source: "xdg-open",
			warning: "Firefox was not found in PATH; opening the default browser with xdg-open."}, nil
	}
	return browserChoice{}, nil
}

// browserArgv inserts the URL: a word that is exactly "%u" is replaced,
// otherwise the URL is appended.
func browserArgv(argv []string, url string) []string {
	out := make([]string, 0, len(argv)+1)
	replaced := false
	for _, w := range argv {
		if w == "%u" {
			out = append(out, url)
			replaced = true
		} else {
			out = append(out, w)
		}
	}
	if !replaced {
		out = append(out, url)
	}
	return out
}

// splitWords splits a command like a POSIX shell would (single and double
// quotes, backslash escapes) without expanding anything. The result is never
// run through a shell.
func splitWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil, errors.New("unterminated single quote")
			}
			cur.WriteString(s[i+1 : i+1+j])
			i += j + 1
			inWord = true
		case '"':
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0 {
					i++
				}
				cur.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New("unterminated double quote")
			}
			inWord = true
		case '\\':
			if i+1 >= len(s) {
				return nil, errors.New("trailing backslash")
			}
			i++
			cur.WriteByte(s[i])
			inWord = true
		case ' ', '\t', '\n':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// hasDisplay implements the check of REQ-CLI-004.
func hasDisplay(getenv func(string) string) bool {
	return getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
}

// startDetached starts argv in its own process group with stdin and stdout
// on /dev/null and stderr in stderrPath, without a shell. The returned
// channel receives the exit error (nil on success) when the process ends.
func startDetached(argv []string, stderrPath string) (<-chan error, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var errFile *os.File
	if stderrPath != "" {
		f, err := os.OpenFile(stderrPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err == nil {
			errFile = f
			cmd.Stderr = f
		}
	}
	if err := cmd.Start(); err != nil {
		if errFile != nil {
			errFile.Close()
		}
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if errFile != nil {
			errFile.Close()
		}
		done <- err
	}()
	return done, nil
}

// browserFailureGrace is how long a browser failure is reported.
const browserFailureGrace = 3 * time.Second

// lockedProfile reports whether browser error output points at a profile
// locked by a Firefox running elsewhere (typically a shared NFS home).
func lockedProfile(stderr string) bool {
	s := strings.ToLower(stderr)
	for _, m := range []string{"already running", ".parentlock", "parent.lock", "profile is locked", "profile is in use"} {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

func describeExit(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.String()
	}
	return fmt.Sprint(err)
}
