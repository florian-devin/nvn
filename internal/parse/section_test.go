package parse

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/florian-devin/nvn/internal/gen"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// loadChunks loads a DSPF text with a chunk size and returns its cell
// "chain" and the number of chunks parsed twice.
func loadChunks(t *testing.T, data []byte, gz bool, chunk int64) (*ir.Subckt, int64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chain.dspf")
	if gz {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		path, data = path+".gz", b.Bytes()
	}
	writeFile(t, path, data)
	o := DefaultOptions()
	o.Entries, o.ChunkSize, o.Pool, o.Progress = []string{path}, chunk, parallel.New(4), &Progress{}
	sub := Load(o).Subckts["chain"]
	if sub == nil || sub.Parasitics == nil {
		t.Fatal("cell chain not read")
	}
	return sub, o.Progress.Reparsed.Load()
}

// The chunks of the net sections of a DSPF file are parsed once: parsed
// first as designed elements, they would be in memory all together.
//
// Covers: REQ-CMP-033, REQ-PAR-052
func TestDSPFChunksParsedOnce(t *testing.T) {
	var b bytes.Buffer
	if err := gen.Write(&b, gen.Spec{Format: gen.DSPF, Cells: 20, SubNodes: 200}); err != nil {
		t.Fatal(err)
	}
	for _, gz := range []bool{false, true} {
		want, _ := loadChunks(t, b.Bytes(), gz, 1<<30)
		got, twice := loadChunks(t, b.Bytes(), gz, 4096)
		if twice != 0 {
			t.Errorf("gzip %v: %d chunks parsed twice", gz, twice)
		}
		if len(got.Elements) != 40 || got.Parasitics.Resistors != want.Parasitics.Resistors || got.Parasitics.Capacitors != want.Parasitics.Capacitors {
			t.Errorf("gzip %v: %d elements, %d R, %d C; in one chunk: %d, %d, %d", gz, len(got.Elements), got.Parasitics.Resistors, got.Parasitics.Capacitors,
				len(want.Elements), want.Parasitics.Resistors, want.Parasitics.Capacitors)
		}
	}
}

// The chunks of an instance section made of resistors that nothing tells
// from parasitic ones are assumed to be in a net section, then parsed
// again: the result is that of a single chunk.
//
// Covers: REQ-PAR-052
func TestDSPFLongInstanceSection(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("*|DSPF 1.3\n*|DELIMITER :\n.SUBCKT chain A B\n*|NET A 1f\n*|P (A B 0)\nR1 A A:1 1\nC1 A:1 0 1f\n* Instance Section\n")
	const n = 20000
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "Rd%d A B 1k\n", i)
	}
	b.WriteString(".ENDS\n")
	names := func(s *ir.Subckt) (out []string) {
		for _, e := range s.Elements {
			out = append(out, e.Name)
		}
		return out
	}
	for _, gz := range []bool{false, true} {
		want, _ := loadChunks(t, b.Bytes(), gz, 1<<30)
		got, twice := loadChunks(t, b.Bytes(), gz, 4096)
		if len(want.Elements) != n || !reflect.DeepEqual(names(got), names(want)) || got.Parasitics.Resistors != 1 {
			t.Errorf("gzip %v: %d elements and %d parasitic R, want %d and 1", gz, len(got.Elements), got.Parasitics.Resistors, n)
		}
		if twice == 0 {
			t.Errorf("gzip %v: no chunk parsed twice, the test checks nothing", gz)
		}
	}
}
