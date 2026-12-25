// Package include expands and resolves include paths
// (specs/input/includes-and-libraries.md).
package include

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// UndefinedEnvError reports an undefined environment variable in a path
// (INC-E-UNDEFINED-ENV).
type UndefinedEnvError struct{ Name string }

func (e *UndefinedEnvError) Error() string {
	return fmt.Sprintf("environment variable %s is not defined", e.Name)
}

// ErrURL is returned for a path that is a URL (INC-E-NOT-A-FILE).
var ErrURL = errors.New("URLs are never fetched")

// Expander expands variables and home directories.
type Expander struct {
	// LookupEnv returns the value of an environment variable.
	LookupEnv func(string) (string, bool)
	// HomeDir returns the home directory of a user ("" = current user).
	HomeDir func(user string) (string, error)
}

// SystemExpander uses the process environment.
func SystemExpander() Expander {
	return Expander{LookupEnv: os.LookupEnv, HomeDir: homeDir}
}

func homeDir(name string) (string, error) {
	if name == "" {
		return os.UserHomeDir()
	}
	u, err := user.Lookup(name)
	if err != nil {
		return "", err
	}
	return u.HomeDir, nil
}

// Unquote removes one pair of surrounding quotes.
func Unquote(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// Expand expands $VAR, ${VAR} and a leading ~ or ~user (REQ-INC-003).
func (x Expander) Expand(p string) (string, error) {
	if strings.Contains(p, "://") {
		return "", ErrURL
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] != '$' || i+1 >= len(p) {
			b.WriteByte(p[i])
			continue
		}
		var name string
		j := i + 1
		if p[j] == '{' {
			k := strings.IndexByte(p[j:], '}')
			if k < 0 {
				b.WriteByte(p[i])
				continue
			}
			name = p[j+1 : j+k]
			i = j + k
		} else {
			k := j
			for k < len(p) && (p[k] == '_' || p[k] >= 'a' && p[k] <= 'z' || p[k] >= 'A' && p[k] <= 'Z' || p[k] >= '0' && p[k] <= '9') {
				k++
			}
			if k == j {
				b.WriteByte(p[i])
				continue
			}
			name = p[j:k]
			i = k - 1
		}
		v, ok := x.LookupEnv(name)
		if !ok {
			return "", &UndefinedEnvError{Name: name}
		}
		b.WriteString(v)
	}
	s := b.String()
	if strings.HasPrefix(s, "~") {
		rest := s[1:]
		name, tail, _ := strings.Cut(rest, "/")
		home, err := x.HomeDir(name)
		if err != nil || home == "" {
			return "", fmt.Errorf("cannot find the home directory of %q", "~"+name)
		}
		if tail == "" && !strings.Contains(rest, "/") {
			return home, nil
		}
		s = filepath.Join(home, tail)
	}
	return s, nil
}

// Rule names of the resolution order (REQ-INC-004).
const (
	RuleAbsolute  = "absolute path"
	RuleIncluding = "including file directory"
	RuleEntry     = "entry file directory"
	RuleCwd       = "working directory"
	RuleNetlist   = "netlist search path"
	RuleUser      = "user search path"
)

// Context is what relative paths are resolved against.
type Context struct {
	IncludingDir string   // directory of the including file
	EntryDir     string   // directory of the side's first entry file
	Cwd          string   // "" for uploaded inputs
	NetlistPaths []string // .option search, in order of declaration
	UserPaths    []string // side-specific, common, NVN_INCLUDE_PATH, config
	// Seen, when set, is told each path tried and what was found there
	// (nil: nothing). It may be called concurrently.
	Seen func(path string, st fs.FileInfo)
}

// Candidate is a path tried by one rule.
type Candidate struct {
	Path string
	Rule string
	// Dir is the directory the path was resolved from ("" for an
	// absolute path).
	Dir string
}

// Result of a resolution.
type Result struct {
	Path string // absolute, cleaned
	Rule string
	// Dir is the directory the path was resolved from ("" for an
	// absolute path).
	Dir string
	// Others are existing files found by later rules that are different
	// files (REQ-INC-005).
	Others []Candidate
}

// ErrNotFound is returned when no rule finds a file.
var ErrNotFound = errors.New("file not found")

// NotRegularError reports a path that exists but is not a regular file.
type NotRegularError struct{ Path string }

func (e *NotRegularError) Error() string { return e.Path + " is not a regular file" }

// Stat is os.Stat; tests replace it.
var Stat = os.Stat

// Candidates lists the paths tried for p, in resolution order.
func (c Context) Candidates(p string) []Candidate {
	if filepath.IsAbs(p) {
		return []Candidate{{filepath.Clean(p), RuleAbsolute, ""}}
	}
	var out []Candidate
	add := func(dir, rule string) {
		if dir != "" {
			out = append(out, Candidate{filepath.Join(dir, p), rule, dir})
		}
	}
	add(c.IncludingDir, RuleIncluding)
	add(c.EntryDir, RuleEntry)
	add(c.Cwd, RuleCwd)
	for _, d := range c.NetlistPaths {
		add(d, RuleNetlist)
	}
	for _, d := range c.UserPaths {
		add(d, RuleUser)
	}
	return out
}

// Resolve finds the file an include path names: the first candidate that
// is an existing regular file wins. Different files found by other rules
// are reported in Result.Others.
func (c Context) Resolve(p string) (Result, error) {
	var res Result
	var first fs.FileInfo
	var notRegular string
	for _, cand := range c.Candidates(p) {
		st, err := Stat(cand.Path)
		if err != nil {
			st = nil
		}
		if c.Seen != nil {
			c.Seen(cand.Path, st)
		}
		if err != nil {
			continue
		}
		if !st.Mode().IsRegular() {
			if notRegular == "" {
				notRegular = cand.Path
			}
			continue
		}
		abs, err := filepath.Abs(cand.Path)
		if err != nil {
			continue
		}
		if first == nil {
			first, res.Path, res.Rule, res.Dir = st, abs, cand.Rule, cand.Dir
			continue
		}
		if !os.SameFile(first, st) && !containsPath(res.Others, abs) {
			res.Others = append(res.Others, Candidate{abs, cand.Rule, cand.Dir})
		}
	}
	if first == nil {
		if notRegular != "" {
			return res, &NotRegularError{notRegular}
		}
		return res, ErrNotFound
	}
	return res, nil
}

func containsPath(cs []Candidate, p string) bool {
	for _, c := range cs {
		if c.Path == p {
			return true
		}
	}
	return false
}
