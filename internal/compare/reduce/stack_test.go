package reduce

import (
	"testing"

	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
)

func mosg(path string, d, g, s elab.NetID, w, l float64) elab.Device {
	return mos(path, d, g, s, w, l)
}

func pins(dev *elab.Device) (d, s elab.NetID) { return pinNet(dev, "d"), pinNet(dev, "s") }

// REQ-CMP-034: a two-device stack becomes one device with l summed and
// the diffusion parameters of its end pins.
func TestStackMerge(t *testing.T) {
	d := build(
		mosg("MB", 5, 2, 3, 1e-6, 0.2e-6), // listed first: walks d → n5 → MA
		mosg("MA", 1, 2, 5, 1e-6, 0.3e-6),
	)
	normalize.Set(&d.Devices[1], "ad", 11)
	normalize.Set(&d.Devices[1], "as", 12)
	normalize.Set(&d.Devices[0], "ad", 21)
	normalize.Set(&d.Devices[0], "as", 22)
	normalize.Set(&d.Devices[0], "sa", 1)
	normalize.Set(&d.Devices[1], "sa", 1)
	normalize.Set(&d.Devices[0], "sb", 1)
	normalize.Set(&d.Devices[1], "sb", 2)
	st := Run(d, Options{MergeSeriesMOS: true, Tolerance: 0.005})
	if st.MergedStacks != 1 || len(d.Devices) != 1 {
		t.Fatalf("stats %+v, %d devices", st, len(d.Devices))
	}
	h := &d.Devices[0]
	if dn, sn := pins(h); dn != 1 || sn != 3 || h.Path != "MB" || len(h.Origin) != 2 {
		t.Errorf("pins d=%d s=%d path %s origins %d", dn, sn, h.Path, len(h.Origin))
	}
	if l := get(h, "l"); l < 0.499e-6 || l > 0.501e-6 {
		t.Errorf("l %g", l)
	}
	// d end is MA's d pin (ad 11), s end is MB's s pin (as 22).
	if get(h, "ad") != 11 || get(h, "as") != 22 || get(h, "sa") != 1 {
		t.Errorf("ad %g as %g sa %g", get(h, "ad"), get(h, "as"), get(h, "sa"))
	}
	if _, ok := normalize.Get(h, "sb"); ok {
		t.Errorf("sb kept although the devices differ")
	}
	if _, ok := normalize.Get(h, "pd"); ok {
		t.Errorf("pd invented")
	}
}

func TestStackChainOfThree(t *testing.T) {
	d := build(
		mosg("M1", 1, 2, 5, 1e-6, 1e-6),
		mosg("M2", 6, 2, 5, 1e-6, 1e-6), // d and s swapped
		mosg("M3", 6, 2, 3, 1e-6, 1e-6),
	)
	st := Run(d, Options{MergeSeriesMOS: true})
	if st.MergedStacks != 2 || len(d.Devices) != 1 {
		t.Fatalf("stats %+v, %d devices", st, len(d.Devices))
	}
	if dn, sn := pins(&d.Devices[0]); dn != 1 || sn != 3 || get(&d.Devices[0], "l") != 3e-6 {
		t.Errorf("d=%d s=%d l=%g", dn, sn, get(&d.Devices[0], "l"))
	}
}

func TestStackNotMerged(t *testing.T) {
	cases := map[string]*elab.Design{
		"different gate": build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 4, 3, 1e-6, 1e-6)),
		"different w":    build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 2e-6, 1e-6)),
		"port net":       build(mosg("M1", 1, 2, 0, 1e-6, 1e-6), mosg("M2", 0, 2, 3, 1e-6, 1e-6)),
		"third pin":      build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6), two("C1", ir.KindCap, 5, 3, "c", 1e-15)),
		"gate on net":    build(mosg("M1", 1, 5, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6)),
		"same ends":      build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 1, 1e-6, 1e-6)),
		"ring":           build(mosg("M1", 5, 2, 6, 1e-6, 1e-6), mosg("M2", 6, 2, 7, 1e-6, 1e-6), mosg("M3", 7, 2, 5, 1e-6, 1e-6)),
	}
	d := build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6))
	d.Devices[1].Parasitic = true
	cases["parasitic"] = d
	d = build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6))
	d.Devices[1].Params[0].Value = ir.Value{Raw: "lx"}
	cases["l not numeric"] = d
	d = build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6))
	normalize.Set(&d.Devices[1], "nf", 2)
	cases["nf on one device"] = d
	for name, d := range cases {
		n := len(d.Devices)
		if st := Run(d, Options{MergeSeriesMOS: true}); st.MergedStacks != 0 || len(d.Devices) != n {
			t.Errorf("%s: stats %+v", name, st)
		}
	}
}

// Two parallel stacks become one device after the second parallel pass,
// and fingers sharing a stack net merge before the stack.
func TestStackAndParallel(t *testing.T) {
	d := build(
		mosg("M1", 0, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6),
		mosg("M3", 0, 2, 6, 1e-6, 1e-6), mosg("M4", 6, 2, 3, 1e-6, 1e-6),
	)
	// n0 and n3 join two pins each but are ports: they end the stacks.
	d.Nets[3].Port = true
	st := Run(d, Options{MergeSeriesMOS: true, MergeParallelMOS: true})
	if st.MergedStacks != 2 || st.MergedMOS != 1 || len(d.Devices) != 1 {
		t.Fatalf("separate stack nets: stats %+v, %d devices", st, len(d.Devices))
	}
	if h := &d.Devices[0]; h.Merges != elab.MergedSeries|elab.MergedParallel {
		t.Errorf("merges %d", h.Merges)
	}
	if h := &d.Devices[0]; get(h, "w") != 2e-6 || get(h, "l") != 2e-6 || len(h.Origin) != 4 {
		t.Errorf("w %g l %g origins %d", get(h, "w"), get(h, "l"), len(h.Origin))
	}
	d = build(
		mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6),
		mosg("M3", 1, 2, 5, 1e-6, 1e-6), mosg("M4", 5, 2, 3, 1e-6, 1e-6),
	)
	st = Run(d, Options{MergeSeriesMOS: true, MergeParallelMOS: true})
	if st.MergedStacks != 1 || st.MergedMOS != 2 || len(d.Devices) != 1 {
		t.Fatalf("shared stack net: stats %+v, %d devices", st, len(d.Devices))
	}
	if h := &d.Devices[0]; get(h, "w") != 2e-6 || get(h, "l") != 2e-6 {
		t.Errorf("w %g l %g", get(h, "w"), get(h, "l"))
	}
}

// 3-terminal MOS have a placeholder bulk net each (REQ-PAR-034): they
// still form a stack, and the merge records a series merge.
func TestStackThreeTerminal(t *testing.T) {
	d := build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6))
	d.Nets[7].Placeholder, d.Nets[8].Placeholder = true, true
	d.Devices[0].Pins[3].Net, d.Devices[1].Pins[3].Net = 7, 8
	st := Run(d, Options{MergeSeriesMOS: true})
	if st.MergedStacks != 1 || len(d.Devices) != 1 || d.Devices[0].Merges != elab.MergedSeries {
		t.Fatalf("stats %+v, %d devices, merges %d", st, len(d.Devices), d.Devices[0].Merges)
	}
	// A real bulk net differs from a placeholder.
	d = build(mosg("M1", 1, 2, 5, 1e-6, 1e-6), mosg("M2", 5, 2, 3, 1e-6, 1e-6))
	d.Nets[7].Placeholder = true
	d.Devices[0].Pins[3].Net = 7
	if st := Run(d, Options{MergeSeriesMOS: true}); st.MergedStacks != 0 {
		t.Errorf("placeholder and real bulk merged: %+v", st)
	}
}
