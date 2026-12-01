package compare_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/gen"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// benchFiles writes the schematic and the DSPF extraction of the
// tools/gennetlist family (NVN_BENCH_CELLS inverters, 3 sub-nodes per
// net) to a temporary directory.
func benchFiles(b testing.TB, cells int) (string, string) {
	dir := b.TempDir()
	write := func(name string, s gen.Spec) string {
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			b.Fatal(err)
		}
		if err := gen.Write(f, s); err != nil {
			b.Fatal(err)
		}
		if err := f.Close(); err != nil {
			b.Fatal(err)
		}
		return p
	}
	return write("sch.cir", gen.Spec{Format: gen.Schematic, Cells: cells}),
		write("ext.dspf", gen.Spec{Format: gen.DSPF, Cells: cells, SubNodes: 3})
}

func benchCells() int {
	if n, err := strconv.Atoi(os.Getenv("NVN_BENCH_CELLS")); err == nil && n > 0 {
		return n
	}
	return 20000
}

// BenchmarkCompare measures the end-to-end comparison (parse both sides,
// compare, classify) of a schematic against its DSPF extraction. Class M
// is NVN_BENCH_CELLS=250000 (500 k devices, about 200 MB of DSPF).
func BenchmarkCompare(b *testing.B) {
	pa, pb := benchFiles(b, benchCells())
	pool := parallel.New(runtime.GOMAXPROCS(0))
	b.ResetTimer()
	for range b.N {
		stages := map[string]time.Duration{}
		t0 := time.Now()
		last, lastName := t0, "parse"
		mark := func(s string) {
			now := time.Now()
			stages[lastName] += now.Sub(last)
			last, lastName = now, s
		}
		load := func(p string, side ir.Side) *ir.Netlist {
			po := parse.DefaultOptions()
			po.Side, po.Entries, po.Pool = side, []string{p}, pool
			return parse.Load(po)
		}
		a, bn := load(pa, ir.SideA), load(pb, ir.SideB)
		o := compare.Defaults()
		_ = o.ApplyPreset(compare.DefaultPreset)
		c := compare.Run(a, bn, o, compare.Env{Pool: pool, Progress: mark})
		mark("classify")
		r := c.Classify("bench")
		mark("end")
		if r.Summary.Differences != 0 {
			b.Fatalf("%d differences", r.Summary.Differences)
		}
		for _, s := range []string{"parse", "elaborate", "normalize", "reduce", "match", "classify"} {
			b.ReportMetric(stages[s].Seconds(), s+"-s")
		}
	}
}

// Covers: REQ-GEN-025
func TestCancelInsideElaborationAndMatching(t *testing.T) {
	pa, pb := benchFiles(t, 5000)
	pool := parallel.New(2)
	load := func(p string, side ir.Side) *ir.Netlist {
		po := parse.DefaultOptions()
		po.Side, po.Entries, po.Pool = side, []string{p}, pool
		return parse.Load(po)
	}
	a, bn := load(pa, ir.SideA), load(pb, ir.SideB)
	o := compare.Defaults()
	_ = o.ApplyPreset(compare.DefaultPreset)

	// Cancelled while elaborating side A: side B is never elaborated.
	// Elaboration polls from several workers at once.
	var polls atomic.Int64
	c := compare.Run(a, bn, o, compare.Env{Pool: pool, Cancelled: func() bool { polls.Add(1); return true }})
	if !c.Cancelled || c.A.Design == nil || !c.A.Design.Cancelled || c.B.Design != nil || polls.Load() == 0 {
		t.Fatalf("elaboration: cancelled=%v polls=%d", c.Cancelled, polls.Load())
	}

	// Cancelled once matching started: refinement stops.
	stage := ""
	c = compare.Run(a, bn, o, compare.Env{Pool: pool, Progress: func(s string) { stage = s },
		Cancelled: func() bool { return stage == "match" }})
	if !c.Cancelled || c.Match == nil || !c.Match.Cancelled || c.Match.Stats.Rounds != 0 {
		t.Fatalf("matching: cancelled=%v match=%+v", c.Cancelled, c.Match)
	}

	// Not cancelled: the same inputs compare as identical.
	c = compare.Run(a, bn, o, compare.Env{Pool: pool, Cancelled: func() bool { return false }})
	if c.Cancelled || c.Classify("test").Summary.Differences != 0 {
		t.Fatal("a run that is not cancelled must complete")
	}
}
