package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// decodeJSON runs nvn and decodes the JSON it writes on stdout.
func decodeJSON(t *testing.T, args ...string) (map[string]any, int, string) {
	t.Helper()
	e, out, errb := env(args, nil)
	code := Main(e)
	var v map[string]any
	if err := json.Unmarshal([]byte(out.String()), &v); err != nil {
		t.Fatalf("%v: invalid JSON (%v); exit %d; stderr: %s", args, err, code, errb.String())
	}
	return v, code, errb.String()
}

func listLen(v map[string]any, key string) int {
	l, _ := v[key].([]any)
	return len(l)
}

// --json-detail all writes every row, differences only the rows that
// differ (with their ids), summary no row; omitted counts what was
// left out, and the exit code does not change.
// Covers: REQ-CLI-024
func TestCompareJSONDetail(t *testing.T) {
	dir := filepath.Join(compareCases, "conn-difference")
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	base := []string{"compare", "-j", "1", "--json", "-", a, b}

	all, code, _ := decodeJSON(t, base...)
	if code != ExitDifferences || listLen(all, "devices") != 4 || all["detail"] != nil || all["omitted"] != nil {
		t.Fatalf("all: exit %d, %d devices, detail %v, omitted %v", code, listLen(all, "devices"), all["detail"], all["omitted"])
	}
	explicit, _, _ := decodeJSON(t, append(base, "--json-detail", "all")...)
	if a1, _ := json.Marshal(all); string(a1) != mustMarshal(explicit) {
		t.Error("--json-detail all differs from the default")
	}

	diffs, code, _ := decodeJSON(t, append(base, "--json-detail=differences")...)
	if code != ExitDifferences || diffs["detail"] != "differences" {
		t.Fatalf("differences: exit %d, detail %v", code, diffs["detail"])
	}
	var ids []float64
	for _, d := range diffs["devices"].([]any) {
		row := d.(map[string]any)
		if row["status"] == "identical" {
			t.Errorf("differences: identical row %v", row["id"])
		}
		ids = append(ids, row["id"].(float64))
	}
	if len(ids) != 2 || ids[0] != 2 || ids[1] != 3 {
		t.Errorf("differences: device ids %v, want [2 3]", ids)
	}
	om := diffs["omitted"].(map[string]any)
	if om["devices"] != float64(2) || om["nets"] != float64(5) {
		t.Errorf("differences: omitted %v", om)
	}
	if diffs["options"] == nil {
		t.Error("differences: options left out")
	}

	sum, code, _ := decodeJSON(t, append(base, "--json-detail", "summary")...)
	if code != ExitDifferences || sum["detail"] != "summary" || listLen(sum, "devices") != 0 || sum["summary"] == nil {
		t.Fatalf("summary: exit %d, detail %v, %d devices", code, sum["detail"], listLen(sum, "devices"))
	}
	if sum["options"] != nil || sum["run"] != nil {
		t.Errorf("summary: options or run written")
	}
	if om := sum["omitted"].(map[string]any); om["devices"] != float64(4) {
		t.Errorf("summary: omitted %v", om)
	}
	if n := len(mustMarshal(sum)); n > 3000 {
		t.Errorf("summary: %d bytes", n)
	}

	// --view selects the device rows of the JSON document too.
	view, _, _ := decodeJSON(t, append(base, "--view", "status:conn")...)
	if listLen(view, "devices") != 1 || view["omitted"].(map[string]any)["devices"] != float64(3) {
		t.Errorf("--view: %d devices, omitted %v", listLen(view, "devices"), view["omitted"])
	}

	e, _, errb := env(append(base, "--json-detail", "rows"), nil)
	if code := Main(e); code != ExitUsage || !strings.Contains(errb.String(), "invalid --json-detail") {
		t.Errorf("--json-detail rows: exit %d: %s", code, errb.String())
	}
}

// The summary level lists at most --max-diagnostics diagnostics.
// Covers: REQ-CLI-024
func TestCompareJSONSummaryDiagnostics(t *testing.T) {
	a, b := summaryCase(t)
	for _, c := range []struct {
		max            string
		listed, hidden int
	}{{"", 20, 5}, {"5", 5, 20}, {"0", 25, 0}} {
		args := []string{"compare", "-j", "1", "--json", "-", "--json-detail", "summary", a, b}
		if c.max != "" {
			args = append(args, "--max-diagnostics", c.max)
		}
		v, _, _ := decodeJSON(t, args...)
		hidden := 0.0
		if om, ok := v["omitted"].(map[string]any); ok {
			hidden, _ = om["diagnostics"].(float64)
		}
		if listLen(v, "diagnostics") != c.listed || int(hidden) != c.hidden {
			t.Errorf("--max-diagnostics %q: %d listed, %v omitted", c.max, listLen(v, "diagnostics"), hidden)
		}
	}
}

// nvn parse --json-detail summary writes counts, not the parsed
// elements; differences is a usage error.
// Covers: REQ-CLI-024
func TestParseJSONSummary(t *testing.T) {
	a, _ := summaryCase(t)
	v, code, errb := decodeJSON(t, "parse", "-j", "1", "--json", "-", "--json-detail", "summary", "--max-diagnostics", "3", a)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errb)
	}
	if v["schema"] != ParseSummarySchema || v["subckts"] != float64(0) || v["top_elements"] != float64(25) {
		t.Errorf("summary: %v", v)
	}
	if el := v["elements"].(map[string]any); el["res"] != float64(25) {
		t.Errorf("elements: %v", el)
	}
	if listLen(v, "diagnostics") != 3 || v["omitted_diagnostics"] != float64(20) || listLen(v, "unresolved_includes") != 23 {
		t.Errorf("diagnostics: %d listed, %v omitted, %d unresolved", listLen(v, "diagnostics"), v["omitted_diagnostics"], listLen(v, "unresolved_includes"))
	}
	if inc := v["includes"].(map[string]any); inc["not-found"] != float64(23) {
		t.Errorf("includes: %v", inc)
	}
	e, _, eb := env([]string{"parse", "--json", "-", "--json-detail", "differences", a}, nil)
	if code := Main(e); code != ExitUsage {
		t.Errorf("parse --json-detail differences: exit %d: %s", code, eb.String())
	}
}

func mustMarshal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
