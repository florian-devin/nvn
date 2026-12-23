package parse

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/gen"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse/spice"
)

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// netlist builds a SPICE netlist with n subcircuits of a few elements.
func netlist(n int) string {
	var b strings.Builder
	b.WriteString("* generated\n.param w0=1u\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, ".subckt cell%d a b vdd vss w=1u\n", i)
		fmt.Fprintf(&b, "M1 a b vss vss nch w={w*2} l=40n\n+ nf=2 $ comment\n* comment\nR%d a b %dk\nC1 a 0 1.5f\n", i, i+1)
		b.WriteString(".ends\n")
		fmt.Fprintf(&b, "X%d n%d n%d vdd 0 cell%d w=w0\n", i, i, i+1, i)
	}
	return b.String()
}

// mixedNetlist builds a Spectre netlist that switches to SPICE and back
// every few subcircuits.
func mixedNetlist(n int) string {
	var b strings.Builder
	b.WriteString("// generated\nsimulator lang=spectre\nparameters w0=1u\n")
	for i := 0; i < n; i++ {
		if i%3 == 1 {
			fmt.Fprintf(&b, "simulator lang=spice\n.subckt cell%d a b vdd vss\nM1 a b vss vss nch w=1u l=40n\nR1 a b 1M\n.ends\nsimulator lang=spectre\n", i)
		} else {
			fmt.Fprintf(&b, "subckt cell%d (a b vdd vss)\n  M1 (a b vss vss) nch w=w0 \\\n    l=40n\n  R1 (a b) resistor r=1M\nends cell%d\n", i, i)
		}
		fmt.Fprintf(&b, "X%d (n%d n%d vdd 0) cell%d\n", i, i, i+1, i)
	}
	return b.String()
}

// Covers: REQ-IN-003, REQ-PAR-052
func TestGzipGivesTheSameIR(t *testing.T) {
	gzipSameIR(t, "a.sp", netlist(300))
	gzipSameIR(t, "m.scs", mixedNetlist(100))
}

func gzipSameIR(t *testing.T, base, netlist string) {
	dir := t.TempDir()
	text := []byte(netlist)
	writeFile(t, filepath.Join(dir, base), text)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(text)
	zw.Close()
	writeFile(t, filepath.Join(dir, base+".gz"), gz.Bytes())

	load := func(name string, cs int64, workers int) string {
		o := DefaultOptions()
		o.Entries = []string{filepath.Join(dir, name)}
		o.ChunkSize, o.Pool = cs, parallel.New(workers)
		nl := Load(o)
		if nl.Files[0].Gzip != strings.HasSuffix(name, ".gz") {
			t.Errorf("%s: gzip flag %v", name, nl.Files[0].Gzip)
		}
		nl.Files[0].Path, nl.Files[0].Size, nl.Files[0].Gzip = "", 0, false
		var b bytes.Buffer
		ir.WriteJSON(&b, nl)
		return b.String()
	}
	want := load(base, 1<<20, 1)
	for _, cs := range []int64{64, 4096} {
		if got := load(base, cs, 4); got != want {
			t.Errorf("%s, chunk size %d: IR differs:\n%s", base, cs, firstDiff([]byte(want), []byte(got)))
		}
		if got := load(base+".gz", cs, 4); got != want {
			t.Errorf("%s.gz, chunk size %d: IR differs:\n%s", base, cs, firstDiff([]byte(want), []byte(got)))
		}
	}
}

// Covers: REQ-GEN-038, REQ-PAR-051, REQ-PAR-053
func TestWorkersAndChunksDoNotChangeResults(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "top.sp"), []byte(".include 'a.inc'\n.include 'b.inc'\n"+netlist(50)))
	writeFile(t, filepath.Join(dir, "a.inc"), []byte(netlist(800)))
	writeFile(t, filepath.Join(dir, "b.inc"), []byte(".subckt cell1 a b\nR1 a b 1\n.ends\n"))
	var want string
	var wantCP []ir.Checkpoint
	for _, w := range []int{1, 2, 8} {
		for _, cs := range []int64{64, 1000, 1 << 20} {
			o := DefaultOptions()
			o.Entries = []string{filepath.Join(dir, "top.sp")}
			o.ChunkSize, o.Pool = cs, parallel.New(w)
			nl := Load(o)
			var b bytes.Buffer
			ir.WriteJSON(&b, nl)
			if want == "" {
				want, wantCP = b.String(), nl.Files[1].Checkpoints
				continue
			}
			if b.String() != want {
				t.Fatalf("-j %d, chunk %d: IR differs:\n%s", w, cs, firstDiff([]byte(want), b.Bytes()))
			}
			if fmt.Sprint(nl.Files[1].Checkpoints) != fmt.Sprint(wantCP) {
				t.Fatalf("-j %d, chunk %d: checkpoints differ", w, cs)
			}
		}
	}
	if len(wantCP) < 2 {
		t.Errorf("expected several checkpoints, got %v", wantCP)
	}
}

// Covers: REQ-PAR-001
func TestEveryObjectHasALocation(t *testing.T) {
	cases, _ := filepath.Glob("../../testdata/parse/*/*")
	for _, dir := range cases {
		abs, _ := filepath.Abs(dir)
		o := caseOptions(t, abs, filepath.Base(filepath.Dir(abs)))
		nl := Load(o)
		check := func(what string, l ir.Loc) {
			if !l.Valid() || int(l.File) >= len(nl.Files) {
				t.Errorf("%s: %s has location %v", dir, what, l)
			}
		}
		var walk func(s *ir.Subckt)
		walk = func(s *ir.Subckt) {
			if s != nl.Top {
				check("subckt "+s.Name, s.Loc)
			}
			for _, e := range s.Elements {
				check("element "+e.Name, e.Loc)
				for _, p := range e.Params {
					check("parameter "+p.Name, p.Loc)
				}
			}
			for _, m := range s.Models {
				check("model "+m.Name, m.Loc)
			}
			for _, c := range s.Subckts {
				walk(c)
			}
		}
		walk(nl.Top)
		for _, s := range nl.Subckts {
			walk(s)
		}
		for _, m := range nl.Models {
			check("model "+m.Name, m.Loc)
		}
		for _, p := range nl.Params {
			check("param "+p.Name, p.Loc)
		}
	}
}

// Covers: REQ-PAR-040, REQ-GEN-015
func TestDiagnosticsAreBounded(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 2500; i++ {
		fmt.Fprintf(&b, "X%d a b missing\n", i)
	}
	path := filepath.Join(t.TempDir(), "many.sp")
	writeFile(t, path, []byte(b.String()))
	o := DefaultOptions()
	o.Entries = []string{path}
	o.ChunkSize, o.Pool = 4096, parallel.New(4)
	nl := Load(o)
	n := 0
	for _, d := range nl.Diags {
		if d.Code == "PAR-W-UNDEFINED-SUBCKT" {
			n++
		}
	}
	if n != ir.MaxDiagsPerCode || nl.DiagOverflow["PAR-W-UNDEFINED-SUBCKT"] != 1500 {
		t.Errorf("stored %d, overflow %d", n, nl.DiagOverflow["PAR-W-UNDEFINED-SUBCKT"])
	}
	if nl.Diags[0].Message != "X0: subcircuit missing is not defined; treated as a black box" {
		t.Errorf("first diagnostic: %s", nl.Diags[0].Message)
	}
}

func TestEntryErrors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "bin"), []byte("R1 a b 1\x00\x01"))
	o := DefaultOptions()
	o.Entries = []string{filepath.Join(dir, "bin"), filepath.Join(dir, "missing.sp")}
	nl := Load(o)
	if len(nl.Diags) != 2 || nl.Diags[0].Code != "IN-E-BINARY" || nl.Diags[1].Code != "IN-E-NOT-FOUND" {
		t.Errorf("diagnostics: %+v", nl.Diags)
	}
}

func FuzzParseChunk(f *testing.F) {
	f.Add([]byte(netlist(2)), uint8(0))
	f.Add([]byte(".lib x\n.if (a)\nR1 a b 'x\n.subckt\n*.PININFO a:I\n$[x]\n"), uint8(3))
	f.Fuzz(func(t *testing.T, data []byte, d uint8) {
		dialects := []ir.Dialect{ir.Spice, ir.HSpice, ir.Eldo, ir.CDL}
		spice.ParseChunk(data, spice.Options{Dialect: dialects[int(d)%4], Title: spice.TitleAuto})
	})
}

// flat builds a flat, element-heavy netlist like an extraction output.
func flat(n int) string {
	var b strings.Builder
	b.WriteString("* flat\n.subckt top a b vdd vss\n")
	for i := 0; i < n; i++ {
		switch i % 4 {
		case 0:
			fmt.Fprintf(&b, "XM%d n%d g%d vss vss sky130_fd_pr__nfet_01v8 w=0.65 l=0.15 ad=0.17 as=0.17 pd=1.82 ps=1.82\n", i, i, i)
		case 1:
			fmt.Fprintf(&b, "C%d n%d n%d 1.234e-16\n", i, i, i+7)
		case 2:
			fmt.Fprintf(&b, "R%d n%d n%d#2 12.5\n", i, i, i)
		default:
			fmt.Fprintf(&b, "M%d d%d g%d s%d vss nch w=1u l=40n nf=2 m=1\n", i, i, i, i)
		}
	}
	b.WriteString(".ends\n")
	return b.String()
}

// BenchmarkParseFlat measures one worker on an element-heavy netlist
// (REQ-GEN-020: at least 50 MB/s per worker).
func BenchmarkParseFlat(b *testing.B) {
	path := filepath.Join(b.TempDir(), "flat.sp")
	data := []byte(flat(400000))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		o := DefaultOptions()
		o.Entries = []string{path}
		Load(o)
	}
}

// BenchmarkParse measures lexing + parsing throughput on one worker
// (REQ-GEN-020: at least 50 MB/s per worker).
func BenchmarkParse(b *testing.B) {
	path := filepath.Join(b.TempDir(), "big.sp")
	data := []byte(netlist(60000))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		o := DefaultOptions()
		o.Entries = []string{path}
		Load(o)
	}
}

// dspfNetlist builds a DSPF file whose net sections hold elements that are
// parasitic only because they are in a section (no sub-node, no
// parasitic name), so chunks inside a section depend on the section
// state at their start.
func dspfNetlist(nets, per int) string {
	var b strings.Builder
	b.WriteString("*|DSPF 1.3\n*|DIVIDER /\n*|DELIMITER :\n.SUBCKT top VSS")
	for i := 0; i < nets; i++ {
		fmt.Fprintf(&b, " n%d", i)
	}
	b.WriteString("\n*|GROUND_NET VSS\n")
	for i := 0; i < nets; i++ {
		fmt.Fprintf(&b, "*|NET n%d 1PF\n*|I (M%d:G M%d G I 0 0 0)\n", i, i, i)
		for j := 0; j < per; j++ {
			fmt.Fprintf(&b, "Cx%d_%d n%d VSS %df\n", i, j, i, j+1)
			if j%4 == 0 {
				fmt.Fprintf(&b, "Rx%d_%d n%d M%d:G %d\n", i, j, i, i, j+1)
			}
		}
	}
	b.WriteString("* Instance Section\n")
	for i := 0; i < nets; i++ {
		fmt.Fprintf(&b, "M%d d%d M%d:G VSS VSS nch w=1u l=0.1u\nCd%d d%d VSS 1p\n", i, i, i, i, i)
	}
	b.WriteString(".ENDS\n")
	return b.String()
}

// Covers: REQ-PAR-052, REQ-CMP-033, REQ-DIA-001
func TestDSPFSectionStateAcrossChunks(t *testing.T) {
	gzipSameIR(t, "a.dspf", dspfNetlist(30, 20))
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.dspf"), []byte(dspfNetlist(30, 20)))
	o := DefaultOptions()
	o.Entries = []string{filepath.Join(dir, "a.dspf")}
	nl := Load(o)
	top := nl.Subckts["top"]
	if top == nil || top.Parasitics == nil {
		t.Fatal("no parasitics")
	}
	if p := top.Parasitics; p.Capacitors != 600 || p.Resistors != 150 || len(p.CapPairs) != 30 {
		t.Errorf("parasitics: %d C, %d R, %d pairs", p.Capacitors, p.Resistors, len(p.CapPairs))
	}
	// Designed: 30 MOS and 30 capacitors of the instance section.
	if len(top.Elements) != 60 || top.Elements[0].Nodes[1] != "n0" {
		t.Errorf("elements: %d, %v", len(top.Elements), top.Elements[0].Nodes)
	}
}

// Covers: REQ-GEN-035
func TestMemoryPrecheck(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sp")
	writeFile(t, p, []byte(netlist(500)))
	e := EstimateMemory([]string{p}, 2, 16<<20)
	if e.Devices < 1000 || e.Devices > 3000 || e.Bytes < 256<<20 {
		t.Errorf("estimate: %+v", e)
	}
	o := DefaultOptions()
	o.Entries = []string{p}
	o.MemoryLimit, o.MemoryLimitSource = 200<<20, "test"
	nl := Load(o)
	if len(nl.Diags) == 0 || nl.Diags[0].Code != "RES-W-MEMORY" {
		t.Errorf("diagnostics: %+v", nl.Diags)
	}
	o.MemoryLimit = 64 << 30
	if nl := Load(o); len(nl.Diags) != 0 {
		t.Errorf("diagnostics with a large limit: %+v", nl.Diags)
	}
	// An extraction output: parasitic elements cost nothing.
	q := filepath.Join(dir, "b.dspf")
	writeFile(t, q, []byte(dspfNetlist(30, 50)))
	if e := EstimateMemory([]string{q}, 1, 16<<20); e.Devices > 100 {
		t.Errorf("DSPF estimate: %+v", e)
	}
	// Spectre instances are counted whatever their first letter.
	sp := filepath.Join(dir, "c.scs")
	writeFile(t, sp, []byte(mixedNetlist(300)))
	if e := EstimateMemory([]string{sp}, 1, 16<<20); e.Devices < 500 {
		t.Errorf("Spectre estimate: %+v", e)
	}
}

// FuzzLoad parses arbitrary input in every dialect: it must never panic,
// and 64-byte chunks on 4 workers must give the IR of one chunk
// (REQ-PAR-052).
func FuzzLoad(f *testing.F) {
	f.Add([]byte(mixedNetlist(3)), uint8(4))
	f.Add([]byte(dspfNetlist(2, 3)), uint8(5))
	f.Add([]byte("simulator lang=spectre\nstatistics {\n} }\nR1 (a b:1) resistor r=1\nsubckt x (a)\nends\n"), uint8(4))
	f.Add([]byte("simulator lang=spectre\nsubckt x (a b)\nparameters m=1\nif (m==1)\n\n// c\nR1 (a b) resistor r=1\nelse if (m==2) { c_1 (a b) capacitor c=1f }\nelse\n{\nR2 (a b) resistor r=2\n}\nends\nreal f(real x)\n{\nreturn x*2;\n}\n"), uint8(4))
	f.Add([]byte(".param f(x)='x*2' a=1\n.subckt x a b m=1\n.if (m==1)\n.param k=2\nR1 a b k\n.elseif (m==2)\nR_1 a b 1\n.else\nC_1 a b 1\n.endif\n.ends\nX1 a b x m=2\n"), uint8(1))
	f.Add([]byte("*|DSPF\n*|NET a 1\n*|S (q)\nR1 a q 1\nC1 q 0 'x'\n* instance section\nM1 a q 0 0 n\n"), uint8(5))
	f.Fuzz(func(t *testing.T, data []byte, d uint8) {
		dir := t.TempDir()
		p := filepath.Join(dir, "in")
		writeFile(t, p, data)
		load := func(cs int64, w int) string {
			o := DefaultOptions()
			o.Entries = []string{p}
			o.Dialect = ir.Dialects[int(d)%len(ir.Dialects)]
			o.Cwd = dir
			o.ChunkSize, o.Pool = cs, parallel.New(w)
			var b bytes.Buffer
			ir.WriteJSON(&b, Load(o))
			return b.String()
		}
		if a, b := load(1<<20, 1), load(64, 4); a != b {
			t.Fatalf("64-byte chunks give another IR:\n%s", firstDiff([]byte(a), []byte(b)))
		}
	})
}

// BenchmarkParseDSPF measures one worker on a DSPF extraction of the
// tools/gennetlist family, the shape of class L and XL inputs
// (REQ-GEN-020: at least 50 MB/s per worker).
func BenchmarkParseDSPF(b *testing.B) {
	path := filepath.Join(b.TempDir(), "chain.dspf")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	if err := gen.Write(f, gen.ForSize(gen.DSPF, 2000, 64<<20)); err != nil {
		b.Fatal(err)
	}
	st, _ := f.Stat()
	f.Close()
	b.SetBytes(st.Size())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		o := DefaultOptions()
		o.Entries = []string{path}
		o.Pool = parallel.New(1)
		Load(o)
	}
}

// An undefined parameter is a warning; an invalid -D value an error of
// its own.
//
// Covers: REQ-PAR-023
func TestUndefinedParameterAndInvalidDefine(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sp")
	writeFile(t, p, []byte(".subckt c a y\nM1 y a 0 0 nch w=1u l=0.1u m=number\n.ends\n"))
	o := DefaultOptions()
	o.Entries = []string{p}
	o.Defines = []Define{{"bad", "'1+"}}
	nl := Load(o)
	got := map[string]ir.Severity{}
	for _, d := range nl.Diags {
		got[d.Code] = d.Severity
	}
	if got["EXPR-W-UNDEFINED"] != ir.SevWarning || got["EXPR-E-DEFINE"] != ir.SevError {
		t.Fatalf("diagnostics: %+v", nl.Diags)
	}
	if _, ok := got["EXPR-E-UNDEFINED"]; ok {
		t.Error("EXPR-E-UNDEFINED is no longer raised")
	}
}

// The numbers after the model of a junction device are its area and, for a
// diode, its perimeter; nets and models may look like numbers.
//
// Covers: REQ-PAR-041
func TestJunctionNumbers(t *testing.T) {
	for _, x := range []struct{ line, nodes, master, params string }{
		{"D1 a k dn", "a k", "dn", ""},
		{"D1 a k dn 1p", "a k", "dn", "area=1p"},
		{"D1 a k dn 1p 4u", "a k", "dn", "area=1p pj=4u"},
		{"D1 a k dn '2*x' '3*x' m=2", "a k", "dn", "area=2*x pj=3*x m=2"},
		{"D1 a k sub dn 1p 4u", "a k sub", "dn", "area=1p pj=4u"},
		{"D1 1 2 1n4148", "1 2", "1n4148", ""},
		{"D1 1 2 1n4148 1p 4u", "1 2", "1n4148", "area=1p pj=4u"},
		{"D1 1 2 $[dn]", "1 2", "dn", ""},
		{"D1 1 2 1p 4u $[dn]", "1 2", "dn", "area=1p pj=4u"},
		{"Q1 1 2 3 npn 2", "1 2 3", "npn", "area=2"},
		{"Q1 1 2 3 0 npn 2", "1 2 3 0", "npn", "area=2"},
		{"J1 1 2 3 nj 2", "1 2 3", "nj", "area=2"},
	} {
		o := DefaultOptions()
		o.Entries, o.Pool = []string{filepath.Join(t.TempDir(), "a.cir")}, parallel.New(1)
		if strings.Contains(x.line, "$[") {
			o.Dialect = ir.CDL
		}
		writeFile(t, o.Entries[0], []byte("* junctions\n.subckt t a k\n"+x.line+"\n.ends\n"))
		nl := Load(o)
		if len(nl.Subckts["t"].Elements) != 1 {
			t.Errorf("%s: not read", x.line)
			continue
		}
		e := nl.Subckts["t"].Elements[0]
		var ps []string
		for _, p := range e.Params {
			ps = append(ps, p.Name+"="+p.Value.Raw)
		}
		slices.Sort(ps)
		want := strings.Fields(x.params)
		slices.Sort(want)
		if strings.Join(e.Nodes, " ") != x.nodes || e.Master != x.master || !slices.Equal(ps, want) {
			t.Errorf("%s: nodes %v, model %s, %v", x.line, e.Nodes, e.Master, ps)
		}
	}
}

// A parameter that another file defines after a condition of the cell is
// reported; in the same file, the choice is left to elaboration.
//
// Covers: REQ-PAR-027
func TestParameterDefinedAfterACondition(t *testing.T) {
	dir := t.TempDir()
	cell := func(def string) string {
		return ".param mode=1\n.subckt cell a b\n.if (mode==1)\nR1 a b 1k\n.else\nR1 a b 2k\n.endif\n" + def + "\n.ends\nX1 p q cell\n"
	}
	writeFile(t, filepath.Join(dir, "late.inc"), []byte(".param mode=2\n"))
	for name, c := range map[string]struct {
		def   string
		conds int
		diag  bool
	}{
		"none":         {"", 0, false},
		"same file":    {".param mode=2", 1, false},
		"another file": {".include 'late.inc'", 0, true},
	} {
		p := filepath.Join(dir, "a.sp")
		writeFile(t, p, []byte("* t\n"+cell(c.def)))
		nl := Load(Options{Entries: []string{p}, Pool: parallel.New(1)})
		diag := slices.ContainsFunc(nl.Diags, func(d ir.Diagnostic) bool { return d.Code == "LEX-W-CONDITION" })
		if n := len(nl.Subckts["cell"].Conds); n != c.conds || diag != c.diag {
			t.Errorf("%s: %d conditional blocks, want %d; LEX-W-CONDITION %v, want %v", name, n, c.conds, diag, c.diag)
		}
	}
}
