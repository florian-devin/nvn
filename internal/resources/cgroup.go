package resources

import (
	"fmt"
	"path"
	"strconv"
	"strings"
)

// cgroupDirs returns, for each limit file of interest, the cgroup directories
// of this process from the leaf up to the mount point (inclusive).
//
// v2 is the unified hierarchy; v1 maps a controller ("cpu", "memory") to its
// own hierarchy.
type cgroupDirs struct {
	v2 []string
	v1 map[string][]string
}

type mount struct {
	root, point, fstype string
	super               []string
}

func readCgroups(h Host) cgroupDirs {
	var out cgroupDirs
	mi, err := h.readSys("/proc/self/mountinfo")
	if err != nil {
		return out
	}
	cg, err := h.readSys("/proc/self/cgroup")
	if err != nil {
		return out
	}

	var mounts []mount
	for _, line := range strings.Split(string(mi), "\n") {
		// id parent maj:min root mountpoint opts [optional...] - fstype source superopts
		left, right, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		lf, rf := strings.Fields(left), strings.Fields(right)
		if len(lf) < 5 || len(rf) < 1 {
			continue
		}
		m := mount{root: unescape(lf[3]), point: unescape(lf[4]), fstype: rf[0]}
		if len(rf) >= 3 {
			m.super = strings.Split(rf[2], ",")
		}
		if m.fstype == "cgroup" || m.fstype == "cgroup2" {
			mounts = append(mounts, m)
		}
	}

	out.v1 = map[string][]string{}
	for _, line := range strings.Split(string(cg), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		controllers, cgPath := parts[1], parts[2]
		if parts[0] == "0" && controllers == "" {
			for _, m := range mounts {
				if m.fstype == "cgroup2" {
					out.v2 = ancestors(m, cgPath)
					break
				}
			}
			continue
		}
		for _, c := range strings.Split(controllers, ",") {
			if c != "cpu" && c != "memory" {
				continue
			}
			for _, m := range mounts {
				if m.fstype == "cgroup" && contains(m.super, c) {
					out.v1[c] = ancestors(m, cgPath)
					break
				}
			}
		}
	}
	return out
}

// ancestors lists the directories of cgroup cgPath inside mount m, from the
// leaf up to the mount point.
func ancestors(m mount, cgPath string) []string {
	rel := cgPath
	switch {
	case m.root == "/":
	case cgPath == m.root:
		rel = "/"
	case strings.HasPrefix(cgPath, m.root+"/"):
		rel = strings.TrimPrefix(cgPath, m.root)
	default:
		// The cgroup is outside the mounted subtree (cgroup namespace without
		// remount): only the mount point itself is visible.
		rel = "/"
	}
	var dirs []string
	for {
		dirs = append(dirs, path.Join(m.point, rel))
		if rel == "/" || rel == "." || rel == "" {
			return dirs
		}
		rel = path.Dir(rel)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// unescape decodes the octal escapes of /proc/self/mountinfo (\040 for space).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (h Host) readTrim(p string) (string, bool) {
	data, err := h.readSys(p)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

// cgroupCPU returns the CPU quota of the process cgroup, the smallest over
// its ancestors, rounded up to whole CPUs.
func cgroupCPU(h Host) *term {
	dirs := readCgroups(h)
	best := 0
	src := ""
	for _, d := range dirs.v2 {
		s, ok := h.readTrim(path.Join(d, "cpu.max"))
		if !ok {
			continue
		}
		f := strings.Fields(s)
		if len(f) != 2 || f[0] == "max" {
			continue
		}
		q, err1 := strconv.ParseUint(f[0], 10, 64)
		p, err2 := strconv.ParseUint(f[1], 10, 64)
		if err1 != nil || err2 != nil || q == 0 || p == 0 {
			continue
		}
		n := int((q + p - 1) / p)
		if best == 0 || n < best {
			best, src = n, "cgroup cpu.max"
		}
	}
	for _, d := range dirs.v1["cpu"] {
		qs, ok1 := h.readTrim(path.Join(d, "cpu.cfs_quota_us"))
		ps, ok2 := h.readTrim(path.Join(d, "cpu.cfs_period_us"))
		if !ok1 || !ok2 {
			continue
		}
		q, err1 := strconv.ParseInt(qs, 10, 64)
		p, err2 := strconv.ParseInt(ps, 10, 64)
		if err1 != nil || err2 != nil || q <= 0 || p <= 0 {
			continue
		}
		n := int((q + p - 1) / p)
		if best == 0 || n < best {
			best, src = n, "cgroup cpu.cfs_quota_us"
		}
	}
	if best == 0 {
		return nil
	}
	return &term{best, fmt.Sprintf("%s: %d %s", src, best, plural(best, "CPU", "CPUs")), 1}
}

// cgroupMemory returns the memory limit of the process cgroup, the smallest
// over its ancestors, and the name of the file it came from.
func cgroupMemory(h Host) (uint64, string) {
	dirs := readCgroups(h)
	var best uint64
	src := ""
	for _, d := range dirs.v2 {
		s, ok := h.readTrim(path.Join(d, "memory.max"))
		if !ok || s == "max" {
			continue
		}
		if n, err := strconv.ParseUint(s, 10, 64); err == nil && n > 0 && (best == 0 || n < best) {
			best, src = n, "cgroup memory.max"
		}
	}
	for _, d := range dirs.v1["memory"] {
		s, ok := h.readTrim(path.Join(d, "memory.limit_in_bytes"))
		if !ok {
			continue
		}
		// v1 reports "no limit" as a huge page-aligned number.
		if n, err := strconv.ParseUint(s, 10, 64); err == nil && n > 0 && n < 1<<62 && (best == 0 || n < best) {
			best, src = n, "cgroup memory.limit_in_bytes"
		}
	}
	return best, src
}
