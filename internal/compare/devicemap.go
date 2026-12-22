package compare

import (
	"strings"

	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/parallel"
)

// Manual device pairs (specs/comparison/matching.md#manual-device-pairs).

// deviceMapShard is the number of devices per lookup task.
const deviceMapShard = 16384

// devHit is a device found for a device_map path: by its own path
// (direct) or by the path of an element merged into it.
type devHit struct {
	dev    int32
	direct bool
}

// better reports whether h should replace the hit o: a direct hit wins,
// then the first device.
func (h devHit) better(o devHit) bool {
	if h.direct != o.direct {
		return h.direct
	}
	return h.dev < o.dev
}

// findDevices looks up normalised device paths in a design, in parallel
// over fixed shards of devices, so that the result does not depend on
// the number of workers.
func findDevices(d *elab.Design, want map[string]bool, no *normalize.Options, pool *parallel.Pool) map[string]devHit {
	shards := parallel.Shards(len(d.Devices), deviceMapShard)
	found := make([]map[string]devHit, len(shards))
	pool.For(len(shards), func(si int) {
		hits := map[string]devHit{}
		add := func(name string, h devHit) {
			if !want[name] {
				return
			}
			if o, ok := hits[name]; !ok || h.better(o) {
				hits[name] = h
			}
		}
		for i := shards[si][0]; i < shards[si][1]; i++ {
			dev := &d.Devices[i]
			add(dev.NormPath, devHit{int32(i), true})
			if len(dev.Origin) > 1 {
				for _, o := range dev.Origin {
					add(normalize.Name(o.Path, no), devHit{int32(i), false})
				}
			}
		}
		found[si] = hits
	})
	out := map[string]devHit{}
	for _, hits := range found {
		for k, h := range hits {
			if o, ok := out[k]; !ok || h.better(o) {
				out[k] = h
			}
		}
	}
	return out
}

// resolveDeviceMap turns the device_map entries into pairs of device
// indexes; entries that cannot be applied are reported with
// CMP-W-DEVICE-MAP (REQ-CMP-045). shown are the entries as the user wrote
// them (with the cell prefixes in per-subcircuit mode).
func (c *Compare) resolveDeviceMap(entries, shown [][2]string, no *normalize.Options, pool *parallel.Pool) [][2]int32 {
	if len(entries) == 0 {
		return nil
	}
	wantA, wantB := map[string]bool{}, map[string]bool{}
	norm := make([][2]string, len(entries))
	for i, e := range entries {
		norm[i] = [2]string{normalize.Name(strings.TrimSpace(e[0]), no), normalize.Name(strings.TrimSpace(e[1]), no)}
		wantA[norm[i][0]], wantB[norm[i][1]] = true, true
	}
	hitA := findDevices(c.A.Design, wantA, no, pool)
	hitB := findDevices(c.B.Design, wantB, no, pool)
	usedA, usedB := map[int32]bool{}, map[int32]bool{}
	var out [][2]int32
	for i, e := range norm {
		label := shown[i][0] + " = " + shown[i][1]
		ha, oka := hitA[e[0]]
		hb, okb := hitB[e[1]]
		switch {
		case !oka:
			c.Diags.Addf("CMP-W-DEVICE-MAP", nil, "device_map %s skipped: no device %s in A", label, shown[i][0])
		case !okb:
			c.Diags.Addf("CMP-W-DEVICE-MAP", nil, "device_map %s skipped: no device %s in B", label, shown[i][1])
		case c.A.Design.Devices[ha.dev].Kind != c.B.Design.Devices[hb.dev].Kind:
			c.Diags.Addf("CMP-W-DEVICE-MAP", nil, "device_map %s skipped: the devices have different kinds (%s, %s)",
				label, c.A.Design.Devices[ha.dev].Kind, c.B.Design.Devices[hb.dev].Kind)
		case usedA[ha.dev] || usedB[hb.dev]:
			c.Diags.Addf("CMP-W-DEVICE-MAP", nil, "device_map %s skipped: a device is already in an earlier entry", label)
		default:
			usedA[ha.dev], usedB[hb.dev] = true, true
			out = append(out, [2]int32{ha.dev, hb.dev})
			if c.manualEntry == nil {
				c.manualEntry = map[int32][2]string{}
			}
			c.manualEntry[ha.dev] = shown[i]
		}
	}
	return out
}

// deviceMapCells returns the cell pair each device_map entry belongs to in
// per-subcircuit mode, -1 for none: the pair whose names prefix both
// paths. The longest names win, so that "outer.inner.R1" is a device of
// the cell inner nested in outer. cells are the names of each pair, ""
// for a side that is not compared.
func deviceMapCells(entries [][2]string, cells [][2]string, key func(string) string) []int {
	out := make([]int, len(entries))
	for i, e := range entries {
		out[i] = -1
		a, b := key(strings.TrimSpace(e[0])), key(strings.TrimSpace(e[1]))
		best := 0
		for k, c := range cells {
			pa, pb := key(cellPrefix(c[0])), key(cellPrefix(c[1]))
			if pa == "" || pb == "" || len(a) <= len(pa) || len(b) <= len(pb) ||
				!strings.HasPrefix(a, pa) || !strings.HasPrefix(b, pb) {
				continue
			}
			if n := len(pa) + len(pb); n > best {
				best, out[i] = n, k
			}
		}
	}
	return out
}

// cellDeviceMap returns the device_map entries of cell pair k, without the
// cell prefixes, and the entries as written.
func cellDeviceMap(entries [][2]string, cellOf []int, k int, cellA, cellB string) (local, shown [][2]string) {
	for i, e := range entries {
		if cellOf[i] != k {
			continue
		}
		a, b := strings.TrimSpace(e[0]), strings.TrimSpace(e[1])
		local = append(local, [2]string{a[len(cellPrefix(cellA)):], b[len(cellPrefix(cellB)):]})
		shown = append(shown, e)
	}
	return local, shown
}
