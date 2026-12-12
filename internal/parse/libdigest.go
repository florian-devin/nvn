package parse

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/source"
)

// libPath is the library path of a resolved file
// (specs/comparison/model-libraries.md#encrypted-blocks-and-verilog-a):
// its path relative to the include search path entry that found it, or
// to the entry directory of the side for the other rules (the including
// file's directory is below or beside it), with / separators. A file
// named by an absolute path keeps it.
func (a *assembler) libPath(res include.Result) string {
	base := a.entryDir
	switch res.Rule {
	case include.RuleAbsolute:
		base = ""
	case include.RuleNetlist, include.RuleUser:
		base = res.Dir
	}
	if base != "" {
		if rel, err := filepath.Rel(base, res.Path); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(res.Path)
}

// setLibPath records the library path of a file the first time the
// side (or, in the second pass of library mode, the section) reaches it.
func (a *assembler) setLibPath(id ir.FileID, p string) {
	if a.shared != nil {
		if u := a.uses[id]; u != nil && u.libPath == "" {
			u.libPath = p
		}
		return
	}
	if int(id) < len(a.nl.Files) && a.nl.Files[id].LibPath == "" {
		a.nl.Files[id].LibPath = p
	}
}

// protectStarts lists the first lines of the encrypted blocks of a file
// result, in file order, whatever sections and conditionals select: the
// ordinals of REQ-CMP-088 do not depend on the section reading the file.
func protectStarts(r *fileResult) []int32 {
	var out []int32
	region := ""
	for ci := range r.chunks {
		for _, it := range r.chunks[ci].items {
			switch {
			case region != "":
				if it.Kind == item.SkipEnd && it.Name == region {
					region = ""
				}
			case it.Kind == item.SkipStart:
				region = it.Name
				if it.Name == "protect" {
					out = append(out, it.Loc.Line)
				}
			}
		}
	}
	return out
}

// digest completes the encrypted blocks and Verilog-A includes of the
// sections of a library side (REQ-CMP-088): the ordinal of every block
// in its file and the SHA-256 of its lines, and the SHA-256 of every
// Verilog-A file found. A file is read once per side, however many
// sections reach it; files are read in parallel.
func digest(o *Options, lib *Library, out []*assembler) {
	results := map[ir.FileID]*fileResult{}
	blocks := map[ir.FileID]map[int32]int32{} // start line → end line (0: end of file)
	ahdl := map[string]string{}
	for _, a := range out {
		for id, u := range a.uses {
			results[id] = u.r
		}
		for _, e := range a.nl.Encrypted {
			if blocks[e.Loc.File] == nil {
				blocks[e.Loc.File] = map[int32]int32{}
			}
			var end int32
			if e.End.Valid() {
				end = e.End.Line
			}
			blocks[e.Loc.File][statementEnd(e.Loc)] = end
		}
		for _, inc := range a.nl.Includes {
			if inc.Status == ir.IncAHDL && inc.Target != "" {
				ahdl[inc.Target] = ""
			}
		}
	}
	type job struct {
		id     ir.FileID
		path   string
		ahdl   bool
		starts []int32 // last lines of the start statements, sorted
		ends   []int32
		sums   []string
	}
	var jobs []*job
	ids := make([]ir.FileID, 0, len(blocks))
	for id := range blocks {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		j := &job{id: id, path: lib.Files[id].Path}
		for s := range blocks[id] {
			j.starts = append(j.starts, s)
		}
		sort.Slice(j.starts, func(x, y int) bool { return j.starts[x] < j.starts[y] })
		for _, s := range j.starts {
			j.ends = append(j.ends, blocks[id][s])
		}
		jobs = append(jobs, j)
	}
	paths := make([]string, 0, len(ahdl))
	for p := range ahdl {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		jobs = append(jobs, &job{path: p, ahdl: true})
	}
	o.Pool.For(len(jobs), func(k int) {
		j := jobs[k]
		var err error
		if j.ahdl {
			var s string
			s, err = fileSum(j.path)
			j.sums = []string{s}
		} else {
			j.sums, err = blockSums(j.path, j.starts, j.ends)
		}
		if err != nil {
			j.sums = nil
		}
	})
	sums := map[ir.FileID]map[int32]string{}
	for _, j := range jobs {
		if j.ahdl {
			if len(j.sums) == 1 {
				ahdl[j.path] = j.sums[0]
			}
			continue
		}
		m := map[int32]string{}
		for i, s := range j.starts {
			if i < len(j.sums) {
				m[s] = j.sums[i]
			}
		}
		sums[j.id] = m
	}
	ordinals := map[ir.FileID]map[int32]int{}
	for id := range blocks {
		m := map[int32]int{}
		if r := results[id]; r != nil {
			for i, l := range protectStarts(r) {
				m[l] = i + 1
			}
		}
		ordinals[id] = m
	}
	for _, a := range out {
		for i := range a.nl.Encrypted {
			e := &a.nl.Encrypted[i]
			e.Ordinal = ordinals[e.Loc.File][e.Loc.Line]
			e.SHA256 = sums[e.Loc.File][statementEnd(e.Loc)]
		}
		for i := range a.nl.Includes {
			if inc := &a.nl.Includes[i]; inc.Status == ir.IncAHDL && inc.Target != "" {
				inc.SHA256 = ahdl[inc.Target]
			}
		}
	}
}

// statementEnd is the last line of a statement.
func statementEnd(l ir.Loc) int32 {
	if l.EndLine > l.Line {
		return l.EndLine
	}
	return l.Line
}

// blockSums returns the SHA-256 of the lines of each block of a file: the
// lines after starts[i] and before ends[i] (to the end of the file when
// ends[i] is 0), each ending with LF whatever the file uses.
func blockSums(path string, starts, ends []int32) ([]string, error) {
	f, err := source.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	rc, err := f.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	hs := make([]interface {
		io.Writer
		Sum([]byte) []byte
	}, len(starts))
	for i := range hs {
		hs[i] = sha256.New()
	}
	br := bufio.NewReaderSize(rc, 1<<16)
	var line int32
	k := 0 // blocks are disjoint and sorted: the first one not ended
	for {
		text, err := br.ReadString('\n')
		if text == "" && err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		line++
		text = strings.TrimRight(text, "\r\n")
		for k < len(starts) && ends[k] != 0 && line >= ends[k] {
			k++
		}
		if k < len(starts) && line > starts[k] {
			_, _ = io.WriteString(hs[k], text)
			_, _ = io.WriteString(hs[k], "\n")
		}
		if err != nil {
			break
		}
	}
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = hex.EncodeToString(h.Sum(nil))
	}
	return out, nil
}

// fileSum returns the SHA-256 of the bytes of a file.
func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
