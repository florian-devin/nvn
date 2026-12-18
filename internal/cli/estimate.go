package cli

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
)

// Throughput model of nvn estimate (specs/architecture/performance.md):
// REQ-GEN-020 asks for 50 MB/s per worker, REQ-GEN-027 for a parallel
// efficiency of 70 % up to 16 workers and 50 % up to 64.
const (
	estimateRate    = 50e6 // bytes per second per worker
	estimateTarget  = 120  // seconds of reading the advised cores aim at
	estimateMaxCPU  = 64
	estimateMargin  = 1.2 // headroom of the garbage collector above the peak heap
	estimateHeapCap = 0.9 // nvn keeps its heap below 90 % of the limit
	// estimateTotal is the end-to-end time of a comparison over its
	// reading time: reading is about 45 % of it in the scaling test.
	estimateTotal = 2.2
)

func estimateUsage() string {
	var b strings.Builder
	b.WriteString(`Usage: nvn estimate [OPTIONS] A [B]

Estimate the cores, memory and time a comparison of A and B (or the
parse of A) needs, from the file sizes and the first 64 KiB of each file,
without parsing: a few lines and a job line for LSF. Folders are scanned
as nvn compare does; included files are not followed. The estimate is
rough: use it to size a job, not as a limit.

Examples:
  nvn estimate schematic.cdl layout.spf
  nvn estimate --format json schematic.cdl pex/

Options:
`)
	for _, opt := range optionTable {
		if opt.validIn("estimate") && !opt.hidden {
			b.WriteString(formatOption(opt))
		}
	}
	b.WriteString(`
Exit codes: 0 success, 2 usage error, 3 input error (a path is missing).
`)
	return b.String()
}

// estimateResult is what nvn estimate prints (REQ-CLI-028).
type estimateResult struct {
	Sides       []estimateSide `json:"sides"`
	Cores       int            `json:"cores"`
	MemoryBytes int64          `json:"memory_bytes"`
	RequestGB   int64          `json:"request_mem_gb"`
	ReadSeconds int64          `json:"read_seconds"`
	Seconds     int64          `json:"seconds"`
	LSF         string         `json:"lsf"`
}

type estimateSide struct {
	Side          string `json:"side"`
	Files         int    `json:"files"`
	Bytes         int64  `json:"bytes"`
	ExpandedBytes int64  `json:"expanded_bytes"`
	Devices       int64  `json:"devices"`
	Nets          int64  `json:"nets"`
	CapPairs      int64  `json:"cap_pairs"`
}

// advisedCores is the number of cores that reads expanded bytes in about
// estimateTarget seconds, as a power of two from 1 to 64.
func advisedCores(expanded int64) int {
	need := float64(expanded) / (estimateRate * estimateTarget * efficiency(16))
	w := 1
	for float64(w) < need && w < estimateMaxCPU {
		w *= 2
	}
	return w
}

func efficiency(w int) float64 {
	switch {
	case w <= 1:
		return 1
	case w <= 16:
		return 0.7
	default:
		return 0.5
	}
}

// runEstimate implements nvn estimate (REQ-CLI-028).
func runEstimate(env Env, o options) int {
	switch len(o.args) {
	case 0:
	case 1:
		o.a = append(o.a, o.args[0])
	case 2:
		o.a = append(o.a, o.args[0])
		o.b = append(o.b, o.args[1])
	default:
		return usageFail(env, usagef("nvn estimate takes one or two netlists, A [B] (use -a and -b for more paths per side)"))
	}
	if len(o.a) == 0 {
		return usageFail(env, usagef("nvn estimate needs a netlist: nvn estimate A [B]"))
	}
	l, err := loadLayers(env, o)
	if err != nil {
		return usageFail(env, err)
	}
	co, netlist, _, err := compareOptionsFrom(&o, l)
	if err != nil {
		return usageFail(env, err)
	}
	ro, err := resolveResources(env, o, l)
	if err != nil {
		return usageFail(env, err)
	}
	host := resources.SystemHost()
	if env.Host != nil {
		host = *env.Host
	}
	pool := parallel.New(resources.Detect(host, ro).CPU.Workers)
	sides := []ir.Side{ir.SideA}
	if len(o.b) > 0 {
		sides = append(sides, ir.SideB)
	}
	var ests []parse.SideEstimate
	var res estimateResult
	var expanded int64
	for _, side := range sides {
		po, err := sideOptions(env, o, &co, netlist, side, pool)
		if err != nil {
			return usageFail(env, err)
		}
		for _, p := range po.Entries {
			if _, err := os.Stat(p); err != nil {
				fmt.Fprintf(env.Stderr, "nvn: %s: cannot read: %v [IN-E-NOT-FOUND]\n", p, unwrapPathError(err))
				return ExitInput
			}
		}
		e := parse.EstimateSide(po)
		ests = append(ests, e)
		expanded += e.Expanded
		res.Sides = append(res.Sides, estimateSide{Side: side.String(), Files: e.Files, Bytes: e.Size,
			ExpandedBytes: e.Expanded, Devices: e.Devices, Nets: e.Nets, CapPairs: e.Pairs})
	}
	res.Cores = advisedCores(expanded)
	if o.jobsSet && o.jobs > 0 {
		res.Cores = o.jobs
	}
	res.MemoryBytes = parse.PeakMemory(ests, res.Cores)
	res.RequestGB = int64(math.Ceil(float64(res.MemoryBytes) * estimateMargin / estimateHeapCap / (1 << 30)))
	read := float64(expanded) / (estimateRate * float64(res.Cores) * efficiency(res.Cores))
	res.ReadSeconds = int64(math.Ceil(read))
	res.Seconds = res.ReadSeconds
	if len(sides) == 2 {
		res.Seconds = int64(math.Ceil(read * estimateTotal))
	}
	cmd := "nvn parse"
	if len(sides) == 2 {
		cmd = "nvn compare"
	}
	for _, a := range o.args {
		cmd += " " + shellQuote(a)
	}
	if len(o.args) == 0 {
		for _, a := range o.a {
			cmd += " -a " + shellQuote(a)
		}
		for _, b := range o.b {
			cmd += " -b " + shellQuote(b)
		}
	}
	span := ""
	if res.Cores > 1 {
		span = "span[hosts=1] "
	}
	res.LSF = fmt.Sprintf(`bsub -n %d -R "%srusage[mem=%dG]" %s`, res.Cores, span, res.RequestGB, cmd)
	if o.qFormat == "json" {
		writeJSONLine(env.Stdout, res)
		return ExitOK
	}
	w := env.Stdout
	for _, s := range res.Sides {
		size := humanBytes(s.Bytes)
		if s.ExpandedBytes != s.Bytes {
			size += " (" + humanBytes(s.ExpandedBytes) + " expanded)"
		}
		fmt.Fprintf(w, "%s: %s, %s, ~%s devices, ~%s nets", s.Side, plural(s.Files, "file"), size, humanCount(s.Devices), humanCount(s.Nets))
		if s.CapPairs > 0 {
			fmt.Fprintf(w, ", ~%s cap pairs", humanCount(s.CapPairs))
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "cores: %d\nmemory: %s peak at most, request %dG\ntime: ~%s with %s (reading ~%s)\nlsf: %s\n",
		res.Cores, humanBytes(res.MemoryBytes), res.RequestGB, humanSeconds(res.Seconds), plural(res.Cores, "core"), humanSeconds(res.ReadSeconds), res.LSF)
	return ExitOK
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_./=:,+@%-]+$`)

// shellQuote quotes s for a POSIX shell when it needs it.
func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func humanCount(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1fG", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func humanSeconds(s int64) string {
	switch {
	case s >= 3600:
		return fmt.Sprintf("%dh%02dm", s/3600, s%3600/60)
	case s >= 60:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", max(s, 1))
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
