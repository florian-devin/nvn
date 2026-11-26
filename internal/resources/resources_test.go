package resources

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHost builds a Host over a temporary root with the given files
// (relative to the root) and environment.
func fakeHost(t *testing.T, files map[string]string, env map[string]string) Host {
	t.Helper()
	root := t.TempDir()
	for p, content := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return Host{
		Root:     root,
		Getenv:   func(k string) string { return env[k] },
		Hostname: func() (string, error) { return "cmp042.example.com", nil },
		Affinity: func() (int, error) { return 64, nil },
		Rlimit:   func(int) (uint64, error) { return Unlimited, nil },
		ReadFile: func(p string) ([]byte, error) {
			if c, ok := files[p]; ok {
				return []byte(c), nil
			}
			return nil, os.ErrNotExist
		},
	}
}

const meminfo = "MemTotal:       263842716 kB\nMemFree:  1 kB\n"

const mountinfoV2 = `24 30 0:22 / /sys rw,nosuid shared:7 - sysfs sysfs rw
30 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw
35 24 0:30 / /sys/fs/cgroup rw,nosuid,nodev,noexec shared:9 - cgroup2 cgroup2 rw,nsdelegate
`

const mountinfoV1 = `30 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw
40 39 0:35 / /sys/fs/cgroup/cpu,cpuacct rw,nosuid shared:15 - cgroup cgroup rw,cpu,cpuacct
41 39 0:36 / /sys/fs/cgroup/memory rw,nosuid shared:16 - cgroup cgroup rw,memory
42 39 0:37 / /sys/fs/cgroup/pids rw,nosuid shared:17 - cgroup cgroup rw,pids
`

// Covers: REQ-GEN-030
func TestAffinityOnly(t *testing.T) {
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, nil)
	h.Affinity = func() (int, error) { return 8, nil }
	a := Detect(h, Options{})
	if a.CPU.Workers != 8 || a.CPU.Source != "CPU affinity: 8 CPUs" {
		t.Fatalf("got %+v", a.CPU)
	}
	if got := a.CPULine(); got != "8 workers (CPU affinity: 8 CPUs)" {
		t.Fatalf("CPULine = %q", got)
	}
	if len(a.Notes) != 0 {
		t.Fatalf("unexpected notes %v", a.Notes)
	}
}

// Covers: REQ-GEN-030
func TestCgroupV2Quota(t *testing.T) {
	h := fakeHost(t, map[string]string{
		"proc/self/mountinfo":                        mountinfoV2,
		"proc/self/cgroup":                           "0::/user.slice/job.scope\n",
		"sys/fs/cgroup/user.slice/job.scope/cpu.max": "max 100000\n",
		"sys/fs/cgroup/user.slice/cpu.max":           "350000 100000\n", // 3.5 CPUs -> 4
		"sys/fs/cgroup/cpu.max":                      "max 100000\n",
		"proc/meminfo":                               meminfo,
	}, nil)
	a := Detect(h, Options{})
	if a.CPU.Workers != 4 || a.CPU.Source != "cgroup cpu.max: 4 CPUs" {
		t.Fatalf("got %+v", a.CPU)
	}
}

// Covers: REQ-GEN-030
func TestCgroupV1Quota(t *testing.T) {
	h := fakeHost(t, map[string]string{
		"proc/self/mountinfo": mountinfoV1,
		"proc/self/cgroup":    "5:pids:/lsf/job1\n4:cpu,cpuacct:/lsf/job1\n3:memory:/lsf/job1\n",
		"sys/fs/cgroup/cpu,cpuacct/lsf/job1/cpu.cfs_quota_us":  "200000\n",
		"sys/fs/cgroup/cpu,cpuacct/lsf/job1/cpu.cfs_period_us": "100000\n",
		"sys/fs/cgroup/cpu,cpuacct/cpu.cfs_quota_us":           "-1\n",
		"sys/fs/cgroup/cpu,cpuacct/cpu.cfs_period_us":          "100000\n",
		"sys/fs/cgroup/memory/lsf/job1/memory.limit_in_bytes":  "17179869184\n",
		"sys/fs/cgroup/memory/memory.limit_in_bytes":           "9223372036854771712\n",
		"proc/meminfo": meminfo,
	}, nil)
	a := Detect(h, Options{})
	if a.CPU.Workers != 2 || a.CPU.Source != "cgroup cpu.cfs_quota_us: 2 CPUs" {
		t.Fatalf("got %+v", a.CPU)
	}
	if a.Memory.Limit != 16<<30 || a.Memory.Source != "cgroup memory.limit_in_bytes" {
		t.Fatalf("got %+v", a.Memory)
	}
	if got := a.MemoryLine(); got != "limit 16 GiB (cgroup memory.limit_in_bytes)" {
		t.Fatalf("MemoryLine = %q", got)
	}
}

// Covers: REQ-GEN-030
//
// A container whose cgroup namespace shows its own cgroup as the root.
func TestCgroupNamespaceRoot(t *testing.T) {
	h := fakeHost(t, map[string]string{
		"proc/self/mountinfo":      mountinfoV2,
		"proc/self/cgroup":         "0::/\n",
		"sys/fs/cgroup/cpu.max":    "600000 100000\n",
		"sys/fs/cgroup/memory.max": "8589934592\n",
		"proc/meminfo":             meminfo,
	}, nil)
	a := Detect(h, Options{})
	if a.CPU.Workers != 6 {
		t.Fatalf("got %+v", a.CPU)
	}
	if a.Memory.Limit != 8<<30 || a.Memory.Source != "cgroup memory.max" {
		t.Fatalf("got %+v", a.Memory)
	}
}

// Covers: REQ-GEN-031
func TestLSFMcpuHosts(t *testing.T) {
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{
		"LSB_JOBID":      "812345",
		"LSB_MCPU_HOSTS": "cmp042.example.com 16",
	})
	a := Detect(h, Options{})
	if a.CPU.Workers != 16 {
		t.Fatalf("got %+v", a.CPU)
	}
	if got := a.CPULine(); got != "16 workers (LSF job 812345: 16 slots on cmp042)" {
		t.Fatalf("CPULine = %q", got)
	}
	if len(a.Notes) != 0 {
		t.Fatalf("notes = %v", a.Notes)
	}
}

// Covers: REQ-GEN-030, REQ-GEN-031
//
// Plain bsub gives one slot even on a 64-CPU host.
func TestLSFOneSlot(t *testing.T) {
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{
		"LSB_JOBID":      "7",
		"LSB_MCPU_HOSTS": "cmp042 1",
	})
	if a := Detect(h, Options{}); a.CPU.Workers != 1 || a.CPULine() != "1 worker (LSF job 7: 1 slot on cmp042)" {
		t.Fatalf("got %q", a.CPULine())
	}
}

// Covers: REQ-GEN-031
func TestLSFFallbacks(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want int
	}{
		{"hostfile", map[string]string{
			"LSB_JOBID": "1", "LSB_DJOB_HOSTFILE": "/lsf/hostfile",
		}, 3},
		{"hosts", map[string]string{
			"LSB_JOBID": "1", "LSB_HOSTS": "cmp042 cmp042 cmp042 cmp042 cmp042",
		}, 5},
		{"numproc", map[string]string{
			"LSB_JOBID": "1", "LSB_DJOB_NUMPROC": "12", "LSB_MAX_NUM_PROCESSORS": "99",
		}, 12},
		{"max processors", map[string]string{
			"LSB_JOBID": "1", "LSB_MAX_NUM_PROCESSORS": "6",
		}, 6},
		{"mcpu wins", map[string]string{
			"LSB_JOBID": "1", "LSB_MCPU_HOSTS": "cmp042 4", "LSB_HOSTS": "cmp042 cmp042", "LSB_DJOB_NUMPROC": "9",
		}, 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := fakeHost(t, map[string]string{
				"proc/meminfo":  meminfo,
				"/lsf/hostfile": "cmp042\ncmp042.example.com\nCMP042\n",
			}, c.env)
			if a := Detect(h, Options{}); a.CPU.Workers != c.want {
				t.Fatalf("workers = %d (%s), want %d", a.CPU.Workers, a.CPU.Source, c.want)
			}
		})
	}
}

// Covers: REQ-GEN-031
func TestLSFNoSlots(t *testing.T) {
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{"LSB_JOBID": "55"})
	a := Detect(h, Options{})
	if a.CPU.Workers != 1 {
		t.Fatalf("workers = %d", a.CPU.Workers)
	}
	if len(a.Notes) != 1 || a.Notes[0].Code != "RES-W-NO-SLOTS" {
		t.Fatalf("notes = %v", a.Notes)
	}
}

// Covers: REQ-GEN-032
func TestLSFMultiHost(t *testing.T) {
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{
		"LSB_JOBID":        "9",
		"LSB_MCPU_HOSTS":   "cmp001 8 cmp042 4 cmp077 4",
		"LSB_DJOB_NUMPROC": "16",
	})
	a := Detect(h, Options{})
	if a.CPU.Workers != 4 {
		t.Fatalf("workers = %d", a.CPU.Workers)
	}
	if len(a.Notes) != 1 || a.Notes[0].Code != "RES-I-MULTI-HOST" || !strings.Contains(a.Notes[0].Message, "span[hosts=1]") {
		t.Fatalf("notes = %v", a.Notes)
	}
}

// Covers: REQ-GEN-032
//
// When the host lists show several hosts but not this one, the job total must
// not be used.
func TestLSFMultiHostNotListed(t *testing.T) {
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{
		"LSB_JOBID":        "9",
		"LSB_MCPU_HOSTS":   "cmp001 8 cmp077 4",
		"LSB_DJOB_NUMPROC": "12",
	})
	a := Detect(h, Options{})
	if a.CPU.Workers != 1 {
		t.Fatalf("workers = %d", a.CPU.Workers)
	}
	codes := []string{}
	for _, n := range a.Notes {
		codes = append(codes, n.Code)
	}
	if strings.Join(codes, ",") != "RES-I-MULTI-HOST,RES-W-NO-SLOTS" {
		t.Fatalf("notes = %v", a.Notes)
	}
}

// Covers: REQ-GEN-030
//
// The smallest term wins: LSF slots above the cgroup quota are capped.
func TestMinimumOfTerms(t *testing.T) {
	h := fakeHost(t, map[string]string{
		"proc/self/mountinfo":   mountinfoV2,
		"proc/self/cgroup":      "0::/\n",
		"sys/fs/cgroup/cpu.max": "800000 100000\n",
		"proc/meminfo":          meminfo,
	}, map[string]string{"LSB_JOBID": "3", "LSB_MCPU_HOSTS": "cmp042 16"})
	a := Detect(h, Options{})
	if a.CPU.Workers != 8 || a.CPU.Source != "cgroup cpu.max: 8 CPUs" {
		t.Fatalf("got %+v", a.CPU)
	}
	// Equal values: the scheduler is the most informative source.
	h.Affinity = func() (int, error) { return 16, nil }
	h2 := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{"LSB_JOBID": "3", "LSB_MCPU_HOSTS": "cmp042 16"})
	h2.Affinity = h.Affinity
	if a := Detect(h2, Options{}); a.CPU.Source != "LSF job 3: 16 slots on cmp042" {
		t.Fatalf("got %+v", a.CPU)
	}
}

func TestOtherSchedulers(t *testing.T) {
	cases := []struct {
		env    map[string]string
		want   int
		source string
	}{
		{map[string]string{"SLURM_JOB_ID": "5", "SLURM_CPUS_PER_TASK": "6", "SLURM_CPUS_ON_NODE": "32"}, 6, "Slurm job 5: SLURM_CPUS_PER_TASK=6"},
		{map[string]string{"SLURM_JOB_ID": "5", "SLURM_CPUS_ON_NODE": "32"}, 32, "Slurm job 5: SLURM_CPUS_ON_NODE=32"},
		{map[string]string{"NSLOTS": "3"}, 3, "Grid Engine job: NSLOTS=3"},
		{map[string]string{"PBS_JOBID": "77.srv", "NCPUS": "10"}, 10, "PBS job 77.srv: NCPUS=10"},
		{map[string]string{"PBS_JOBID": "77.srv", "PBS_NUM_PPN": "2"}, 2, "PBS job 77.srv: PBS_NUM_PPN=2"},
	}
	for _, c := range cases {
		h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, c.env)
		a := Detect(h, Options{})
		if a.CPU.Workers != c.want || a.CPU.Source != c.source {
			t.Errorf("%v: got %+v", c.env, a.CPU)
		}
	}
}

// Covers: REQ-GEN-030, REQ-GEN-033
func TestOverride(t *testing.T) {
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{
		"LSB_JOBID": "812345", "LSB_MCPU_HOSTS": "cmp042 16",
	})
	a := Detect(h, Options{Jobs: Override[int]{32, "-j 32"}})
	if a.CPU.Workers != 32 || a.CPU.Detected != 16 || a.CPULine() != "32 workers (-j 32)" {
		t.Fatalf("got %+v", a.CPU)
	}
	if len(a.Notes) != 1 || a.Notes[0].Code != "RES-W-OVERSUBSCRIBED" ||
		a.Notes[0].Message != "-j 32 exceeds the 16 cores allocated (LSF job 812345: 16 slots on cmp042)" {
		t.Fatalf("notes = %v", a.Notes)
	}
	// Below the allocation: no warning.
	if a := Detect(h, Options{Jobs: Override[int]{4, "NVN_JOBS=4"}}); a.CPU.Workers != 4 || len(a.Notes) != 0 {
		t.Fatalf("got %+v %v", a.CPU, a.Notes)
	}
}

// Covers: REQ-GEN-034
func TestMemorySources(t *testing.T) {
	base := map[string]string{
		"proc/self/mountinfo":          mountinfoV2,
		"proc/self/cgroup":             "0::/job\n",
		"sys/fs/cgroup/job/memory.max": "max\n",
		"sys/fs/cgroup/memory.max":     "137438953472\n", // 128 GiB, on the parent
		"proc/meminfo":                 meminfo,          // ~251 GiB
	}
	h := fakeHost(t, base, nil)
	if a := Detect(h, Options{}); a.Memory.Limit != 128<<30 || a.Memory.Source != "cgroup memory.max" {
		t.Fatalf("cgroup: %+v", a.Memory)
	}

	h.Rlimit = func(r int) (uint64, error) {
		if r == resourceRSS {
			return 100 << 30, nil
		}
		return Unlimited, nil
	}
	a := Detect(h, Options{})
	if a.Memory.Limit != 100<<30 || a.Memory.Source != "RLIMIT_RSS" {
		t.Fatalf("rss: %+v", a.Memory)
	}
	if a.Memory.GCLimit != (100<<30)/10*9 {
		t.Fatalf("gc limit = %d", a.Memory.GCLimit)
	}

	h.Rlimit = func(r int) (uint64, error) {
		if r == resourceAS {
			return 64 << 30, nil
		}
		return 0, errors.New("unsupported")
	}
	if a := Detect(h, Options{}); a.Memory.Source != "RLIMIT_AS" {
		t.Fatalf("as: %+v", a.Memory)
	}

	// The override replaces detection, even when larger.
	if a := Detect(h, Options{MemoryLimit: Override[uint64]{512 << 30, "--memory-limit 512G"}}); a.Memory.Limit != 512<<30 || a.MemoryLine() != "limit 512 GiB (--memory-limit 512G)" {
		t.Fatalf("override: %+v", a.Memory)
	}

	// Nothing but physical memory.
	h2 := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, nil)
	if a := Detect(h2, Options{}); a.Memory.Limit != 263842716*1024 || a.Memory.Source != "physical memory" {
		t.Fatalf("physical: %+v", a.Memory)
	}

	// Nothing at all.
	h3 := fakeHost(t, nil, nil)
	if a := Detect(h3, Options{}); a.Memory.Limit != 0 || a.MemoryLine() != "no limit found" {
		t.Fatalf("none: %+v", a.Memory)
	}
}

func TestParseSize(t *testing.T) {
	good := map[string]uint64{
		"120G": 120 << 30, "512M": 512 << 20, "512m": 512 << 20, "1.5T": 3 << 39,
		"64GiB": 64 << 30, "64GB": 64 << 30, "4096": 4096, "2 G": 2 << 30, "8k": 8 << 10,
	}
	for in, want := range good {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "G", "-1G", "12X", "auto", "1e400G", "0"} {
		if _, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) should fail", in)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	cases := map[uint64]string{
		0: "0 B", 1023: "1023 B", 1024: "1 KiB", 120 << 30: "120 GiB", 3 << 39: "1.5 TiB",
	}
	for in, want := range cases {
		if got := FormatBytes(in); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestMountinfoEscapes(t *testing.T) {
	h := fakeHost(t, map[string]string{
		"proc/self/mountinfo":      "35 24 0:30 / /sys/fs/my\\040cgroup rw - cgroup2 cgroup2 rw\n",
		"proc/self/cgroup":         "0::/\n",
		"sys/fs/my cgroup/cpu.max": "100000 100000\n",
		"proc/meminfo":             meminfo,
	}, nil)
	if a := Detect(h, Options{}); a.CPU.Workers != 1 {
		t.Fatalf("got %+v", a.CPU)
	}
}

func TestSystemHost(t *testing.T) {
	a := Detect(SystemHost(), Options{})
	if a.CPU.Workers < 1 {
		t.Fatalf("workers = %d", a.CPU.Workers)
	}
	t.Logf("CPU %s; Memory %s; notes %v", a.CPULine(), a.MemoryLine(), a.Notes)
}

// Covers: REQ-GEN-031
//
// LSF may name the execution host differently from os.Hostname (alias,
// other domain). A single-host allocation is still this host's.
func TestLSFHostAlias(t *testing.T) {
	cases := []map[string]string{
		{"LSB_JOBID": "1", "LSB_MCPU_HOSTS": "cmp042-ib 8"},
		{"LSB_JOBID": "1", "LSB_HOSTS": "cmp042-ib cmp042-ib cmp042-ib cmp042-ib cmp042-ib cmp042-ib cmp042-ib cmp042-ib"},
	}
	for _, env := range cases {
		h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, env)
		if a := Detect(h, Options{}); a.CPU.Workers != 8 || len(a.Notes) != 0 {
			t.Errorf("%v: workers %d, notes %v", env, a.CPU.Workers, a.Notes)
		}
	}
	// Several hosts, none of them this one: stay conservative.
	h := fakeHost(t, map[string]string{"proc/meminfo": meminfo}, map[string]string{
		"LSB_JOBID": "1", "LSB_MCPU_HOSTS": "cmp001-ib 8 cmp002-ib 8",
	})
	if a := Detect(h, Options{}); a.CPU.Workers != 1 {
		t.Errorf("multi-host alias: workers %d", a.CPU.Workers)
	}
}
