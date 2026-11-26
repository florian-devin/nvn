package resources

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// detectMemory implements REQ-GEN-034.
func detectMemory(h Host, override Override[uint64]) Memory {
	var m Memory
	if override.Value > 0 {
		m.Limit, m.Source = override.Value, override.Label
	} else {
		consider := func(v uint64, src string) {
			if v > 0 && v != Unlimited && (m.Limit == 0 || v < m.Limit) {
				m.Limit, m.Source = v, src
			}
		}
		consider(cgroupMemory(h))
		if h.Rlimit != nil {
			if v, err := h.Rlimit(resourceAS); err == nil {
				consider(v, "RLIMIT_AS")
			}
			if v, err := h.Rlimit(resourceRSS); err == nil {
				consider(v, "RLIMIT_RSS")
			}
		}
		consider(physicalMemory(h), "physical memory")
	}
	if m.Limit > 0 {
		m.GCLimit = m.Limit / 10 * 9
	}
	return m
}

// physicalMemory reads MemTotal from /proc/meminfo.
func physicalMemory(h Host) uint64 {
	data, err := h.readSys("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		rest, ok := strings.CutPrefix(line, "MemTotal:")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			return 0
		}
		kb, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			return 0
		}
		return kb * 1024
	}
	return 0
}

// ParseSize parses a memory size such as "120G", "512M", "1.5T", "64GiB" or
// a plain number of bytes. Suffixes are binary multiples (G = 2^30).
func ParseSize(s string) (uint64, error) {
	t := strings.TrimSpace(s)
	num := strings.TrimRightFunc(t, func(r rune) bool {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	})
	unit := strings.ToUpper(strings.TrimPrefix(t[len(num):], " "))
	num = strings.TrimSpace(num)
	unit = strings.TrimSuffix(strings.TrimSuffix(unit, "B"), "I")
	shift := map[string]uint{"": 0, "K": 10, "M": 20, "G": 30, "T": 40, "P": 50}
	sh, ok := shift[unit]
	if !ok || num == "" {
		return 0, fmt.Errorf("invalid size %q (expected e.g. 120G or 512M)", s)
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || v <= 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("invalid size %q (expected e.g. 120G or 512M)", s)
	}
	b := v * float64(uint64(1)<<sh)
	if b >= float64(math.MaxUint64) || b < 1 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	return uint64(b), nil
}

// FormatBytes formats a size with a binary unit: "120 GiB", "1.5 TiB".
func FormatBytes(n uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
