package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// settingsCase writes a SPICE side with options, an overridden option, a
// -D-able parameter and a library section, and returns its entry file.
func settingsCase(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"top.sp": "* settings\n.option post method=gear\n.option reltol=1e-3\n.temp 27\n.param vdd=0.8 wn=1u\n" +
			".lib 'pdk.lib' tt\n.option reltol=1e-4\nM1 d g 0 0 nch w=wn l=0.1u\n",
		"pdk.lib": ".lib tt\n.param dvth=0.01 dvtp=0.02\n.model nch nmos\n.endl tt\n",
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "top.sp")
}

// Covers: REQ-CLI-031
func TestParseSettingsText(t *testing.T) {
	top := settingsCase(t)
	dir := filepath.Dir(top)
	run := func(args ...string) string {
		t.Helper()
		e, out, errb := parseEnv(t, append(args, top), nil)
		e.Cwd = dir
		if code := Main(e); code != ExitOK {
			t.Fatalf("nvn parse %v: exit %d: %s", args, code, errb.String())
		}
		return out.String()
	}
	s := run("--settings", "-D", "wn=2u")
	for _, want := range []string{
		"Options (4)\n", "  method  gear  top.sp:2\n", "  post    flag  top.sp:2\n",
		"  reltol  1e-4  top.sp:7\n          overridden: 1e-3 at top.sp:3\n", "  temp    27    top.sp:4\n",
		"Parameters (2)\n", "  vdd  0.8  top.sp:5\n", "  wn   2u   -D\n       overridden: 1u at top.sp:5\n",
		"  + 2 library parameters (--library lists them)\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("settings lack %q:\n%s", want, s)
		}
	}
	if s := run("--settings", "params", "--library", "--max-settings", "2"); strings.Contains(s, "Options") ||
		!strings.Contains(s, "Parameters (4)\n  dvth  0.01  pdk.lib:2 (library section tt)\n") || !strings.Contains(s, "… 2 more (--max-settings 0 lists them all)") {
		t.Errorf("params --library --max-settings 2:\n%s", s)
	}
	if s := run("--settings", "options"); strings.Contains(s, "Parameters") || !strings.HasPrefix(s, "Options (4)") {
		t.Errorf("options:\n%s", s)
	}
	// The report counts them; --brief is short.
	if s := run(); !strings.Contains(s, "options: 4, global parameters: 2, library parameters: 2 (Settings: nvn parse --settings)") {
		t.Errorf("report:\n%s", s)
	}
	s = run("--brief")
	for _, want := range []string{"Entry files: ", "Top cell candidates: (top level)", "Options: 4, global parameters: 2, library parameters: 2",
		"Diagnostics: 0 errors, 0 warnings, 1 info", "PAR-I-OVERRIDDEN", "Settings: nvn parse --settings"} {
		if !strings.Contains(s, want) {
			t.Errorf("brief lacks %q:\n%s", want, s)
		}
	}
	for _, args := range [][]string{{"--settings", "--tree"}, {"--settings", "--sections"}, {"--brief", "--tree"}, {"--settings", "--brief"}, {"--max-settings", "-1"}} {
		e, _, _ := parseEnv(t, append(args, top), nil)
		if code := Main(e); code != ExitUsage {
			t.Errorf("nvn parse %v: exit %d, want %d", args, code, ExitUsage)
		}
	}
}

// Covers: REQ-CLI-031
func TestParseSettingsJSON(t *testing.T) {
	top := settingsCase(t)
	e, out, errb := parseEnv(t, []string{"--settings", "--max-settings", "3", "--json", "-", top}, nil)
	if code := Main(e); code != ExitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var doc struct {
		Schema  string           `json:"schema"`
		Files   []string         `json:"files"`
		Options []map[string]any `json:"options"`
		Params  []map[string]any `json:"params"`
		Omitted map[string]int   `json:"omitted"`
	}
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if doc.Schema != "nvn.parse-settings/1" || len(doc.Files) != 2 || len(doc.Options) != 3 || len(doc.Params) != 2 ||
		doc.Omitted["options"] != 1 || doc.Omitted["library_params"] != 2 {
		t.Fatalf("document: %s", out.String())
	}
	post := doc.Options[1]
	if post["name"] != "post" || post["flag"] != true || post["value"] != nil || post["loc"] != "0:2:1" {
		t.Errorf("flag: %v", post)
	}
	if r := doc.Options[2]; r["name"] != "reltol" || len(r["overridden"].([]any)) != 1 {
		t.Errorf("reltol: %v", r)
	}
	// The parse summary counts the settings.
	v, code, eb := decodeJSON(t, "parse", "-j", "1", "--json", "-", "--json-detail", "summary", top)
	if code != ExitOK || v["options"] != float64(4) || v["params"] != float64(2) || v["library_params"] != float64(2) {
		t.Errorf("summary counts: %v %s", v, eb)
	}
}

// Covers: REQ-PAR-063, REQ-CLI-031
//
// Repeated .option xa_cmd commands are all listed, in deck order, across
// files and within one statement, and none is overridden.
func TestParseSettingsCumulative(t *testing.T) {
	dir := t.TempDir()
	for n, c := range map[string]string{
		"deck.cir": "* deck\n.option xa_cmd=\"set_message_option -limit 5\" eps=1\n.include 'option'\n.option XA_CMD=\"set_speed_scale 0 0.25\"\nr1 a b 1k\n.end\n",
		"option":   ".option xa_cmd=\"set_dc_option -method spice\"\n.option xa_cmd=\"set_multi_core -core 2\"\n+ xa_cmd=\"set_dc_option -method spice\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	top := filepath.Join(dir, "deck.cir")
	e, out, errb := parseEnv(t, []string{"--dialect", "eldo", "--settings", "options", top}, nil)
	e.Cwd = dir
	if code := Main(e); code != ExitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	want := `Options (6)
  eps     1                              deck.cir:2
  xa_cmd  "set_message_option -limit 5"  deck.cir:2
  xa_cmd  "set_dc_option -method spice"  option:1
  xa_cmd  "set_multi_core -core 2"       option:2
  xa_cmd  "set_dc_option -method spice"  option:2
  XA_CMD  "set_speed_scale 0 0.25"       deck.cir:4
`
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
	e, out, _ = parseEnv(t, []string{"--dialect", "eldo", "--settings", "options", "--json", "-", "--max-settings", "0", top}, nil)
	if code := Main(e); code != ExitOK || strings.Count(out.String(), `"cumulative":true`) != 5 || strings.Contains(out.String(), "overridden") {
		t.Errorf("JSON: exit %d: %s", code, out.String())
	}
}
