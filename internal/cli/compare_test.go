package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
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
