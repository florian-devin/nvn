package compare_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// load parses netlist text written to a temporary file.
func load(t testing.TB, name, text string, side ir.Side, workers int) *ir.Netlist {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	po := parse.DefaultOptions()
	po.Side = side
	po.Entries = []string{p}
	po.Pool = parallel.New(workers)
	return parse.Load(po)
}

func run(t testing.TB, a, b string, workers int, set ...string) *compare.Result {
	t.Helper()
	o := compare.Defaults()
	if err := o.ApplyPreset(compare.DefaultPreset); err != nil {
		t.Fatal(err)
	}
	for _, s := range set {
		k, v, _ := strings.Cut(s, "=")
		if err := o.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	na := load(t, "a.cir", a, ir.SideA, workers)
	nb := load(t, "b.cir", b, ir.SideB, workers)
	c := compare.Run(na, nb, o, compare.Env{Pool: parallel.New(workers)})
	if c.Fatal {
		t.Fatalf("comparison failed: %v", c.Diags.List)
	}
	return c.Classify("test")
}

// circuit is a random flat circuit: MOS devices, resistors and
// capacitors on random nets, with ports.
type circuit struct {
	lines []string
	nets  []string
}

func newCircuit(seed int64, devices, nets int) *circuit {
	r := rand.New(rand.NewSource(seed))
	c := &circuit{}
	c.nets = append(c.nets, "vdd", "0", "in0", "in1", "out0", "out1")
	for i := 0; i < nets; i++ {
		c.nets = append(c.nets, fmt.Sprintf("n%d", i))
	}
	pick := func() string { return c.nets[r.Intn(len(c.nets))] }
	for i := 0; i < devices; i++ {
		switch k := r.Intn(10); {
		case k < 7:
			model, bulk := "nch", "0"
			if r.Intn(2) == 0 {
				model, bulk = "pch", "vdd"
			}
			w := float64(1+r.Intn(40)) * 0.05
			l := []float64{0.1, 0.15, 0.2}[r.Intn(3)]
			c.lines = append(c.lines, fmt.Sprintf("M%d %s %s %s %s %s w=%gu l=%gu", i, pick(), pick(), pick(), bulk, model, w, l))
		case k < 9:
			c.lines = append(c.lines, fmt.Sprintf("R%d %s %s %dk", i, pick(), pick(), 1+r.Intn(50)))
		default:
			c.lines = append(c.lines, fmt.Sprintf("C%d %s %s %df", i, pick(), pick(), 1+r.Intn(50)))
		}
	}
	return c
}

const header = ".model nch nmos level=1\n.model pch pmos level=1\n"

func (c *circuit) text() string {
	return "* random circuit\n" + header + ".subckt top in0 in1 out0 out1 vdd\n" + strings.Join(c.lines, "\n") + "\n.ends\n"
}

// renamed returns the circuit with instance and internal net names
// replaced by random ones and the statements shuffled.
func (c *circuit) renamed(seed int64) string {
	r := rand.New(rand.NewSource(seed))
	netMap := map[string]string{}
	for i, n := range r.Perm(len(c.nets)) {
		name := c.nets[i]
		if strings.HasPrefix(c.nets[i], "n") {
			netMap[name] = fmt.Sprintf("x_%d_%d", n, r.Intn(1000))
		} else {
			netMap[name] = name // ports, ground and supply keep their names
		}
	}
	lines := make([]string, len(c.lines))
	for i, l := range c.lines {
		f := strings.Fields(l)
		f[0] = fmt.Sprintf("%c_r%d", f[0][0], r.Intn(1<<30))
		nodes := 2
		if f[0][0] == 'M' {
			nodes = 4
		}
		for j := 1; j <= nodes; j++ {
			f[j] = netMap[f[j]]
		}
		lines[i] = strings.Join(f, " ")
	}
	r.Shuffle(len(lines), func(i, j int) { lines[i], lines[j] = lines[j], lines[i] })
	return "* renamed\n" + header + ".subckt top in0 in1 out0 out1 vdd\n" + strings.Join(lines, "\n") + "\n.ends\n"
}

func differences(r *compare.Result) []string {
	var out []string
	for _, d := range r.Devices {
		if d.Status != diff.Identical {
			pa, pb := "-", "-"
			if d.A != nil {
				pa = d.A.Path
			}
			if d.B != nil {
				pb = d.B.Path
			}
			out = append(out, fmt.Sprintf("%s %s %s %s", d.Status, pa, pb, d.Summary))
		}
	}
	return out
}

// Covers: REQ-CMP-041, REQ-CMP-040
func TestRenameShuffleInvariance(t *testing.T) {
	for seed := int64(1); seed <= 12; seed++ {
		c := newCircuit(seed, 60+int(seed)*10, 30+int(seed)*3)
		for _, mode := range []string{"auto", "ports"} {
			r := run(t, c.text(), c.renamed(seed*7), 2, "net_names="+mode)
			if d := differences(r); len(d) > 0 || r.Summary.Topology != "matches" {
				t.Errorf("seed %d, net_names=%s: %d differences, topology %s: %v", seed, mode, len(d), r.Summary.Topology, d)
			}
		}
	}
}

// Covers: REQ-CMP-042
func TestOneExtraDevice(t *testing.T) {
	for seed := int64(1); seed <= 12; seed++ {
		c := newCircuit(seed, 80, 40)
		b := strings.Replace(c.renamed(seed), ".ends", "Mextra in0 out1 in1 0 nch w=0.77u l=0.33u\n.ends", 1)
		r := run(t, c.text(), b, 2)
		d := differences(r)
		if len(d) != 1 || r.Summary.Devices.ByStatus[diff.BOnly] != 1 {
			t.Errorf("seed %d: want exactly one b-only device, got %v", seed, d)
		}
		if n := r.Summary.Nets; n.UnpairedA+n.UnpairedB != 0 {
			t.Errorf("seed %d: unpaired nets %+v", seed, n)
		}
	}
}

// Covers: REQ-PAR-020
func TestSuffixRewrite(t *testing.T) {
	c := newCircuit(3, 80, 30)
	b := strings.NewReplacer("w=0.05u", "w=50n", "l=0.1u", "l=100n", "k\n", "e3\n").Replace(c.text())
	r := run(t, c.text(), b, 1, "tolerance=0")
	if d := differences(r); len(d) > 0 {
		t.Errorf("differences after rewriting suffixes: %v", d)
	}
	// Spectre M is mega, SPICE M is milli.
	a := header + ".subckt top a b\nR1 a b 2M\n.ends\n"
	sp := "simulator lang=spectre\nsubckt top a b\nR1 (a b) resistor r=2m\nends top\n"
	r = run(t, a, sp, 1)
	if d := differences(r); len(d) > 0 {
		t.Errorf("Spectre m vs SPICE M: %v", d)
	}
}

// Covers: REQ-CMP-032
func TestFingerSplit(t *testing.T) {
	a := header + ".subckt top d g s\nMN1 d g s 0 nch w=1.6u l=0.1u m=2\nMP1 d g s vdd pch w=2u l=0.1u nf=2\n.ends\n"
	b := header + ".subckt top d g s\nMN41 d g s 0 nch w=1.6u l=0.1u\nMN42 s g d 0 nch w=1.6u l=0.1u\n" +
		"MP7 d g s vdd pch w=1u l=0.1u\nMP8 d g s vdd pch w=1u l=0.1u\n.ends\n"
	r := run(t, a, b, 1)
	if d := differences(r); len(d) > 0 {
		t.Errorf("finger split: %v", d)
	}
	// Extracted fingers with their own layout parameters (ignored by the
	// preset) and coordinates still merge.
	a3 := header + ".subckt top d g s\nMP1 d g s vdd pch w=10u l=0.5u nf=4\n.ends\n"
	b3 := header + ".subckt top d g s\n" +
		"MP1 d g s vdd pch w=2.5u l=0.5u nrd=0.1 sa=0.2u sb=1u $X=10 $Y=3\n" +
		"MP1_2 s g d vdd pch w=2.5u l=0.5u nrd=0.2 sa=0.5u sb=0.7u $X=12 $Y=3\n" +
		"MP1_3 d g s vdd pch w=2.5u l=0.5u nrd=0.2 sa=0.7u sb=0.5u $X=14 $Y=3\n" +
		"MP1_4 s g d vdd pch w=2.5u l=0.5u nrd=0.1 sa=1u sb=0.2u $X=16 $Y=3\n.ends\n"
	if d := differences(run(t, a3, b3, 1)); len(d) > 0 {
		t.Errorf("extracted fingers: %v", d)
	}
	// The example of the spec: 2 × 0.76u against 0.8u with m=2.
	b2 := header + ".subckt top d g s\nMN41 d g s 0 nch w=0.76u l=0.1u\nMN42 d g s 0 nch w=0.76u l=0.1u\n.ends\n"
	a2 := header + ".subckt top d g s\nMN_sa3 d g s 0 nch w=0.8u l=0.1u m=2\n.ends\n"
	r = run(t, a2, b2, 1)
	d := differences(r)
	if len(d) != 1 || !strings.Contains(d[0], "Σw 1.6u → 1.52u (2 merged)") {
		t.Errorf("merged summary: %v", d)
	}
}

// The drain and source parameters follow the nets when a device is drawn
// the other way round, merged or not.
//
// Covers: REQ-CMP-032, REQ-CMP-053
func TestReversedFingers(t *testing.T) {
	wrap := func(cards ...string) string {
		return header + ".subckt top d g s\n" + strings.Join(cards, "\n") + "\n.ends\n"
	}
	const (
		one      = "M1 d g s 0 nch w=3u l=0.1u nf=3 ad=3p as=6p pd=3u ps=6u"
		forward  = "%s d g s 0 nch w=1u l=0.1u ad=1p as=2p pd=1u ps=2u nrd=0.1 nrs=0.2"
		reversed = "%s s g d 0 nch w=1u l=0.1u ad=2p as=1p pd=2u ps=1u nrd=0.2 nrs=0.1"
	)
	f := func(format, name string) string { return strings.Replace(format, "%s", name, 1) }
	whole := one + " nrd=0.1 nrs=0.2"
	cases := []struct {
		name, a, b string
		set        []string
		want       string // in the only difference; "" for none
	}{
		{"reversed second", wrap(whole), wrap(f(forward, "M1"), f(reversed, "M1@2"), f(forward, "M1@3")), nil, ""},
		{"reversed first", wrap(whole), wrap(f(reversed, "M1"), f(forward, "M1@2"), f(forward, "M1@3")), nil, ""},
		{"reversed on both sides", wrap(f(reversed, "M1"), f(forward, "M1@2")), wrap(f(forward, "M1"), f(reversed, "M1@2")), nil, ""},
		{"one device, not merged", wrap(f(forward, "M1")), wrap(f(reversed, "M1")), []string{"merge_parallel_mos=false"}, ""},
		// The pins alone are exchanged: the areas are on the other nets.
		{"values not exchanged", wrap(one), wrap(strings.Replace(one, "d g s", "s g d", 1)), nil, "ad 3p → 6p"},
	}
	for _, c := range cases {
		d := differences(run(t, c.a, c.b, 1, append(c.set, "ignore_params=[]")...))
		if c.want == "" && len(d) > 0 || c.want != "" && (len(d) != 1 || !strings.Contains(d[0], c.want)) {
			t.Errorf("%s: %v, want %q", c.name, d, c.want)
		}
	}
}

// Parallel devices that are not merged and have other names are told apart
// by their areas, seen from the nets.
//
// Covers: REQ-CMP-053
func TestReversedParallelDevices(t *testing.T) {
	set := []string{"merge_parallel_mos=false", "ignore_params=[]"}
	wrap := func(cards []string) string {
		return header + ".subckt top d g s\n" + strings.Join(cards, "\n") + "\n.ends\n"
	}
	// The areas are opposite: by name, M1 looks like X1.
	a := wrap([]string{"M1 d g s 0 nch w=1u l=0.1u ad=1p as=2p", "M2 d g s 0 nch w=1u l=0.1u ad=2p as=1p"})
	b := wrap([]string{"MX1 s g d 0 nch w=1u l=0.1u ad=1p as=2p", "MX2 s g d 0 nch w=1u l=0.1u ad=2p as=1p"})
	if d := differences(run(t, a, b, 1, set...)); len(d) > 0 {
		t.Errorf("opposite areas: %v", d)
	}
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 200; i++ {
		var as, bs []string
		for k, n := 0, 2+r.Intn(4); k < n; k++ {
			ad, src := 1+r.Intn(3), 1+r.Intn(3)
			card := func(name string) string {
				if r.Intn(2) == 0 {
					return fmt.Sprintf("%s s g d 0 nch w=1u l=0.1u ad=%dp as=%dp", name, src, ad)
				}
				return fmt.Sprintf("%s d g s 0 nch w=1u l=0.1u ad=%dp as=%dp", name, ad, src)
			}
			as = append(as, card(fmt.Sprintf("M%d", k)))
			bs = append(bs, card(fmt.Sprintf("MX%d", k)))
		}
		r.Shuffle(len(bs), func(x, y int) { bs[x], bs[y] = bs[y], bs[x] })
		if d := differences(run(t, wrap(as), wrap(bs), 1, set...)); len(d) > 0 {
			t.Fatalf("%v\n%s\n%s", d, wrap(as), wrap(bs))
		}
	}
}

// Covers: REQ-CMP-001, REQ-GEN-038, REQ-CLI-006
func TestWorkersDeterminism(t *testing.T) {
	c := newCircuit(5, 3000, 900)
	b := c.renamed(11)
	b = strings.Replace(b, ".ends", "Mextra in0 out1 in1 0 nch w=0.77u l=0.33u\n.ends", 1)
	var first []byte
	for _, w := range []int{1, 2, 8} {
		r := run(t, c.text(), b, w)
		for i := range r.Inputs {
			for j := range r.Inputs[i].Files {
				r.Inputs[i].Files[j].Path = filepath.Base(r.Inputs[i].Files[j].Path)
			}
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", " ")
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		// Temporary directories differ between runs.
		out := []byte(stripDirs(buf.String()))
		if first == nil {
			first = out
			continue
		}
		if !bytes.Equal(first, out) {
			t.Fatalf("result with %d workers differs from 1 worker", w)
		}
	}
}

func stripDirs(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if i := strings.Index(line, "\"/"); i >= 0 {
			if j := strings.LastIndex(line, "/"); j > i {
				line = line[:i+1] + line[j+1:]
			}
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// Covers: REQ-CMP-062, REQ-CMP-060
func TestCapShuffleExactSums(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	var caps []string
	for i := 0; i < 400; i++ {
		caps = append(caps, fmt.Sprintf("C%d n%d n%d %gf", i, r.Intn(5), 5+r.Intn(3), float64(r.Intn(1000))*0.0173))
	}
	a := header + ".subckt top n0 n1 n2 n3 n4 n5 n6 n7\nM1 n0 n1 n2 0 nch w=1u l=1u\n" + strings.Join(caps, "\n") + "\n.ends\n"
	r.Shuffle(len(caps), func(i, j int) { caps[i], caps[j] = caps[j], caps[i] })
	b := header + ".subckt top n0 n1 n2 n3 n4 n5 n6 n7\nM1 n0 n1 n2 0 nch w=1u l=1u\n" + strings.Join(caps, "\n") + "\n.ends\n"
	res := run(t, a, b, 4, "tolerance=0", "cap_tolerance=0", "cap_abs_tolerance=0")
	if res.Summary.Capacitance.Outside != 0 {
		t.Errorf("%d pairs outside tolerance after shuffling", res.Summary.Capacitance.Outside)
	}
	for _, c := range res.Capacitance {
		if c.A == nil || c.B == nil || c.A.Sum != c.B.Sum {
			t.Fatalf("sums differ: %+v", c)
		}
	}
}

// A rewired resistor in a large network of identical resistors without
// any anchor: the devices disturbed by the change are re-paired by the
// greedy partial assignment (groups above 64 × 64) and by net votes, and
// only the rewired one differs.
func TestPartialGreedyLargeGroup(t *testing.T) {
	for seed := int64(1); seed <= 8; seed++ {
		r := rand.New(rand.NewSource(seed))
		var lines []string
		for i := 0; i < 900; i++ {
			lines = append(lines, fmt.Sprintf("R%d n%d n%d 1k", i, r.Intn(300), r.Intn(300)))
		}
		body := func(ls []string) string {
			return "* r\n.subckt top n0 n1 n2\n" + strings.Join(ls, "\n") + "\n.ends\n"
		}
		b := append([]string{}, lines...)
		k := r.Intn(900)
		b[k] = fmt.Sprintf("R%d n7 n299 1k", k)
		res := run(t, body(lines), body(b), 2, "net_names=auto")
		for _, d := range differences(res) {
			if !strings.Contains(d, fmt.Sprintf("R%d ", k)) && !strings.HasSuffix(strings.Fields(d)[2], fmt.Sprintf("R%d", k)) {
				t.Errorf("seed %d, R%d rewired: unexpected difference %s", seed, k, d)
			}
		}
		if dc := res.Summary.Devices; dc.Matched < dc.DevicesA-1 {
			t.Errorf("seed %d: matched %d of %d", seed, dc.Matched, dc.DevicesA)
		}
	}
}
