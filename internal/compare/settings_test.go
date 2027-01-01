package compare_test

import (
	"strings"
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

// Covers: REQ-CMP-104
//
// The commands of a cumulative option are compared one by one, in order.
func TestSettingsCumulative(t *testing.T) {
	deck := func(cmds ...string) string {
		s := "* deck\n"
		for _, c := range cmds {
			s += ".option xa_cmd=\"" + c + "\"\n"
		}
		return s + settingsCircuit
	}
	check := func(a, b string, want ...string) {
		t.Helper()
		r := run(t, a, b, 1)
		var got []string
		for _, s := range r.Settings {
			line := s.Status
			if s.ValueA != nil {
				line += " " + s.ValueA.Raw
			}
			if s.ValueB != nil {
				line += " " + s.ValueB.Raw
			}
			got = append(got, strings.ReplaceAll(line, "\"", ""))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	// The last command is equal: the difference is in an earlier one.
	check(deck("dc spice", "core 2", "speed 0 0.25"), deck("dc spice", "core 4", "mode 3", "speed 0  0.25"),
		"identical dc spice dc spice", "mismatch core 2 core 4", "b-only mode 3", "identical speed 0 0.25 speed 0  0.25")
	// Order counts, and words are kept apart.
	check(deck("dc 1", "core 2"), deck("core 2", "dc 1"), "a-only dc 1", "identical core 2 core 2", "b-only dc 1")
	check(deck("speed 0 0.25"), deck("speed 00.25"), "mismatch speed 0 0.25 speed 00.25")
	check(deck("dc 1"), deck("core 2"), "a-only dc 1", "b-only core 2")
	check(deck(), deck("dc 1", "core 2"), "b-only dc 1", "b-only core 2")
	check(deck("dc 1", "core 2"), deck(), "a-only dc 1", "a-only core 2")
}
