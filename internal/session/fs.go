package session

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/server/api"
)

// extensionHints guesses a dialect from a file extension for the file
// browser (specs/input/format-detection.md#extensions).
var extensionHints = map[string]string{
	".sp": "spice", ".spi": "cdl", ".spice": "spice", ".cir": "spice", ".net": "spice", ".ckt": "spice",
	".hsp": "hspice", ".hspice": "hspice", ".lib": "spice", ".inc": "spice", ".mod": "spice",
	".cdl": "cdl", ".scs": "spectre", ".spectre": "spectre", ".dspf": "dspf", ".spf": "dspf", ".pex": "dspf", ".spef": "spef",
	".eldo": "eldo", ".ckt.eldo": "eldo",
}

func hint(name string) string {
	n := strings.ToLower(strings.TrimSuffix(name, ".gz"))
	return extensionHints[filepath.Ext(n)]
}

// List lists a directory for the file browser (REQ-IN-002): directories
// and files the user can read, hidden entries skipped.
func (s *Session) List(dir string) (api.FsList, error) {
	if dir == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		} else {
			dir = "/"
		}
	}
	dir = filepath.Clean(expandHome(dir))
	if !filepath.IsAbs(dir) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return api.FsList{}, errorf(400, "API-E-BAD-REQUEST", "%v", err)
		}
		dir = abs
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return api.FsList{}, errorf(400, "IN-E-NOT-FOUND", "%s: cannot list: %v", dir, unwrap(err))
	}
	out := api.FsList{Path: dir, Parent: filepath.Dir(dir), Entries: []api.FsEntry{}, Recent: s.Recent()}
	if out.Parent == dir {
		out.Parent = ""
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, e.Name())) // follows links
		if err != nil {
			continue
		}
		fe := api.FsEntry{Name: e.Name(), Dir: info.IsDir(), ModTime: info.ModTime().UTC().Format(time.RFC3339)}
		if !fe.Dir {
			if !info.Mode().IsRegular() {
				continue
			}
			fe.Size, fe.Hint = info.Size(), hint(e.Name())
		}
		out.Entries = append(out.Entries, fe)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return naturalLess(a.Name, b.Name)
	})
	return out, nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}

// naturalLess compares names with digit runs as numbers.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// CompletePath completes a typed path (GET /fs/complete): entries of its
// directory that start with its last element; directories end with "/".
func (s *Session) CompletePath(prefix string) api.FsComplete {
	out := api.FsComplete{Completions: []string{}}
	if prefix == "" {
		return out
	}
	p := expandHome(prefix)
	dir, base := filepath.Split(p)
	if dir == "" {
		dir = "."
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range ents {
		name := e.Name()
		if !strings.HasPrefix(name, base) || strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		full := strings.TrimSuffix(prefix, base) + name
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.IsDir() {
			full += "/"
		}
		out.Completions = append(out.Completions, full)
		if len(out.Completions) == 50 {
			break
		}
	}
	sort.Slice(out.Completions, func(i, j int) bool { return naturalLess(out.Completions[i], out.Completions[j]) })
	return out
}
