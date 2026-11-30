package session

import (
	"bufio"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/server/api"
)

var statFile = os.Stat

// maxLineBytes is the longest source line returned; longer lines are cut.
const maxLineBytes = 2000

// readLines reads lines from..from+n-1 (1-based) of a file, starting at
// the closest line checkpoint so that a large file is not read from the
// start (specs/architecture/overview.md#source-locations).
func readLines(f *ir.File, from int64, n int) []string {
	if from < 1 || n <= 0 {
		return nil
	}
	fh, err := os.Open(f.Path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	var r io.Reader = fh
	line := int64(1)
	if f.Gzip {
		gz, err := gzip.NewReader(fh)
		if err != nil {
			return nil
		}
		defer func() { _ = gz.Close() }()
		r = gz
	} else if cps := f.Checkpoints; len(cps) > 0 {
		k := sort.Search(len(cps), func(i int) bool { return cps[i].Line > from }) - 1
		if k >= 0 {
			if _, err := fh.Seek(cps[k].Offset, io.SeekStart); err == nil {
				line = cps[k].Line
			}
		}
	}
	br := bufio.NewReaderSize(r, 64<<10)
	var out []string
	for {
		s, err := readOne(br)
		if err != nil && s == "" {
			// End of file: a final newline does not start another line.
			return out
		}
		if line >= from {
			out = append(out, s)
			if len(out) == n {
				return out
			}
		}
		if err != nil {
			return out
		}
		line++
	}
}

// readOne reads one line without its end, cut at maxLineBytes.
func readOne(br *bufio.Reader) (string, error) {
	var b strings.Builder
	for {
		chunk, isPrefix, err := br.ReadLine()
		if b.Len() < maxLineBytes {
			room := maxLineBytes - b.Len()
			if len(chunk) > room {
				chunk = chunk[:room]
			}
			b.Write(chunk)
		}
		if err != nil {
			return b.String(), err
		}
		if !isPrefix {
			return strings.TrimRight(b.String(), "\r"), nil
		}
	}
}

func readLine(f *ir.File, line int64) string {
	ls := readLines(f, line, 1)
	if len(ls) == 0 {
		return ""
	}
	return ls[0]
}

// Source returns lines of a file of a side (GET /source/{a|b}/{file}),
// at most 2,000 per request. The file is its full path as given in the
// side's file list; other paths are refused.
func (s *Session) Source(letter, file string, from, to int) (api.SourceLines, error) {
	nl, _, err := s.netlist(letter)
	if err != nil {
		return api.SourceLines{}, err
	}
	var f *ir.File
	for _, x := range nl.Files {
		if x.Path == file || filepath.Base(x.Path) == file && f == nil {
			f = x
		}
	}
	if f == nil {
		return api.SourceLines{}, errorf(404, "API-E-NOT-FOUND", "%s is not a file of side %s", file, strings.ToUpper(letter))
	}
	if from < 1 {
		from = 1
	}
	if to < from {
		to = from
	}
	if to-from >= 2000 {
		to = from + 1999
	}
	lines := readLines(f, int64(from), to-from+1)
	if lines == nil {
		lines = []string{}
	}
	return api.SourceLines{File: f.Path, From: from, Lines: lines, Total: f.Lines}, nil
}

// sourceFile returns a file of a side by full path (or base name).
func (s *Session) sourceFile(letter, file string) (*ir.File, error) {
	nl, _, err := s.netlist(letter)
	if err != nil {
		return nil, err
	}
	var f *ir.File
	for _, x := range nl.Files {
		if x.Path == file || filepath.Base(x.Path) == file && f == nil {
			f = x
		}
	}
	if f == nil {
		return nil, errorf(404, "API-E-NOT-FOUND", "%s is not a file of side %s", file, strings.ToUpper(letter))
	}
	return f, nil
}

// Find returns the next line at or after from that contains text,
// case-insensitive, wrapping to the start of the file once
// (GET /source/{a|b}/{file}/find).
func (s *Session) Find(letter, file, text string, from int) (api.SourceFind, error) {
	f, err := s.sourceFile(letter, file)
	if err != nil {
		return api.SourceFind{}, err
	}
	if text == "" {
		return api.SourceFind{}, errorf(400, "API-E-BAD-REQUEST", "text is empty")
	}
	if from < 1 {
		from = 1
	}
	needle := strings.ToLower(text)
	scan := func(start, end int64) int {
		fh, err := os.Open(f.Path)
		if err != nil {
			return 0
		}
		defer fh.Close()
		var r io.Reader = fh
		line := int64(1)
		if f.Gzip {
			gz, err := gzip.NewReader(fh)
			if err != nil {
				return 0
			}
			defer func() { _ = gz.Close() }()
			r = gz
		} else if cps := f.Checkpoints; len(cps) > 0 {
			k := sort.Search(len(cps), func(i int) bool { return cps[i].Line > start }) - 1
			if k >= 0 {
				if _, err := fh.Seek(cps[k].Offset, io.SeekStart); err == nil {
					line = cps[k].Line
				}
			}
		}
		br := bufio.NewReaderSize(r, 64<<10)
		for end <= 0 || line < end {
			l, err := readOne(br)
			if err != nil && l == "" {
				return 0
			}
			if line >= start && strings.Contains(strings.ToLower(l), needle) {
				return int(line)
			}
			if err != nil {
				return 0
			}
			line++
		}
		return 0
	}
	if n := scan(int64(from), 0); n > 0 {
		return api.SourceFind{Line: n}, nil
	}
	if from > 1 {
		if n := scan(1, int64(from)); n > 0 {
			return api.SourceFind{Line: n, Wrapped: true}, nil
		}
	}
	return api.SourceFind{}, nil
}
