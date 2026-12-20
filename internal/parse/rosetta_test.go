package parse

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

const rosettaDir = "../../testdata/rosetta"

// rosettaDialects maps the schematic file names of the Rosetta set to
// their dialect.
var rosettaDialects = map[string]ir.Dialect{
	"spice.cir": ir.Spice, "hspice.sp": ir.HSpice, "eldo.cir": ir.Eldo, "cdl.cdl": ir.CDL, "spectre.scs": ir.Spectre,
}

// canonical writes the parts of a netlist that must be the same in every
// dialect: definitions, ports, parameters, elements and model kinds, with
// names compared without case and no source locations.
func canonical(nl *ir.Netlist) string {
	var b strings.Builder
	num := func(v ir.Value) string {
		if v.IsNum {
			return strconv.FormatFloat(v.Num, 'g', 12, 64)
		}
		if v.Expr != nil {
			return strings.ToLower(v.Expr.Text())
		}
		return strings.ToLower(v.Raw)
	}
	low := func(ss []string) string { return strings.ToLower(strings.Join(ss, " ")) }
	scope := func(s *ir.Subckt) {
		var ps []string
		for _, p := range s.Params {
			ps = append(ps, strings.ToLower(p.Name)+"="+num(p.Default))
		}
		sort.Strings(ps)
		fmt.Fprintf(&b, "subckt %s (%s) %s\n", strings.ToLower(s.Name), low(s.Ports), strings.Join(ps, " "))
		var es []string
		for _, e := range s.Elements {
			var params []string
			for _, p := range e.Params {
				params = append(params, strings.ToLower(p.Name)+"="+num(p.Value))
			}
			sort.Strings(params)
			v := ""
			if e.Value != nil {
				v = num(*e.Value)
			}
			es = append(es, fmt.Sprintf("  %s %s (%s) %s %s %s", strings.ToLower(e.Name), e.Kind, low(e.Nodes),
				strings.ToLower(e.Master), v, strings.Join(params, " ")))
		}
		sort.Strings(es)
		b.WriteString(strings.Join(es, "\n") + "\n")
	}
	scope(nl.Top)
	for _, k := range sortedKeys(nl.Subckts) {
		scope(nl.Subckts[k])
	}
	var ms []string
	for _, m := range nl.Models {
		ms = append(ms, strings.ToLower(m.Name)+":"+string(m.Kind))
	}
	sort.Strings(ms)
	b.WriteString("models " + strings.Join(ms, " ") + "\n")
	// Effective options with a value (flags are output switches of one
	// simulator) and global parameters (REQ-PAR-060, REQ-PAR-062).
	var ss []string
	for _, s := range nl.OptionSettings() {
		if !s.Def.Flag && s.Def.Origin == "" {
			ss = append(ss, s.Key+"="+num(s.Def.Value))
		}
	}
	for _, s := range nl.ParamSettings() {
		ss = append(ss, "param "+s.Key+"="+num(s.Def.Default))
	}
	b.WriteString("settings " + strings.Join(ss, " ") + "\n")
	return b.String()
}

func loadRosetta(t *testing.T, path string, d ir.Dialect, cs int64, workers int) *ir.Netlist {
	t.Helper()
	o := DefaultOptions()
	o.Entries = []string{path}
	o.Dialect = d
	o.ChunkSize, o.Pool = cs, parallel.New(workers)
	nl := Load(o)
	for _, dg := range nl.Diags {
		if dg.Severity != ir.SevInfo {
			t.Errorf("%s: %s", filepath.Base(path), dg.Message)
		}
	}
	return nl
}

// Every schematic dialect of a Rosetta circuit parses to the same IR.
//
// Covers: REQ-PAR-020, REQ-PAR-030, REQ-PAR-031, REQ-IN-010, REQ-PAR-060, REQ-PAR-062
func TestRosettaSchematics(t *testing.T) {
	circuits, _ := filepath.Glob(filepath.Join(rosettaDir, "*"))
	n := 0
	for _, c := range circuits {
		if st, err := os.Stat(c); err != nil || !st.IsDir() || filepath.Base(c) == "library" {
			continue // the library Rosetta case is a model library, compared in internal/cli
		}
		n++
		t.Run(filepath.Base(c), func(t *testing.T) {
			want, wantName := "", ""
			for _, name := range []string{"spice.cir", "hspice.sp", "eldo.cir", "cdl.cdl", "spectre.scs"} {
				p := filepath.Join(c, name)
				if _, err := os.Stat(p); err != nil {
					t.Errorf("missing %s", name)
					continue
				}
				got := canonical(loadRosetta(t, p, rosettaDialects[name], 1<<20, 1))
				// Detection without forcing finds the same dialect.
				if d := loadRosetta(t, p, "", 1<<20, 1).Files[0].Dialect; d != rosettaDialects[name] {
					t.Errorf("%s detected as %s", name, d)
				}
				if small := canonical(loadRosetta(t, p, rosettaDialects[name], 64, 4)); small != got {
					t.Errorf("%s: 64-byte chunks give another IR", name)
				}
				if want == "" {
					want, wantName = got, name
					continue
				}
				if got != want {
					t.Errorf("%s differs from %s:\n%s", name, wantName, firstDiff([]byte(want), []byte(got)))
				}
			}
		})
	}
	if n < 4 {
		t.Errorf("only %d Rosetta circuits", n)
	}
}

// expectedPairs are the parasitic totals of the extracted variants
// (testdata/rosetta/README.md).
var expectedPairs = map[string]struct {
	resistors int64
	pairs     map[[2]string]string // nets (by key order) → sum in units of 1e-24 F
	devices   int
}{
	"inv-chain/extracted.dspf": {6, map[[2]string]string{
		{"n1", "VSS"}: "300000000", {"n1", "n2"}: "50000000", {"n2", "VSS"}: "250000000", {"out", "VSS"}: "200000000"}, 6},
	"sense-amp/extracted.scs": {4, map[[2]string]string{
		{"bl", "blb"}: "913000000", {"bl", "vss"}: "400000000", {"blb", "vss"}: "400000000"}, 7},
}

// Extracted variants: designed devices only, on named nets, with the
// documented parasitic totals.
//
// Covers: REQ-CMP-030, REQ-CMP-033, REQ-CMP-060, REQ-DIA-001
func TestRosettaExtracted(t *testing.T) {
	for name, exp := range expectedPairs {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(rosettaDir, name)
			nl := loadRosetta(t, p, "", 1<<20, 1)
			var s *ir.Subckt
			for _, x := range nl.Subckts {
				if x.Parasitics != nil {
					s = x
				}
			}
			if s == nil {
				t.Fatal("no parasitics")
			}
			if s.Parasitics.Resistors != exp.resistors || s.Parasitics.Unfolded != 0 {
				t.Errorf("resistors: %d (%d unfolded)", s.Parasitics.Resistors, s.Parasitics.Unfolded)
			}
			got := map[[2]string]string{}
			for _, cp := range s.Parasitics.CapPairs {
				got[cp.Nets] = cp.Sum.Units()
			}
			if fmt.Sprint(got) != fmt.Sprint(exp.pairs) {
				t.Errorf("pairs: %v\nwant   %v", got, exp.pairs)
			}
			if len(s.Elements) != exp.devices {
				t.Errorf("%d elements, want %d designed devices", len(s.Elements), exp.devices)
			}
			for _, e := range s.Elements {
				for _, n := range e.Nodes {
					if strings.Contains(n, ":") {
						t.Errorf("%s: node %s not folded", e.Name, n)
					}
				}
			}
			ref := canonical(nl)
			if small := canonical(loadRosetta(t, p, "", 64, 4)); small != ref {
				t.Errorf("64-byte chunks give another IR:\n%s", firstDiff([]byte(ref), []byte(small)))
			}
		})
	}
}
