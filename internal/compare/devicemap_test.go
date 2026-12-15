package compare_test

import (
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/match"
)

// rowOf returns the device row with the given A path (or B path when a is
// empty).
func rowOf(r *compare.Result, a, b string) *compare.DeviceRow {
	for i := range r.Devices {
		d := &r.Devices[i]
		if a != "" && d.A != nil && d.A.Path == a || a == "" && d.B != nil && d.B.Path == b {
			return d
		}
	}
	return nil
}

func diagText(r *compare.Result, code string) string {
	var out []string
	for _, d := range r.Diagnostics {
		if d.Code == code {
			out = append(out, d.Message)
		}
	}
	return strings.Join(out, "\n")
}

// Covers: REQ-CMP-044
func TestDeviceMapPairsDevices(t *testing.T) {
	// The models differ: matching leaves both devices one-sided.
	a := sub("M1 a b c 0 nch w=1u l=1u\nM2 c d a 0 nch w=1u l=1u")
	b := strings.Replace(sub("M1 a b c 0 nch w=1u l=1u\nMX c d a 0 nch_svt w=1u l=1u"), ".model nch nmos", ".model nch_svt nmos level=1\n.model nch nmos", 1)
	r := run(t, a, b, 1)
	if statuses(r)[diff.AOnly] != 1 || statuses(r)[diff.BOnly] != 1 {
		t.Fatalf("without device_map: %v", differences(r))
	}
	for _, workers := range []int{1, 4} {
		r = run(t, a, b, workers, "device_map=M2=MX")
		d := rowOf(r, "M2", "")
		if d == nil || d.B == nil || d.B.Path != "MX" || d.Method != match.Manual {
			t.Fatalf("workers %d: M2 not paired by hand: %+v", workers, d)
		}
		if !strings.HasPrefix(d.Explanation, "Paired by hand") || !strings.Contains(d.Explanation, "model differs") {
			t.Errorf("explanation %q", d.Explanation)
		}
		if statuses(r)[diff.AOnly]+statuses(r)[diff.BOnly] != 0 {
			t.Errorf("workers %d: one-sided rows left: %v", workers, differences(r))
		}
		if r.Summary.Devices.ByMethod["manual"] != 1 {
			t.Errorf("by_method %v", r.Summary.Devices.ByMethod)
		}
		if hasDiag(r, "CMP-W-DEVICE-MAP") || hasDiag(r, "CMP-W-PARTIAL-MATCH") {
			t.Errorf("unexpected diagnostics: %v", r.Diagnostics)
		}
	}
	// A manual pair whose nets differ is a connection mismatch.
	b2 := sub("M1 a b c 0 nch w=1u l=1u\nM2 c d b 0 nch w=1u l=1u")
	r = run(t, a, b2, 1, "device_map=M2=M2")
	if d := rowOf(r, "M2", ""); d == nil || d.B == nil || d.Status != diff.Conn || d.Method != match.Manual {
		t.Errorf("rewired manual pair: %+v", d)
	}
}

// Covers: REQ-CMP-045
func TestDeviceMapSkippedEntries(t *testing.T) {
	a := sub("M1 a b c 0 nch w=1u l=1u\nR1 a b 1k\nR2 c d 1k")
	b := sub("M1 a b c 0 nch w=1u l=1u\nR1 a b 1k\nR2 c d 1k")
	r := run(t, a, b, 1, "device_map=MZ=M1,M1=RZ,M1=R1,R1=R2,R1=R1,R2=R1,M1=M1")
	msg := diagText(r, "CMP-W-DEVICE-MAP")
	for _, want := range []string{
		"MZ = M1 skipped: no device MZ in A",
		"M1 = RZ skipped: no device RZ in B",
		"M1 = R1 skipped: the devices have different kinds",
		"R1 = R1 skipped: a device is already in an earlier entry",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in:\n%s", want, msg)
		}
	}
	// R1=R2 is applied (first entry wins), and R2=R1: the resistors are
	// crossed.
	if d := rowOf(r, "R1", ""); d == nil || d.B == nil || d.B.Path != "R2" || d.Method != match.Manual {
		t.Errorf("R1: %+v", d)
	}
	if d := rowOf(r, "R2", ""); d == nil || d.B == nil || d.B.Path != "R1" || d.Method != match.Manual || d.Status != diff.Conn {
		t.Errorf("R2: %+v", d)
	}
	if d := rowOf(r, "M1", ""); d == nil || d.Method != match.Manual || d.Status != diff.Identical {
		t.Errorf("M1: %+v", d)
	}
}

// Covers: REQ-CMP-044
func TestDeviceMapMergedAndNormalisedPaths(t *testing.T) {
	// M2 is merged into M1 (parallel MOS); its path still finds it.
	a := sub("M1 a b c 0 nch w=1u l=1u\nM2 a b c 0 nch w=1u l=1u\nM3 c d a 0 nch w=1u l=1u")
	b := sub("MA a b c 0 nch w=2u l=1u nf=2\nMB c d a 0 nch w=1u l=1u")
	r := run(t, a, b, 1, "device_map=m2=ma")
	found := false
	for _, d := range r.Devices {
		if d.B != nil && d.B.Path == "MA" {
			found = d.Method == match.Manual && d.A != nil && d.Status == diff.Identical
		}
	}
	if !found || hasDiag(r, "CMP-W-DEVICE-MAP") {
		t.Errorf("merged device not paired by an origin path: %v %v", differences(r), r.Diagnostics)
	}
	// The row carries the entry as written, so that Unpair can remove it.
	for _, d := range r.Devices {
		if d.Method == match.Manual && (d.DeviceMapEntry == nil || *d.DeviceMapEntry != [2]string{"m2", "ma"}) {
			t.Errorf("entry of %s: %v", d.A.Path, d.DeviceMapEntry)
		}
	}
}

// Covers: REQ-CMP-044
func TestDeviceMapPerSubckt(t *testing.T) {
	cell := ".subckt inv in out vdd vss\nMP out in vdd vdd pch w=2u l=1u\nMN out in vss vss nch w=1u l=1u\n.ends\n"
	cellB := ".subckt inv in out vdd vss\nMP out in vdd vdd pch w=2u l=1u\nMQ out vss in vss nch w=1u l=1u\n.ends\n"
	top := ".subckt top a b vdd vss\nX1 a b vdd vss inv\n.ends\n"
	r := run(t, header+cell+top, header+cellB+top, 1, "hierarchy=per_subckt", "device_map=inv.MN=inv.MQ,top.MZ=top.MY,MN=MQ")
	d := rowOf(r, "inv.MN", "")
	if d == nil || d.B == nil || d.B.Path != "inv.MQ" || d.Method != match.Manual || d.Status != diff.Conn {
		t.Errorf("inv.MN: %+v", d)
	} else if d.DeviceMapEntry == nil || *d.DeviceMapEntry != [2]string{"inv.MN", "inv.MQ"} {
		t.Errorf("inv.MN entry: %v", d.DeviceMapEntry)
	}
	// All-cells mode (no top cell) uses the same prefixes.
	other := ".subckt buf in out vdd vss\nMB out in vss vss nch w=1u l=1u\n.ends\n"
	ra := run(t, header+cell+other, header+cellB+other, 1, "device_map=inv.MN=inv.MQ")
	if d := rowOf(ra, "inv.MN", ""); d == nil || d.B == nil || d.B.Path != "inv.MQ" || d.Method != match.Manual {
		t.Errorf("all cells, inv.MN: %+v", d)
	}
	if !hasDiag(ra, "CMP-I-ALL-CELLS") {
		t.Error("expected all-cells mode")
	}
	msg := diagText(r, "CMP-W-DEVICE-MAP")
	if !strings.Contains(msg, "top.MZ = top.MY skipped: no device top.MZ in A") || !strings.Contains(msg, "MN = MQ skipped: the paths name no compared cell pair") {
		t.Errorf("diagnostics:\n%s", msg)
	}
}

// Covers: REQ-CMP-046
func TestDeviceMapRepeatingPairsChangesNothing(t *testing.T) {
	for seed := int64(1); seed <= 8; seed++ {
		c := newCircuit(seed, 60+int(seed)*10, 30+int(seed)*3)
		bText := c.renamed(seed * 7)
		r0 := run(t, c.text(), bText, 2)
		var entries []string
		for i, d := range r0.Devices {
			if i%3 == 0 && d.A != nil && d.B != nil {
				entries = append(entries, d.A.Path+"="+d.B.Path)
			}
		}
		r1 := run(t, c.text(), bText, 2, "device_map="+strings.Join(entries, ","))
		if len(r0.Devices) != len(r1.Devices) {
			t.Fatalf("seed %d: %d rows, want %d", seed, len(r1.Devices), len(r0.Devices))
		}
		pairs := map[string]string{}
		for _, d := range r0.Devices {
			if d.A != nil && d.B != nil {
				pairs[d.A.Path] = d.B.Path + " " + d.Status
			}
		}
		manual := 0
		for _, d := range r1.Devices {
			if d.Method == match.Manual {
				manual++
			}
			if d.A != nil && d.B != nil && pairs[d.A.Path] != d.B.Path+" "+d.Status {
				t.Errorf("seed %d: %s paired with %s (%s), was %s", seed, d.A.Path, d.B.Path, d.Status, pairs[d.A.Path])
			}
		}
		if manual != len(entries) || hasDiag(r1, "CMP-W-DEVICE-MAP") {
			t.Errorf("seed %d: %d manual pairs, want %d", seed, manual, len(entries))
		}
	}
}
