// Package discover finds the entry files of a folder entry path
// (specs/input/sources.md#folders, REQ-IN-004).
package discover

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/detect"
	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/source"
)

// ScanLimit is the number of bytes of each candidate read by the include
// pre-scan: include statements are near the start of files, and the
// largest extraction outputs are never read whole for discovery.
const ScanLimit = 64 << 20

// Options of a discovery.
type Options struct {
	Recursive    bool
	Expander     include.Expander
	IncludePaths []string
	Cwd          string
	// Pool runs the per-file checks and pre-scans; nil means one worker.
	Pool *parallel.Pool
	// Seen, when set, is told each folder, file and include path looked
	// up and what was found there (nil: nothing). It may be called
	// concurrently.
	Seen func(path string, st fs.FileInfo)
}

// Result of a discovery.
type Result struct {
	Folder  ir.Folder
	Entries []string // in natural order
	Diags   ir.Diags
}

type candidate struct {
	path     string
	included bool
}

// Folder discovers the entry files of a folder: it lists the netlist
// files (sub-folders with Recursive), pre-scans them for include
// statements, and takes as entry files the candidates that no other
// candidate includes.
func Folder(dir string, o Options) Result {
	res := Result{Folder: ir.Folder{Path: dir, Files: []ir.FolderFile{}}}
	var files []string
	ignored := map[string]string{}
	seenDirs := map[string]bool{}
	var walk func(d string)
	walk = func(d string) {
		real, err := filepath.EvalSymlinks(d)
		if err != nil || seenDirs[real] {
			return // unreadable, or a symbolic link loop
		}
		seenDirs[real] = true
		if o.Seen != nil {
			// The folder before its list: a file added later changes it.
			st, err := os.Stat(d)
			if err != nil {
				st = nil
			}
			o.Seen(d, st)
		}
		ents, err := os.ReadDir(d)
		if err != nil {
			ignored[d] = "folder not readable"
			return
		}
		names := make([]string, 0, len(ents))
		for _, e := range ents {
			names = append(names, e.Name())
		}
		sort.Slice(names, func(i, j int) bool { return NaturalLess(names[i], names[j]) })
		for _, n := range names {
			if strings.HasPrefix(n, ".") {
				continue // hidden
			}
			p := filepath.Join(d, n)
			st, err := os.Stat(p) // follows symbolic links
			if o.Seen != nil {
				if err != nil {
					st = nil
				}
				o.Seen(p, st)
			}
			switch {
			case err != nil:
				ignored[p] = "not readable"
			case st.IsDir():
				if o.Recursive {
					walk(p)
				} else {
					ignored[p] = "folder (use --recursive)"
				}
			case !st.Mode().IsRegular():
				ignored[p] = "not a regular file"
			default:
				files = append(files, p)
			}
		}
	}
	walk(dir)
	pool := o.Pool
	if pool == nil {
		pool = parallel.New(1)
	}

	// Candidates: the checks read every file's head, in parallel; results
	// are taken in listing order. Two paths to the same file (symbolic
	// links) give one candidate, the first in natural order.
	reasons := make([]string, len(files))
	reals := make([]string, len(files))
	pool.For(len(files), func(i int) {
		reasons[i] = check(files[i])
		if r, err := filepath.EvalSymlinks(files[i]); err == nil {
			reals[i] = r
		} else {
			reals[i] = files[i]
		}
	})
	var cands []*candidate
	firstOf := map[string]string{}
	for i, p := range files {
		switch {
		case reasons[i] != "":
			ignored[p] = reasons[i]
		case firstOf[reals[i]] != "":
			ignored[p] = "same file as " + rel(dir, firstOf[reals[i]])
		default:
			firstOf[reals[i]] = p
			cands = append(cands, &candidate{path: p})
		}
	}

	// Include graph between candidates.
	byPath := map[string]*candidate{}
	for _, c := range cands {
		byPath[c.path] = c
	}
	// Pre-scan in parallel; the graph is built in candidate order.
	incs := make([][]string, len(cands))
	pool.For(len(cands), func(i int) { incs[i] = includes(cands[i].path) })
	edges := map[*candidate][]*candidate{}
	for ci, c := range cands {
		for _, inc := range incs[ci] {
			x, err := o.Expander.Expand(inc)
			if err != nil {
				continue
			}
			ctx := include.Context{IncludingDir: filepath.Dir(c.path), EntryDir: dir, Cwd: o.Cwd, UserPaths: o.IncludePaths, Seen: o.Seen}
			r, err := ctx.Resolve(x)
			if err != nil {
				continue
			}
			if t := byPath[r.Path]; t != nil && t != c {
				t.included = true
				edges[c] = append(edges[c], t)
			}
		}
	}
	// Roots: candidates not included by another one. Files only reached
	// through an include cycle get their first file as a root.
	reached := map[*candidate]bool{}
	var mark func(c *candidate)
	mark = func(c *candidate) {
		if reached[c] {
			return
		}
		reached[c] = true
		for _, t := range edges[c] {
			mark(t)
		}
	}
	var roots []*candidate
	for _, c := range cands {
		if !c.included {
			roots = append(roots, c)
			mark(c)
		}
	}
	for _, c := range cands {
		if !reached[c] {
			c.included = false
			roots = append(roots, c)
			mark(c)
		}
	}
	sort.SliceStable(roots, func(i, j int) bool { return NaturalLess(roots[i].path, roots[j].path) })
	for _, r := range roots {
		res.Entries = append(res.Entries, r.path)
	}
	if len(roots) > 1 {
		var names []string
		for _, r := range roots {
			names = append(names, rel(dir, r.path))
		}
		res.Diags.Addf("IN-W-MULTI-ROOT", nil, "%s: %d files are not included by another file; all are entry files: %s",
			dir, len(roots), strings.Join(names, ", "))
	}
	for _, c := range cands {
		role := "entry"
		if c.included {
			role = "included"
		}
		res.Folder.Files = append(res.Folder.Files, ir.FolderFile{Path: c.path, Role: role})
	}
	var ips []string
	for p := range ignored {
		ips = append(ips, p)
	}
	sort.Slice(ips, func(i, j int) bool { return NaturalLess(ips[i], ips[j]) })
	for _, p := range ips {
		res.Folder.Files = append(res.Folder.Files, ir.FolderFile{Path: p, Role: "ignored", Reason: ignored[p]})
		res.Diags.Addf("IN-I-IGNORED", nil, "%s: ignored (%s)", p, ignored[p])
	}
	if len(cands) == 0 {
		res.Diags.Addf("IN-E-NOT-FOUND", nil, "%s: no netlist file in this folder", dir)
	}
	return res
}

func rel(dir, p string) string {
	if r, err := filepath.Rel(dir, p); err == nil {
		return r
	}
	return p
}

// check tells why a file is not a candidate, or "" when it is one: a file
// with a netlist extension, or another file whose head sniffs as a
// netlist.
func check(p string) string {
	f, err := source.Open(p)
	if err != nil {
		if errors.Is(err, source.ErrBinary) {
			return "binary file"
		}
		return "not readable"
	}
	defer func() { _ = f.Close() }()
	if detect.Extension(p) {
		return ""
	}
	head, err := f.Head(detect.HeadSize)
	if err != nil {
		return "not readable"
	}
	if detect.Sniff(head) {
		return ""
	}
	return "not a netlist"
}

// includes returns the paths named by the include statements of a file
// (fast scan of lines, no parse): SPICE .include, .inc and .lib with a
// section or a quoted path, and Spectre include.
func includes(p string) []string {
	f, err := source.Open(p)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	r, err := f.Reader()
	if err != nil {
		return nil
	}
	defer func() { _ = r.Close() }()
	// Lines are read through a fixed buffer: only the start of a long line
	// is looked at (include statements are short), so a long line never
	// stops the scan.
	br := bufio.NewReaderSize(io.LimitReader(r, ScanLimit), 64<<10)
	var out []string
	for {
		line, err := br.ReadSlice('\n')
		for errors.Is(err, bufio.ErrBufferFull) {
			_, err = br.ReadSlice('\n') // the rest of a long line
		}
		if inc, ok := includeOf(line); ok {
			out = append(out, inc)
		}
		if err != nil {
			return out
		}
	}
}

// includeOf returns the path an include statement line names.
func includeOf(line []byte) (string, bool) {
	t := strings.TrimSpace(string(line))
	if t == "" || t[0] == '*' || t[0] == '+' {
		return "", false
	}
	fs := strings.Fields(t)
	kw := strings.ToLower(fs[0])
	switch {
	case (kw == ".include" || kw == ".inc") && len(fs) > 1:
		return include.Unquote(fs[1]), true
	case kw == ".lib" && len(fs) > 1:
		q := fs[1][0] == '\'' || fs[1][0] == '"'
		if len(fs) > 2 || q {
			return include.Unquote(fs[1]), true
		}
	case fs[0] == "include" && len(fs) > 1:
		return include.Unquote(fs[1]), true
	}
	return "", false
}

// NaturalLess orders names with their digit runs compared as numbers
// (cell2 before cell10).
func NaturalLess(a, b string) bool {
	for a != "" && b != "" {
		ca, cb := a[0], b[0]
		if isDigit(ca) && isDigit(cb) {
			i, j := 0, 0
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			na, nb := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			if i != j {
				return i < j
			}
			a, b = a[i:], b[j:]
			continue
		}
		if ca != cb {
			return ca < cb
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
