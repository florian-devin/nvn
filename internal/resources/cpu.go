package resources

import (
	"fmt"
	"strconv"
	"strings"
)

// term is one input of the worker formula (REQ-GEN-030).
type term struct {
	value  int
	source string
	rank   int // tie-break: the most specific source wins
}

func detectCPU(h Host, override Override[int]) (CPU, []Note) {
	var terms []term
	var notes []Note

	if s, n := schedulerSlots(h); s != nil {
		terms = append(terms, *s)
		notes = append(notes, n...)
	} else {
		notes = append(notes, n...)
	}
	if t := cgroupCPU(h); t != nil {
		terms = append(terms, *t)
	}
	if h.Affinity != nil {
		if n, err := h.Affinity(); err == nil && n > 0 {
			terms = append(terms, term{n, fmt.Sprintf("CPU affinity: %d %s", n, plural(n, "CPU", "CPUs")), 0})
		}
	}

	best := term{value: 1, source: "no CPU information"}
	for i, t := range terms {
		if i == 0 || t.value < best.value || (t.value == best.value && t.rank > best.rank) {
			best = t
		}
	}
	if best.value < 1 {
		best.value = 1
	}
	cpu := CPU{Workers: best.value, Source: best.source, Detected: best.value, DetectedSource: best.source}

	if override.Value > 0 {
		cpu.Workers = override.Value
		cpu.Source = override.Label
		if override.Value > cpu.Detected {
			notes = append(notes, Note{
				Code:     "RES-W-OVERSUBSCRIBED",
				Severity: SeverityWarning,
				Message: fmt.Sprintf("%s exceeds the %d %s allocated (%s)",
					override.Label, cpu.Detected, plural(cpu.Detected, "core", "cores"), cpu.DetectedSource),
			})
		}
	}
	return cpu, notes
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// schedulerSlots returns the slots allocated on this host by a batch
// scheduler, or nil when nvn does not run inside a scheduler job.
func schedulerSlots(h Host) (*term, []Note) {
	get := h.Getenv
	if get == nil {
		return nil, nil
	}
	if job := get("LSB_JOBID"); job != "" {
		return lsfSlots(h, job)
	}
	if job := get("SLURM_JOB_ID"); job != "" {
		for _, v := range []string{"SLURM_CPUS_PER_TASK", "SLURM_CPUS_ON_NODE"} {
			if n, ok := positive(get(v)); ok {
				return &term{n, fmt.Sprintf("Slurm job %s: %s=%d", job, v, n), 2}, nil
			}
		}
		return nil, nil
	}
	if n, ok := positive(get("NSLOTS")); ok {
		return &term{n, fmt.Sprintf("Grid Engine job: NSLOTS=%d", n), 2}, nil
	}
	if job := get("PBS_JOBID"); job != "" {
		for _, v := range []string{"NCPUS", "PBS_NUM_PPN"} {
			if n, ok := positive(get(v)); ok {
				return &term{n, fmt.Sprintf("PBS job %s: %s=%d", job, v, n), 2}, nil
			}
		}
	}
	return nil, nil
}

func positive(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n > 0
}

// lsfSlots implements REQ-GEN-031 and REQ-GEN-032.
func lsfSlots(h Host, job string) (*term, []Note) {
	get := h.Getenv
	host := ""
	if h.Hostname != nil {
		host, _ = h.Hostname()
	}
	same := func(name string) bool { return sameHost(name, host) }

	var notes []Note
	multi := false
	slots := 0

	// 1. LSB_MCPU_HOSTS: "hostA 8 hostB 4".
	if f := strings.Fields(get("LSB_MCPU_HOSTS")); len(f) >= 2 {
		hosts := map[string]bool{}
		total := 0
		for i := 0; i+1 < len(f); i += 2 {
			hosts[shortName(f[i])] = true
			if n, ok := positive(f[i+1]); ok {
				total += n
				if same(f[i]) {
					slots += n
				}
			}
		}
		multi = len(hosts) > 1
		if slots == 0 && len(hosts) == 1 {
			// A single-host job runs on that host, whatever name LSF uses
			// for it (alias, other domain): take its slots.
			slots = total
		}

	}
	// 2. LSB_DJOB_HOSTFILE: one line per slot.
	if slots == 0 && h.ReadFile != nil {
		if p := get("LSB_DJOB_HOSTFILE"); p != "" {
			if data, err := h.ReadFile(p); err == nil {
				n, hosts := countHosts(strings.Split(string(data), "\n"), same)
				if hosts > 0 {
					multi = multi || hosts > 1
					slots = n
				}
			}
		}
	}
	// 3. LSB_HOSTS: one entry per slot.
	if slots == 0 {
		if f := strings.Fields(get("LSB_HOSTS")); len(f) > 0 {
			n, hosts := countHosts(f, same)
			multi = multi || hosts > 1
			slots = n
		}
	}
	// 4. Total processor count, only meaningful on a single host.
	if slots == 0 && !multi {
		for _, v := range []string{"LSB_DJOB_NUMPROC", "LSB_MAX_NUM_PROCESSORS"} {
			if n, ok := positive(get(v)); ok {
				slots = n
				break
			}
		}
	}

	if multi {
		notes = append(notes, Note{
			Code:     "RES-I-MULTI-HOST",
			Severity: SeverityInfo,
			Message: fmt.Sprintf("LSF job %s spans several hosts; only the %d %s on %s %s used "+
				`(submit with -R "span[hosts=1]" to get all slots on one host)`,
				job, slots, plural(slots, "slot", "slots"), shortName(host), plural(slots, "is", "are")),
		})
	}
	if slots == 0 {
		notes = append(notes, Note{
			Code:     "RES-W-NO-SLOTS",
			Severity: SeverityWarning,
			Message:  "LSF job without slot information: using 1 core; pass -j to override",
		})
		return &term{1, fmt.Sprintf("LSF job %s: no slot information", job), 3}, notes
	}
	src := fmt.Sprintf("LSF job %s: %d %s on %s", job, slots, plural(slots, "slot", "slots"), shortName(host))
	return &term{slots, src, 3}, notes
}

// countHosts counts the entries naming this host and the distinct hosts.
// When all entries name one other host, they are taken as this host.
func countHosts(entries []string, same func(string) bool) (mine, hosts int) {
	seen := map[string]bool{}
	total := 0
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		seen[shortName(e)] = true
		total++
		if same(e) {
			mine++
		}
	}
	if mine == 0 && len(seen) == 1 {
		// Single host under another name (alias): all entries are ours.
		mine = total
	}
	return mine, len(seen)
}

func shortName(h string) string {
	if i := strings.IndexByte(h, '.'); i > 0 {
		return h[:i]
	}
	return h
}

// sameHost compares host names on their short form, so that "cmp042" and
// "cmp042.example.com" match. No name is resolved.
func sameHost(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(shortName(a), shortName(b))
}
