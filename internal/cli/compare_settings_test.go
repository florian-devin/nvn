package cli

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Covers: REQ-EXP-002, REQ-CMP-102, REQ-CMP-103
//
// The settings rows of the settings-cross-dialect case in the text
// summary, settings.csv, the HTML report and nvn query, the same with 1
// and 4 workers; settings differences give exit code 1 unless --fail-on
// topology.
func TestCompareSettingsOutputs(t *testing.T) {
	dir, _ := filepath.Abs(filepath.Join(compareCases, "settings-cross-dialect"))
	tmp := t.TempDir()
	base := []string{"compare", "--set", "option_map=runlvl=errpreset", "--set", "ignore_options=prob*",
		"--waivers", filepath.Join(dir, "waivers.toml")}
	var csvs [2]string
	for i, j := range []string{"1", "4"} {
		out := filepath.Join(tmp, j)
		args := append(append([]string{}, base...), "-j", j, "--csv", out, "--report", filepath.Join(out, "r.html"),
			"--json", filepath.Join(out, "r.json"), filepath.Join(dir, "a"), filepath.Join(dir, "b"))
		e, stdout, stderr := env(args, nil)
		if code := Main(e); code != ExitDifferences {
			t.Fatalf("exit %d, want 1; %s", code, stderr.String())
		}
		text := stdout.String()
		for _, want := range []string{"Settings     3 differ (options: 1, parameters: 2)", "option post: flag → — (top.sp:2 / —)",
			"param dvt (library): 0 → 0.01 (models.lib:3 / top.scs:4)"} {
			if !strings.Contains(text, want) {
				t.Errorf("summary lacks %q:\n%s", want, text)
			}
		}
		b, err := os.ReadFile(filepath.Join(out, "settings.csv"))
		if err != nil {
			t.Fatal(err)
		}
		csvs[i] = string(b)
		html, _ := os.ReadFile(filepath.Join(out, "r.html"))
		if !strings.Contains(string(html), `id="t-settings"`) || !strings.Contains(string(html), "Settings differing") {
			t.Error("HTML report lacks the Settings section")
		}
	}
	if csvs[0] != csvs[1] {
		t.Error("settings.csv differs between 1 and 4 workers")
	}
	recs, err := csv.NewReader(strings.NewReader(csvs[0])).ReadAll()
	if err != nil || len(recs) != 12 || recs[0][0] != "kind" || recs[0][13] != "source_b" {
		t.Fatalf("settings.csv: %v %v", err, recs)
	}
	for _, r := range recs[1:] {
		if r[1] == "runlvl" && (r[2] != "errpreset" || r[3] != "waived" || r[4] != "mismatch") {
			t.Errorf("runlvl row %v", r)
		}
	}
	e, stdout, _ := env([]string{"query", filepath.Join(tmp, "1", "r.json"), "settings", "kind:param"}, nil)
	if code := Main(e); code != ExitOK || !strings.Contains(stdout.String(), "settings: 3 rows match") {
		t.Errorf("query settings: %d %s", code, stdout.String())
	}
	args := append(append([]string{}, base...), "--fail-on", "topology", filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	if e, _, _ := env(args, nil); Main(e) != ExitOK {
		t.Error("--fail-on topology must ignore settings")
	}
}
