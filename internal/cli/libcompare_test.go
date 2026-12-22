package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// libCase runs nvn compare on a library golden case with extra options.
func libCase(t *testing.T, name string, extra ...string) (int, string, string) {
	t.Helper()
	dir, _ := filepath.Abs(filepath.Join(compareCases, name))
	args := append([]string{"compare", "-j", "2"}, extra...)
	args = append(append(args, caseArgs(t, dir)...), filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	e, out, errb := env(args, nil)
	e.Cwd = t.TempDir()
	return Main(e), out.String(), errb.String()
}

// Library waiver targets: a section parameter with expected values, a
// card parameter of a bin in every section, a whole bin; stale and
// invalid waivers count again.
//
// Covers: REQ-CMP-070, REQ-CMP-089
func TestLibraryWaivers(t *testing.T) {
	tmp := t.TempDir()
	all := `version = 1
[[waiver]]
id = "w-0001"
target = { kind = "param", section = "ff", name = "dvth_n" }
expect = { a = "-0.03", b = "-0.035" }
reason = "fast corner tightened"
[[waiver]]
id = "w-0002"
target = { kind = "model", name = "nch", range = { lmin = "20n", lmax = "1u", wmin = "100n", wmax = "10u" } }
param = "vth0"
reason = "follows dvth_n"
[[waiver]]
id = "w-0003"
target = { kind = "model", name = "NCH", range = { lmin = "1u", lmax = "20u", wmin = "0.1u", wmax = "10u" } }
reason = "follows dvth_n"
`
	path := writeFile(t, filepath.Join(tmp, "w.toml"), all)
	code, out, errb := libCase(t, "lib-corner-param", "--waivers", path)
	if code != ExitOK {
		t.Fatalf("all waived: exit %d\n%s%s", code, out, errb)
	}
	for _, s := range []string{"Libraries match · 0 differences", "w.toml: 3 applied, 0 unused, 0 stale, 0 invalid", "Sections     1 identical, 0 mismatch, 0 A only, 0 B only, 1 waived"} {
		if !strings.Contains(out, s) {
			t.Errorf("summary lacks %q:\n%s", s, out)
		}
	}
	for _, x := range []struct{ from, to, want string }{
		{`b = "-0.035"`, `b = "-0.04"`, "w-0001 stale: dvth_n changed: now -30m → -35m (expected -0.03 → -0.04)"},
		{`, wmax = "10u" } }` + "\nparam", ` } }` + "\nparam", "w-0002 stale: model nch (lmin=20n, lmax=1u, wmin=100n) not found"},
		{`section = "ff", name = "dvth_n"`, `section = "tt", name = "dvth_n"`, "w-0001 stale: dvth_n changed: now 0 → 0"},
	} {
		writeFile(t, path, strings.Replace(all, x.from, x.to, 1))
		code, out, _ := libCase(t, "lib-corner-param", "--waivers", path)
		if code != ExitDifferences || !strings.Contains(out, x.want) {
			t.Errorf("%s: exit %d\n%s", x.to, code, out)
		}
	}
	writeFile(t, path, all+"[[waiver]]\nid = \"w-0004\"\nquery = \"status:a-only\"\nreason = \"q\"\n")
	if _, out, _ := libCase(t, "lib-corner-param", "--waivers", path); !strings.Contains(out, "w-0004 invalid: queries on library rows are not supported yet") {
		t.Errorf("query waiver:\n%s", out)
	}
}

// --csv writes sections.csv, models.csv and model-params.csv in library
// mode; --report is refused until the library report exists.
//
// Covers: REQ-CLI-006
func TestLibraryCSV(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "csv")
	if code, _, errb := libCase(t, "lib-corner-param", "--no-summary", "--csv", dir); code != ExitDifferences {
		t.Fatalf("exit %d: %s", code, errb)
	}
	want := map[string][]string{
		"sections.csv": {"section_a,section_b,status,params_changed,models_a,models_b,differences", "tt,tt,identical,0,2,2,0", "ff,ff,mismatch,1,2,2,3"},
		"models.csv": {"section_a,section_b,kind,name_a,name_b,family,range_a,range_b,ordinal,status,underlying_status,type_a,type_b,structural,changed,delta_max,summary,waived,source_a,source_b",
			`ff,ff,model,nch.1,nch.1,nch,"L [20n, 1u) × W [100n, 10u)","L [20n, 1u) × W [100n, 10u)",1,mismatch,mismatch,nmos,nmos,false,vth0,`},
		"model-params.csv": {"section_a,section_b,kind,name_a,name_b,param,expr_a,value_a,expr_b,value_b,delta,equal,expr_changed,ignored",
			"ff,ff,param,dvth_n,dvth_n,dvth_n,,-0.03,,-0.035,",
			"ff,ff,model,nch.1,nch.1,vth0,(0.42+dvth_n),0.39,(0.42+dvth_n),0.385,"},
	}
	for name, lines := range want {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.HasPrefix(text, lines[0]+"\n") {
			t.Errorf("%s header:\n%s", name, text)
		}
		for _, l := range lines[1:] {
			if !strings.Contains(text, l) {
				t.Errorf("%s lacks %q:\n%s", name, l, text)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "devices.csv")); err == nil {
		t.Error("devices.csv written in library mode")
	}
	// The HTML report of a library comparison (step 5), filtered by a
	// query of the Models view.
	report := filepath.Join(dir, "r.html")
	if code, _, errb := libCase(t, "lib-corner-param", "--report", report, "--view", "kind:param"); code != 1 {
		t.Errorf("--report: exit %d: %s", code, errb)
	}
	if data, err := os.ReadFile(report); err != nil || !strings.Contains(string(data), "Section parameters changed") ||
		!strings.Contains(string(data), "kind:param") || strings.Contains(string(data), "http://") || strings.Contains(string(data), "https://") {
		t.Errorf("report: %v", err)
	}
	if code, _, errb := libCase(t, "lib-corner-param", "--report", report, "--view", "modle:x"); code != ExitUsage || !strings.Contains(errb, "--view") {
		t.Errorf("--view error: exit %d: %s", code, errb)
	}
	// --netlists forces the netlist comparison of the same inputs.
	if code, out, _ := libCase(t, "lib-corner-param", "--netlists", "--json", "-"); code == ExitUsage || strings.Contains(out, `"mode":"libraries"`) {
		t.Errorf("--netlists: exit %d, %.200s", code, out)
	}
	// --section is ignored, with a warning, in a netlist comparison.
	if _, out, _ := libCase(t, "lib-corner-param", "--netlists", "--section", "tt", "--json", "-"); !strings.Contains(out, `"code":"LIB-W-SECTION"`) {
		t.Errorf("--section with --netlists: no LIB-W-SECTION")
	}
}

// Library waivers: a param name in another case, an expect that holds in
// one section only (stale everywhere), and bin ranges written as on the
// card (scalm, the 1 m default bound).
//
// Covers: REQ-CMP-070
func TestLibraryWaiverMatching(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "w.toml")
	run := func(caseName, waivers string, extra ...string) (int, string) {
		writeFile(t, path, "version = 1\n"+waivers)
		code, out, errb := libCase(t, caseName, append([]string{"--waivers", path}, extra...)...)
		return code, out + errb
	}
	if code, out := run("lib-corner-param", `[[waiver]]
id = "w-0001"
target = { kind = "param", section = "ff", name = "dvth_n" }
reason = "r"
[[waiver]]
id = "w-0003"
target = { kind = "model", name = "nch", range = { lmin = "20n", lmax = "1u", wmin = "100n", wmax = "10u" } }
param = "VTH0"
reason = "r"
[[waiver]]
id = "w-0004"
target = { kind = "model", name = "nch", range = { lmin = "1u", lmax = "20u", wmin = "100n", wmax = "10u" } }
param = "Vth0"
reason = "r"
`); code != ExitOK || !strings.Contains(out, "3 applied, 0 unused, 0 stale") {
		t.Errorf("param case: exit %d\n%s", code, out)
	}
	code, out := run("lib-corner-param", `[[waiver]]
id = "w-0001"
target = { kind = "param", name = "dvth_n" }
expect = { a = "-0.03", b = "-0.035" }
reason = "holds in ff, not in tt"
`)
	if code != ExitDifferences || !strings.Contains(out, "w-0001 stale") || !strings.Contains(out, "Parameters   1 identical, 1 mismatch") {
		t.Errorf("stale in one section: exit %d\n%s", code, out)
	}

	dir := t.TempDir()
	card := ".option scalm=1e-6\n.model nch.1 nmos level=54 lmin=0.02 lmax=1 wmin=0.1 wmax=1e6 vth0=%s\n.model nch.2 nmos level=54 lmin=1 lmax=20 wmin=0.1 wmax=1e6 vth0=0.4\n"
	a := writeFile(t, filepath.Join(dir, "a", "m.lib"), fmt.Sprintf(card, "0.42"))
	b := writeFile(t, filepath.Join(dir, "b", "m.lib"), fmt.Sprintf(card, "0.43"))
	writeFile(t, path, `version = 1
[[waiver]]
id = "w-0001"
target = { kind = "model", name = "nch", range = { lmin = "0.02", lmax = "1", wmin = "0.1", wmax = "1e6" } }
param = "vth0"
reason = "as written on the card"
[[waiver]]
id = "w-0002"
target = { kind = "model", name = "nch", range = { lmin = "20n", lmax = "1u", wmin = "100n" } }
param = "vth0"
reason = "as shown in the result"
`)
	e, o, eb := env([]string{"compare", "--libraries", "--waivers", path, a, b}, nil)
	e.Cwd = t.TempDir()
	if code := Main(e); code != ExitOK || !strings.Contains(o.String(), "2 applied") {
		t.Errorf("range as written: exit %d\n%s%s", code, o.String(), eb.String())
	}
}

// Waivers on the rows of step 4: a macro-model cell in every section, an
// encrypted block by library path and ordinal, a Verilog-A file; a wrong
// ordinal is stale.
//
// Covers: REQ-CMP-070, REQ-CMP-087, REQ-CMP-088
func TestLibraryCellAndDigestWaivers(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "w.toml")
	cases := []struct {
		name, waivers string
		code          int
		want          []string
	}{
		{"lib-encrypted", `version = 1
[[waiver]]
id = "w-0001"
target = { kind = "encrypted", name = "enc.inc", ordinal = 1 }
reason = "re-encrypted, same models"
[[waiver]]
id = "w-0002"
target = { kind = "encrypted", name = "enc.inc", ordinal = 3 }
reason = "new block"
`, ExitOK, []string{"2 applied, 0 unused, 0 stale", "Encrypted    1 identical, 0 mismatch, 0 A only, 0 B only, 2 waived"}},
		{"lib-encrypted", `version = 1
[[waiver]]
id = "w-0001"
target = { kind = "encrypted", name = "enc.inc", ordinal = 4 }
reason = "no such block"
`, ExitDifferences, []string{"w-0001 stale: encrypted enc.inc #4 not found"}},
		{"lib-ahdl", `version = 1
[[waiver]]
id = "w-0001"
target = { kind = "ahdl", name = "va/diode.va" }
reason = "comment changed"
[[waiver]]
id = "w-0002"
target = { kind = "ahdl", name = "va/extra.va" }
reason = "installed separately"
`, ExitOK, []string{"2 applied", "Verilog-A    1 identical, 0 mismatch, 0 A only, 0 B only, 2 waived"}},
		{"lib-subckt", `version = 1
[[waiver]]
id = "w-0001"
target = { kind = "subckt", name = "nch_rf" }
reason = "cgd added"
[[waiver]]
id = "w-0002"
target = { kind = "subckt", name = "pch_rf" }
reason = "dropped"
[[waiver]]
id = "w-0003"
target = { kind = "subckt", section = "tt", name = "nch_esd" }
reason = "bulk port"
[[waiver]]
id = "w-0004"
target = { kind = "param", section = "ff", name = "rgate" }
reason = "rgate"
`, ExitDifferences, []string{"4 applied, 0 unused, 0 stale", "Subcircuits  0 identical, 1 mismatch, 0 A only, 0 B only, 5 waived"}},
	}
	for _, c := range cases {
		writeFile(t, path, c.waivers)
		code, out, errb := libCase(t, c.name, "--waivers", path)
		if code != c.code {
			t.Errorf("%s: exit %d, want %d\n%s%s", c.name, code, c.code, out, errb)
		}
		for _, s := range c.want {
			if !strings.Contains(out, s) {
				t.Errorf("%s: summary lacks %q:\n%s", c.name, s, out)
			}
		}
	}
}

// --fail-on topology counts the subcircuit pairs whose topology differs,
// not the parameter differences inside cells.
//
// Covers: REQ-CMP-087
func TestLibraryCellTopology(t *testing.T) {
	tmp := t.TempDir()
	a := writeFile(t, filepath.Join(tmp, "a", "m.lib"), ".lib tt\n.param r0=10\n.model nch nmos level=54\n.subckt nch_rf d g s b w=1u\nm0 d gi s b nch w=w\nrg g gi r0\n.ends\n.endl tt\n")
	b := writeFile(t, filepath.Join(tmp, "b", "m.lib"), ".lib tt\n.param r0=12\n.model nch nmos level=54\n.subckt nch_rf d g s b w=1u\nm0 d gi s b nch w=w\nrg g gi r0\n.ends\n.endl tt\n")
	e, out, errb := env([]string{"compare", "--fail-on", "topology", a, b}, nil)
	if code := Main(e); code != ExitOK || !strings.Contains(out.String(), "Subcircuits  0 identical, 1 mismatch") {
		t.Errorf("parameter change in a cell: exit %d\n%s%s", code, out.String(), errb.String())
	}
	writeFile(t, b, ".lib tt\n.param r0=10\n.model nch nmos level=54\n.subckt nch_rf d g s b w=1u\nm0 d g s b nch w=w\nrg g gi r0\n.ends\n.endl tt\n")
	e, out, errb = env([]string{"compare", "--fail-on", "topology", a, b}, nil)
	if code := Main(e); code != ExitDifferences {
		t.Errorf("topology change in a cell: exit %d\n%s%s", code, out.String(), errb.String())
	}
}

// A definition nested in a macro-model cell is a row of its own, also when
// it is named like a device.
//
// Covers: REQ-CMP-087
func TestLibraryNestedCell(t *testing.T) {
	for _, inner := range []string{"core", "nch_core"} {
		tmp := t.TempDir()
		lib := func(r string) string {
			return ".lib tt\n.model nch nmos level=54\n.subckt wrap d s\n.subckt " + inner + " x y\nR1 x y " + r +
				"\n.ends\nX1 d s " + inner + "\n.ends\n.endl tt\n"
		}
		a := writeFile(t, filepath.Join(tmp, "a", "m.lib"), lib("42"))
		b := writeFile(t, filepath.Join(tmp, "b", "m.lib"), lib("99"))
		e, out, errb := env([]string{"compare", a, b}, nil)
		if code := Main(e); code != ExitDifferences || !strings.Contains(out.String(), "Subcircuits  1 identical, 1 mismatch") ||
			!strings.Contains(out.String(), "wrap."+inner) {
			t.Errorf("%s: exit %d\n%s%s", inner, code, out.String(), errb.String())
		}
	}
}

// Library mode uses the same summary limits.
func TestLibrarySummaryLimits(t *testing.T) {
	_, out, _ := libCase(t, "lib-corner-param", "--max-differences", "1")
	if !strings.Contains(out, "dvth_n") || strings.Contains(out, "vth0 0.39") ||
		!strings.Contains(out, "… 2 more (--max-differences 0 lists them all") {
		t.Errorf("--max-differences 1:\n%s", out)
	}
	_, out, _ = libCase(t, "lib-coverage-gap")
	if !strings.Contains(out, "LIB-W-BIN-GAP") {
		t.Errorf("default: no diagnostics:\n%s", out)
	}
	_, out, _ = libCase(t, "lib-coverage-gap", "--no-diagnostics")
	if strings.Contains(out, "Diagnostics (") || strings.Contains(out, "LIB-W-BIN-GAP") ||
		!strings.Contains(out, "errors and warnings (hidden by --no-diagnostics)") {
		t.Errorf("--no-diagnostics:\n%s", out)
	}
}
