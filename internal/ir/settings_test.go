package ir

import "testing"

func num(raw string, n float64) Value { return Value{Raw: raw, Num: n, IsNum: true} }

// Covers: REQ-PAR-061, REQ-PAR-062
//
// Settings are grouped without case, the last definition is effective, a
// -D override wins, and PAR-I-OVERRIDDEN leaves out repeated equal values,
// definitions that are not from a file and library-only parameters.
func TestSettings(t *testing.T) {
	loc := func(line int32) Loc { return Loc{File: 0, Line: line, Col: 1} }
	nl := &Netlist{
		OptionDefs: []OptionDef{
			{Name: "scale", Value: num("1e-6", 1e-6), Origin: "config", Loc: NoLoc},
			{Name: "reltol", Value: num("1e-3", 1e-3), Loc: loc(1)},
			{Name: "Method", Value: Value{Raw: "gear"}, Loc: loc(1)},
			{Name: "post", Flag: true, Loc: loc(2)},
			{Name: "RELTOL", Value: num("1e-4", 1e-4), Loc: loc(3)},
			{Name: "method", Value: Value{Raw: "'GEAR'"}, Loc: loc(3)},
			{Name: "scale", Value: num("1e-6", 1e-6), Loc: loc(4)},
		},
		Params: []ParamDef{
			{Name: "vdd", Default: num("0.8", 0.8), Loc: loc(5)},
			{Name: "dvth", Default: num("0.01", 0.01), Loc: Loc{File: 1, Line: 2}, Library: true, Section: "tt"},
			{Name: "dvth", Default: num("0.02", 0.02), Loc: Loc{File: 1, Line: 9}, Library: true, Section: "ff"},
			{Name: "w", Default: num("1u", 1e-6), Loc: loc(6)},
		},
		Defines: []ParamDef{{Name: "W", Default: num("2u", 2e-6), Loc: NoLoc, Origin: "define"}},
	}
	opts := nl.OptionSettings()
	if len(opts) != 4 || opts[0].Key != "method" || opts[1].Key != "post" || opts[2].Key != "reltol" || opts[3].Key != "scale" {
		t.Fatalf("options %+v", opts)
	}
	if r := opts[2]; r.Def.Name != "RELTOL" || r.Def.Value.Num != 1e-4 || len(r.Overridden) != 1 {
		t.Errorf("reltol %+v", r)
	}
	params := nl.ParamSettings()
	if len(params) != 3 || params[2].Key != "w" || params[2].Def.Origin != "define" || len(params[2].Overridden) != 1 {
		t.Fatalf("params %+v", params)
	}
	var ds Diags
	nl.OverriddenDiags(&ds)
	if len(ds.List) != 1 || ds.List[0].Code != "PAR-I-OVERRIDDEN" || ds.List[0].Loc.Line != 3 || len(ds.List[0].Related) != 1 {
		t.Fatalf("diagnostics %+v", ds.List)
	}
}

// Covers: REQ-PAR-063
//
// Every xa_cmd is a setting of its own, in reading order.
func TestCumulativeOption(t *testing.T) {
	nl := &Netlist{OptionDefs: []OptionDef{
		{Name: "xa_cmd", Value: Value{Raw: `"set_dc_option -method spice"`}, Loc: Loc{Line: 1}},
		{Name: "post", Flag: true, Loc: Loc{Line: 2}},
		{Name: "XA_CMD", Value: Value{Raw: `"set_multi_core -core 2"`}, Loc: Loc{Line: 3}},
		{Name: "xa_cmd", Value: Value{Raw: `"set_dc_option -method spice"`}, Loc: Loc{Line: 4}},
	}}
	opts := nl.OptionSettings()
	if len(opts) != 4 || opts[0].Key != "post" || nl.CountSettings().Options != 4 {
		t.Fatalf("options %+v", opts)
	}
	for i, line := range []int32{1, 3, 4} {
		if o := opts[i+1]; o.Key != "xa_cmd" || o.Def.Loc.Line != line || len(o.Overridden) != 0 {
			t.Errorf("xa_cmd %d: %+v", i, o)
		}
	}
	var ds Diags
	nl.OverriddenDiags(&ds)
	if len(ds.List) != 0 {
		t.Errorf("diagnostics %+v", ds.List)
	}
}
