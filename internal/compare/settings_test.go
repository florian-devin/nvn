package compare_test

import (
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
)

func settingRows(r *compare.Result) map[string]compare.SettingRow {
	out := map[string]compare.SettingRow{}
	for _, s := range r.Settings {
		name := s.NameA
		if name == "" {
			name = s.NameB
		}
		out[s.Kind+" "+name] = s
	}
	return out
}

const settingsCircuit = ".subckt top a b\nR1 a b 1k\n.ends\n"

// Covers: REQ-CMP-100, REQ-CMP-101, REQ-CMP-102
func TestSettingsRows(t *testing.T) {
	a := "* a\n.option reltol=1e-3 post=1 method=gear dcon=0 runlvl=5 probe\n.temp 27\n.param vdd=0.8 w=1u\n" + settingsCircuit
	b := "* b\n.option RELTOL=1.004e-3 post method=GEAR dcon accurate\n.temp 27\n.param vdd=0.9 W=1u\n" + settingsCircuit
	r := run(t, a, b, 1, "tolerance=0.5%", "ignore_options=prob*")
	rows := settingRows(r)
	want := map[string]string{
		"option reltol":   "identical", // within tolerance, names without case
		"option post":     "identical", // post=1 and a flag
		"option method":   "identical", // text without case in the SPICE family
		"option dcon":     "mismatch",  // dcon=0 is not a flag
		"option runlvl":   "a-only",
		"option accurate": "b-only",
		"option probe":    "a-only",
		"option temp":     "identical",
		"param vdd":       "mismatch",
		"param w":         "identical",
	}
	for k, st := range want {
		if rows[k].Status != st {
			t.Errorf("%s: status %q, want %q (%+v)", k, rows[k].Status, st, rows[k])
		}
	}
	if !rows["option probe"].Ignored || rows["option runlvl"].Ignored {
		t.Error("ignore_options")
	}
	if d := rows["param vdd"].Delta; d == nil || *d < 0.12 || *d > 0.13 {
		t.Errorf("vdd delta %v", d)
	}
	s := r.Summary.Settings
	if !s.Compared || s.Differences != 4 || s.Options != 3 || s.Params != 1 || s.Ignored != 1 {
		t.Errorf("summary %+v", s)
	}
	if r.Summary.Differences != 0 || r.Summary.Topology != "matches" {
		t.Errorf("settings changed the device verdict: %+v", r.Summary)
	}
	// Rows: options first, by A key, then B-only rows.
	if r.Settings[0].Kind != "option" || r.Settings[len(r.Settings)-1].Kind != "param" {
		t.Error("row order")
	}
	for i, row := range r.Settings {
		if row.ID != i {
			t.Errorf("row %d has id %d", i, row.ID)
		}
	}

	// option_map pairs names; compare_settings = false turns rows off.
	r = run(t, a, b, 1, "option_map=runlvl=accurate")
	if st := settingRows(r)["option runlvl"]; st.NameB != "accurate" || st.Status != "mismatch" {
		t.Errorf("option_map: %+v", st)
	}
	r = run(t, a, b, 1, "compare_settings=false")
	if len(r.Settings) != 0 || r.Summary.Settings.Compared || r.Summary.Settings.Reason == "" {
		t.Errorf("compare_settings=false: %+v", r.Summary.Settings)
	}
}

// Covers: REQ-CMP-101
//
// Spectre text values keep their case; option names never do.
func TestSettingsSpectreCase(t *testing.T) {
	sp := func(v string) string {
		return "simulator lang=spectre\nopts options Method=" + v + "\nsubckt top a b\nR1 (a b) resistor r=1k\nends top\n"
	}
	r := run(t, sp("gear"), sp("GEAR"), 1)
	if st := settingRows(r)["option Method"]; st.Status != "mismatch" {
		t.Errorf("Spectre text case: %+v", st)
	}
	r = run(t, sp("gear"), "* b\n.option method=GEAR\n"+settingsCircuit, 1)
	if st := settingRows(r)["option Method"]; st.Status != "identical" {
		t.Errorf("Spectre vs SPICE: %+v", st)
	}
}
