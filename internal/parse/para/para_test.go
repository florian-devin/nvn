package para

import (
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"testing"

	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
)

// The hand-written default sub-node matcher is the default pattern.
func TestDefaultSubnodeMatchesPattern(t *testing.T) {
	re := regexp.MustCompile(DefaultSubnodePattern)
	for _, s := range []string{"BL:3", "BL#3", "a.n2", "a.n", "x.n12", "a:1:2", "n1", ":3", "#3", ".n3",
		"net", "a:b12", "a_45_443#", "BL:", "XI0/MN12:D", "a.n2b", "aa.nn3", "q#12#7", "0"} {
		want := ""
		if m := re.FindStringSubmatch(s); m != nil {
			want = m[1]
		}
		got, ok := defaultSubnode(s)
		if got != want || ok != (want != "") {
			t.Errorf("%q: got %q %v, want %q", s, got, ok, want)
		}
	}
}

// A.n2 is a sub-node of A only in a file of Magic, and only when the user
// chose no pattern.
//
// Covers: REQ-PAR-035
func TestMagicSubnodes(t *testing.T) {
	rules := DefaultRules()
	own := rules
	own.Magic = false
	for _, x := range []struct {
		f     File
		rules *Rules
		node  string
		want  string
	}{
		{File{Magic: true}, &rules, "x1.n2", "x1"}, {File{}, &rules, "x1.n2", "x1.n2"}, {File{Magic: true}, &own, "x1.n2", "x1.n2"},
		{File{Magic: true}, &rules, "x1.n2b", "x1.n2b"}, {File{Magic: true}, &rules, ".n2", ".n2"}, {File{Magic: true}, &rules, "BL#3", "BL"},
	} {
		if got, _ := x.f.Candidate(x.node, x.rules); got != x.want || x.f.IsSubnode(x.node, x.rules) != (x.want != x.node) {
			t.Errorf("%+v, %s: got %s, want %s", x.f, x.node, got, x.want)
		}
	}
}

func TestDefaultNameMatchesPatterns(t *testing.T) {
	m, _ := NameMatcher(DefaultNamePatterns)
	for _, s := range []string{"R1", "C1", "RR0", "CC0", "r_12", "C_1184", "R_par_2194", "c_parx", "r_", "r_1a", "rpar", "x_1"} {
		if got, want := defaultName(s), m(s); got != want {
			t.Errorf("%q: got %v, want %v", s, got, want)
		}
	}
}

func TestKeepTop(t *testing.T) {
	var top []ir.Contributor
	for i, v := range []float64{3, 1, 4, 1, 5, 9, 2, 6} {
		keepTop(&top, ir.Contributor{Name: fmt.Sprint("c", i), Value: v, Loc: ir.Loc{Line: int32(i + 1)}}, 4, true)
	}
	got := fmt.Sprint(top[0].Value, top[1].Value, top[2].Value, top[3].Value)
	if len(top) != 4 || got != "9 6 5 4" {
		t.Errorf("top: %v", top)
	}
	// Ties keep source order.
	top = nil
	keepTop(&top, ir.Contributor{Name: "b", Value: 1, Loc: ir.Loc{Line: 2}}, 2, true)
	keepTop(&top, ir.Contributor{Name: "a", Value: 1, Loc: ir.Loc{Line: 1}}, 2, true)
	keepTop(&top, ir.Contributor{Name: "c", Value: 1, Loc: ir.Loc{Line: 3}}, 2, true)
	if top[0].Name != "a" || top[1].Name != "b" {
		t.Errorf("ties: %v", top)
	}
}

func elem(name string, kind byte, a, b string, v float64, line int) *Element {
	return &Element{Name: name, Kind: kind, Nodes: [2]string{a, b}, Value: ir.Value{Num: v, IsNum: true}, Loc: ir.Loc{Line: int32(line)}}
}

// Covers: REQ-CMP-030, REQ-CMP-031
func TestFoldStrategies(t *testing.T) {
	rules := DefaultRules()
	rd := &Reducer{Rules: &rules, File: &File{}}
	r := &Run{}
	rd.Add(r, elem("R1", 'r', "a", "a:1", 1, 1))   // naming
	rd.Add(r, elem("R2", 'r', "a:1", "n7", 1, 2))  // n7: network
	rd.Add(r, elem("R3", 'r', "n7", "m1:d", 1, 3)) // m1:d: instance pin, network
	rd.Add(r, elem("R4", 'r', "n7", "b", 1, 4))    // would join a and b: kept
	rd.Add(r, elem("C1", 'c', "n7", "b:2", 1e-15, 5))
	rd.Add(r, elem("C2", 'c', "a:1", "n7", 1e-15, 6)) // intra-net after folding
	sc := &Scope{Ports: []string{"a", "b"}, Runs: []*Run{r}}
	f := Fold(sc, &rules, func(yield func(string)) { yield("m1:d") })
	if len(f.Kept) != 1 || f.Kept[0].Name != "R4" {
		t.Fatalf("kept: %+v", f.Kept)
	}
	if len(f.P.CapPairs) != 1 || f.P.CapPairs[0].Nets != [2]string{"a", "b"} || f.P.IntraNet != 1 {
		t.Errorf("pairs: %+v, intra %d", f.P.CapPairs, f.P.IntraNet)
	}
	if f.P.NetworkNodes != 2 {
		t.Errorf("network nodes: %d", f.P.NetworkNodes)
	}
	if n, ok := f.Net("m1:d", &File{}); !ok || n != "a" {
		t.Errorf("m1:d → %q %v", n, ok)
	}
	if n, ok := f.Net("b:5", &File{}); !ok || n != "b" {
		t.Errorf("b:5 → %q %v (a sub-node of b)", n, ok)
	}
	if n, ok := f.Net("b", &File{}); ok {
		t.Errorf("b → %q (unchanged)", n)
	}
}

// Capacitor statements in any order, split into any runs, give the same
// sums and counts (REQ-CMP-062).
//
// Covers: REQ-CMP-062
func TestFoldOrderFree(t *testing.T) {
	rules := DefaultRules()
	rng := rand.New(rand.NewSource(7))
	var els []*Element
	for i := 0; i < 2000; i++ {
		a := fmt.Sprintf("n%d:%d", rng.Intn(20), rng.Intn(50))
		b := fmt.Sprintf("n%d:%d", rng.Intn(20), rng.Intn(50))
		els = append(els, elem(fmt.Sprint("C", i), 'c', a, b, rng.Float64()*1e-15, i+1))
	}
	sums := func(runs int) string {
		rd := &Reducer{Rules: &rules, File: &File{}}
		rs := make([]*Run, runs)
		for i := range rs {
			rs[i] = &Run{}
		}
		for i, e := range els {
			rd.Add(rs[i%runs], e)
		}
		ports := []string{}
		for i := 0; i < 20; i++ {
			ports = append(ports, fmt.Sprint("n", i))
		}
		f := Fold(&Scope{Ports: ports, Runs: rs}, &rules, nil)
		s := fmt.Sprint(f.P.IntraNet)
		for _, p := range f.P.CapPairs {
			s += fmt.Sprintf(" %v=%s/%d", p.Nets, p.Sum.Units(), p.Count)
		}
		return s
	}
	want := sums(1)
	rng.Shuffle(len(els), func(i, j int) { els[i], els[j] = els[j], els[i] })
	for _, runs := range []int{1, 3, 17} {
		if got := sums(runs); got != want {
			t.Fatalf("%d runs, shuffled: sums differ", runs)
		}
	}
}

// Folded resistors add r / m to the total resistance of their net, those
// folded in their chunk as well as those folded through the network;
// kept resistors and inductors are not counted, and expressions are
// evaluated with the scope's parameters.
//
// Covers: REQ-CMP-063
func TestFoldResistance(t *testing.T) {
	rules := DefaultRules()
	rd := &Reducer{Rules: &rules, File: &File{}}
	r := &Run{}
	rd.Add(r, elem("R1", 'r', "a", "a:1", 1, 1))   // same candidate: summed in the chunk
	rd.Add(r, elem("R2", 'r', "a:1", "n7", 2, 2))  // network
	rd.Add(r, elem("R3", 'r', "n7", "m1:d", 4, 3)) // network
	rd.Add(r, elem("R4", 'r', "n7", "b", 8, 4))    // joins a and b: kept
	r5 := elem("R5", 'r', "b", "b:1", 3, 5)
	r5.M, r5.HasM = ir.Value{Num: 3, IsNum: true}, true
	rd.Add(r, r5)
	rd.Add(r, &Element{Name: "R6", Kind: 'r', Nodes: [2]string{"b:1", "b:2"}, Value: ir.Value{Raw: "rv", Expr: &expr.Node{Op: expr.OpIdent, Name: "rv"}}, Loc: ir.Loc{Line: 6}})
	rd.Add(r, &Element{Name: "R7", Kind: 'r', Nodes: [2]string{"x", "x:1"}, Value: ir.Value{Raw: "undef", Expr: &expr.Node{Op: expr.OpIdent, Name: "undef"}}, Loc: ir.Loc{Line: 7}})
	rd.Add(r, elem("L1", 'l', "a", "a:2", 1e-9, 8))
	rd.Add(r, elem("C1", 'c', "a:1", "b:1", 1e-15, 9))
	sc := &Scope{Ports: []string{"a", "b", "x"}, Runs: []*Run{r}, Eval: func(v ir.Value) (float64, error) {
		if v.Raw == "rv" {
			return 5, nil
		}
		return 0, errors.New("undefined")
	}}
	f := Fold(sc, &rules, func(yield func(string)) { yield("m1:d") })
	got := ""
	for _, nr := range f.P.NetRes {
		got += fmt.Sprintf("%s=%g/%d ", nr.Net, nr.Sum.Float64(), nr.Count)
	}
	if got != "a=7/3 b=6/2 " || f.P.Summed != 5 {
		t.Errorf("net resistance: %s(summed %d)", got, f.P.Summed)
	}
	if len(f.P.CapPairs) != 1 || f.P.CapPairs[0].Count != 1 {
		t.Errorf("a deferred resistor is not a capacitor: %+v", f.P.CapPairs)
	}
	undefined := 0
	for _, d := range f.Diags.List {
		if d.Code == "EXPR-W-UNDEFINED" {
			undefined++
		}
	}
	if undefined != 1 {
		t.Errorf("diagnostics: %+v", f.Diags.List)
	}
	// keep mode: no total resistance.
	keep := DefaultRules()
	keep.Fold = false
	if f := Fold(&Scope{Ports: []string{"a"}, Runs: []*Run{{}}}, &keep, nil); len(f.P.NetRes) != 0 {
		t.Errorf("keep: %+v", f.P.NetRes)
	}
}

// Resistor statements in any order, split into any runs, give the same
// exact totals per net.
//
// Covers: REQ-CMP-064
func TestFoldResistanceOrderFree(t *testing.T) {
	rules := DefaultRules()
	rng := rand.New(rand.NewSource(11))
	var els []*Element
	for i := 0; i < 3000; i++ {
		n := rng.Intn(25)
		a := fmt.Sprintf("n%d:%d", n, rng.Intn(40))
		b := fmt.Sprintf("n%d:%d", n, rng.Intn(40))
		if rng.Intn(4) == 0 {
			b = fmt.Sprintf("s%d_%d", n, rng.Intn(5)) // folded through the network
		}
		els = append(els, elem(fmt.Sprint("R", i), 'r', a, b, rng.Float64()*100, i+1))
	}
	sums := func(runs int) string {
		rd := &Reducer{Rules: &rules, File: &File{}}
		rs := make([]*Run, runs)
		for i := range rs {
			rs[i] = &Run{}
		}
		for i, e := range els {
			rd.Add(rs[i%runs], e)
		}
		ports := []string{}
		for i := 0; i < 25; i++ {
			ports = append(ports, fmt.Sprint("n", i))
		}
		f := Fold(&Scope{Ports: ports, Runs: rs}, &rules, nil)
		s := fmt.Sprint(f.P.Summed)
		for _, p := range f.P.NetRes {
			s += fmt.Sprintf(" %s=%s/%d", p.Net, p.Sum.Units(), p.Count)
		}
		return s
	}
	want := sums(1)
	rng.Shuffle(len(els), func(i, j int) { els[i], els[j] = els[j], els[i] })
	for _, runs := range []int{1, 4, 23} {
		if got := sums(runs); got != want {
			t.Fatalf("%d runs, shuffled: totals differ:\n%s\n%s", runs, got, want)
		}
	}
}
