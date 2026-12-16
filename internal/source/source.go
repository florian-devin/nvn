// Package source reads netlist files in fixed-size chunks that start on
// statement boundaries (specs/parsing/chunked-parsing.md).
package source

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// DefaultChunkSize is the nominal chunk size. It does not depend on the
// number of workers, so chunk boundaries are the same on every machine.
const DefaultChunkSize = 16 << 20

// CheckpointInterval is the distance between line checkpoints (REQ-PAR-053).
const CheckpointInterval = 64 << 10

// BinarySniff is the number of leading bytes checked for a NUL byte.
const BinarySniff = 8 << 10

// ErrBinary is returned for a file that contains a NUL byte in its first
// BinarySniff bytes (IN-E-BINARY).
var ErrBinary = errors.New("file looks binary")

// IsGzip reports whether a path names a gzip file (by extension).
func IsGzip(path string) bool { return strings.HasSuffix(strings.ToLower(path), ".gz") }

// Chunk is a part of a file that starts on a statement start and ends where
// the next chunk starts.
type Chunk struct {
	Index int
	Start int64 // offset in the (decompressed) stream
	Data  []byte
}

// NominalChunks returns the number of chunks of a file of the given size.
func NominalChunks(size, chunkSize int64) int {
	if size <= 0 {
		return 1
	}
	return int((size + chunkSize - 1) / chunkSize)
}

// ReadChunk reads chunk k of a file with positional reads. Its start is the
// first statement start at or after k×chunkSize (0 for the first chunk);
// its end is the start of chunk k+1. A chunk with no statement start is
// empty.
func ReadChunk(r io.ReaderAt, size int64, k int, chunkSize int64) (Chunk, error) {
	return ReadChunkInto(nil, r, size, k, chunkSize)
}

// ReadChunkInto is ReadChunk reading into buf when it is large enough, so
// that a caller can recycle chunk buffers once a chunk is parsed.
func ReadChunkInto(buf []byte, r io.ReaderAt, size int64, k int, chunkSize int64) (Chunk, error) {
	return ReadChunkAligned(buf, r, size, k, chunkSize, AlignStart)
}

// Aligner returns the first chunk start at or after off: AlignStart
// (statement starts) or AlignLine (any line start).
type Aligner func(r io.ReaderAt, size, off int64) (int64, error)

// ReadChunkAligned is ReadChunkInto with another alignment rule.
func ReadChunkAligned(buf []byte, r io.ReaderAt, size int64, k int, chunkSize int64, align Aligner) (Chunk, error) {
	c := Chunk{Index: k}
	start, err := align(r, size, int64(k)*chunkSize)
	if err != nil {
		return c, err
	}
	end, err := align(r, size, int64(k+1)*chunkSize)
	if err != nil {
		return c, err
	}
	c.Start = start
	if start >= end {
		c.Start = end
		return c, nil
	}
	if n := end - start; int64(cap(buf)) >= n {
		c.Data = buf[:n]
	} else {
		c.Data = make([]byte, n)
	}
	if _, err := r.ReadAt(c.Data, start); err != nil && !errors.Is(err, io.EOF) {
		return c, err
	}
	return c, nil
}

// AlignStart returns the first statement start at or after off, or size
// when there is none. Offset 0 is always a start.
//
// A statement start is the beginning of a line whose first non-blank
// character is not a comment ('*', '//', or an inline-comment character
// '$', ';', '!' used at the start of a line) nor a SPICE continuation '+',
// and whose previous line does not end with a Spectre continuation '\'.
// The rule holds under both SPICE and Spectre lexical rules; lines it
// rejects simply stay in the previous chunk, where they are lexed exactly
// as in a sequential read.
func AlignStart(r io.ReaderAt, size, off int64) (int64, error) {
	if off <= 0 {
		return 0, nil
	}
	if off >= size {
		return size, nil
	}
	const block = 64 << 10
	// Find the first line start p >= off: just after the first '\n' at or
	// after off-1.
	pos := off - 1
	buf := make([]byte, block)
	p := int64(-1)
	for pos < size && p < 0 {
		n, err := r.ReadAt(buf[:min(block, size-pos)], pos)
		if n == 0 && err != nil {
			return 0, err
		}
		if i := bytes.IndexByte(buf[:n], '\n'); i >= 0 {
			p = pos + int64(i) + 1
		}
		pos += int64(n)
	}
	if p < 0 || p >= size {
		return size, nil
	}
	prevBackslash, err := lineEndsWithBackslash(r, p)
	if err != nil {
		return 0, err
	}
	// Examine lines from p.
	lr := &lineReader{r: r, size: size, pos: p, buf: buf}
	for {
		start := lr.pos
		line, err := lr.next()
		if err != nil {
			return 0, err
		}
		if line == nil {
			return size, nil
		}
		if !prevBackslash && isStatementStart(line.head) {
			return start, nil
		}
		prevBackslash = line.backslash
	}
}

// AlignLine returns the first line start at or after off, or size when
// there is none. Offset 0 is always a start. It is the alignment of
// formats without continuation lines (SPEF).
func AlignLine(r io.ReaderAt, size, off int64) (int64, error) {
	if off <= 0 {
		return 0, nil
	}
	if off >= size {
		return size, nil
	}
	const block = 64 << 10
	buf := make([]byte, block)
	for pos := off - 1; pos < size; {
		n, err := r.ReadAt(buf[:min(block, size-pos)], pos)
		if n == 0 && err != nil {
			return 0, err
		}
		if i := bytes.IndexByte(buf[:n], '\n'); i >= 0 {
			return min(pos+int64(i)+1, size), nil
		}
		pos += int64(n)
	}
	return size, nil
}

type lineInfo struct {
	head      []byte // first bytes of the line (up to 2 non-blank bytes)
	backslash bool   // last non-blank character is '\'
}

// lineReader reads lines from a position, keeping only what the alignment
// rule needs, so that long lines cost no memory.
type lineReader struct {
	r    io.ReaderAt
	size int64
	pos  int64
	buf  []byte
}

func (lr *lineReader) next() (*lineInfo, error) {
	if lr.pos >= lr.size {
		return nil, nil
	}
	li := &lineInfo{}
	var headBuf [2]byte
	head := headBuf[:0]
	var last byte
	for lr.pos < lr.size {
		n, err := lr.r.ReadAt(lr.buf[:min(int64(len(lr.buf)), lr.size-lr.pos)], lr.pos)
		if n == 0 && err != nil {
			return nil, err
		}
		chunk := lr.buf[:n]
		end := bytes.IndexByte(chunk, '\n')
		part := chunk
		if end >= 0 {
			part = chunk[:end]
		}
		for _, c := range part {
			if c == ' ' || c == '\t' || c == '\r' {
				continue
			}
			if len(head) < 2 {
				head = append(head, c)
			}
			last = c
		}
		if end >= 0 {
			lr.pos += int64(end) + 1
			break
		}
		lr.pos += int64(n)
	}
	// A line with leading blanks: head holds its first non-blank bytes.
	li.head = append([]byte(nil), head...)
	li.backslash = last == '\\'
	return li, nil
}

// isStatementStart applies the alignment rule to the first two non-blank
// bytes of a line.
func isStatementStart(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	switch head[0] {
	case '*', '+', '$', ';', '!':
		return false
	case '/':
		return len(head) < 2 || head[1] != '/'
	}
	return true
}

// lineEndsWithBackslash reports whether the line that ends just before p
// (p is a line start, p > 0) has '\' as its last non-blank character.
func lineEndsWithBackslash(r io.ReaderAt, p int64) (bool, error) {
	var b [256]byte
	pos := p - 1 // the '\n' of the previous line
	for pos > 0 {
		lo := max(0, pos-int64(len(b)))
		n := pos - lo
		if _, err := r.ReadAt(b[:n], lo); err != nil && !errors.Is(err, io.EOF) {
			return false, err
		}
		for i := n - 1; i >= 0; i-- {
			switch b[i] {
			case ' ', '\t', '\r':
				continue
			case '\\':
				return true, nil
			}
			return false, nil
		}
		pos = lo
	}
	return false, nil
}

// File is an open input file.
type File struct {
	Path string
	f    *os.File
	Size int64 // on-disk size
	Gzip bool
}

// Open opens a file for chunked reading. It fails with ErrBinary when the
// file looks binary.
func Open(path string) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !st.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	sf := &File{Path: path, f: f, Size: st.Size(), Gzip: IsGzip(path)}
	head, err := sf.Head(BinarySniff)
	if err != nil {
		f.Close()
		return nil, err
	}
	if bytes.IndexByte(head, 0) >= 0 {
		f.Close()
		return nil, ErrBinary
	}
	return sf, nil
}

// Close closes the file.
func (f *File) Close() error { return f.f.Close() }

// ReaderAt returns the file for positional reads (uncompressed files only).
func (f *File) ReaderAt() io.ReaderAt { return f.f }

// Head returns up to n leading bytes of the (decompressed) content.
func (f *File) Head(n int) ([]byte, error) {
	var r io.Reader = io.NewSectionReader(f.f, 0, f.Size)
	if f.Gzip {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer func() { _ = zr.Close() }()
		r = zr
	}
	buf := make([]byte, n)
	m, err := io.ReadFull(r, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:m], nil
}

// Reader returns a sequential reader of the (decompressed) content.
func (f *File) Reader() (io.ReadCloser, error) {
	sr := io.NewSectionReader(f.f, 0, f.Size)
	if !f.Gzip {
		return io.NopCloser(sr), nil
	}
	return gzip.NewReader(sr)
}

// GzipChunks decompresses a gzip file in one stream and sends chunks of
// about chunkSize bytes, aligned on statement starts, to out. It closes
// out when done. Chunk boundaries differ from those of the uncompressed
// file, which does not change results (REQ-PAR-052).
func (f *File) GzipChunks(chunkSize int64, out chan<- Chunk) error {
	return f.GzipChunksAligned(chunkSize, out, AlignStart, nil)
}

// GzipChunksAligned is GzipChunks with another alignment rule. When stop
// is closed, no more chunks are sent.
func (f *File) GzipChunksAligned(chunkSize int64, out chan<- Chunk, align Aligner, stop <-chan struct{}) error {
	defer close(out)
	zr, err := gzip.NewReader(io.NewSectionReader(f.f, 0, f.Size))
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	var pending []byte
	var offset int64
	index := 0
	eof := false
	for !eof {
		need := int(chunkSize) + 1
		for len(pending) < need && !eof {
			buf := make([]byte, max(need-len(pending), 64<<10))
			n, err := io.ReadFull(zr, buf)
			pending = append(pending, buf[:n]...)
			if err != nil {
				if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
					return err
				}
				eof = true
			}
		}
		if eof {
			break
		}
		// Cut at the first statement start at or after chunkSize within
		// pending; read more if there is none yet.
		cut, err := align(bytes.NewReader(pending), int64(len(pending)), chunkSize)
		if err != nil {
			return err
		}
		for cut >= int64(len(pending)) && !eof {
			buf := make([]byte, int(chunkSize))
			n, err := io.ReadFull(zr, buf)
			pending = append(pending, buf[:n]...)
			if err != nil {
				if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
					return err
				}
				eof = true
			}
			if cut, err = align(bytes.NewReader(pending), int64(len(pending)), chunkSize); err != nil {
				return err
			}
		}
		if cut >= int64(len(pending)) {
			break
		}
		select {
		case out <- Chunk{Index: index, Start: offset, Data: pending[:cut:cut]}:
		case <-stop:
			return nil
		}
		index++
		offset += cut
		pending = append([]byte(nil), pending[cut:]...)
	}
	if len(pending) > 0 || index == 0 {
		select {
		case out <- Chunk{Index: index, Start: offset, Data: pending}:
		case <-stop:
		}
	}
	return nil
}

// Lines describes the lines of a chunk.
type Lines struct {
	Newlines      int64 // number of '\n' bytes
	LastLineStart int64 // offset of the last line start in the chunk
	// Checkpoints for line starts after the first one, with lines relative
	// to the chunk's first line (0-based).
	Checkpoints []Checkpoint
}

// Checkpoint is a line checkpoint; Line is relative until fixed up.
type Checkpoint struct {
	Offset int64
	Line   int64
}

// ScanLines counts lines and records the checkpoints of a chunk: for every
// multiple b of CheckpointInterval, the first line start at or after b.
// Checkpoints that fall on the chunk's first line are added by
// MergeCheckpoints, which knows the previous chunk.
func ScanLines(c Chunk) Lines {
	l := Lines{LastLineStart: c.Start}
	prev := c.Start
	data := c.Data
	for i := 0; i < len(data); {
		j := bytes.IndexByte(data[i:], '\n')
		if j < 0 {
			break
		}
		i += j + 1
		l.Newlines++
		ls := c.Start + int64(i)
		if i >= len(data) {
			break // end of chunk: the next chunk's first line
		}
		for b := (prev/CheckpointInterval + 1) * CheckpointInterval; b <= ls; b += CheckpointInterval {
			l.Checkpoints = append(l.Checkpoints, Checkpoint{Offset: ls, Line: l.Newlines})
		}
		prev = ls
		l.LastLineStart = ls
	}
	return l
}

// FirstLineCheckpoints returns the checkpoints that land on a chunk's first
// line start: one per multiple of CheckpointInterval in (prevLineStart,
// start]. prevLineStart is -1 for the first chunk.
func FirstLineCheckpoints(prevLineStart, start, line int64) []Checkpoint {
	var cps []Checkpoint
	b := (prevLineStart/CheckpointInterval + 1) * CheckpointInterval
	if prevLineStart < 0 {
		b = 0
	}
	for ; b <= start; b += CheckpointInterval {
		cps = append(cps, Checkpoint{Offset: start, Line: line})
	}
	return cps
}
