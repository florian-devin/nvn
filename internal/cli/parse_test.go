package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func parseEnv(t *testing.T, args []string, vars map[string]string) (Env, *syncBuffer, *syncBuffer) {
	e, out, errb := env(append([]string{"parse"}, args...), vars)
	e.Host = fakeHost(t)
	return e, out, errb
}

func writeNetlists(t *testing.T) string {
	dir := t.TempDir()
	files := map[string]string{
		"top.sp":       "* top\n.include 'cells.inc'\n.include 'missing.inc'\nX1 a b inv\n.tran 1n 1u\n",
		"cells.inc":    ".subckt inv a y\nM1 y a 0 0 nch w=1u l=40n\n.ends\n",
		"warn.sp":      "* w\nX1 a b undefined_cell\n",
		"inc/extra.sp": ".model nch nmos\n",
		"with_inc.sp":  "* i\n.include 'extra.sp'\nM1 d g s b nch\n",
	}
	for n, c := range files {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(c), 0o644)
	}
	return dir
}

// Covers: REQ-CLI-007
func TestParseExitCodes(t *testing.T) {
	dir := writeNetlists(t)
	cases := []struct {
		args []string
		code int
	}{
		{[]string{filepath.Join(dir, "top.sp")}, ExitOK}, // a missing include is not fatal
		{[]string{"--strict", filepath.Join(dir, "top.sp")}, ExitInput},
		{[]string{"--strict", filepath.Join(dir, "warn.sp")}, ExitInput},
		{[]string{filepath.Join(dir, "nope.sp")}, ExitInput},
		{[]string{dir}, ExitOK},            // a folder: its entry files
		{[]string{t.TempDir()}, ExitInput}, // an empty folder
		{[]string{"--set", "netlist.subnode_pattern=(", filepath.Join(dir, "top.sp")}, ExitUsage},
		{[]string{}, ExitUsage},
		{[]string{"--dialect", "verilog", filepath.Join(dir, "top.sp")}, ExitUsage},
		{[]string{"--set", "netlist.nope=1", filepath.Join(dir, "top.sp")}, ExitUsage},
		{[]string{"--set", "netlist.b.scale=1", filepath.Join(dir, "top.sp")}, ExitUsage},
		{[]string{"-D", "noequals", filepath.Join(dir, "top.sp")}, ExitUsage},
		{[]string{"--no-browser", filepath.Join(dir, "top.sp")}, ExitUsage},
		{[]string{"-b", filepath.Join(dir, "top.sp")}, ExitUsage},
		{[]string{"--set", "netlist.model_libraries=skip", filepath.Join(dir, "top.sp")}, ExitOK},
		{[]string{"--set", "netlist.model_libraries=none", filepath.Join(dir, "top.sp")}, ExitUsage},
	}
	for _, c := range cases {
		e, _, errb := parseEnv(t, c.args, nil)
		if got := Main(e); got != c.code {
			t.Errorf("nvn parse %s: exit %d, want %d (%s)", strings.Join(c.args, " "), got, c.code, errb.String())
		}
	}
	// Parse options are refused in interactive mode in this version.
	e, _, _ := env([]string{"--strict", filepath.Join(dir, "top.sp")}, nil)
	if got := Main(e); got != ExitUsage {
		t.Errorf("interactive --strict: exit %d", got)
	}
}

func TestParseReport(t *testing.T) {
	dir := writeNetlists(t)
	e, out, errb := parseEnv(t, []string{filepath.Join(dir, "top.sp")}, nil)
	if code := Main(e); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	// Standard output is not a terminal: the version, CPU and memory
	// lines go to standard error (REQ-CLI-027).
	for _, want := range []string{"nvn 1.0.0", "CPU     16 workers (LSF job 812345"} { // REQ-GEN-036
		if !strings.Contains(errb.String(), want) || strings.Contains(out.String(), want) {
			t.Errorf("%q not on standard error alone:\nstdout:\n%s\nstderr:\n%s", want, out.String(), errb.String())
		}
	}
	s := out.String()
	for _, want := range []string{
		"Files", "spice · ", "Include tree", "cells.inc", "NOT FOUND",
		"Subcircuits (1)", "inv", "nmos       1", "instance   1",
		"ignored analysis and output statements: .tran 1",
		"Diagnostics: 1 errors", "top.sp:3:1: error: include file missing.inc not found [INC-E-NOT-FOUND]",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("report lacks %q:\n%s", want, s)
		}
	}
}

func TestParseTree(t *testing.T) {
	dir := writeNetlists(t)
	e, out, _ := parseEnv(t, []string{"--tree", filepath.Join(dir, "top.sp")}, nil)
	Main(e)
	s := out.String()
	if !strings.HasPrefix(s, "Include tree\n") || strings.Contains(s, "Diagnostics") ||
		!strings.Contains(s, "├── cells.inc") || !strings.Contains(s, "└── missing.inc") {
		t.Errorf("tree:\n%s", s)
	}
}

// Covers: REQ-PAR-002, REQ-INC-004
func TestParseJSON(t *testing.T) {
	dir := writeNetlists(t)
	path := filepath.Join(dir, "with_inc.sp")
	// -I and NVN_INCLUDE_PATH are user search directories.
	for _, args := range [][]string{
		{"--json", "-", "-I", filepath.Join(dir, "inc"), path},
		{"--json", "-", path},
	} {
		vars := map[string]string{}
		if len(args) == 3 {
			vars["NVN_INCLUDE_PATH"] = filepath.Join(dir, "inc")
		}
		e, out, errb := parseEnv(t, args, vars)
		if code := Main(e); code != ExitOK {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
		var nl struct {
			Files       []struct{ Path, Resolution string }
			Diagnostics []struct{ Code string }
		}
		if err := json.Unmarshal([]byte(out.String()), &nl); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, out.String())
		}
		if len(nl.Files) != 2 || nl.Files[1].Resolution != "user search path" || len(nl.Diagnostics) != 0 {
			t.Errorf("%v: %+v", args, nl)
		}
		if errb.String() != "" {
			t.Errorf("stderr: %s", errb.String())
		}
	}
	// Byte-identical output for -j 1 and -j 4 and any chunk size.
	var first string
	for _, extra := range [][]string{{"-j", "1"}, {"-j", "4", "--chunk-size", "64"}} {
		e, out, _ := parseEnv(t, append(extra, "--json", "-", filepath.Join(dir, "top.sp")), nil)
		Main(e)
		if first == "" {
			first = out.String()
		} else if out.String() != first {
			t.Errorf("JSON differs with %v", extra)
		}
	}
	// --json FILE writes the file and still prints the report.
	jf := filepath.Join(dir, "out.json")
	e, out, _ := parseEnv(t, []string{"--json", jf, filepath.Join(dir, "top.sp")}, nil)
	Main(e)
	data, err := os.ReadFile(jf)
	if err != nil || string(data) != first || !strings.Contains(out.String(), "Include tree") {
		t.Errorf("--json FILE: %v", err)
	}
}

func TestParseSetAndDefine(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sp")
	os.WriteFile(p, []byte("* a\n.param w=1u\nX0 d g s b sky130_fd_pr__nfet_01v8 w=0.65 l=0.15\nR1 a b {w*1e9}\n"), 0o644)
	e, out, _ := parseEnv(t, []string{"--json", "-", "--set", "netlist.a.scale=1e-6", "-D", "w=2u", p}, nil)
	Main(e)
	s := out.String()
	if strings.Contains(s, "VAL-W-SUSPICIOUS-GEOMETRY") || !strings.Contains(s, `"num": 2000`) {
		t.Errorf("scale or define not applied:\n%s", s)
	}
	e, out, _ = parseEnv(t, []string{"--json", "-", p}, nil)
	Main(e)
	if !strings.Contains(out.String(), "VAL-W-SUSPICIOUS-GEOMETRY") {
		t.Errorf("no geometry warning without scale")
	}
}

func TestParseHelp(t *testing.T) {
	e, out, _ := env([]string{"help", "parse"}, nil)
	Main(e)
	for _, want := range []string{"Usage: nvn parse", "--json FILE", "--tree", "-I, --include-path DIR", "--strict", "model_libraries"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help parse lacks %q", want)
		}
	}
	if strings.Contains(out.String(), "chunk-size") {
		t.Error("hidden option listed")
	}
}

// nvn parse --sections lists the sections of a library, each read as in
// a library comparison; a duplicate section is an input error only with
// --strict.
//
// Covers: REQ-CMP-080, REQ-CMP-081
func TestParseSections(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "models.lib"), []byte("* lib\n.lib tt\n.param dvth=0\n.include 'cards.mdl'\n.endl tt\n.lib ff\n.param dvth=-0.03\n.include 'cards.mdl'\n.endl ff\n.lib tt\n.endl tt\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "cards.mdl"), []byte(".model nch.1 nmos lmin=0 lmax=1u\n.model nch.2 nmos lmin=1u lmax=1\n.model pch pmos\n"), 0o644)
	lib := filepath.Join(dir, "models.lib")
	e, out, errb := parseEnv(t, []string{"--sections", lib}, nil)
	if code := Main(e); code != ExitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	s := out.String()
	for _, want := range []string{
		"Library: yes (the entry files define 2 library sections and no element outside them)",
		"Sections (2)", "Params  Models", "Files (2)", "cards.mdl", "[LIB-E-DUPLICATE-SECTION]",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
	if !regexpMatch(`(?m)^  tt +1 +3 +2 +1 +0 +0 +0  .*models\.lib:2$`, s) || !regexpMatch(`(?m)^  ff +1 +3 +2 +1 `, s) {
		t.Errorf("section rows:\n%s", s)
	}
	if e, _, _ := parseEnv(t, []string{"--sections", "--strict", lib}, nil); Main(e) != ExitInput {
		t.Errorf("--strict with a duplicate section: want exit %d", ExitInput)
	}
	if e, _, _ := parseEnv(t, []string{"--sections", "--tree", lib}, nil); Main(e) != ExitUsage {
		t.Errorf("--sections --tree: want exit %d", ExitUsage)
	}
	if e, _, _ := parseEnv(t, []string{"--sections", filepath.Join(dir, "nope.lib")}, nil); Main(e) != ExitInput {
		t.Errorf("missing entry: want exit %d", ExitInput)
	}
	e, out, _ = parseEnv(t, []string{"--sections", "--json", "-", lib}, nil)
	if code := Main(e); code != ExitOK {
		t.Fatalf("--json -: exit %d", code)
	}
	var sum struct {
		Library  bool `json:"library"`
		Sections []struct {
			Name string `json:"name"`
		} `json:"sections"`
	}
	if err := json.Unmarshal([]byte(out.String()), &sum); err != nil || !sum.Library || len(sum.Sections) != 2 || sum.Sections[1].Name != "ff" {
		t.Errorf("JSON summary: %v %+v\n%s", err, sum, out.String())
	}
}

func regexpMatch(re, s string) bool { return regexp.MustCompile(re).MatchString(s) }
