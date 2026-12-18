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

// Time model of nvn estimate, calibrated on measurements (2026-12-18,
// tools/gennetlist schematic against its DSPF extraction, 94 MB, 4-core
// host: 14.1 s with one worker, 10.9 s with two, 8.2 s with four). A
// comparison runs at about 6.5 MB/s per core end to end, reading alone
// (nvn parse) at about 14 MB/s, and the time with n cores follows
// Amdahl's law with a serial fraction of 0.45. Recalibrate from the
// nightly scaling report (mb_per_s_per_worker, parallel_efficiency).
const (
	compareRate    = 6.5e6 // bytes per second, one core, end to end
	parseRate      = 14e6  // bytes per second, one core, nvn parse
	serialFraction = 0.45
	estimateMaxCPU = 64
	// Cores are doubled while the run takes more than a minute and
	// doubling saves at least 10 % of the time.
	worthCores  = 60
	worthSaving = 0.10
)

// estimatedSeconds is the time of a run that takes t1 seconds on one core
// when it runs on n cores.
func estimatedSeconds(t1 float64, n int) float64 {
	return t1 * (serialFraction + (1-serialFraction)/float64(n))
}

// advisedCores is the number of cores worth reserving for a run of t1
// seconds on one core: a power of two from 1 to 64.
func advisedCores(t1 float64) int {
	n := 1
	for n < estimateMaxCPU && estimatedSeconds(t1, n) > worthCores &&
		estimatedSeconds(t1, 2*n) <= (1-worthSaving)*estimatedSeconds(t1, n) {
		n *= 2
	}
	return n
}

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
	RequestMB   int64          `json:"request_mem_mb"`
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
	rate := float64(parseRate)
	if len(sides) == 2 {
		rate = compareRate
	}
	t1 := float64(expanded) / rate
	res.Cores = advisedCores(t1)
	if o.jobsSet && o.jobs > 0 {
		res.Cores = o.jobs
	}
	res.MemoryBytes = parse.PeakMemory(ests, res.Cores)
	res.RequestMB = parse.RequestMemory(res.MemoryBytes) >> 20
	res.Seconds = int64(math.Ceil(estimatedSeconds(t1, res.Cores)))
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
	res.LSF = fmt.Sprintf(`bsub -n %d -R "%srusage[mem=%s]" %s`, res.Cores, span, lsfMemory(res.RequestMB), cmd)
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
	fmt.Fprintf(w, "cores: %d\nmemory: ~%s peak, request %s\ntime: ~%s with %s\nlsf: %s\n",
		res.Cores, humanBytes(res.MemoryBytes), lsfMemory(res.RequestMB), humanSeconds(res.Seconds), plural(res.Cores, "core"), res.LSF)
	return ExitOK
}

// lsfMemory writes a memory request in megabytes as LSF reads it: in G
// when it is a whole number of gigabytes, else in M.
func lsfMemory(mb int64) string {
	if mb%1024 == 0 {
		return fmt.Sprintf("%dG", mb/1024)
	}
	return fmt.Sprintf("%dM", mb)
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
