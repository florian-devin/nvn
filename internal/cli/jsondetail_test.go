package cli

import (
	"encoding/json"
	"fmt"
	"os"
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
	if listLen(v, "diagnostics") != 3 || v["omitted_diagnostics"] != float64(20) ||
		listLen(v, "unresolved_includes") != 3 || v["omitted_unresolved_includes"] != float64(20) {
		t.Errorf("diagnostics: %d listed, %v omitted, %d unresolved, %v omitted", listLen(v, "diagnostics"), v["omitted_diagnostics"],
			listLen(v, "unresolved_includes"), v["omitted_unresolved_includes"])
	}
	if inc := v["includes"].(map[string]any); inc["not-found"] != float64(23) {
		t.Errorf("includes: %v", inc)
	}
	e, _, eb := env([]string{"parse", "--json", "-", "--json-detail", "differences", a}, nil)
	if code := Main(e); code != ExitUsage {
		t.Errorf("parse --json-detail differences: exit %d: %s", code, eb.String())
	}
}

// includesCase writes two sides whose top file includes n files.
func includesCase(t *testing.T, n int) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, side := range []string{"a", "b"} {
		d := filepath.Join(dir, side)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		var top strings.Builder
		top.WriteString("* top\n")
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("part_with_a_rather_long_file_name_%04d.sp", i)
			fmt.Fprintf(&top, ".include %s\n", name)
			if err := os.WriteFile(filepath.Join(d, name), []byte(fmt.Sprintf("R%d n%d n%d 1k\n", i, i, i+1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(d, "top.sp"), []byte(top.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "a", "top.sp"), filepath.Join(dir, "b", "top.sp")
}

// The summary documents do not grow with the number of input files.
// Covers: REQ-CLI-024
func TestJSONSummaryBoundedByFiles(t *testing.T) {
	a, b := includesCase(t, 300)
	e, out, errb := env([]string{"compare", "-j", "1", "--json", "-", "--json-detail", "summary", a, b}, nil)
	Main(e)
	if n := len(out.String()); n > 4000 {
		t.Errorf("compare summary: %d bytes; stderr: %s", n, errb.String())
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out.String()), &v); err != nil {
		t.Fatal(err)
	}
	if om := v["omitted"].(map[string]any); om["files"] != float64(600) {
		t.Errorf("compare summary: omitted %v", om)
	}
	if files := v["inputs"].(map[string]any)["a"].(map[string]any)["files"].([]any); len(files) != 1 {
		t.Errorf("compare summary: %d files of A", len(files))
	}
	p, code, _ := decodeJSON(t, "parse", "-j", "1", "--json", "-", "--json-detail", "summary", a)
	if code != ExitOK || listLen(p, "files") != 1 || p["omitted_files"] != float64(300) || len(mustMarshal(p)) > 4000 {
		t.Errorf("parse summary: exit %d, %d files, %v omitted, %d bytes", code, listLen(p, "files"), p["omitted_files"], len(mustMarshal(p)))
	}
}

// A folder of many files: the summaries list at most --max-diagnostics
// entry files.
// Covers: REQ-CLI-024
func TestJSONSummaryBoundedByFolder(t *testing.T) {
	dir := t.TempDir()
	for _, side := range []string{"a", "b"} {
		d := filepath.Join(dir, side)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 111; i++ {
			text := fmt.Sprintf("* part\n.subckt cell_with_a_long_name_%04d a b\nR1 a b 1k\n.ends\n", i)
			if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("part_with_a_rather_long_file_name_%04d.sp", i)), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	args := []string{"compare", "-j", "1", "--json", "-", "--json-detail", "summary", "--top-a", "cell_with_a_long_name_0000",
		"--top-b", "cell_with_a_long_name_0000", a, b}
	v, _, _ := decodeJSON(t, args...)
	if files := v["inputs"].(map[string]any)["a"].(map[string]any)["files"].([]any); len(files) != 20 {
		t.Errorf("compare summary: %d files of A", len(files))
	}
	if om := v["omitted"].(map[string]any); om["files"] != float64(2*91) {
		t.Errorf("compare summary: omitted %v", om)
	}
	v, _, errb := decodeJSON(t, append(args, "--max-diagnostics", "5")...)
	if n := len(mustMarshal(v)); n > 6000 {
		t.Errorf("compare summary, 5 files and diagnostics: %d bytes; stderr: %s", n, errb)
	}
	p, _, _ := decodeJSON(t, "parse", "-j", "1", "--json", "-", "--json-detail", "summary", "--max-diagnostics", "5", a)
	if listLen(p, "files") != 5 || p["omitted_files"] != float64(106) || len(mustMarshal(p)) > 6000 {
		t.Errorf("parse summary: %d files, %v omitted, %d bytes", listLen(p, "files"), p["omitted_files"], len(mustMarshal(p)))
	}
}

// --json-detail needs --json; nvn parse --sections ignores it.
// Covers: REQ-CLI-024
func TestJSONDetailUsage(t *testing.T) {
	dir := filepath.Join(compareCases, "conn-difference")
	for _, args := range [][]string{
		{"compare", "--json-detail", "summary", filepath.Join(dir, "a"), filepath.Join(dir, "b")},
		{"parse", "--json-detail", "summary", filepath.Join(dir, "a")},
	} {
		e, _, errb := env(args, nil)
		if code := Main(e); code != ExitUsage || !strings.Contains(errb.String(), "--json-detail needs --json") {
			t.Errorf("%v: exit %d: %s", args, code, errb.String())
		}
	}
	lib := filepath.Join(compareCases, "lib-structural", "a", "models.lib")
	e, _, errb := env([]string{"parse", "--sections", "--json", "-", "--json-detail", "differences", lib}, nil)
	if code := Main(e); code == ExitUsage {
		t.Errorf("parse --sections --json-detail differences: exit %d: %s", code, errb.String())
	}
}

// Library mode: differences keeps the library rows that differ, --view
// selects library rows, summary writes none.
// Covers: REQ-CLI-024
func TestLibraryJSONDetail(t *testing.T) {
	dir := filepath.Join(compareCases, "lib-structural")
	base := []string{"compare", "-j", "1", "--json", "-", filepath.Join(dir, "a"), filepath.Join(dir, "b")}
	rows := func(v map[string]any) []any {
		l, _ := v["library"].(map[string]any)["rows"].([]any)
		return l
	}
	all, _, _ := decodeJSON(t, base...)
	total := len(rows(all))
	diffs, _, _ := decodeJSON(t, append(base, "--json-detail", "differences")...)
	identical := 0
	for _, r := range rows(all) {
		if r.(map[string]any)["status"] == "identical" {
			identical++
		}
	}
	if identical == 0 || len(rows(diffs)) != total-identical || diffs["omitted"].(map[string]any)["library_rows"] != float64(identical) {
		t.Errorf("differences: %d of %d rows (%d identical), omitted %v", len(rows(diffs)), total, identical, diffs["omitted"])
	}
	for _, r := range rows(diffs) {
		if r.(map[string]any)["status"] == "identical" {
			t.Errorf("differences: identical row %v", r.(map[string]any)["id"])
		}
	}
	view, _, errb := decodeJSON(t, append(base, "--view", "kind:model")...)
	for _, r := range rows(view) {
		if r.(map[string]any)["kind"] != "model" {
			t.Errorf("--view kind:model: row of kind %v", r.(map[string]any)["kind"])
		}
	}
	if len(rows(view)) == 0 || len(rows(view)) == total {
		t.Errorf("--view kind:model: %d of %d rows; stderr: %s", len(rows(view)), total, errb)
	}
	sum, _, _ := decodeJSON(t, append(base, "--json-detail", "summary")...)
	if len(rows(sum)) != 0 || sum["omitted"].(map[string]any)["library_rows"] != float64(total) {
		t.Errorf("summary: %d rows, omitted %v", len(rows(sum)), sum["omitted"])
	}
}

func mustMarshal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
