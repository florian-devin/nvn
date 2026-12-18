package cli

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeMOSNetlist writes a flat netlist of n transistors, gzipped when
// the name ends in .gz.
func writeMOSNetlist(t *testing.T, path string, n int) {
	t.Helper()
	var b strings.Builder
	b.WriteString("* estimate test\n")
	for i := range n {
		fmt.Fprintf(&b, "M%d n%d g%d n%d vss nch w=1u l=0.1u\n", i, i, i%97, i+1)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if strings.HasSuffix(path, ".gz") {
		z := gzip.NewWriter(f)
		z.Write([]byte(b.String()))
		z.Close()
		return
	}
	f.WriteString(b.String())
}

// nvn estimate prints a few lines from the file sizes and heads, without
// parsing: counts per side, cores, memory and an LSF line; --format json
// gives the same numbers; -j fixes the cores.
// Covers: REQ-CLI-028
func TestEstimate(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.sp"), filepath.Join(dir, "b dir", "b.sp.gz")
	os.Mkdir(filepath.Dir(b), 0o755)
	writeMOSNetlist(t, a, 20000)
	writeMOSNetlist(t, b, 20000)
	code, out, errb := runNvn("estimate", a, b)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != ExitOK || len(lines) != 6 || !strings.HasPrefix(lines[0], "A: 1 file, ") ||
		!strings.Contains(lines[1], "expanded)") || lines[2] != "cores: 1" ||
		!strings.HasPrefix(lines[5], `lsf: bsub -n 1 -R "rusage[mem=`) || !strings.HasSuffix(lines[5], "nvn compare "+a+" '"+b+"'") {
		t.Fatalf("text: exit %d\n%s%s", code, out, errb)
	}
	code, out, _ = runNvn("estimate", "--format", "json", "-j", "8", a)
	var r estimateResult
	if err := json.Unmarshal([]byte(out), &r); code != ExitOK || err != nil {
		t.Fatalf("json: exit %d, %v\n%s", code, err, out)
	}
	if len(r.Sides) != 1 || r.Sides[0].Side != "A" || r.Sides[0].Devices < 10000 || r.Sides[0].Devices > 40000 ||
		r.Cores != 8 || r.MemoryBytes <= 0 || r.RequestMB < 512 || r.RequestMB%512 != 0 || r.Seconds < 1 || !strings.Contains(r.LSF, `-n 8 -R "span[hosts=1] rusage[mem=`) ||
		!strings.HasSuffix(r.LSF, "nvn parse "+a) {
		t.Errorf("json: %+v", r)
	}
	if code, _, errb := runNvn("estimate", filepath.Join(dir, "missing.sp")); code != ExitInput || !strings.Contains(errb, "IN-E-NOT-FOUND") {
		t.Errorf("missing: exit %d %s", code, errb)
	}
	if code, _, _ := runNvn("estimate"); code != ExitUsage {
		t.Errorf("no operand: exit %d", code)
	}
}

// Cores are doubled while the run takes over a minute and doubling saves
// 10 %: with a serial fraction of 0.45 that stops at 8 cores.
func TestAdvisedCores(t *testing.T) {
	for _, c := range []struct {
		t1   float64
		want int
	}{{0, 1}, {30, 1}, {100, 4}, {1000, 8}, {1e6, 8}} {
		if got := advisedCores(c.t1); got != c.want {
			t.Errorf("advisedCores(%g) = %d, want %d", c.t1, got, c.want)
		}
	}
}
