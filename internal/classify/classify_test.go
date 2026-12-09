package classify

import (
	"testing"

	"github.com/florian-devin/nvn/internal/ir"
)

// Covers: REQ-PAR-032
func TestDefaultRules(t *testing.T) {
	cases := map[string]ir.DeviceKind{
		"sky130_fd_pr__nfet_01v8":          ir.KindNMOS,
		"sky130_fd_pr__pfet_g5v0d10v5":     ir.KindPMOS,
		"sky130_fd_pr__pfet_01v8_hvt":      ir.KindPMOS,
		"sky130_fd_pr__nfet_g5v0d10v5":     ir.KindNMOS,
		"sg13_lv_nmos":                     ir.KindNMOS,
		"sg13_hv_pmos":                     ir.KindPMOS,
		"nch":                              ir.KindNMOS,
		"nch_svt":                          ir.KindNMOS,
		"nch.3":                            ir.KindNMOS,
		"n":                                ir.KindNMOS,
		"NMOS":                             ir.KindNMOS,
		"nlvt":                             ir.KindNMOS,
		"pch_mac":                          ir.KindPMOS,
		"p18":                              ir.KindPMOS,
		"NUHVT":                            ir.KindNMOS,
		"PUHVT":                            ir.KindPMOS,
		"NULLMOS":                          ir.KindNMOS,
		"NLLMOS4":                          ir.KindNMOS,
		"PLLMOS4":                          ir.KindPMOS,
		"PULLMOS":                          ir.KindPMOS,
		"cmos090a_puhvt":                   ir.KindPMOS,
		"cmos090a_nuhvt":                   ir.KindNMOS,
		"NULLMOSPG":                        ir.KindNMOS,
		"NULLMOSPD":                        ir.KindNMOS,
		"PULLMOSPU":                        ir.KindPMOS,
		"nch18":                            ir.KindNMOS,
		"pmos1v8":                          ir.KindPMOS,
		"tsmc_nulvt":                       ir.KindNMOS,
		"nand2_x0":                         ir.KindNone,
		"nand3":                            ir.KindNone,
		"nbuf_x2":                          ir.KindNone,
		"pad_io":                           ir.KindNone,
		"pvt_corner":                       ir.KindNone,
		"pullup_cell":                      ir.KindNone,
		"nullcheck":                        ir.KindNone,
		"pmoscap":                          ir.KindNone,
		"cmos090a":                         ir.KindNone,
		"inv_nlvt_buf":                     ir.KindNone,
		"nlvt_inv":                         ir.KindNone,
		"INVX1_NLVT":                       ir.KindNone,
		"nch_nand2":                        ir.KindNone,
		"pmos_nor3x1":                      ir.KindNone,
		"xor2_nch":                         ir.KindNone,
		"xnor_puhvt":                       ir.KindNone,
		"mux4_nullmos":                     ir.KindNone,
		"dffr_nlvt":                        ir.KindNone,
		"nlvt_aoi21":                       ir.KindNone,
		"nch_orx2":                         ir.KindNone,
		"sky130_fd_pr__special_nfet_latch": ir.KindNMOS, // a PDK transistor: latch is not a gate word
		"nch_android":                      ir.KindNMOS, // "and" is a word, not a prefix of one
		"nmos_inverter":                    ir.KindNMOS, // idem for "inv"
		"nor2":                             ir.KindNone,
		"ndio":                             ir.KindNone,
		"pwell_tap":                        ir.KindNone,
		"inv_x1":                           ir.KindNone,
		"sky130_fd_pr__res_xhigh_po_0p69":  ir.KindNone,
		"sky130_fd_sc_hd__nand2_1":         ir.KindNone,
	}
	for name, want := range cases {
		got, _ := KindFromName(DefaultRules, name)
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestModelKind(t *testing.T) {
	cases := []struct {
		typ, tp string
		want    ir.DeviceKind
	}{
		{"NMOS", "", ir.KindNMOS}, {"pmos", "", ir.KindPMOS}, {"r", "", ir.KindRes},
		{"res", "", ir.KindRes}, {"C", "", ir.KindCap}, {"d", "", ir.KindDiode},
		{"npn", "", ir.KindBJT}, {"pnp", "", ir.KindBJT}, {"njf", "", ir.KindJFET},
		{"bsim4", "n", ir.KindNMOS}, {"psp103", "p", ir.KindPMOS}, {"bsim4", "", ir.KindMOS},
		{"sw", "", ir.KindOther},
	}
	for _, c := range cases {
		if got := ModelKind(c.typ, c.tp); got != c.want {
			t.Errorf("ModelKind(%s, %s) = %s, want %s", c.typ, c.tp, got, c.want)
		}
	}
}

// Covers: REQ-PAR-038
func TestUserRules(t *testing.T) {
	rules := append(UserRules([]string{"NMOS_cap*", "pullmos"}, []string{"my_n*"}, []string{"MYP_??"}), DefaultRules...)
	cases := map[string]ir.DeviceKind{
		"my_nfoo":      ir.KindNMOS, // declared
		"myp_ab":       ir.KindPMOS,
		"nmos_cap_big": ir.KindNone, // excluded, although the built-in rule matches
		"PULLMOS":      ir.KindNone, // excluded, case-insensitive, exact
		"pullmos4":     ir.KindPMOS, // the exclusion is on the whole name
		"nch":          ir.KindNMOS, // built-in rules still apply
	}
	for name, want := range cases {
		got, ok := KindFromName(rules, name)
		if got != want || ok != (want != ir.KindNone) {
			t.Errorf("%s: %q %v, want %q", name, got, ok, want)
		}
	}
	// The user's declarations come before the logic-gate exclusion.
	decl := append(UserRules(nil, []string{"inv_nlvt_buf"}, nil), DefaultRules...)
	if k, ok := KindFromName(decl, "inv_nlvt_buf"); k != ir.KindNMOS || !ok {
		t.Errorf("declared name: %q %v", k, ok)
	}
	if !ValidGlob("a*") || ValidGlob("[") || ValidGlob(" ") {
		t.Error("ValidGlob")
	}
}

// Covers: REQ-PAR-032
// A name with a logic-gate word that also looks like a transistor is
// ambiguous: Lookup gives the kind it would have, and the context decides.
func TestLookupAmbiguous(t *testing.T) {
	cases := []struct {
		name    string
		kind    ir.DeviceKind
		ok, amb bool
	}{
		{"inv_nlvt_buf", ir.KindNMOS, false, true},
		{"nch_nand2", ir.KindNMOS, false, true},
		{"xnor_puhvt", ir.KindPMOS, false, true},
		{"nch", ir.KindNMOS, true, false},
		{"nand2", ir.KindNone, false, false},
		// Variant letters are few, and ao/oa need a number: these words
		// are not gate words, so the names are plain transistors.
		{"nch_hv_oa", ir.KindNMOS, true, false},
		{"nch_ore", ir.KindNMOS, true, false},
		{"pch_ao", ir.KindPMOS, true, false},
		{"nch_invt", ir.KindNMOS, true, false},
		{"nch_bufe", ir.KindNMOS, true, false},
		// Real variants still are gate words.
		{"nch_ao21", ir.KindNMOS, false, true},
		{"dffrs_nlvt", ir.KindNMOS, false, true},
		{"invx_plvt", ir.KindPMOS, false, true},
	}
	for _, c := range cases {
		r := Lookup(DefaultRules, c.name)
		if r.Kind != c.kind || r.OK != c.ok || r.Ambiguous != c.amb {
			t.Errorf("%s: %+v, want kind %q ok %v ambiguous %v", c.name, r, c.kind, c.ok, c.amb)
		}
	}
	// A user exclusion is final, a user declaration wins over ambiguity.
	rules := append(UserRules([]string{"nch_nand2"}, []string{"inv_*"}, nil), DefaultRules...)
	if r := Lookup(rules, "nch_nand2"); r.OK || r.Ambiguous {
		t.Errorf("excluded: %+v", r)
	}
	if r := Lookup(rules, "inv_nlvt_buf"); !r.OK || r.Ambiguous || r.Kind != ir.KindNMOS {
		t.Errorf("declared: %+v", r)
	}
}
