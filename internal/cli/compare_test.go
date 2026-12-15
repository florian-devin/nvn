package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the expected.json files of the compare golden tests")

const compareCases = "../../testdata/compare"

// caseArgs reads args.txt: one option per line, its value after the
// first space.
func caseArgs(t *testing.T, dir string) []string {
	f, err := os.Open(filepath.Join(dir, "args.txt"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var args []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, " ")
		args = append(args, k)
		if ok {
			args = append(args, strings.TrimSpace(v))
		}
	}
	return args
}

func runCase(t *testing.T, dir string, workers int) ([]byte, int, string) {
	t.Helper()
	args := []string{"compare", "--json", "-", "--no-summary", "-j", strconv.Itoa(workers)}
	args = append(args, caseArgs(t, dir)...)
	args = append(args, filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	e, out, errb := env(args, nil)
	code := Main(e)
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(out.String()), "", "  "); err != nil {
		t.Fatalf("%s: invalid JSON (%v); stderr: %s", dir, err, errb.String())
	}
	s := strings.ReplaceAll(buf.String(), dir, ".")
	return []byte(s), code, errb.String()
}

// Covers: REQ-CLI-006, REQ-CMP-001, REQ-CLI-007
func TestCompareGolden(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join(compareCases, "*"))
	if err != nil || len(dirs) == 0 {
		t.Fatal("no compare cases")
	}
	for _, rel := range dirs {
		dir, _ := filepath.Abs(rel)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			got, code, stderr := runCase(t, dir, 1)
			if b, err := os.ReadFile(filepath.Join(dir, "exit.txt")); err == nil {
				want, _ := strconv.Atoi(strings.TrimSpace(string(b)))
				if code != want {
					t.Errorf("exit code %d, want %d; stderr: %s", code, want, stderr)
				}
			}
			again, _, _ := runCase(t, dir, 4)
			if !bytes.Equal(got, again) {
				t.Error("output with 4 workers differs from 1 worker")
			}
			exp := filepath.Join(dir, "expected.json")
			if *update {
				if err := os.WriteFile(exp, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(exp)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/cli -run TestCompareGolden -update)", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("result differs from expected.json; run with -update and review the diff")
			}
		})
	}
}

// Covers: REQ-FLT-001
func TestScopeExclusionsCounted(t *testing.T) {
	dir, _ := filepath.Abs(filepath.Join(compareCases, "scope-exclude"))
	out, code, stderr := runCase(t, dir, 2)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var r struct {
		Summary struct {
			Topology string `json:"topology"`
			Scope    []struct {
				Query     string   `json:"query"`
				ExcludedA int      `json:"excluded_a"`
				ExcludedB int      `json:"excluded_b"`
				Examples  []string `json:"examples"`
			} `json:"scope"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	if r.Summary.Topology != "matches" || len(r.Summary.Scope) != 3 {
		t.Fatalf("summary = %+v", r.Summary)
	}
	for _, s := range r.Summary.Scope {
		if s.ExcludedA != 1 || s.ExcludedB != 0 || len(s.Examples) != 1 {
			t.Errorf("rule %q: %+v", s.Query, s)
		}
	}
	// Without the rules the extra devices are differences.
	e, _, _ := env([]string{"compare", "--no-summary", filepath.Join(dir, "a"), filepath.Join(dir, "b")}, nil)
	if c := Main(e); c != ExitDifferences {
		t.Errorf("without scope: exit %d", c)
	}
	e, _, errb := env([]string{"compare", "--scope", "modle:x", filepath.Join(dir, "a"), filepath.Join(dir, "b")}, nil)
	if c := Main(e); c != ExitUsage || !strings.Contains(errb.String(), "Did you mean `model`") {
		t.Errorf("bad scope: exit %d: %s", c, errb.String())
	}
}

// Covers: REQ-CMP-090
func TestModelCardsDeclarationsOnly(t *testing.T) {
	// Without model_libraries = full, the cards of the library are not
	// loaded: nothing is compared.
	dir, _ := filepath.Abs(filepath.Join(compareCases, "model-card-library"))
	e, out, errb := env([]string{"compare", "--json", "-", "--no-summary", "--set", "model_cards=mismatch",
		filepath.Join(dir, "a"), filepath.Join(dir, "b")}, nil)
	if code := Main(e); code != ExitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if s := out.String(); strings.Contains(s, "model_changed") || strings.Contains(s, "modelcard") {
		t.Errorf("cards compared without model_libraries = full")
	}
}

// summaryCase writes two netlists with 25 resistor mismatches and 23
// missing includes on side A: 24 diagnostics with the partial-match
// warning, which has no location.
func summaryCase(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	var a, b strings.Builder
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&a, "R%d n%d n%d 1k\n", i, i, i+1)
		fmt.Fprintf(&b, "R%d n%d n%d 2k\n", i, i, i+1)
	}
	for i := 1; i <= 23; i++ {
		fmt.Fprintf(&a, ".include missing%d.sp\n", i)
	}
	for side, text := range map[string]string{"a": a.String(), "b": b.String()} {
		if err := os.MkdirAll(filepath.Join(dir, side), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, side, "top.sp"), []byte("* "+side+"\n"+text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "a"), filepath.Join(dir, "b")
}

// The lists of the text summary: 20 lines by default, --max-differences
// and --max-diagnostics change the limit (0: no limit), --no-diagnostics
// leaves the Diagnostics section out.
func TestSummaryLimits(t *testing.T) {
	a, b := summaryCase(t)
	run := func(extra ...string) (int, string, string) {
		e, out, errb := env(append(append([]string{"compare", "-j", "1"}, extra...), a, b), nil)
		return Main(e), out.String(), errb.String()
	}
	count := func(out, prefix string) int {
		n := 0
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, prefix) {
				n++
			}
		}
		return n
	}
	cases := []struct {
		args                     []string
		diffs, diags             int
		more, moreDiags, diagHdr bool
	}{
		{nil, 20, 20, true, true, true},
		{[]string{"--max-differences", "5"}, 5, 20, true, true, true},
		{[]string{"--max-diagnostics", "5"}, 20, 5, true, true, true},
		{[]string{"--max-differences=0", "--max-diagnostics", "0"}, 25, 23, false, false, true},
		{[]string{"--max-differences", "25", "--max-diagnostics", "24"}, 25, 23, false, false, true},
		{[]string{"--no-diagnostics"}, 20, 0, true, false, false},
	}
	for _, c := range cases {
		code, out, errb := run(c.args...)
		if code != ExitDifferences {
			t.Fatalf("%v: exit %d: %s", c.args, code, errb)
		}
		if n := count(out, "  mismatch "); n != c.diffs {
			t.Errorf("%v: %d differences listed, want %d", c.args, n, c.diffs)
		}
		if n := count(out, "  "+a); n != c.diags {
			t.Errorf("%v: %d diagnostics listed, want %d", c.args, n, c.diags)
		}
		if got := strings.Contains(out, "--max-differences 0 lists them all"); got != c.more {
			t.Errorf("%v: more line = %v, want %v", c.args, got, c.more)
		}
		if got := strings.Contains(out, "--max-diagnostics 0 lists them all"); got != c.moreDiags {
			t.Errorf("%v: diagnostics more line = %v, want %v", c.args, got, c.moreDiags)
		}
		if c.moreDiags && !strings.Contains(out, fmt.Sprintf("  … %d more (--max-diagnostics 0", 24-c.diags)) {
			t.Errorf("%v: wrong count of diagnostics not listed:\n%s", c.args, out)
		}
		if got := strings.Contains(out, "Diagnostics ("); got != c.diagHdr {
			t.Errorf("%v: Diagnostics section = %v, want %v", c.args, got, c.diagHdr)
		}
		if got := strings.Contains(out, "Diagnostics  24 errors and warnings (hidden by --no-diagnostics)"); got == c.diagHdr {
			t.Errorf("%v: hidden diagnostics line = %v, want %v", c.args, got, !c.diagHdr)
		}
	}
	// --strict with the diagnostics hidden still says why it fails.
	if code, out, errb := run("--strict", "--no-diagnostics"); code != ExitInput ||
		!strings.Contains(errb, "--strict: 24 errors and warnings") || strings.Contains(out, "missing1.sp") {
		t.Errorf("--strict --no-diagnostics: exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errb)
	}
	for _, bad := range []string{"-1", "x", ""} {
		if code, _, errb := run("--max-differences=" + bad); code != ExitUsage || !strings.Contains(errb, "invalid --max-differences") {
			t.Errorf("--max-differences=%q: exit %d: %s", bad, code, errb)
		}
	}
	if code, _, _ := run("--max-diagnostics=-2"); code != ExitUsage {
		t.Errorf("--max-diagnostics=-2: exit %d", code)
	}
}
