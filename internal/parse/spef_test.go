package parse

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// netDigest is the JSON of a netlist without its file list, which holds
// sizes and the gzip flag.
func netDigest(t *testing.T, nl *ir.Netlist) string {
	t.Helper()
	nl.Files = nil
	var b bytes.Buffer
	if err := ir.WriteJSON(&b, nl); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func loadWith(path string, cs int64, workers int) *ir.Netlist {
	o := DefaultOptions()
	o.Side = ir.SideA
	o.Entries = []string{path}
	o.ChunkSize, o.Pool = cs, parallel.New(workers)
	return Load(o)
}

func writeGzip(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write(data)
	_ = zw.Close()
	if err := os.WriteFile(dst, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// genSPEF writes a SPEF file with a name map that spans many chunks,
// coupling capacitors listed in both nets, triplets, comments, reduced
// nets and instances.
func genSPEF(nets int, seed int64) string {
	rng := rand.New(rand.NewSource(seed))
	var b strings.Builder
	b.WriteString("*SPEF \"IEEE 1481-1998\"\n*DESIGN \"gen\"\n*DIVIDER /\n*DELIMITER :\n*BUS_DELIMITER [ ]\n")
	b.WriteString("*T_UNIT 1 NS\n*C_UNIT 1 FF\n*R_UNIT 1 OHM\n*L_UNIT 1 HENRY\n\n*NAME_MAP\n")
	for i := 1; i <= nets; i++ {
		fmt.Fprintf(&b, "*%d top/blk%d/net\\[%d\\]\n", i, i%7, i)
	}
	for i := 1; i <= nets; i++ {
		fmt.Fprintf(&b, "*%d top/blk%d/u%d\n", nets+i, i%7, i)
	}
	b.WriteString("\n*PORTS\n*1 I\n*2 O\n\n")
	for i := 1; i <= nets; i++ {
		if i%23 == 0 {
			fmt.Fprintf(&b, "*R_NET *%d 1.0\n*DRIVER *%d:Y\n*C2_R1_C1 0.1 0.2 3\n*END\n\n", i, nets+i)
			continue
		}
		fmt.Fprintf(&b, "*D_NET *%d %d.5\n*CONN\n", i, i%9)
		if i <= 2 {
			fmt.Fprintf(&b, "*P *%d I\n", i)
		}
		fmt.Fprintf(&b, "*I *%d:Y O *D INV\n*I *%d:A I *L 0.01\n", nets+i, nets+1+i%nets)
		if i%11 == 0 {
			b.WriteString("/* a comment\n   *D_NET hidden 1\n   that spans lines */\n")
		}
		subs := 2 + rng.Intn(6)
		b.WriteString("*CAP\n")
		id := 1
		for k := 1; k <= subs; k++ {
			fmt.Fprintf(&b, "%d *%d:%d %.3f:%.3f:%.3f\n", id, i, k, 0.1, 0.01*float64(rng.Intn(90)+1), 0.9)
			id++
		}
		// Coupling to the neighbours, listed in both nets.
		for _, j := range []int{i - 1, i + 1} {
			if j < 1 || j > nets || j%23 == 0 {
				continue
			}
			lo, hi := min(i, j), max(i, j)
			fmt.Fprintf(&b, "%d *%d:1 *%d:1 %.4f // to %d\n", id, i, j, 0.001*float64(lo*7%13+hi%5+1), j)
			id++
		}
		b.WriteString("*RES\n")
		fmt.Fprintf(&b, "1 *%d:Y *%d:1 2.5\n", nets+i, i)
		for k := 1; k < subs; k++ {
			fmt.Fprintf(&b, "%d *%d:%d *%d:%d %d.25\n", k+1, i, k, i, k+1, rng.Intn(5))
		}
		fmt.Fprintf(&b, "%d *%d:%d *%d:A 1\n", subs+1, i, subs, nets+1+i%nets)
		b.WriteString("*END\n\n")
	}
	return b.String()
}

// A SPEF file gives the same netlist for any chunk size and number of
// workers, gzipped or not, and when the lines before the first anchor of
// a chunk are parsed again instead of kept.
//
// Covers: REQ-DIA-010, REQ-DIA-011, REQ-DIA-014, REQ-DIA-016, REQ-IN-003, REQ-PAR-052
func TestSPEFChunkingAndGzip(t *testing.T) {
	dir := t.TempDir()
	gen := filepath.Join(dir, "gen.spef")
	if err := os.WriteFile(gen, []byte(genSPEF(400, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []string{gen, filepath.Join(rosettaDir, "inv-chain/extracted.spef")}
	cases, _ := filepath.Glob("../../testdata/parse/spef/*/top.spef")
	files = append(files, cases...)
	for _, p := range files {
		t.Run(filepath.Base(filepath.Dir(p))+"/"+filepath.Base(p), func(t *testing.T) {
			ref := loadWith(p, 16<<20, 1)
			if ref.Files[0].Dialect != ir.SPEF {
				t.Fatalf("detected as %s", ref.Files[0].Dialect)
			}
			want := netDigest(t, ref)
			gz := filepath.Join(dir, filepath.Base(filepath.Dir(p))+"-"+filepath.Base(p)+".gz")
			writeGzip(t, p, gz)
			for _, path := range []string{p, gz} {
				for _, cs := range []int64{64, 97, 1000, 4096} {
					for _, w := range []int{1, 4} {
						for _, mp := range []int{0, 40} {
							spefMaxPrefix = mp
							nl := loadWith(path, cs, w)
							spefMaxPrefix = 0
							if path == gz && !nl.Files[0].Gzip {
								t.Fatal("not read as gzip")
							}
							if got := netDigest(t, nl); got != want {
								t.Fatalf("%s, %d-byte chunks, %d workers, prefix limit %d: another netlist:\n%s",
									filepath.Base(path), cs, w, mp, firstDiff([]byte(want), []byte(got)))
							}
						}
					}
				}
			}
		})
	}
	// The generated file: what the result must hold.
	nl := loadWith(gen, 4096, 4)
	s := nl.Subckts["gen"]
	if s == nil {
		t.Fatal("no gen cell")
	}
	if s.Parasitics.Mirrored == 0 || s.Parasitics.Unfolded != 0 {
		t.Errorf("mirrored %d, unfolded %d", s.Parasitics.Mirrored, s.Parasitics.Unfolded)
	}
	codes := map[string]int{}
	for _, d := range nl.Diags {
		codes[d.Code]++
	}
	if codes["PAR-W-UNSUPPORTED"] != 1 || len(codes) != 1 {
		t.Errorf("diagnostics: %v", codes)
	}
	for _, e := range s.Elements {
		if strings.HasPrefix(e.Name, "*") || strings.Contains(e.Name, `\`) {
			t.Errorf("name %s not resolved", e.Name)
		}
	}
	if len(s.Ports) != 2 || s.Ports[0] != "top/blk1/net[1]" {
		t.Errorf("ports %v", s.Ports)
	}
}

// Every chunk size from 8 bytes, plain and gzipped, gives the same
// netlist for the SPEF golden cases: a chunk may start on any line, also
// inside a /* */ comment of a net section or of the name map.
//
// Covers: REQ-DIA-011, REQ-DIA-016
func TestSPEFEveryChunkSize(t *testing.T) {
	dir := t.TempDir()
	cases, _ := filepath.Glob("../../testdata/parse/spef/*/top.spef")
	for _, p := range cases {
		name := filepath.Base(filepath.Dir(p))
		t.Run(name, func(t *testing.T) {
			want := netDigest(t, loadWith(p, 16<<20, 1))
			gz := filepath.Join(dir, name+".spef.gz")
			writeGzip(t, p, gz)
			st, _ := os.Stat(p)
			for _, path := range []string{p, gz} {
				for cs := int64(8); cs <= st.Size()+8; cs++ {
					if got := netDigest(t, loadWith(path, cs, 3)); got != want {
						t.Fatalf("%s, %d-byte chunks: another netlist:\n%s", filepath.Base(path), cs, firstDiff([]byte(want), []byte(got)))
					}
				}
			}
		})
	}
}

// A gzipped DSPF file is read like the plain file, with any chunk size.
//
// Covers: REQ-IN-003, REQ-PAR-052
func TestDSPFGzip(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{filepath.Join(rosettaDir, "inv-chain/extracted.dspf"), "../../testdata/parse/dspf/net-sections/top.dspf"} {
		gz := filepath.Join(dir, filepath.Base(filepath.Dir(p))+".dspf.gz")
		writeGzip(t, p, gz)
		want := netDigest(t, loadWith(p, 16<<20, 1))
		for _, cs := range []int64{64, 4096, 16 << 20} {
			nl := loadWith(gz, cs, 4)
			if !nl.Files[0].Gzip || nl.Files[0].Dialect != ir.DSPF {
				t.Fatalf("%s: gzip %v, dialect %s", gz, nl.Files[0].Gzip, nl.Files[0].Dialect)
			}
			if got := netDigest(t, nl); got != want {
				t.Errorf("%s with %d-byte chunks: another netlist:\n%s", gz, cs, firstDiff([]byte(want), []byte(got)))
			}
		}
	}
}

// The SPEF and DSPF extractions of the inv-chain Rosetta circuit hold the
// same parasitics: net-pair capacitance (ground written 0 in SPEF, VSS in
// DSPF) and per-net resistance, and the same devices.
//
// Covers: REQ-DIA-012, REQ-DIA-013, REQ-DIA-014, REQ-DIA-015
func TestRosettaSPEFMatchesDSPF(t *testing.T) {
	load := func(name string) *ir.Subckt {
		nl := loadRosetta(t, filepath.Join(rosettaDir, "inv-chain", name), "", 1<<20, 1)
		return nl.Subckts["inv_chain"]
	}
	d, s := load("extracted.dspf"), load("extracted.spef")
	if d == nil || s == nil {
		t.Fatal("missing inv_chain")
	}
	pairs := func(c *ir.Subckt) string {
		var out []string
		for _, p := range c.Parasitics.CapPairs {
			n := p.Nets
			for i := range n {
				if strings.EqualFold(n[i], "VSS") {
					n[i] = "0"
				}
			}
			if n[1] < n[0] {
				n[0], n[1] = n[1], n[0]
			}
			out = append(out, fmt.Sprintf("%s-%s=%s/%d", n[0], n[1], p.Sum.Units(), p.Count))
		}
		for _, r := range c.Parasitics.NetRes {
			out = append(out, fmt.Sprintf("R %s=%s/%d", r.Net, r.Sum.Units(), r.Count))
		}
		sortStrings(out)
		return strings.Join(out, "\n")
	}
	if a, b := pairs(d), pairs(s); a != b {
		t.Errorf("parasitics differ:\nDSPF\n%s\nSPEF\n%s", a, b)
	}
	if s.Parasitics.Mirrored != 1 {
		t.Errorf("mirrored %d, want 1", s.Parasitics.Mirrored)
	}
	if len(s.Elements) != len(d.Elements) {
		t.Errorf("%d SPEF instances, %d DSPF devices", len(s.Elements), len(d.Elements))
	}
	for _, e := range s.Elements {
		if !strings.HasPrefix(string(e.Kind), "pmos") && !strings.HasPrefix(string(e.Kind), "nmos") {
			t.Errorf("%s: kind %s", e.Name, e.Kind)
		}
	}
	if strings.Join(s.Ports, " ") != "in out vdd VSS" {
		t.Errorf("ports %v", s.Ports)
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
