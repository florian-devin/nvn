package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

const rosettaDir = "../../testdata/rosetta"

type rosettaResult struct {
	Summary struct {
		Topology    string         `json:"topology"`
		Differences int            `json:"differences"`
		Devices     map[string]any `json:"devices"`
		Capacitance struct {
			Pairs  int     `json:"pairs"`
			TotalB float64 `json:"total_b"`
		} `json:"capacitance"`
		Settings *struct {
			Identical   int `json:"identical"`
			Ignored     int `json:"ignored"`
			Differences int `json:"differences"`
		} `json:"settings"`
	} `json:"summary"`
	Devices []struct {
		Status  string `json:"status"`
		Summary string `json:"summary"`
		A       *struct {
			Path string `json:"path"`
		} `json:"a"`
	} `json:"devices"`
	Diagnostics []struct {
		Code     string `json:"code"`
		Severity string `json:"severity"`
	} `json:"diagnostics"`
}

func compareFiles(t *testing.T, a, b string, extra ...string) (rosettaResult, int) {
	t.Helper()
	args := append([]string{"compare", "--json", "-", "-j", "2"}, extra...)
	e, out, errb := env(append(args, a, b), nil)
	code := Main(e)
	var r rosettaResult
	if err := json.Unmarshal([]byte(out.String()), &r); err != nil {
		t.Fatalf("%s vs %s: %v; %s", a, b, err, errb.String())
	}
	return r, code
}

// Covers: REQ-CMP-041, REQ-PAR-020, REQ-CMP-100
//
// Every pair of schematic dialects of a Rosetta circuit compares as
// identical, and the extracted variants give the differences documented
// in testdata/rosetta/README.md (specs/quality/testing.md#fixtures).
// Settings compare as identical too: the rc-ladder options (reltol, temp)
// are written in every dialect; the HSPICE inv-chain output options
// (.option post probe) exist in that dialect only and are ignored.
func TestRosettaCompare(t *testing.T) {
	dialects := []string{"spice.cir", "hspice.sp", "eldo.cir", "cdl.cdl", "spectre.scs"}
	for _, c := range []string{"inv-chain", "sense-amp", "bitcell-array", "rc-ladder"} {
		for i, x := range dialects {
			for _, y := range dialects[i+1:] {
				r, code := compareFiles(t, filepath.Join(rosettaDir, c, x), filepath.Join(rosettaDir, c, y), "--preset", "Schematic vs schematic",
					"--set", "ignore_options=post,probe")
				if code != ExitOK || r.Summary.Differences != 0 || r.Summary.Topology != "matches" {
					t.Errorf("%s: %s vs %s: exit %d, %d differences, topology %s", c, x, y, code, r.Summary.Differences, r.Summary.Topology)
				}
				if s := r.Summary.Settings; s == nil || s.Differences != 0 || c == "rc-ladder" && s.Identical < 2 {
					t.Errorf("%s: %s vs %s: settings %+v", c, x, y, s)
				}
				for _, d := range r.Diagnostics {
					if d.Severity != "info" {
						t.Errorf("%s: %s vs %s: %s", c, x, y, d.Code)
					}
				}
			}
		}
	}
	// inv-chain: the first pull-up of the extraction is narrower.
	r, code := compareFiles(t, filepath.Join(rosettaDir, "inv-chain/spice.cir"), filepath.Join(rosettaDir, "inv-chain/extracted.dspf"))
	if code != ExitDifferences || r.Summary.Topology != "matches" || r.Summary.Differences != 1 {
		t.Fatalf("inv-chain extracted: exit %d, %+v", code, r.Summary)
	}
	for _, d := range r.Devices {
		if d.Status != "identical" && (d.A.Path != "X1.M1" || d.Summary != "w 2u → 1u") {
			t.Errorf("inv-chain extracted: %s %s %s", d.Status, d.A.Path, d.Summary)
		}
	}
	if p := r.Summary.Capacitance; p.Pairs != 4 || !near(p.TotalB, 0.80e-15) {
		t.Errorf("inv-chain capacitance %+v", p)
	}
	// sense-amp: identical devices; coupling and ground capacitance on B.
	r, _ = compareFiles(t, filepath.Join(rosettaDir, "sense-amp/spice.cir"), filepath.Join(rosettaDir, "sense-amp/extracted.scs"))
	if r.Summary.Topology != "matches" || r.Summary.Differences != 0 || r.Summary.Capacitance.Pairs != 3 || !near(r.Summary.Capacitance.TotalB, 1.713e-15) {
		t.Errorf("sense-amp extracted: %+v", r.Summary)
	}
}

func near(a, b float64) bool { return a > b*0.999 && a < b*1.001 }

// Covers: REQ-CLI-007
func TestCompareExitCodes(t *testing.T) {
	a := filepath.Join(compareCases, "param-tolerance/a")
	b := filepath.Join(compareCases, "param-tolerance/b")
	cases := []struct {
		args []string
		code int
	}{
		{[]string{a, a}, ExitOK},
		{[]string{a, b}, ExitDifferences},
		{[]string{"--fail-on", "never", a, b}, ExitOK},
		{[]string{"--fail-on", "topology", a, b}, ExitOK},
		{[]string{"--fail-on", "topology", filepath.Join(compareCases, "extra-device/a"), filepath.Join(compareCases, "extra-device/b")}, ExitDifferences},
		{[]string{"--top-a", "nosuchcell", a, b}, ExitInput},
		{[]string{"--preset", "nosuch", a, b}, ExitUsage},
		// param-tolerance is flat: the per-subcircuit mode is refused (REQ-CMP-021).
		{[]string{"--set", "hierarchy=per_subckt", a, b}, ExitUsage},
		{[]string{"--set", "hierarchy=per_subckt", filepath.Join(compareCases, "per-subckt/a"), filepath.Join(compareCases, "per-subckt/b")}, ExitDifferences},
		{[]string{"--set", "netlist.b.scale=x", a, b}, ExitUsage},
		{[]string{"--strict", "--set", "ignore_instance_names=true", filepath.Join(compareCases, "conn-difference/a"), filepath.Join(compareCases, "conn-difference/b")}, ExitInput},
	}
	for _, c := range cases {
		e, _, errb := env(append([]string{"compare", "--no-summary"}, c.args...), nil)
		if got := Main(e); got != c.code {
			t.Errorf("nvn compare %s: exit %d, want %d; %s", strings.Join(c.args, " "), got, c.code, errb.String())
		}
	}
}

func TestCompareSummary(t *testing.T) {
	e, out, _ := env([]string{"compare", "-j", "1", filepath.Join(compareCases, "mos-merge/a"), filepath.Join(compareCases, "mos-merge/b")}, nil)
	e.Host = fakeHost(t)
	if code := Main(e); code != ExitDifferences {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"Topology matches · 1 differences", "Devices      4 matched of 4 rows: 3 identical, 1 mismatch", "mismatch  nmos   MN_sa3", "Σw 1.6u → 1.52u (2 merged)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary misses %q:\n%s", want, out.String())
		}
	}
}

// Covers: REQ-CMP-080, REQ-CMP-083, REQ-CMP-084, REQ-CMP-085, REQ-CMP-086, REQ-CMP-087
//
// The library Rosetta case (testdata/rosetta/library) writes one model
// library in hspice, eldo and spectre: every pair is detected as two
// libraries and compares with zero differences.
func TestRosettaLibraryCompare(t *testing.T) {
	files := []string{"hspice.lib", "eldo.lib", "spectre.scs"}
	for i, x := range files {
		for _, y := range files[i+1:] {
			args := []string{"compare", "--json", "-", "-j", "2", filepath.Join(rosettaDir, "library", x), filepath.Join(rosettaDir, "library", y)}
			e, out, errb := env(args, nil)
			code := Main(e)
			var r struct {
				Mode    string `json:"mode"`
				Library struct {
					Summary struct {
						Differences int `json:"differences"`
						Models      struct {
							Identical int `json:"identical"`
						} `json:"models"`
						Subckts struct {
							Identical int `json:"identical"`
						} `json:"subckts"`
					} `json:"summary"`
				} `json:"library"`
				Diagnostics []struct {
					Code, Severity, Message string
				} `json:"diagnostics"`
			}
			if err := json.Unmarshal([]byte(out.String()), &r); err != nil {
				t.Fatalf("%s vs %s: %v; %s", x, y, err, errb.String())
			}
			if code != ExitOK || r.Mode != "libraries" || r.Library.Summary.Differences != 0 || r.Library.Summary.Models.Identical != 6 ||
				r.Library.Summary.Subckts.Identical != 2 {
				t.Errorf("%s vs %s: exit %d, mode %q, %+v", x, y, code, r.Mode, r.Library.Summary)
			}
			for _, d := range r.Diagnostics {
				if d.Severity != "info" {
					t.Errorf("%s vs %s: %s %s", x, y, d.Code, d.Message)
				}
			}
		}
	}
}
