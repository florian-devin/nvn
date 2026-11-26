// Package resources detects the CPU and memory allocated to the nvn process:
// batch scheduler slots (LSF and others), cgroup quotas, CPU affinity and
// resource limits. See specs/architecture/parallelism-and-resources.md.
package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
)

// Severity of a resource note, as in the diagnostics catalogue.
type Severity string

// Severities.
const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Note is a diagnostic raised by resource detection (RES-… codes in
// specs/parsing/diagnostics.md).
type Note struct {
	Code     string
	Severity Severity
	Message  string
}

// Host gives access to the facts detection depends on. Tests replace every
// field; SystemHost returns the real machine.
type Host struct {
	// Root is prefixed to /proc and /sys paths ("" or "/" for the real system).
	Root string
	// Getenv reads an environment variable.
	Getenv func(string) string
	// Hostname returns the host name (never resolved through DNS).
	Hostname func() (string, error)
	// Affinity returns the number of CPUs in the process affinity mask.
	Affinity func() (int, error)
	// Rlimit returns the soft limit of a resource; Unlimited when none.
	Rlimit func(resource int) (uint64, error)
	// ReadFile reads a file named by the environment (not under Root).
	ReadFile func(string) ([]byte, error)
}

// Unlimited is the value of an absent limit.
const Unlimited = ^uint64(0)

// SystemHost returns the Host of the running process.
func SystemHost() Host {
	return Host{
		Root:     "/",
		Getenv:   os.Getenv,
		Hostname: os.Hostname,
		Affinity: affinity,
		Rlimit:   rlimit,
		ReadFile: os.ReadFile,
	}
}

func (h Host) path(p string) string {
	if h.Root == "" {
		return p
	}
	return filepath.Join(h.Root, p)
}

func (h Host) readSys(p string) ([]byte, error) { return os.ReadFile(h.path(p)) }

// Override is an explicit setting that replaces detection, with the label
// that names where it came from ("--jobs 32", "NVN_JOBS=32").
type Override[T any] struct {
	Value T
	Label string
}

// Options are the user's explicit settings. A zero Value means automatic.
type Options struct {
	Jobs        Override[int]
	MemoryLimit Override[uint64]
}

// CPU is the result of CPU allocation detection (REQ-GEN-030).
type CPU struct {
	// Workers is the number of workers nvn uses.
	Workers int `json:"workers"`
	// Source explains where Workers comes from, e.g.
	// "LSF job 812345: 16 slots on cmp042".
	Source string `json:"source"`
	// Detected is the automatic allocation, even when overridden.
	Detected int `json:"detected"`
	// DetectedSource explains Detected.
	DetectedSource string `json:"detected_source"`
}

// Memory is the result of memory limit detection (REQ-GEN-034).
type Memory struct {
	// Limit in bytes; 0 when no limit could be determined.
	Limit uint64 `json:"limit"`
	// Source names where Limit comes from, e.g. "cgroup memory.max".
	Source string `json:"source"`
	// GCLimit is the Go runtime soft memory limit (90 % of Limit).
	GCLimit uint64 `json:"gc_limit"`
}

// Allocation is everything detection found.
type Allocation struct {
	CPU    CPU
	Memory Memory
	Notes  []Note
}

// Detect computes the allocation. It never fails: unavailable sources are
// ignored, and problems are reported as notes.
func Detect(h Host, o Options) Allocation {
	var a Allocation
	a.CPU, a.Notes = detectCPU(h, o.Jobs)
	a.Memory = detectMemory(h, o.MemoryLimit)
	return a
}

// Apply configures the Go runtime: GOMAXPROCS is set to the worker count and
// the soft memory limit to 90 % of the detected limit.
func (a Allocation) Apply() {
	runtime.GOMAXPROCS(a.CPU.Workers)
	if a.Memory.GCLimit > 0 && a.Memory.GCLimit < 1<<63 {
		debug.SetMemoryLimit(int64(a.Memory.GCLimit))
	}
}

// CPULine is the terminal and UI summary of the CPU allocation
// (REQ-GEN-036), e.g. "16 workers (LSF job 812345: 16 slots on cmp042)".
func (a Allocation) CPULine() string {
	unit := "workers"
	if a.CPU.Workers == 1 {
		unit = "worker"
	}
	return fmt.Sprintf("%d %s (%s)", a.CPU.Workers, unit, a.CPU.Source)
}

// MemoryLine is the terminal and UI summary of the memory limit, e.g.
// "limit 120 GiB (cgroup memory.max)".
func (a Allocation) MemoryLine() string {
	if a.Memory.Limit == 0 {
		return "no limit found"
	}
	return fmt.Sprintf("limit %s (%s)", FormatBytes(a.Memory.Limit), a.Memory.Source)
}
