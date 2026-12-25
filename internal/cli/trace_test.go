package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/trace"
)

const traceDir = "../../testdata/trace"

func traceCases(t *testing.T) map[string][]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(traceDir, "cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" || l[0] == '#' {
			continue
		}
		name, args, _ := strings.Cut(l, ":")
		f := strings.Fields(args)
		f[0] = filepath.Join(traceDir, f[0])
		out[name] = append([]string{"trace"}, f...)
	}
	return out
}

// The text of nvn trace on small circuits, with one worker and several.
// Covers: REQ-CLI-033, REQ-CLI-034, REQ-CLI-035, REQ-CLI-036, REQ-CLI-037,
// REQ-CLI-038, REQ-CLI-039, REQ-CLI-040
func TestTraceGolden(t *testing.T) {
	for name, args := range traceCases(t) {
		t.Run(name, func(t *testing.T) {
			var first string
			for _, j := range []string{"1", "4"} {
				code, out, errb := runNvn(append(args, "-j", j)...)
				got := fmt.Sprintf("%s%sexit %d\n", errb, out, code)
				abs, _ := filepath.Abs(traceDir)
				got = strings.NewReplacer(traceDir+"/", "", abs+"/", "").Replace(got)
				if first == "" {
					first = got
				} else if got != first {
					t.Errorf("-j %s changes the answer:\n%s", j, got)
				}
			}
			file := filepath.Join(traceDir, name+".txt")
			if *update {
				if err := os.WriteFile(file, []byte(first), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, _ := os.ReadFile(file)
			if first != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", first, want)
			}
		})
	}
}

// A schematic and its extraction give the same stages.
// Covers: REQ-CLI-033
func TestTraceExtraction(t *testing.T) {
	c := traceCases(t)
	_, sch, _ := runNvn(c["flat_sch"]...)
	_, pex, _ := runNvn(c["flat_dspf"]...)
	if sch != pex || !strings.Contains(sch, "NAND2") {
		t.Errorf("schematic:\n%s\nextraction:\n%s", sch, pex)
	}
}

// The function computed back from the output of each combinational IHP
// cell to its ports is the one its name says.
// Covers: REQ-CLI-037
func TestTraceStandardCells(t *testing.T) {
	const lib = "../../testdata/external/ihp-open-pdk/sg13g2_stdcell.cdl"
	b := func(x bool) int {
		if x {
			return 1
		}
		return 0
	}
	all := func(v []int) int { return b(!strings.Contains(fmt.Sprint(v), "0")) }
	any := func(v []int) int { return b(strings.Contains(fmt.Sprint(v), "1")) }
	type fn = func(v []int) int // the inputs by name order
	cells := map[string]fn{
		"inv_1": func(v []int) int { return 1 - v[0] }, "buf_16": func(v []int) int { return v[0] },
		"a21oi_1":  func(v []int) int { return 1 - (v[0]&v[1] | v[2]) },
		"a21o_2":   func(v []int) int { return v[0]&v[1] | v[2] },
		"a22oi_1":  func(v []int) int { return 1 - (v[0]&v[1] | v[2]&v[3]) },
		"a221oi_1": func(v []int) int { return 1 - (v[0]&v[1] | v[2]&v[3] | v[4]) },
		"o21ai_1":  func(v []int) int { return 1 - (v[0]|v[1])&v[2] },
		"mux2_1":   func(v []int) int { return v[v[2]] },
		"mux4_1":   func(v []int) int { return v[v[4]+2*v[5]] },
		"xor2_1":   func(v []int) int { return v[0] ^ v[1] }, "xnor2_1": func(v []int) int { return 1 - v[0] ^ v[1] },
		"nand2b_1": func(v []int) int { return 1 - (1-v[0])&v[1] }, "nor2b_1": func(v []int) int { return (1 - v[0]) & v[1] },
		"nand3b_1": func(v []int) int { return 1 - (1-v[0])&v[1]&v[2] },
	}
	for _, n := range []string{"2", "3", "4"} {
		cells["and"+n+"_1"], cells["or"+n+"_1"] = all, any
		cells["nand"+n+"_1"] = func(v []int) int { return 1 - all(v) }
		cells["nor"+n+"_1"] = func(v []int) int { return 1 - any(v) }
	}
	for name, want := range cells {
		out := "Y"
		if !regexp.MustCompile(`^(inv|nand|nor|xnor|a2+1?oi|o21ai|a221oi)`).MatchString(name) {
			out = "X"
		}
		code, text, errb := runNvn("trace", lib, "--top", "sg13g2_"+name, "--node", out, "--depth", "20", "--json", "-")
		var r trace.Result
		if code != ExitOK || json.Unmarshal([]byte(text), &r) != nil {
			t.Errorf("%s: exit %d %s", name, code, errb)
			continue
		}
		stages := map[string]*trace.Stage{}
		var ports []string
		for _, s := range r.Nodes[0].Stages {
			stages[s.Net] = s
			if len(s.Drivers) == 1 && s.Drivers[0].Kind == trace.KindPort {
				ports = append(ports, s.Net)
			}
			if len(s.Passes)+len(s.Loads) > 0 && name != "mux4_1" {
				t.Errorf("%s: %s has pass gates", name, s.Net)
			}
		}
		sortStrings(ports)
		for m := 0; m < 1<<len(ports); m++ {
			val, in := map[string]int{}, make([]int, len(ports))
			for i, p := range ports {
				in[i] = m >> i & 1
				val[p] = in[i]
			}
			if got := evalNet(out, stages, val); got != want(in) {
				t.Errorf("%s: %s = %d for %v %v, want %d\n%+v", name, out, got, ports, in, want(in), stages[out])
				break
			}
		}
	}
}

func sortStrings(l []string) {
	for i := range l {
		for j := i; j > 0 && l[j] < l[j-1]; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

// evalNet evaluates the equations of a trace for values of the ports.
func evalNet(n string, stages map[string]*trace.Stage, val map[string]int) int {
	if v, ok := val[n]; ok {
		return v
	}
	s := stages[n]
	if s == nil {
		return -1
	}
	if len(s.Drivers) == 0 || s.Drivers[0].Kind != trace.KindGate {
		for _, p := range s.Passes {
			if evalNet(p.Controls[0].Net, stages, val) == p.Controls[0].Level {
				return evalNet(p.Net, stages, val)
			}
		}
		return -1
	}
	return evalExpr(s.Drivers[0].Equation, func(x string) int { return evalNet(x, stages, val) })
}

// evalExpr evaluates an expression of names, !, &, | and parentheses.
func evalExpr(s string, name func(string) int) int {
	tok := regexp.MustCompile(`[!&|()]|[^!&|() ]+`).FindAllString(s, -1)
	var or func() int
	factor := func() int {
		neg := 0
		for tok[0] == "!" {
			neg, tok = 1-neg, tok[1:]
		}
		x := tok[0]
		tok = tok[1:]
		v := 0
		if x == "(" {
			v = or()
			tok = tok[1:]
		} else {
			v = name(x)
		}
		return v ^ neg
	}
	and := func() int {
		v := factor()
		for len(tok) > 0 && tok[0] == "&" {
			tok = tok[1:]
			v &= factor()
		}
		return v
	}
	or = func() int {
		v := and()
		for len(tok) > 0 && tok[0] == "|" {
			tok = tok[1:]
			v |= and()
		}
		return v
	}
	return or()
}

// Usage errors, unknown nets and the JSON document.
// Covers: REQ-CLI-033, REQ-CLI-040
func TestTraceCommand(t *testing.T) {
	f := filepath.Join(traceDir, "latch.sp")
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"trace", f}, ExitUsage, "--node"},
		{[]string{"trace", "--node", "x"}, ExitUsage, "path"},
		{[]string{"trace", f, "--node", "x", "--depth", "0"}, ExitUsage, "--depth"},
		{[]string{"trace", f + "x", "--node", "x"}, ExitInput, "IN-E-NOT-FOUND"},
		{[]string{"trace", f, "--node", "xx"}, ExitInput, "TRC-E-NODE"},
		{[]string{"trace", f, "--node", "x", "--supply", "nope"}, ExitInput, "TRC-E-NODE"},
		{[]string{"trace", f, "--node", "x", "--top", "nope"}, ExitInput, "ELAB-E-NO-TOP"},
		{[]string{"trace", f, "--node", "x", "--set", "netlist.top=top"}, ExitOK, ""},
	} {
		code, _, errb := runNvn(c.args...)
		if code != c.code || !strings.Contains(errb, c.msg) {
			t.Errorf("%v: exit %d (want %d): %s", c.args, code, c.code, errb)
		}
	}
	path := filepath.Join(t.TempDir(), "t.json")
	if code, out, errb := runNvn("trace", f, "--node", "x", "--json", path); code != ExitOK || !strings.Contains(out, "INV") {
		t.Fatalf("exit %d %s%s", code, out, errb)
	}
	b, _ := os.ReadFile(path)
	var r trace.Result
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	s := r.Nodes[0].Stages[0]
	want := []trace.Control{{Net: "ck", Level: 1, Type: "nmos"}, {Net: "ckb", Level: 0, Type: "pmos"}}
	if r.Schema != trace.Schema || s.Drivers[0].Equation != "!q" || len(s.Passes) != 1 || s.Passes[0].Net != "d" ||
		!s.Passes[0].Transmission || !reflect.DeepEqual(s.Passes[0].Controls, want) {
		t.Errorf("%s", b)
	}
}
