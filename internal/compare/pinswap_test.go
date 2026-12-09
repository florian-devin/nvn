package compare_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// runPinSwap compares a and b with the pin_swap items given to both sides.
func runPinSwap(t *testing.T, a, b string, items ...string) *compare.Result {
	t.Helper()
	o := compare.Defaults()
	if err := o.ApplyPreset(compare.DefaultPreset); err != nil {
		t.Fatal(err)
	}
	po := parse.DefaultOptions()
	if err := po.SetList("pin_swap", items); err != nil {
		t.Fatal(err)
	}
	na := load(t, "a.cir", a, ir.SideA, 1)
	nb := load(t, "b.cir", b, ir.SideB, 1)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1), ParseA: &po, ParseB: &po})
	if c.Fatal {
		t.Fatalf("comparison failed: %v", c.Diags.List)
	}
	return c.Classify("test")
}

// Covers: REQ-PAR-037
// A black-box cell whose drain and source (pins 1 and 3) are swapped on
// one side is a connectivity difference, unless pin_swap declares them
// permutable.
func TestPinSwapBlackBox(t *testing.T) {
	a := ".subckt top vdd g n vdds sub\nXMM3 vdd g n vdds sub MYCELL\n.ends\n"
	b := ".subckt top vdd g n vdds sub\nXMM3 n g vdd vdds sub MYCELL\n.ends\n"
	if r := run(t, a, b, 1); statuses(r)["conn"] != 1 {
		t.Fatalf("without pin_swap: %v", differences(r))
	}
	if r := runPinSwap(t, a, b, "MYCELL:1/3"); len(differences(r)) > 0 || r.Summary.Topology != "matches" {
		t.Errorf("with pin_swap: %v", differences(r))
	}
	// Other pins stay distinct: swapping 1 and 2 is still a difference.
	if r := runPinSwap(t, a, b, "MYCELL:1/2"); statuses(r)["conn"] != 1 {
		t.Errorf("pin_swap on other pins: %v", differences(r))
	}
	// A rule for another cell does not apply.
	if r := runPinSwap(t, a, b, "OTHER:1/3"); statuses(r)["conn"] != 1 {
		t.Errorf("pin_swap on another cell: %v", differences(r))
	}
}

// Covers: REQ-PAR-038
func TestUserMOSNames(t *testing.T) {
	wrapper := ".subckt nch_mac d g s b\nM1 d g s b nch w=1u l=100n\n.ends\n"
	a := header + wrapper + ".subckt top in out vss\nX1 out in vss vss nch_mac\nX2 out in vss vss FOOCELL\n.ends\n"
	kinds := func(items map[string][]string) map[string]ir.DeviceKind {
		o := compare.Defaults()
		po := parse.DefaultOptions()
		for k, v := range items {
			if err := po.SetList(k, v); err != nil {
				t.Fatal(err)
			}
		}
		loadWith := func(side ir.Side) *ir.Netlist {
			p := filepath.Join(t.TempDir(), "a.cir")
			if err := os.WriteFile(p, []byte(a), 0o644); err != nil {
				t.Fatal(err)
			}
			o := po
			o.Side, o.Entries, o.Pool = side, []string{p}, parallel.New(1)
			return parse.Load(o)
		}
		na, nb := loadWith(ir.SideA), loadWith(ir.SideB)
		c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1), ParseA: &po, ParseB: &po})
		out := map[string]ir.DeviceKind{}
		for _, d := range c.Classify("t").Devices {
			out[d.A.Path] = d.A.Kind
		}
		return out
	}
	if k := kinds(nil); k["X1"] != ir.KindNMOS || k["X2"] != ir.KindBlackBox {
		t.Errorf("default: %v", k)
	}
	if k := kinds(map[string][]string{"nmos_cells": {"foo*"}}); k["X2"] != ir.KindNMOS {
		t.Errorf("nmos_cells: %v", k)
	}
	if k := kinds(map[string][]string{"pmos_cells": {"FOOCELL"}}); k["X2"] != ir.KindPMOS {
		t.Errorf("pmos_cells: %v", k)
	}
	// Excluded from the MOS: the wrapper is flattened like any cell.
	if k := kinds(map[string][]string{"not_mos_cells": {"nch_mac"}}); k["X1"] != "" || k["X1.M1"] != ir.KindNMOS {
		t.Errorf("not_mos_cells: %v", k)
	}
}

// Covers: REQ-PAR-037
// pin_swap set on one side only applies to both: the devices still pair
// up and the swap is not a difference.
func TestPinSwapOneSide(t *testing.T) {
	a := ".subckt top vdd g n vdds sub\nXMM3 vdd g n vdds sub MYCELL\n.ends\n"
	b := ".subckt top vdd g n vdds sub\nXMM3 n g vdd vdds sub MYCELL\n.ends\n"
	o := compare.Defaults()
	if err := o.ApplyPreset(compare.DefaultPreset); err != nil {
		t.Fatal(err)
	}
	pa, pb := parse.DefaultOptions(), parse.DefaultOptions()
	if err := pa.SetList("pin_swap", []string{"MYCELL:1/3"}); err != nil {
		t.Fatal(err)
	}
	na := load(t, "a.cir", a, ir.SideA, 1)
	nb := load(t, "b.cir", b, ir.SideB, 1)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1), ParseA: &pa, ParseB: &pb})
	if c.Fatal {
		t.Fatalf("comparison failed: %v", c.Diags.List)
	}
	if r := c.Classify("test"); len(differences(r)) > 0 || r.Summary.Topology != "matches" {
		t.Errorf("pin_swap on A only: %v", differences(r))
	}
}

// Covers: REQ-PAR-037
// A rule that names a cell but finds fewer than two of its pins does
// nothing, and says so once per rule and cell.
func TestPinSwapUnusedWarning(t *testing.T) {
	a := ".subckt top vdd g n vdds sub\nXMM3 vdd g n vdds sub MYCELL\nXMM4 vdd g n vdds sub MYCELL\n.ends\n"
	o := compare.Defaults()
	po := parse.DefaultOptions()
	if err := po.SetList("pin_swap", []string{"MYCELL:d/s", "MYCELL:1/3"}); err != nil {
		t.Fatal(err)
	}
	na := load(t, "a.cir", a, ir.SideA, 1)
	nb := load(t, "b.cir", a, ir.SideB, 1)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1), ParseA: &po, ParseB: &po})
	n := 0
	for _, d := range c.A.Design.Diags.List {
		if d.Code == "ELAB-W-PIN-SWAP" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d ELAB-W-PIN-SWAP, want 1 (rule d/s on an undefined cell)", n)
	}
}

// Covers: REQ-PAR-037
// Both sides use the union of the items, but only the side that declared
// an item that does nothing reports it.
func TestPinSwapUnusedOwnSide(t *testing.T) {
	a := ".subckt top vdd g n vdds sub\nXMM3 vdd g n vdds sub MYCELL\n.ends\n"
	o := compare.Defaults()
	pa, pb := parse.DefaultOptions(), parse.DefaultOptions()
	if err := pb.SetList("pin_swap", []string{"MYCELL:d/s"}); err != nil {
		t.Fatal(err)
	}
	na := load(t, "a.cir", a, ir.SideA, 1)
	nb := load(t, "b.cir", a, ir.SideB, 1)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(1), ParseA: &pa, ParseB: &pb})
	count := func(d *ir.Diags) int {
		n := 0
		for _, x := range d.List {
			if x.Code == "ELAB-W-PIN-SWAP" {
				n++
			}
		}
		return n
	}
	if na, nb := count(&c.A.Design.Diags), count(&c.B.Design.Diags); na != 0 || nb != 1 {
		t.Errorf("ELAB-W-PIN-SWAP on A %d, on B %d; want 0 and 1", na, nb)
	}
}

// Covers: REQ-PAR-032
// Each side decides an ambiguous name by its own devices; when one side
// reads it as a transistor and the other as a cell, both read it as the
// transistor, so that the devices still pair up.
func TestAmbiguousNameAgree(t *testing.T) {
	a := ".subckt top a b y vdd vss\nXC1 a b y vdd vss NAND2X1\nXC2 a b y vdd vss NOR2X1\nXA1 y a vss vss nch_or_mac\n.ends\n"
	b := ".subckt top a b y vdd vss\nXN1 y a vss vss nch_lvt\nXN2 y b vss vss nch_lvt\nXN3 y a vdd vdd pch_lvt\nXA1 y a vss vss nch_or_mac\n.ends\n"
	na := load(t, "a.cir", a, ir.SideA, 1)
	nb := load(t, "b.cir", b, ir.SideB, 1)
	if na.AmbiguousNames["nch_or_mac"].MOS || !nb.AmbiguousNames["nch_or_mac"].MOS {
		t.Fatalf("parsing: A %+v, B %+v; want a cell on A, a transistor on B", na.AmbiguousNames, nb.AmbiguousNames)
	}
	po := parse.DefaultOptions()
	c := compare.Run(na, nb, compare.Defaults(), compare.Env{Pool: parallel.New(1), ParseA: &po, ParseB: &po})
	if c.Fatal {
		t.Fatalf("comparison failed: %v", c.Diags.List)
	}
	for _, d := range []*elab.Design{c.A.Design, c.B.Design} {
		for _, dev := range d.Devices {
			if dev.Model == "nch_or_mac" && dev.Kind != ir.KindNMOS {
				t.Errorf("side %v: %s is %s, want nmos", d.Side, dev.Path, dev.Kind)
			}
		}
	}
	n := 0
	for _, d := range c.Diags.List {
		if d.Code == "CMP-W-AMBIGUOUS-NAME" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d CMP-W-AMBIGUOUS-NAME, want 1", n)
	}
}
