package source

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `title line
* comment
.subckt inv a y
M1 y a 0 0 nch
+ w=1u
* inner comment
+ l=40n
$ dollar comment
; semicolon
! bang

R1 a b 1k \
c2 (a b) capacitor c=1f
.ends
// spectre comment
X1 a b inv
`

func chunksOf(t *testing.T, data []byte, cs int64) []Chunk {
	t.Helper()
	r := bytes.NewReader(data)
	var out []Chunk
	for k := 0; k < NominalChunks(int64(len(data)), cs); k++ {
		c, err := ReadChunk(r, int64(len(data)), k, cs)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// Covers: REQ-PAR-050
func TestChunksPartitionTheFile(t *testing.T) {
	data := []byte(sample)
	starts := map[int64]bool{0: true}
	for cs := int64(1); cs <= int64(len(data))+1; cs++ {
		var joined []byte
		next := int64(0)
		for _, c := range chunksOf(t, data, cs) {
			if c.Start != next {
				t.Fatalf("cs=%d chunk %d starts at %d, want %d", cs, c.Index, c.Start, next)
			}
			next += int64(len(c.Data))
			joined = append(joined, c.Data...)
			if len(c.Data) > 0 {
				starts[c.Start] = true
			}
		}
		if !bytes.Equal(joined, data) {
			t.Fatalf("cs=%d: chunks do not rebuild the file", cs)
		}
	}
	// Only real statement starts are used.
	for off := range starts {
		if off == 0 {
			continue
		}
		line := string(data[off:])
		line = line[:strings.IndexByte(line, '\n')]
		switch line {
		case ".subckt inv a y", "M1 y a 0 0 nch", "R1 a b 1k \\", ".ends", "X1 a b inv":
		default:
			t.Errorf("chunk starts on %q", line)
		}
	}
}

func TestAlignAfterBackslash(t *testing.T) {
	data := []byte("a b \\  \nc d\ne f\n")
	got, err := AlignStart(bytes.NewReader(data), int64(len(data)), 1)
	if err != nil || got != int64(strings.Index(string(data), "e f")) {
		t.Errorf("AlignStart = %d, %v", got, err)
	}
}

// Covers: REQ-PAR-053
func TestCheckpointsDoNotDependOnChunkSize(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < 5*CheckpointInterval; i++ {
		fmt.Fprintf(&b, "R%d a%d b%d %d\n", i, i, i, i)
		if i%997 == 0 {
			b.WriteString(strings.Repeat("x", 70000) + "\n") // a line longer than the interval
		}
	}
	data := []byte(b.String())
	want := checkpoints(t, data, int64(len(data))+1)
	if len(want) < 5 {
		t.Fatalf("only %d checkpoints", len(want))
	}
	for i, cp := range want {
		if cp.Offset < int64(i)*CheckpointInterval || cp.Offset != 0 && data[cp.Offset-1] != '\n' {
			t.Fatalf("checkpoint %d = %+v is not the first line start after %d", i, cp, int64(i)*CheckpointInterval)
		}
		if n := int64(bytes.Count(data[:cp.Offset], []byte("\n"))) + 1; n != cp.Line {
			t.Fatalf("checkpoint %d line %d, want %d", i, cp.Line, n)
		}
	}
	for _, cs := range []int64{64, 1000, 65536, 100000} {
		got := checkpoints(t, data, cs)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("chunk size %d: checkpoints differ", cs)
		}
	}
}

func checkpoints(t *testing.T, data []byte, cs int64) []Checkpoint {
	var all []Checkpoint
	line := int64(1)
	prevLast := int64(-1)
	for _, c := range chunksOf(t, data, cs) {
		if len(c.Data) == 0 {
			continue
		}
		l := ScanLines(c)
		all = append(all, FirstLineCheckpoints(prevLast, c.Start, line)...)
		for _, cp := range l.Checkpoints {
			all = append(all, Checkpoint{cp.Offset, cp.Line + line})
		}
		line += l.Newlines
		prevLast = l.LastLineStart
	}
	return all
}

func TestGzipChunks(t *testing.T) {
	dir := t.TempDir()
	var raw strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&raw, "R%d a b 1k\n+ m=1\n* c\n", i)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte(raw.String()))
	zw.Close()
	path := filepath.Join(dir, "a.sp.gz")
	if err := os.WriteFile(path, gz.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, cs := range []int64{64, 4096, 1 << 20} {
		out := make(chan Chunk, 4)
		errc := make(chan error, 1)
		go func() { errc <- f.GzipChunks(cs, out) }()
		var joined []byte
		n := 0
		for c := range out {
			if c.Index != n || c.Start != int64(len(joined)) {
				t.Fatalf("cs=%d: chunk %d at %d", cs, c.Index, c.Start)
			}
			if c.Start > 0 && !bytes.HasPrefix(c.Data, []byte("R")) {
				t.Fatalf("cs=%d: chunk starts with %q", cs, c.Data[:min(10, len(c.Data))])
			}
			joined = append(joined, c.Data...)
			n++
		}
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
		if string(joined) != raw.String() {
			t.Fatalf("cs=%d: decompressed chunks differ", cs)
		}
	}
}

func TestBinary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bin")
	os.WriteFile(path, []byte("abc\x00def"), 0o600)
	if _, err := Open(path); err != ErrBinary {
		t.Errorf("Open = %v, want ErrBinary", err)
	}
}
