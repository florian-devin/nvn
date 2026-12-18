package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// Usage errors carry a code and suggest the closest option; with
// --error-format json (or NVN_ERROR_FORMAT=json) every error line is
// a JSON object.
// Covers: REQ-CLI-026
func TestErrorCodesAndJSONErrors(t *testing.T) {
	code, _, errb := runNvn("compare", "--jsn", "x", "a", "b")
	if code != ExitUsage || !strings.Contains(errb, "unknown option --jsn (did you mean --json?) [CLI-E-UNKNOWN-OPTION]") {
		t.Errorf("text: exit %d: %s", code, errb)
	}
	code, _, errb = runNvn("compare", "--jsn", "x", "a", "b", "--error-format", "json")
	var e map[string]string
	if err := json.Unmarshal([]byte(errb), &e); err != nil || code != ExitUsage || e["code"] != "CLI-E-UNKNOWN-OPTION" ||
		e["severity"] != "error" || !strings.Contains(e["message"], "did you mean --json") {
		t.Errorf("json: exit %d, %v: %q", code, err, errb)
	}
	ev, _, errbuf := env([]string{"compare", "/no/such/a.sp", "/no/such/b.sp"}, map[string]string{"NVN_ERROR_FORMAT": "json"})
	code = Main(ev)
	if err := json.Unmarshal([]byte(errbuf.String()), &e); err != nil || code != ExitInput || e["code"] != "IN-E-NOT-FOUND" {
		t.Errorf("NVN_ERROR_FORMAT: exit %d, %v: %q", code, err, errbuf.String())
	}
	// Diagnostics printed by --strict keep their location.
	a, _ := summaryCase(t)
	_, _, errb = runNvn("parse", "--strict", "--error-format=json", "--json", filepath.Join(t.TempDir(), "x.json"), a)
	for _, l := range strings.Split(strings.TrimSpace(errb), "\n") {
		if l != "" && !strings.HasPrefix(l, "{") {
			t.Errorf("not JSON: %q", l)
		}
	}
	if code, _, errb := runNvn("compare", "--max-differences", "x", "a", "b"); !strings.Contains(errb, "[CLI-E-VALUE]") || code != ExitUsage {
		t.Errorf("bad value: exit %d: %s", code, errb)
	}
	if code, _, errb := runNvn("compare", "a", "b", "--json"); !strings.Contains(errb, "[CLI-E-MISSING-VALUE]") || code != ExitUsage {
		t.Errorf("missing value: exit %d: %s", code, errb)
	}
}

// The help topics for scripts: fields, codes, schema, JSON version and
// presets.
// Covers: REQ-CLI-026
func TestAgentHelpTopics(t *testing.T) {
	if code, out, _ := runNvn("help", "fields"); code != ExitOK || !strings.Contains(out, "devices ") || !strings.Contains(out, "nets ") {
		t.Errorf("help fields: exit %d\n%s", code, out)
	}
	if code, out, _ := runNvn("help", "fields", "nets"); code != ExitOK || !strings.Contains(out, "routside") || strings.Contains(out, "devices:") {
		t.Errorf("help fields nets: exit %d\n%s", code, out)
	}
	if code, _, _ := runNvn("help", "fields", "wires"); code != ExitUsage {
		t.Errorf("help fields wires: exit %d", code)
	}
	code, out, _ := runNvn("help", "codes", "inc-e")
	if code != ExitOK || !strings.Contains(out, "INC-E-NOT-FOUND  ") {
		t.Errorf("help codes: exit %d\n%s", code, out)
	}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(l, "INC-E-") {
			t.Errorf("help codes inc-e: %q", l)
		}
	}
	code, out, _ = runNvn("schema")
	var s map[string]any
	if err := json.Unmarshal([]byte(out), &s); err != nil || code != ExitOK || s["$id"] != "nvn.result-1.json" {
		t.Errorf("schema: exit %d, %v", code, err)
	}
	if code, out, _ := runNvn("version", "--format", "json"); code != ExitOK || strings.TrimSpace(out) != `{"version":"1.0.0"}` {
		t.Errorf("version: exit %d: %s", code, out)
	}
	code, out, _ = runNvn("presets", "list", "--format", "json")
	var p struct {
		Default string   `json:"default"`
		Builtin []string `json:"builtin"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil || code != ExitOK || p.Default == "" || len(p.Builtin) != 4 {
		t.Errorf("presets: exit %d, %v: %s", code, err, out)
	}
	for _, cmd := range []string{"compare", "parse", "query"} {
		if _, out, _ := runNvn("help", cmd); !strings.Contains(out, "Examples:") {
			t.Errorf("help %s has no examples", cmd)
		}
	}
}
