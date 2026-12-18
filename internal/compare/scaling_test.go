package compare_test

import (
	"encoding/json"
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

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/gen"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// Scaling tests when the design grows (specs/quality/testing.md#scaling-tests):
// the tools/gennetlist schematic is compared with its DSPF extraction at
// four sizes, doubling the number of cells (3 parasitic sub-nodes per net),
// up to NVN_SCALING_MAX_MB of input, schematic and DSPF together (the test
// runs only when it is set: 64 in the pull-request job, 200 nightly, at
// most 2047 so that no test input reaches 2 GB: REQ-GEN-029). They check
// that peak memory follows the memory model and the memory pre-check; with
// NVN_SCALING_TIMING=1 (nightly), that time grows linearly. They report
// the parallel efficiency and extrapolate class XL. With
// NVN_SCALING_REPORT set, the measurements are written there as JSON.

// maxInput is the largest input a test may write or read, both sides
// together (REQ-GEN-029).
const maxInput = 2 << 30

// envInt reads an integer environment variable.
func envInt(t *testing.T, name string, def, lo, hi int64) int64 {
	s := os.Getenv(name)
	if s == "" {
		return def
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < lo || v > hi {
		t.Fatalf("%s=%s: expected %d to %d", name, s, lo, hi)
	}
	return v
}

// envFloat reads a float environment variable (0 when unset).
func envFloat(t *testing.T, name string) float64 {
	s := os.Getenv(name)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		t.Fatalf("%s=%s: expected a positive number", name, s)
	}
	return v
}

// bytesPerCell is the size of one cell of the family, schematic and DSPF
// with three sub-nodes per net together, measured at 200 k cells (names
// get longer with the cell count) with a 5 % margin.
func bytesPerCell() int64 {
	const cells = 200000
	n := gen.Size(gen.Spec{Format: gen.DSPF, Cells: cells, SubNodes: 3}) + gen.Size(gen.Spec{Format: gen.Schematic, Cells: cells})
	return n * 105 / 100 / cells
}

// point is one measurement of the design-growth series.
type point struct {
	Cells        int     `json:"cells"`
	InputBytes   int64   `json:"input_bytes"`
	Seconds      float64 `json:"seconds"`
	ParseSeconds float64 `json:"parse_seconds"`
	PeakHeap     uint64  `json:"peak_heap_bytes"`
	Model        int64   `json:"model_bytes"`
	Estimate     int64   `json:"estimate_bytes"`
	JobPeak      int64   `json:"job_peak_bytes"`
	Devices      int     `json:"devices"`
	Nets         int     `json:"nets"`
	CapPairs     int     `json:"cap_pairs"`
}

// peakSampler samples the live heap every millisecond.
type peakSampler struct {
	base uint64
	max  atomic.Uint64
	stop chan struct{}
	wg   sync.WaitGroup
}

func liveHeap() uint64 {
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

func startPeak() *peakSampler {
	runtime.GC()
	p := &peakSampler{base: liveHeap(), stop: make(chan struct{})}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		tk := time.NewTicker(time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-tk.C:
				if v := liveHeap(); v > p.max.Load() {
					p.max.Store(v)
				}
			}
		}
	}()
	return p
}

func (p *peakSampler) end() uint64 {
	close(p.stop)
	p.wg.Wait()
	if v := liveHeap(); v > p.max.Load() {
		p.max.Store(v)
	}
	if m := p.max.Load(); m > p.base {
		return m - p.base
	}
	return 0
}

// runOnce parses both sides and compares them; it returns the time, the
// parse time and the designs.
func runOnce(t *testing.T, pa, pb string, workers int) (time.Duration, time.Duration, *compare.Compare) {
	t.Helper()
	pool := parallel.New(workers)
	start := time.Now()
	load := func(p string, side ir.Side) *ir.Netlist {
		po := parse.DefaultOptions()
		po.Side, po.Entries, po.Pool = side, []string{p}, pool
		return parse.Load(po)
	}
	a, b := load(pa, ir.SideA), load(pb, ir.SideB)
	parsed := time.Since(start)
	o := compare.Defaults()
	_ = o.ApplyPreset(compare.DefaultPreset)
	c := compare.Run(a, b, o, compare.Env{Pool: pool})
	r := c.Classify("scaling")
	d := time.Since(start)
	if r.Summary.Differences != 0 {
		t.Fatalf("%d differences", r.Summary.Differences)
	}
	return d, parsed, c
}

// modelBytes is the memory model of both sides
// (specs/architecture/performance.md#memory-model) without its fixed part
// and read buffers: devices, nets and capacitance pairs with their kept
// contributors.
func modelBytes(c *compare.Compare) int64 {
	var n int64
	for _, s := range []*compare.Side{&c.A, &c.B} {
		d := s.Design
		n += int64(len(d.Devices))*2700 + int64(len(d.Nets))*400
		for _, p := range d.Caps {
			n += 64 + 32*int64(len(p.Top))
		}
	}
	return n
}

// linearFit returns the slope, intercept and R² of y = a·x + b.
func linearFit(x, y []float64) (a, b, r2 float64) {
	n := float64(len(x))
	var sx, sy, sxx, sxy float64
	for i := range x {
		sx += x[i]
		sy += y[i]
		sxx += x[i] * x[i]
		sxy += x[i] * y[i]
	}
	a = (n*sxy - sx*sy) / (n*sxx - sx*sx)
	b = (sy - a*sx) / n
	my := sy / n
	var ssr, sst float64
	for i := range x {
		e := y[i] - (a*x[i] + b)
		ssr += e * e
		sst += (y[i] - my) * (y[i] - my)
	}
	return a, b, 1 - ssr/sst
}

// Covers: REQ-GEN-020, REQ-GEN-021, REQ-GEN-022, REQ-GEN-026, REQ-GEN-027, REQ-GEN-028, REQ-GEN-029, REQ-GEN-035, REQ-CLI-028
func TestScalingDesignGrowth(t *testing.T) {
	if testing.Short() || raceEnabled || os.Getenv("NVN_SCALING_MAX_MB") == "" {
		t.Skip("scaling test: set NVN_SCALING_MAX_MB (not with -short or the race detector)")
	}
	maxMB := envInt(t, "NVN_SCALING_MAX_MB", 16, 8, 2047)
	workers := min(runtime.GOMAXPROCS(0), 16)
	per := bytesPerCell()
	maxCells := int(maxMB << 20 / per)
	dir := t.TempDir()
	// A low GC target makes the peak heap follow the live heap.
	defer debug.SetGCPercent(debug.SetGCPercent(10))

	var pts []point
	var last [2]string
	for cells := maxCells / 8; cells <= maxCells; cells *= 2 {
		pa, pb := filepath.Join(dir, "sch.cir"), filepath.Join(dir, "ext.dspf")
		if n := gen.Size(gen.Spec{Format: gen.Schematic, Cells: cells}) + gen.Size(gen.Spec{Format: gen.DSPF, Cells: cells, SubNodes: 3}); n >= maxInput {
			t.Fatalf("%d cells would write %d bytes of input; tests stay below 2 GB (REQ-GEN-029)", cells, n)
		}
		for _, f := range []struct {
			path string
			spec gen.Spec
		}{{pa, gen.Spec{Format: gen.Schematic, Cells: cells}}, {pb, gen.Spec{Format: gen.DSPF, Cells: cells, SubNodes: 3}}} {
			w, err := os.Create(f.path)
			if err != nil {
				t.Fatal(err)
			}
			if err := gen.Write(w, f.spec); err != nil {
				t.Fatal(err)
			}
			w.Close()
		}
		var size int64
		for _, p := range []string{pa, pb} {
			st, _ := os.Stat(p)
			size += st.Size()
		}
		// Warm the page cache, then take the best of two timed runs.
		runOnce(t, pa, pb, workers)
		ps := startPeak()
		d, dp, c := runOnce(t, pa, pb, workers)
		peak := ps.end()
		if d2, dp2, _ := runOnce(t, pa, pb, workers); d2 < d {
			d, dp = d2, dp2
		}
		est := parse.EstimateMemory([]string{pa}, workers, 16<<20).Bytes + parse.EstimateMemory([]string{pb}, workers, 16<<20).Bytes
		var sides []parse.SideEstimate
		for _, p := range []string{pa, pb} {
			po := parse.DefaultOptions()
			po.Entries, po.Pool = []string{p}, parallel.New(workers)
			sides = append(sides, parse.EstimateSide(po))
		}
		jobPeak := parse.PeakMemory(sides, workers)
		pt := point{Cells: cells, InputBytes: size, Seconds: d.Seconds(), ParseSeconds: dp.Seconds(), PeakHeap: peak,
			Model: modelBytes(c), Estimate: est, Devices: len(c.A.Design.Devices) + len(c.B.Design.Devices),
			Nets: len(c.A.Design.Nets) + len(c.B.Design.Nets), CapPairs: len(c.A.Design.Caps) + len(c.B.Design.Caps), JobPeak: jobPeak}
		pts = append(pts, pt)
		t.Logf("%7d cells, %6.1f MB: %6.2f s (parse %5.2f s), peak heap %6.1f MB, model %6.1f MB (×%.2f), estimate %6.1f MB",
			cells, float64(size)/(1<<20), pt.Seconds, pt.ParseSeconds, float64(peak)/(1<<20), float64(pt.Model)/(1<<20),
			float64(peak)/float64(pt.Model), float64(est)/(1<<20))
		last = [2]string{pa, pb}
	}

	// REQ-GEN-028: linear time. The fit must be good and the largest input
	// must not cost more per byte than 1.5 times the second one (the
	// smallest carries fixed costs).
	var x, y []float64
	for _, p := range pts {
		x = append(x, float64(p.InputBytes))
		y = append(y, p.Seconds)
	}
	slope, icpt, r2 := linearFit(x, y)
	n := len(pts)
	perByte := func(p point) float64 { return p.Seconds / float64(p.InputBytes) }
	growth := perByte(pts[n-1]) / perByte(pts[1])
	t.Logf("linear fit: %.1f MB/s end to end with %d workers, R² %.4f; time per byte ×%.2f from the second to the largest input",
		1/slope/(1<<20), workers, r2, growth)
	// Timings vary on shared runners: the time checks run where
	// NVN_SCALING_TIMING=1 (the nightly job and the reference host).
	timing := os.Getenv("NVN_SCALING_TIMING") == "1"
	if timing && r2 < 0.95 {
		t.Errorf("time is not linear in the input size: R² = %.4f", r2)
	}
	if timing && growth > 1.5 {
		t.Errorf("time per byte grew ×%.2f between %d and %d cells (super-linear stage)", growth, pts[1].Cells, pts[n-1].Cells)
	}
	// REQ-GEN-020: throughput target, checked on the reference host
	// (NVN_SCALING_MIN_MBPS, end-to-end MB/s per worker).
	mbps := 1 / slope / (1 << 20) / float64(workers)
	if min := envFloat(t, "NVN_SCALING_MIN_MBPS"); min > 0 && mbps < min {
		t.Errorf("throughput %.1f MB/s per worker is below %.1f", mbps, min)
	}

	// REQ-GEN-022: peak memory within the memory model ×1.2. The model's
	// fixed part (256 MB) covers the runtime and the read buffers; the
	// test allows 64 MB of it.
	for _, p := range pts {
		if limit := 1.2*float64(p.Model) + 64<<20; float64(p.PeakHeap) > limit {
			t.Errorf("%d cells: peak heap %d bytes exceeds the memory model ×1.2 (%d bytes + 64 MB)", p.Cells, p.PeakHeap, p.Model)
		}
	}

	// REQ-GEN-035: the pre-check estimate (fixed part removed) within
	// ±25 % of the measured peak, for class M inputs and larger.
	big := pts[n-1]
	estVar := float64(big.Estimate - 2*(256<<20+2*int64(workers)*16<<20))
	ratio := estVar / float64(big.PeakHeap)
	t.Logf("pre-check estimate without its fixed part: %.1f MB, ×%.2f of the measured peak", estVar/(1<<20), ratio)
	if maxMB >= 100 && (ratio < 0.75 || ratio > 1.25) {
		t.Errorf("memory pre-check estimate is ×%.2f of the measured peak (±25 %% expected)", ratio)
	}

	// REQ-CLI-028: the peak memory nvn estimate expects for the job,
	// without its fixed part and read buffers, is within 25 % of the
	// measured peak, and the memory it advises to request keeps the heap
	// below 90 % of the limit with the garbage collector's headroom (×1.2).
	for _, p := range pts {
		variable := float64(p.JobPeak - (256<<20 + 2*int64(workers)*16<<20))
		ratio := variable / float64(p.PeakHeap)
		request := parse.RequestMemory(p.JobPeak)
		t.Logf("%d cells: nvn estimate peak %.1f MB (×%.2f of the measured peak without its fixed part), request %d MB", p.Cells,
			float64(p.JobPeak)/(1<<20), ratio, request>>20)
		if p.InputBytes >= 16<<20 && (ratio < 0.75 || ratio > 1.25) {
			t.Errorf("%d cells: nvn estimate peak is ×%.2f of the measured peak (0.75 to 1.25 expected)", p.Cells, ratio)
		}
		if 0.9*float64(request) < 1.2*float64(p.PeakHeap) {
			t.Errorf("%d cells: nvn estimate request %d bytes is too small for the measured peak %d", p.Cells, request, p.PeakHeap)
		}
	}

	// REQ-GEN-027: parallel efficiency on the largest input, in the page
	// cache: T1 / (n · Tn) ≥ NVN_SCALING_MIN_EFFICIENCY (0.7 in the CI
	// scaling job; reported only by default).
	eff := 1.0
	if workers > 1 {
		t1, _, _ := runOnce(t, last[0], last[1], 1)
		tn, _, _ := runOnce(t, last[0], last[1], workers)
		eff = t1.Seconds() / (float64(workers) * tn.Seconds())
		t.Logf("parallel efficiency with %d workers: %.0f %% (%.2f s → %.2f s)", workers, 100*eff, t1.Seconds(), tn.Seconds())
		if min := envFloat(t, "NVN_SCALING_MIN_EFFICIENCY"); min > 0 && eff < min {
			t.Errorf("parallel efficiency %.0f %% with %d workers is below %.0f %%", 100*eff, workers, 100*min)
		}
	}

	// REQ-GEN-026: class XL is extrapolated, never run. Time from the
	// linear fit for 100 GB of DSPF (with its schematic); memory from the
	// measured peak per designed device for the XL composition of the
	// spec (20 M devices per side), the capacitance pairs of this family
	// included.
	xlBytes := float64(100<<30) * float64(big.InputBytes) / float64(big.InputBytes-fileSize(t, last[0]))
	xlTime := slope*xlBytes + icpt
	xlMem := float64(big.PeakHeap) / float64(big.Devices) * 2 * 20e6
	t.Logf("class XL extrapolation: %.0f min with %d workers on this host for 100 GB, peak heap %.0f GB for 2 × 20 M devices",
		xlTime/60, workers, xlMem/(1<<30))
	if path := os.Getenv("NVN_SCALING_REPORT"); path != "" {
		rep := map[string]any{
			"workers": workers, "points": pts, "fit": map[string]float64{"seconds_per_byte": slope, "intercept_s": icpt, "r2": r2},
			"mb_per_s_per_worker": mbps, "parallel_efficiency": eff,
			"xl": map[string]float64{"input_bytes": xlBytes, "seconds": xlTime, "peak_heap_bytes": xlMem},
		}
		data, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func fileSize(t *testing.T, p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.Size()
}
