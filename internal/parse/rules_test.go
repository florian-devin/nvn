package parse

import (
	"path/filepath"
	"testing"

	"github.com/florian-devin/nvn/internal/ir"
)

// loadCase loads a golden case.
func loadCase(t *testing.T, name string) *ir.Netlist {
	t.Helper()
	dir, _ := filepath.Abs(filepath.Join("../../testdata/parse", name))
	return Load(caseOptions(t, dir, filepath.Base(filepath.Dir(dir))))
}

func elem(t *testing.T, s *ir.Subckt, name string) ir.Element {
	t.Helper()
	for _, e := range s.Elements {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no element %s in %q", name, s.Name)
	return ir.Element{}
}

func codes(nl *ir.Netlist) map[string]int {
	c := map[string]int{}
	for _, d := range nl.Diags {
		c[d.Code]++
	}
	return c
}

// The golden cases check whole netlists; these assertions state the rule
// each one is about.

// Covers: REQ-PAR-010
func TestTitleRule(t *testing.T) {
	if nl := loadCase(t, "spice/title-auto"); codes(nl)["LEX-I-TITLE"] != 1 {
		t.Error("title-auto: no title")
	}
	if nl := loadCase(t, "spice/title-element"); len(nl.Top.Elements) != 2 || codes(nl)["LEX-I-TITLE"] != 0 {
		t.Error("title-element: first element taken as title")
	}
	if nl := loadCase(t, "spice/title-never"); len(nl.Top.Elements) != 2 {
		t.Error("title-never: first line not parsed")
	}
}

// Covers: REQ-PAR-030, REQ-PAR-034
func TestNodesAndMaster(t *testing.T) {
	nl := loadCase(t, "spice/elements")
	if e := elem(t, nl.Top, "M1"); len(e.Nodes) != 3 || e.Master != "nch" || e.Kind != ir.KindNMOS {
		t.Errorf("3-terminal MOS: %+v", e)
	}
	if e := elem(t, nl.Top, "Q2"); len(e.Nodes) != 4 || e.Master != "qn" {
		t.Errorf("Q with area: %+v", e)
	}
	cdl := loadCase(t, "cdl/slash-instances")
	if e := elem(t, cdl.Top, "XI0"); e.Master != "inv" || len(e.Nodes) != 2 {
		t.Errorf("CDL / form: %+v", e)
	}
}

// Covers: REQ-PAR-031
func TestValueOrModel(t *testing.T) {
	nl := loadCase(t, "spice/rc-value-vs-model")
	want := map[string]struct {
		master string
		value  bool
	}{
		"R1": {"", true}, "R2": {"rpoly", false}, "R3": {"", true}, "R4": {"rhigh", false},
		"R5": {"", true}, "C1": {"cmim", true}, "C2": {"", true}, "L1": {"", true},
	}
	for name, w := range want {
		e := elem(t, nl.Top, name)
		if e.Master != w.master || (e.Value != nil) != w.value {
			t.Errorf("%s: master %q value %v", name, e.Master, e.Value)
		}
	}
	c := codes(nl)
	if c["PAR-W-AMBIGUOUS-VALUE"] != 1 || c["PAR-W-DUPLICATE-VALUE"] != 1 {
		t.Errorf("diagnostics %v", c)
	}
}

// Covers: REQ-PAR-033, REQ-PAR-036
func TestBlackBoxes(t *testing.T) {
	nl := loadCase(t, "spice/blackboxes")
	want := map[string]ir.DeviceKind{
		"X0": ir.KindNMOS, "X1": ir.KindNMOS, "X2": ir.KindBlackBox, "X3": ir.KindBlackBox,
		"X4": ir.KindBlackBox, "M5": ir.KindNMOS, "M6": ir.KindMOS,
	}
	for name, k := range want {
		if e := elem(t, nl.Top, name); e.Kind != k {
			t.Errorf("%s: %s, want %s", name, e.Kind, k)
		}
	}
	c := codes(nl)
	if c["PAR-W-UNDEFINED-SUBCKT"] != 1 || c["PAR-I-EMPTY-SUBCKT"] != 2 || c["PAR-W-UNKNOWN-POLARITY"] != 1 || c["PAR-W-PORT-COUNT"] != 1 {
		t.Errorf("diagnostics %v", c)
	}
}

// Covers: REQ-PAR-021, REQ-PAR-024
func TestScale(t *testing.T) {
	if c := codes(loadCase(t, "spice/geometry-scale")); c["VAL-W-SUSPICIOUS-GEOMETRY"] != 1 {
		t.Errorf("no geometry warning: %v", c)
	}
	nl := loadCase(t, "hspice/option-scale")
	if v := nl.Options["scale"]; !v.IsNum || v.Num != 1e-6 || codes(nl)["VAL-W-SUSPICIOUS-GEOMETRY"] != 0 {
		t.Errorf("scale option: %+v %v", v, codes(nl))
	}
}

// Covers: REQ-INC-001, REQ-INC-007
func TestIncludesAndModelLibraries(t *testing.T) {
	nl := loadCase(t, "spice/include-basic")
	if len(nl.Subckts["wrap"].Elements) != 1 {
		t.Error("include inside a subcircuit body not read into it")
	}
	lib := loadCase(t, "hspice/lib-sections")
	if lib.Files[1].Mode != ir.ReadDeclarations || lib.Subckts["nch_mac"].Body != ir.BodyDeclarations ||
		len(lib.Subckts["nch_mac"].Elements) != 0 || lib.Models["ffonly"] != nil || lib.Models["pch"] == nil {
		t.Errorf("library section: mode %s", lib.Files[1].Mode)
	}
}

// Covers: REQ-IN-005
func TestDuplicateSubckt(t *testing.T) {
	nl := loadCase(t, "spice/duplicate-subckt")
	if codes(nl)["PAR-W-DUP-SUBCKT"] != 1 || nl.Subckts["b"].Elements[0].Value.Num != 2000 {
		t.Error("last definition not used")
	}
	if nl := loadCase(t, "spice/duplicate-first"); nl.Subckts["b"].Elements[0].Value.Num != 1000 {
		t.Error("first definition not used")
	}
}

// Review fixes of PR 3.
func TestReviewRegressions(t *testing.T) {
	// A file included and also given as an entry file: both parses are
	// fixed up (TestEveryObjectHasALocation checks every location).
	nl := loadCase(t, "spice/include-and-entry")
	for _, e := range nl.Subckts["inv"].Elements {
		if !e.Loc.Valid() {
			t.Errorf("include-and-entry: %s at %v", e.Name, e.Loc)
		}
	}
	// include_once = false: each copy is resolved independently.
	nl = loadCase(t, "spice/include-twice")
	for _, s := range []string{"a", "b"} {
		els := nl.Subckts[s].Elements
		if len(els) != 3 || els[0].Value == nil || els[0].Value.Num != 2000 ||
			els[1].Value.Num != 3000 || len(els[1].Params) != 0 || !els[2].Value.IsNum {
			t.Errorf("include-twice %s: %+v", s, els)
		}
	}
	if c := codes(nl); c["PAR-W-DUPLICATE-VALUE"] != 2 {
		t.Errorf("include-twice: %v", c)
	}
	// Eldo '!=' is an operator.
	nl = loadCase(t, "eldo/if-not-equal")
	if len(nl.Top.Elements) != 1 || nl.Top.Elements[0].Name != "R2" || len(codes(nl)) != 0 {
		t.Errorf("if-not-equal: %+v %v", nl.Top.Elements, codes(nl))
	}
	// A bare name as parameter value is a string.
	nl = loadCase(t, "spice/param-string")
	if len(nl.Diags) != 0 || nl.Top.Elements[0].Value.Num != 900 {
		t.Errorf("param-string: %v", codes(nl))
	}
	// Diagnostics carry the side.
	nl = loadCase(t, "spice/include-missing")
	for _, d := range nl.Diags {
		if d.Side != ir.SideA {
			t.Errorf("diagnostic without side: %+v", d)
		}
	}
}
