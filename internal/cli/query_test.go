package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// query runs nvn query and returns the exit code, stdout and stderr.
func runNvn(args ...string) (int, string, string) {
	e, out, errb := env(args, nil)
	code := Main(e)
	return code, out.String(), errb.String()
}

// savedResult writes the result of a compare case to a file.
func savedResult(t *testing.T, name string, extra ...string) string {
	t.Helper()
	dir := filepath.Join(compareCases, name)
	path := filepath.Join(t.TempDir(), "result.json")
	args := append([]string{"compare", "-j", "1", "--json", path, "--no-summary"}, caseArgs(t, dir)...)
	args = append(args, extra...)
	args = append(args, filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	if code, _, errb := runNvn(args...); code > ExitDifferences {
		t.Fatalf("compare %s: exit %d: %s", name, code, errb)
	}
	return path
}

// nvn query lists the differences by default, pages them, applies a
// query and a sort, and prints one row in full with --id.
// Covers: REQ-CLI-025
func TestQueryDevices(t *testing.T) {
	path := savedResult(t, "conn-difference")
	code, out, errb := runNvn("query", path)
	if code != ExitOK || !strings.HasPrefix(out, "devices: 2 rows match; 1 to 2:\n") ||
		!strings.Contains(out, "2\tconn\tnmos\tM3\tM3\tnets differ on g\n") || !strings.Contains(out, "3\ta-only\tres\tR9\t—\t") {
		t.Fatalf("default: exit %d\n%s%s", code, out, errb)
	}
	_, out, _ = runNvn("query", path, "devices", "status:identical,conn", "--limit", "2", "--sort", "id:desc")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 5 || lines[0] != `devices: 3 rows match "status:identical,conn"; 1 to 2:` || lines[1] != "id\tstatus\ttype\tA\tB\tsummary" || lines[4] != "… 1 more (--offset 2)" {
		t.Errorf("paged:\n%s", out)
	}
	_, out, _ = runNvn("query", path, "devices", "status:identical,conn", "--limit", "2", "--sort", "id:desc", "--offset", "2")
	if !strings.Contains(out, "3 to 3:\n") || strings.Contains(out, lines[2]) || strings.Contains(out, lines[3]) {
		t.Errorf("offset:\n%s", out)
	}
	var page struct {
		View  string `json:"view"`
		Total int    `json:"total"`
		Rows  []struct {
			ID     int    `json:"id"`
			Status string `json:"status"`
		} `json:"rows"`
	}
	_, out, _ = runNvn("query", path, "--format", "json", "--limit", "1")
	if err := json.Unmarshal([]byte(out), &page); err != nil || page.View != "devices" || page.Total != 2 || len(page.Rows) != 1 {
		t.Errorf("json: %v\n%s", err, out)
	}
	code, out, _ = runNvn("query", path, "devices", "--id", "2", "--format", "json")
	var row map[string]any
	if err := json.Unmarshal([]byte(out), &row); err != nil || code != ExitOK || row["explanation"] == nil || row["params"] == nil {
		t.Errorf("--id 2: exit %d, %v\n%s", code, err, out)
	}
}

// A reduced document keeps the ids of the full one.
// Covers: REQ-CLI-025, REQ-CLI-024
func TestQueryReducedResult(t *testing.T) {
	path := savedResult(t, "conn-difference", "--json-detail", "differences")
	code, out, errb := runNvn("query", path, "devices", "--id", "3")
	if code != ExitOK || !strings.Contains(out, `"path": "R9"`) {
		t.Errorf("--id 3: exit %d\n%s%s", code, out, errb)
	}
	if code, _, errb := runNvn("query", path, "devices", "--id", "0"); code != ExitUsage || !strings.Contains(errb, "identical rows were left out (--json-detail differences)") {
		t.Errorf("--id 0 (left out): exit %d: %s", code, errb)
	}
	// The rows left out are counted where a query may select them.
	if _, out, _ := runNvn("query", path, "nets"); out != "nets: 0 rows match (5 left out: --json-detail differences)\n" {
		t.Errorf("nets of a reduced result:\n%s", out)
	}
	if _, out, _ := runNvn("query", path, "devices", "status:identical"); !strings.Contains(out, "(2 left out: --json-detail differences)") {
		t.Errorf("identical devices of a reduced result:\n%s", out)
	}
	if _, out, _ := runNvn("query", path); strings.Contains(out, "left out") {
		t.Errorf("differences need no note:\n%s", out)
	}
	// A summary document has no rows: it is refused.
	summary := savedResult(t, "conn-difference", "--json-detail", "summary")
	if code, _, errb := runNvn("query", summary, "nets"); code != ExitInput || !strings.Contains(errb, "compare again with --json-detail differences [IN-E-RESULT]") {
		t.Errorf("summary: exit %d: %s", code, errb)
	}
}

// The other views, and the errors.
// Covers: REQ-CLI-025, REQ-CLI-007
func TestQueryViewsAndErrors(t *testing.T) {
	path := savedResult(t, "conn-difference", "--set", "ignore_instance_names=true")
	if code, out, _ := runNvn("query", path, "nets", "net:c"); code != ExitOK || !strings.Contains(out, "nets: 1 row matches") || !strings.Contains(out, "\tc\tc\tanchor-port") {
		t.Errorf("nets: exit %d\n%s", code, out)
	}
	if code, out, _ := runNvn("query", path, "diagnostics", "partial"); code != ExitOK || !strings.Contains(out, "\n0\t-: warning: ") ||
		!strings.Contains(out, "[CMP-W-PARTIAL-MATCH]") || strings.Contains(out, "LIB-I-MODE") {
		t.Errorf("diagnostics: exit %d\n%s", code, out)
	}
	if code, out, _ := runNvn("query", path, "diagnostics", "--id", "0"); code != ExitOK || !strings.Contains(out, `"code": "CMP-W-PARTIAL-MATCH"`) {
		t.Errorf("diagnostics --id 0: exit %d\n%s", code, out)
	}
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"query"}, ExitUsage, "needs a RESULT"},
		{[]string{"query", path, "wires"}, ExitUsage, `unknown view "wires"`},
		{[]string{"query", path, "devices", "typ:nmos"}, ExitUsage, "Did you mean `type`? [FLT-E-QUERY]\nRun 'nvn help query' for usage."},
		{[]string{"query", path, "devices", "--sort", "size"}, ExitUsage, "cannot sort by"},
		{[]string{"query", path, "library"}, ExitUsage, "not a library comparison"},
		{[]string{"query", path, "--limit", "0"}, ExitUsage, "invalid --limit"},
		{[]string{"query", path, "diagnostics", "--sort", "code"}, ExitUsage, "cannot be sorted"},
		{[]string{"query", filepath.Join(t.TempDir(), "missing.json")}, ExitInput, "IN-E-NOT-FOUND"},
	} {
		code, _, errb := runNvn(c.args...)
		if code != c.code || !strings.Contains(errb, c.msg) {
			t.Errorf("%v: exit %d, want %d with %q: %s", c.args, code, c.code, c.msg, errb)
		}
	}
	notResult := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(notResult, []byte(`{"schema":"other/1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errb := runNvn("query", notResult); code != ExitInput || !strings.Contains(errb, "IN-E-RESULT") {
		t.Errorf("not a result: exit %d: %s", code, errb)
	}
}

// A library comparison opens on the library view.
// Covers: REQ-CLI-025
func TestQueryLibrary(t *testing.T) {
	path := savedResult(t, "lib-structural")
	code, out, errb := runNvn("query", path)
	if code != ExitOK || !strings.HasPrefix(out, "library: ") || strings.Contains(out, "\tidentical\t") {
		t.Fatalf("library: exit %d\n%s%s", code, out, errb)
	}
	id := strings.SplitN(strings.Split(out, "\n")[2], "\t", 2)[0]
	if code, out, _ := runNvn("query", path, "library", "--id", id); code != ExitOK || !strings.Contains(out, `"id": "`+id+`"`) {
		t.Errorf("--id %s: exit %d\n%s", id, code, out)
	}
	if code, _, errb := runNvn("query", path, "devices"); code != ExitUsage || !strings.Contains(errb, "library comparison") {
		t.Errorf("devices of a library result: exit %d: %s", code, errb)
	}
}

// A capacitance pair found on one side only shows new or removed, not a
// percentage.
// Covers: REQ-CLI-025
func TestQueryCapsNew(t *testing.T) {
	path := savedResult(t, "schematic-vs-dspf")
	code, out, errb := runNvn("query", path, "caps", "", "--limit", "1000")
	if code != ExitOK || !strings.Contains(out, "\tnew") && !strings.Contains(out, "\tremoved") || strings.Contains(out, "+0.00%") && strings.Contains(out, "0F → ") {
		t.Errorf("caps: exit %d\n%s%s", code, out, errb)
	}
}
