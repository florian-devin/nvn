package parse

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// loadText loads a netlist written to a temporary file, with workers
// workers and the options set by opt.
func loadText(t *testing.T, text string, workers int, opt func(o *Options)) *ir.Netlist {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.sp")
	writeFile(t, path, []byte(text))
	o := DefaultOptions()
	o.Entries, o.Pool = []string{path}, parallel.New(workers)
	if opt != nil {
		opt(&o)
	}
	return Load(o)
}

// transistors writes n MOS instances of certain names without definition.
func transistors(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "XN%d y a vss vss nch_lvt\nXP%d y a vdd vdd pch_lvt\n", i, i)
	}
	return b.String()
}

// Covers: REQ-PAR-032
// An ambiguous name without definition is a transistor in a netlist made
// mostly of transistors, and a black box in a netlist of cells; both
// decisions are reported once per name.
func TestAmbiguousNameVote(t *testing.T) {
	text := transistors(5) + "XA1 y a vss vss nch_or_mac\nXA2 y b vss vss nch_or_mac\n"
	nl := loadText(t, text, 1, nil)
	if e := elem(t, nl.Top, "XA1"); e.Kind != ir.KindNMOS {
		t.Errorf("transistor-level: XA1 is %s, want nmos", e.Kind)
	}
	if c := codes(nl)["PAR-W-AMBIGUOUS-NAME"]; c != 1 {
		t.Errorf("transistor-level: %d PAR-W-AMBIGUOUS-NAME, want 1", c)
	}

	// Cells without definition: the ambiguous name is a cell too.
	cells := "XC1 a y vdd vss INVX1\nXC2 a b y vdd vss NAND2X1\nXC3 a b y vdd vss NOR2X1\nXC4 a y vdd vss INVX1_NLVT\n"
	nl = loadText(t, cells, 1, nil)
	if e := elem(t, nl.Top, "XC4"); e.Kind != ir.KindBlackBox {
		t.Errorf("cell-level: XC4 is %s, want blackbox", e.Kind)
	}
	if c := codes(nl)["PAR-W-AMBIGUOUS-NAME"]; c != 1 {
		t.Errorf("cell-level: %d PAR-W-AMBIGUOUS-NAME, want 1", c)
	}

	// A transistor has 3 to 6 nodes.
	nl = loadText(t, transistors(5)+"XA1 a b c d e f g nch_or_mac\n", 1, nil)
	if e := elem(t, nl.Top, "XA1"); e.Kind != ir.KindBlackBox {
		t.Errorf("7 nodes: XA1 is %s, want blackbox", e.Kind)
	}

	// The user lists decide without a vote or a warning.
	nl = loadText(t, cells, 1, func(o *Options) { o.NMOSCells = []string{"invx1_nlvt"} })
	if e := elem(t, nl.Top, "XC4"); e.Kind != ir.KindNMOS || codes(nl)["PAR-W-AMBIGUOUS-NAME"] != 0 {
		t.Errorf("nmos_cells: XC4 is %s, %v", e.Kind, codes(nl))
	}
	nl = loadText(t, text, 1, func(o *Options) { o.NotMOSCells = []string{"nch_or_*"} })
	if e := elem(t, nl.Top, "XA1"); e.Kind != ir.KindBlackBox || codes(nl)["PAR-W-AMBIGUOUS-NAME"] != 0 {
		t.Errorf("not_mos_cells: XA1 is %s, %v", e.Kind, codes(nl))
	}
}

// Covers: REQ-PAR-032
// The vote counts the devices of the design once per instance: an
// included library of transistor-level cells that the design does not
// use does not make a cell-level design look transistor-level, and a
// transistor-level cell instantiated many times counts many times.
func TestAmbiguousNameVotePerInstance(t *testing.T) {
	var lib strings.Builder
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&lib, ".subckt LIBCELL%d a y vdd vss\nMN y a vss vss nch_lvt\nMP y a vdd vdd pch_lvt\n.ends\n", i)
	}
	top := "XC1 a b y vdd vss NAND2X1\nXC2 a b y vdd vss NOR2X1\nXC3 a y vdd vss INVX1_NLVT\n"
	nl := loadText(t, lib.String()+top, 1, nil)
	if e := elem(t, nl.Top, "XC3"); e.Kind != ir.KindBlackBox {
		t.Errorf("unused library: XC3 is %s, want blackbox", e.Kind)
	}
	if got := nl.AmbiguousNames["invx1_nlvt"]; got.MOS || got.Kind != ir.KindNMOS {
		t.Errorf("recorded decision %+v", got)
	}

	// One two-transistor cell, instantiated 10 times, against 15 other
	// cells and 3 ambiguous instances: 20 transistors out of 38.
	cell := ".subckt TINV a y vdd vss\nMN y a vss vss nch_lvt\nMP y a vdd vdd pch_lvt\n.ends\n"
	var b strings.Builder
	b.WriteString(cell)
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&b, "XT%d a y vdd vss TINV\n", i)
	}
	for i := 0; i < 15; i++ {
		fmt.Fprintf(&b, "XO%d a b y vdd vss NAND2X1\n", i)
	}
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&b, "XA%d y a vss vss nch_or_mac\n", i)
	}
	nl = loadText(t, b.String(), 1, nil)
	if e := elem(t, nl.Top, "XA0"); e.Kind != ir.KindNMOS {
		t.Errorf("per instance: XA0 is %s, want nmos", e.Kind)
	}

	// Without top-level elements, the design is the largest cell that no
	// other instantiates.
	nl = loadText(t, lib.String()+".subckt TOP a b y vdd vss\n"+top+".ends\n", 1, nil)
	if got := nl.AmbiguousNames["invx1_nlvt"]; got.MOS {
		t.Errorf("no top level: %+v, want a cell", got)
	}
}

// Covers: REQ-PAR-032
// A defined cell is flattened whatever its name says: its content tells
// what it is. An M element is a MOS by its prefix, so an ambiguous model
// name still gives its polarity.
func TestAmbiguousDefinedAndM(t *testing.T) {
	text := ".subckt inv_nmos11 d g s b\nM1 d g s b nmos_vtg w=1u l=50n\n.ends\n" +
		"X1 y a vss vss inv_nmos11\nM2 y a vdd vdd inv_plvt w=1u l=50n\n"
	nl := loadText(t, text, 1, nil)
	if e := elem(t, nl.Top, "X1"); e.Kind != ir.KindInstance {
		t.Errorf("defined: X1 is %s, want instance", e.Kind)
	}
	if e := elem(t, nl.Top, "M2"); e.Kind != ir.KindPMOS {
		t.Errorf("M element: M2 is %s, want pmos", e.Kind)
	}
	if c := codes(nl)["PAR-W-AMBIGUOUS-NAME"]; c != 0 {
		t.Errorf("%d PAR-W-AMBIGUOUS-NAME, want 0", c)
	}
}

// Covers: REQ-PAR-032, REQ-GEN-038
// The vote counts elements in parallel shards: the kinds and diagnostics
// do not depend on the number of workers.
func TestAmbiguousNameWorkers(t *testing.T) {
	var b strings.Builder
	b.WriteString(transistors(5000))
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "XA%d y a vss vss nch_or_mac\nXB%d y a vss vss inv_nlvt_x%d\n", i, i, i%7)
	}
	text := b.String()
	summary := func(nl *ir.Netlist) ([]ir.DeviceKind, []string) {
		var kinds []ir.DeviceKind
		for _, e := range nl.Top.Elements {
			kinds = append(kinds, e.Kind)
		}
		var diags []string
		for _, d := range nl.Diags {
			diags = append(diags, d.Code+" "+d.Message)
		}
		return kinds, diags
	}
	k1, d1 := summary(loadText(t, text, 1, nil))
	k4, d4 := summary(loadText(t, text, 4, nil))
	if !reflect.DeepEqual(k1, k4) || !reflect.DeepEqual(d1, d4) {
		t.Error("results depend on the number of workers")
	}
	amb := 0
	for _, d := range d1 {
		if strings.HasPrefix(d, "PAR-W-AMBIGUOUS-NAME ") {
			amb++
		}
	}
	if amb != 8 {
		t.Errorf("%d PAR-W-AMBIGUOUS-NAME, want 8 (one per name)", amb)
	}
	for i, k := range k1[len(k1)-6000:] {
		if k != ir.KindNMOS {
			t.Fatalf("ambiguous element %d is %s, want nmos", i, k)
		}
	}
}
