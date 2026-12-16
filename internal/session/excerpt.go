package session

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync/atomic"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/lex"
)

// The byte-range re-scan of a DSPF side (REQ-CMP-061): every capacitor of
// a net pair is written in the *|NET section of one of its two nets, and
// the sub-nodes of a net are resolved by that net's section alone. A
// re-scan of a pair therefore only needs the file header (DSPF records
// and the .SUBCKT line) and the two sections. They are copied, from the
// line checkpoints of the load, into a small private file that the two
// passes read instead of the side; locations are mapped back to the
// original lines.

// rescanExcerpts counts the re-scans answered from an excerpt (tests).
var rescanExcerpts atomic.Int64

// excerpt is a temporary DSPF file made of parts of a side's file.
type excerpt struct {
	dir  string
	path string
	file ir.FileID
	// parts map excerpt lines to original lines: part i starts at
	// excerpt line at[i] and original line from[i].
	at, from []int32
}

func (x *excerpt) remove() { _ = os.RemoveAll(x.dir) }

// origin maps a location of the excerpt to the side's file.
func (x *excerpt) origin(l ir.Loc) ir.Loc {
	i := sort.Search(len(x.at), func(i int) bool { return x.at[i] > l.Line }) - 1
	if i < 0 {
		return ir.Loc{}
	}
	d := x.from[i] - x.at[i]
	l.File, l.Line = x.file, l.Line+d
	if l.EndLine != 0 {
		l.EndLine += d
	}
	return l
}

// dspfExcerpt builds the excerpt of the sections of the nets whose keys
// are in keys. It returns nil when the side is not a single plain DSPF
// file or none of the nets has a section.
func dspfExcerpt(nl *ir.Netlist, keys []map[string]bool) (*excerpt, error) {
	// Only a side made of the DSPF file alone: another file (a wrapper
	// defining parameters, an include) would be missing from the excerpt
	// and could change how its values read.
	if nl.DSPF == nil || len(nl.DSPF.Nets) == 0 || len(nl.Files) != 1 {
		return nil, nil
	}
	file := nl.DSPF.Nets[0].Loc.File
	var starts []int64 // first lines of the wanted sections
	first := int64(-1) // first line of the first section
	for _, n := range nl.DSPF.Nets {
		if n.Loc.File != file {
			return nil, nil // sections in several files
		}
		line := int64(n.Loc.Line)
		if first < 0 || line < first {
			first = line
		}
		k := ir.Key(n.Name)
		for _, ks := range keys {
			if ks[k] || ks[n.Name] {
				starts = append(starts, line)
				break
			}
		}
	}
	if len(starts) == 0 || int(file) >= len(nl.Files) || nl.Files[file].Gzip || nl.Files[file].Dialect == ir.SPEF {
		return nil, nil
	}
	f := nl.Files[file]
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	dir, err := os.MkdirTemp("", "nvn-rescan-")
	if err != nil {
		return nil, err
	}
	x := &excerpt{dir: dir, path: filepath.Join(dir, "excerpt.dspf"), file: file}
	ok := false
	defer func() {
		if !ok {
			x.remove()
		}
	}()
	out, err := os.OpenFile(x.path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	w := bufio.NewWriterSize(out, 1<<20)
	in, err := os.Open(f.Path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	line := int32(1) // next line of the excerpt
	copyPart := func(from int64, header bool) error {
		x.at, x.from = append(x.at, line), append(x.from, int32(from))
		br, err := linesFrom(in, f, from)
		if err != nil {
			return err
		}
		for n := from; ; n++ {
			s, err := br.ReadSlice('\n')
			if len(s) == 0 && err != nil {
				return nil
			}
			if err == bufio.ErrBufferFull {
				// A line longer than the buffer: copy it in pieces.
				for err == bufio.ErrBufferFull {
					_, _ = w.Write(s)
					s, err = br.ReadSlice('\n')
				}
			}
			if header && n >= first || !header && n > from && sectionEnd(s) {
				return nil
			}
			_, _ = w.Write(s)
			if len(s) == 0 || s[len(s)-1] != '\n' {
				_ = w.WriteByte('\n')
			}
			line++
			if err == io.EOF {
				return nil
			} else if err != nil {
				return err
			}
		}
	}
	if err := copyPart(1, true); err != nil {
		return nil, err
	}
	for _, st := range starts {
		if err := copyPart(st, false); err != nil {
			return nil, err
		}
	}
	_, _ = w.WriteString(".ENDS\n")
	if err := w.Flush(); err != nil {
		return nil, err
	}
	ok = true
	return x, nil
}

// sectionEnd reports whether a line ends a *|NET section: the next
// section, the instance section, or the end of the subcircuit.
func sectionEnd(s []byte) bool {
	t := bytes.TrimLeft(s, " \t")
	switch {
	case bytes.HasPrefix(t, []byte("*|")):
		r := bytes.TrimLeft(t[2:], " \t")
		return len(r) >= 3 && bytes.EqualFold(r[:3], []byte("NET")) && (len(r) == 3 || r[3] == ' ' || r[3] == '\t')
	case bytes.HasPrefix(t, []byte("*")):
		return lex.IsInstanceSection(bytes.TrimRight(t[1:], "\r\n"))
	case bytes.HasPrefix(t, []byte(".")):
		kw := bytes.ToLower(t[1:min(len(t), 5)])
		return bytes.HasPrefix(kw, []byte("ends")) || bytes.HasPrefix(kw, []byte("eom"))
	}
	return false
}

// linesFrom returns a reader positioned at line from (1-based) of f,
// starting at the closest line checkpoint.
func linesFrom(fh *os.File, f *ir.File, from int64) (*bufio.Reader, error) {
	off, line := int64(0), int64(1)
	cps := f.Checkpoints
	if k := sort.Search(len(cps), func(i int) bool { return cps[i].Line > from }) - 1; k >= 0 {
		off, line = cps[k].Offset, cps[k].Line
	}
	if _, err := fh.Seek(off, io.SeekStart); err != nil {
		return nil, err
	}
	br := bufio.NewReaderSize(fh, 1<<20)
	for ; line < from; line++ {
		if _, err := br.ReadSlice('\n'); err != nil && err != bufio.ErrBufferFull {
			return br, err
		} else if err == bufio.ErrBufferFull {
			line-- // the rest of a long line
		}
	}
	return br, nil
}
