package parse

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/florian-devin/nvn/internal/gen"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// scalingMaxMB is the size of the largest scaling input: 16 MB by default,
// NVN_SCALING_MAX_MB for the CI job and the nightly run (up to 2047, so that no input reaches 2 GB,
// REQ-GEN-029).
func scalingMaxMB(t *testing.T) int64 {
	n := int64(16)
	if s := os.Getenv("NVN_SCALING_MAX_MB"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 8 || v > 2047 {
			t.Fatalf("NVN_SCALING_MAX_MB=%s: expected 8 to 2047", s)
		}
		n = v
	}
	return n
}

// measure loads a netlist and returns the peak live heap while loading
// (the largest heap marked live by a garbage collection, which does not
// depend on when garbage is collected), the heap retained by the result,
// and the time.
func measure(t *testing.T, o Options) (peak, retained uint64, d time.Duration, nl *ir.Netlist) {
	t.Helper()
	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	read := func() uint64 {
		metrics.Read(sample)
		return sample[0].Value.Uint64()
	}
	runtime.GC()
	base := read()
	var max atomic.Uint64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tk := time.NewTicker(time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				if v := read(); v > max.Load() {
					max.Store(v)
				}
			}
		}
	}()
	start := time.Now()
	nl = Load(o)
	d = time.Since(start)
	close(stop)
	wg.Wait()
	// Twice: buffers in a sync.Pool survive one collection.
	runtime.GC()
	runtime.GC()
	retained = read() - base
	// The sparse line index grows with the file size, not with the
	// parasitic elements: 16 bytes per 64 KiB (REQ-PAR-053).
	for _, f := range nl.Files {
		retained -= uint64(cap(f.Checkpoints)) * uint64(unsafe.Sizeof(ir.Checkpoint{}))
	}
	if v := read(); v > max.Load() {
		max.Store(v)
	}
	runtime.KeepAlive(nl)
	if m := max.Load(); m > base {
		peak = m - base
	}
	return peak, retained, d, nl
}

// Budget of the peak live heap: the result, plus the working set of the
// chunks in flight (their bytes, statements and tokens) — at most
// chunkBudget times the chunk size per worker — plus a fixed part. It does
// not depend on the input size: a per-element leak exceeds it quickly
// (the leaks this test found grew the peak by ten times the input size).
// Comparing peaks between sizes is not used: the chunks in flight when the
// collector runs make the peak vary by ±20 % on CI runners.
const (
	chunkBudget = 32
	fixedBudget = 16 << 20
)

// Memory does not grow when only the parasitic density grows: the
// parasitic elements are reduced while parsing and never stored. The
// retained heap must stay within 5 %, the peak within its fixed budget.
//
// Covers: REQ-CMP-033, REQ-GEN-022, REQ-GEN-029
func TestScalingFlatParasiticMemory(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("scaling test: not with -short or the race detector")
	}
	maxMB := scalingMaxMB(t)
	dir := t.TempDir()
	// A low GC target makes the peak heap follow the live heap rather
	// than the garbage collector's pacing.
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	for _, format := range []string{gen.DSPF, gen.Spice} {
		var first uint64
		for mb := maxMB / 8; mb <= maxMB; mb *= 2 {
			s := gen.ForSize(format, 300, mb<<20)
			p := filepath.Join(dir, fmt.Sprintf("chain-%d.%s", mb, format))
			f, err := os.Create(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := gen.Write(f, s); err != nil {
				t.Fatal(err)
			}
			f.Close()
			o := DefaultOptions()
			o.Entries = []string{p}
			const workers, chunk = 2, 1 << 20
			o.ChunkSize = chunk
			o.Pool = parallel.New(workers)
			// The peak is the smaller of two runs: a sampled peak includes
			// the chunks being parsed when the collector runs.
			o.Progress = &Progress{}
			peak, retained, d, nl := measure(t, o)
			if n := o.Progress.Reparsed.Load(); n > 0 {
				// Seen at any size, unlike the memory it costs.
				t.Errorf("%s %d MB: %d chunks parsed twice", format, mb, n)
			}
			if p2, _, d2, _ := measure(t, o); p2 < peak {
				peak, d = p2, min(d, d2)
			}
			os.Remove(p)
			sub := nl.Subckts["chain"]
			if sub == nil || sub.Parasitics == nil || len(sub.Elements) != 600 {
				t.Fatalf("%s %d MB: unexpected result", format, mb)
			}
			t.Logf("%s %4d MB (%d sub-nodes per net): %6.1f MB/s, peak heap %6.1f MB, retained %6.2f MB, %d R folded",
				format, mb, s.SubNodes, float64(mb)/d.Seconds(), float64(peak)/(1<<20), float64(retained)/(1<<20), sub.Parasitics.Resistors)
			if budget := retained + workers*chunkBudget*chunk + fixedBudget; peak > budget {
				t.Errorf("%s %d MB: peak live heap %d bytes exceeds the budget of %d bytes", format, mb, peak, budget)
			}
			if first == 0 {
				first = retained
				continue
			}
			if float64(retained) > 1.05*float64(first) {
				t.Errorf("%s %d MB: retained memory grew from %d to %d bytes", format, mb, first, retained)
			}
		}
	}
}
