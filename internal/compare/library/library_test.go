package library_test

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
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/gen"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// write writes files (name → text) into a new directory.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func load(side ir.Side, entry string, workers int) *parse.Library {
	o := parse.DefaultOptions()
	o.Side, o.Entries, o.Pool = side, []string{entry}, parallel.New(workers)
	return parse.LoadLibrary(o)
}

// run compares two library entry files with the default preset.
func run(t *testing.T, a, b string, workers int, set ...string) (*compare.LibraryCompare, *compare.Result) {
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
	lc := compare.RunLibraries(load(ir.SideA, a, workers), load(ir.SideB, b, workers), o, parallel.New(workers))
	return lc, lc.Classify("test")
}

func differing(r *compare.Result) []string {
	var out []string
	for _, row := range r.Library.Rows {
		if row.Status != diff.Identical {
			out = append(out, row.ID+" "+row.Status+" "+row.Summary)
		}
	}
	return out
}

// randomLibrary writes a library of sections over one shared card file:
// it returns the section texts (each a list of statements) and the
// cards, so that tests can reorder them.
func randomLibrary(rng *rand.Rand) (sections [][]string, cards []string) {
	for s := 0; s < 4; s++ {
		sections = append(sections, []string{
			fmt.Sprintf(".param dvth_n=%dm", s*7-10),
			fmt.Sprintf(".param tox_n=%gn", 1.7+0.05*float64(s)),
		})
	}
	for f := 0; f < 3; f++ {
		lo := 20e-9
		for b := 1; b <= 3; b++ {
			hi := lo * 4
			params := []string{
				fmt.Sprintf("lmin=%g", lo), fmt.Sprintf("lmax=%g", hi), "wmin=100n", "wmax=10u",
				fmt.Sprintf("vth0='0.%d+dvth_n'", 40+b), "toxe=tox_n", fmt.Sprintf("u0=%d.%dm", 30+f, rng.Intn(10)),
			}
			cards = append(cards, fmt.Sprintf(".model n%d.%d nmos level=54 version=4.5 %s", f, b, strings.Join(params, " ")))
			lo = hi
		}
	}
	cards = append(cards, ".model pch pmos level=54 version=4.5 vth0='-0.4-dvth_n' toxe=tox_n")
	return sections, cards
}

func libraryText(names []string, sections [][]string, include string) string {
	var b strings.Builder
	for i, n := range names {
		fmt.Fprintf(&b, ".lib %s\n%s\n.include '%s'\n.endl %s\n\n", n, strings.Join(sections[i], "\n"), include, n)
	}
	return b.String()
}

// Sections, models and parameters reordered, and a model moved into an
// included file, give zero differences.
//
// Covers: REQ-CMP-081, REQ-CMP-084
func TestReorderInvariance(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for trial := 0; trial < 5; trial++ {
		sections, cards := randomLibrary(rng)
		names := []string{"tt", "ff", "ss", "fs"}
		a := write(t, map[string]string{"top.lib": libraryText(names, sections, "cards.inc"), "cards.inc": strings.Join(cards, "\n") + "\n"})

		// B: sections in another order, statements and card parameters
		// shuffled, one card in a nested include.
		perm := rng.Perm(len(names))
		var bn []string
		var bs [][]string
		for _, k := range perm {
			st := append([]string{}, sections[k]...)
			rng.Shuffle(len(st), func(i, j int) { st[i], st[j] = st[j], st[i] })
			bn, bs = append(bn, names[k]), append(bs, st)
		}
		var shuffled []string
		for _, c := range cards {
			f := strings.Fields(c)
			ps := f[3:]
			rng.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
			shuffled = append(shuffled, strings.Join(f[:3], " ")+" "+strings.Join(ps, " "))
		}
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		moved := shuffled[0]
		rest := append([]string{".include 'more.inc'"}, shuffled[1:]...)
		b := write(t, map[string]string{"top.lib": libraryText(bn, bs, "cards.inc"), "cards.inc": strings.Join(rest, "\n") + "\n", "more.inc": moved + "\n"})

		_, r := run(t, filepath.Join(a, "top.lib"), filepath.Join(b, "top.lib"), 2)
		if d := differing(r); len(d) > 0 || r.Library.Summary.Sections.Identical != 4 {
			t.Fatalf("trial %d: %d identical sections, differences:\n%s", trial, r.Library.Summary.Sections.Identical, strings.Join(d, "\n"))
		}
	}
}

// Bins re-numbered (nch.3 ↔ nch.7) give zero differences.
//
// Covers: REQ-CMP-085
func TestBinsRenumbered(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	_, cards := randomLibrary(rng)
	var renum []string
	for _, c := range cards {
		f := strings.Fields(c)
		if i := strings.IndexByte(f[1], '.'); i > 0 {
			f[1] = fmt.Sprintf("%s.%d", f[1][:i], 10+rng.Intn(90))
		}
		renum = append(renum, strings.Join(f, " "))
	}
	// Bin numbers must stay distinct within a family.
	seen := map[string]bool{}
	for i, c := range renum {
		name := strings.Fields(c)[1]
		for seen[name] {
			name += "0"
		}
		seen[name] = true
		f := strings.Fields(c)
		f[1] = name
		renum[i] = strings.Join(f, " ")
	}
	head := ".param dvth_n=0 tox_n=1.8n\n"
	a := write(t, map[string]string{"m.lib": head + strings.Join(cards, "\n") + "\n"})
	b := write(t, map[string]string{"m.lib": head + strings.Join(renum, "\n") + "\n"})
	_, r := run(t, filepath.Join(a, "m.lib"), filepath.Join(b, "m.lib"), 1)
	if d := differing(r); len(d) > 0 {
		t.Fatalf("differences:\n%s", strings.Join(d, "\n"))
	}
	if r.Library.Summary.Models.Identical != len(cards) {
		t.Errorf("%d identical models, want %d", r.Library.Summary.Models.Identical, len(cards))
	}
}

// One card parameter changed in a shared file gives one changed
// parameter per section that reaches it, and one grouped row.
//
// Covers: REQ-CMP-083, REQ-CMP-084
func TestSharedCardChange(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	sections, cards := randomLibrary(rng)
	names := []string{"tt", "ff", "ss", "fs"}
	a := write(t, map[string]string{"top.lib": libraryText(names, sections, "cards.inc"), "cards.inc": strings.Join(cards, "\n") + "\n"})
	changed := append([]string{}, cards...)
	changed[4] = strings.Replace(changed[4], "toxe=tox_n", "toxe='tox_n*1.1'", 1)
	b := write(t, map[string]string{"top.lib": libraryText(names, sections, "cards.inc"), "cards.inc": strings.Join(changed, "\n") + "\n"})
	_, r := run(t, filepath.Join(a, "top.lib"), filepath.Join(b, "top.lib"), 4)
	n := 0
	for _, row := range r.Library.Rows {
		if row.Kind == library.KindModel && row.Status != diff.Identical {
			n++
			if strings.Join(row.Changed, ",") != "toxe" || row.Name != "n1" {
				t.Errorf("%s: changed %v", row.ID, row.Changed)
			}
		}
	}
	if n != len(names) {
		t.Errorf("%d changed model rows, want %d", n, len(names))
	}
	var groups []library.GroupRow
	for _, g := range r.Library.Group() {
		if g.Status != diff.Identical {
			groups = append(groups, g)
		}
	}
	if len(groups) != 1 || len(groups[0].Sections) != len(names) || groups[0].Status != diff.Mismatch {
		t.Errorf("groups: %+v", groups)
	}
}

// The same inputs with 1, 2 and 8 workers give byte-identical JSON.
//
// Covers: REQ-CMP-089
func TestWorkersDeterminism(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	spec := gen.LibrarySpec{Sections: 16, Families: 6, Bins: 5, Params: 4}
	if err := gen.WriteLibrary(a, spec); err != nil {
		t.Fatal(err)
	}
	spec.Bins = 6 // re-binned families, coverage changed
	if err := gen.WriteLibrary(b, spec); err != nil {
		t.Fatal(err)
	}
	var first []byte
	for _, w := range []int{1, 2, 8} {
		_, r := run(t, filepath.Join(a, gen.LibraryEntry), filepath.Join(b, gen.LibraryEntry), w)
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = data
			if r.Library.Summary.Differences == 0 {
				t.Fatal("no difference")
			}
			continue
		}
		if !bytes.Equal(first, data) {
			t.Fatalf("%d workers give another result", w)
		}
	}
}

// Changing the tolerance or the ignored parameters reclassifies a library
// result without re-reading or re-pairing.
//
// Covers: REQ-CMP-002, REQ-CMP-084
func TestReclassify(t *testing.T) {
	a := write(t, map[string]string{"m.lib": ".model nch nmos level=54 vth0=0.400 u0=0.030\n"})
	b := write(t, map[string]string{"m.lib": ".model nch nmos level=54 vth0=0.402 u0=0.031\n"})
	lc, r := run(t, filepath.Join(a, "m.lib"), filepath.Join(b, "m.lib"), 1, "tolerance=0.1%")
	if got := differing(r); len(got) != 2 { // the model and its section
		t.Fatalf("tolerance 0.1%%: %v", got)
	}
	lc.Options.Tolerance = 0.01
	r = lc.Classify("test")
	if got := differing(r); len(got) != 2 || !strings.Contains(got[1], "u0") || strings.Contains(got[1], "vth0") {
		t.Fatalf("tolerance 1%%: %v", got)
	}
	lc.Options.IgnoreParams = []string{"u0"}
	r = lc.Classify("test")
	if got := differing(r); len(got) != 0 {
		t.Fatalf("u0 ignored: %v", got)
	}
}

// A parameter written on one side only compares with
// model_param_defaults; without a default it is a difference.
//
// Covers: REQ-CMP-084
func TestModelParamDefaults(t *testing.T) {
	a := write(t, map[string]string{"m.lib": ".model nch.1 nmos level=54 lmin=1u lmax=2u vth0=0.4 k2=0\n"})
	b := write(t, map[string]string{"m.lib": ".model nch.1 nmos level=54 lmin=1u lmax=2u vth0=0.4\n"})
	_, r := run(t, filepath.Join(a, "m.lib"), filepath.Join(b, "m.lib"), 1)
	if got := differing(r); len(got) != 2 || !strings.Contains(got[1], "k2 0 → —") {
		t.Fatalf("without default: %v", got)
	}
	_, r = run(t, filepath.Join(a, "m.lib"), filepath.Join(b, "m.lib"), 1, "model_param_defaults=n*=k2:0|k1:0.5")
	if got := differing(r); len(got) != 0 {
		t.Fatalf("with default: %v", got)
	}
}

// Overrides (-D) replace section parameters of the same name, on the
// side they apply to, and move the card values that use them.
//
// Covers: REQ-CMP-083
func TestOverrides(t *testing.T) {
	text := ".lib tt\n.param dvth=0\n.model nch nmos level=54 vth0='0.4+dvth'\n.endl tt\n"
	a := write(t, map[string]string{"m.lib": text})
	b := write(t, map[string]string{"m.lib": text})
	oa := parse.DefaultOptions()
	oa.Side, oa.Entries = ir.SideA, []string{filepath.Join(a, "m.lib")}
	ob := parse.DefaultOptions()
	ob.Side, ob.Entries = ir.SideB, []string{filepath.Join(b, "m.lib")}
	ob.Defines = []parse.Define{{Name: "dvth", Value: "0.02"}}
	o := compare.Defaults()
	lc := compare.RunLibraries(parse.LoadLibrary(oa), parse.LoadLibrary(ob), o, nil)
	r := lc.Classify("test")
	got := differing(r)
	if len(got) != 3 || !strings.Contains(got[1], "dvth 0 → 0.02") || !strings.Contains(got[2], "vth0 0.4 → 0.42") {
		t.Fatalf("differences: %v", got)
	}
}

// Dims accepts …min/…max pairs only.
//
// Covers: REQ-CMP-085
func TestDims(t *testing.T) {
	if _, err := library.Dims(library.DefaultBinRangeParams); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"lmin"}, {"lmin", "lmax", "wmax"}, {"lmin", "lmax", "width"}, {"min", "max"}} {
		if _, err := library.Dims(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	o := compare.Defaults()
	if err := o.Set("bin_range_params", "lmin,lmax,wmin"); err == nil {
		t.Error("bin_range_params without wmax accepted")
	}
}

// Coverage is compared in the dimensions of the family pair: a family
// whose bins tile the same (L, W) area differently is identical; one
// whose area differs lists the areas covered by one side only.
//
// Covers: REQ-CMP-085
func TestCoverage(t *testing.T) {
	a := write(t, map[string]string{"m.lib": "" +
		".model n.1 nmos lmin=1u lmax=2u wmin=1u wmax=2u\n" +
		".model n.2 nmos lmin=1u lmax=2u wmin=2u wmax=4u\n" +
		".model n.3 nmos lmin=2u lmax=4u wmin=1u wmax=4u\n"})
	// The same area cut the other way.
	b := write(t, map[string]string{"m.lib": "" +
		".model n.1 nmos lmin=1u lmax=4u wmin=1u wmax=2u\n" +
		".model n.2 nmos lmin=1u lmax=4u wmin=2u wmax=4u\n"})
	_, r := run(t, filepath.Join(a, "m.lib"), filepath.Join(b, "m.lib"), 1)
	fam := family(t, r)
	if fam.Status != diff.Identical || fam.Coverage == nil || !fam.Coverage.ReBinned || strings.Join(fam.Coverage.Dims, ",") != "L,W" {
		t.Fatalf("re-cut family: %+v %+v", fam, fam.Coverage)
	}
	// B covers W up to 5u.
	c := write(t, map[string]string{"m.lib": "" +
		".model n.1 nmos lmin=1u lmax=4u wmin=1u wmax=2u\n" +
		".model n.2 nmos lmin=1u lmax=4u wmin=2u wmax=5u\n"})
	_, r = run(t, filepath.Join(a, "m.lib"), filepath.Join(c, "m.lib"), 1)
	fam = family(t, r)
	if fam.Status != diff.Mismatch || len(fam.Coverage.OnlyA) != 0 || strings.Join(fam.Coverage.OnlyB, ";") != "L [1u, 4u) × W [4u, 5u)" {
		t.Fatalf("wider family: %+v %+v", fam, fam.Coverage)
	}
	if r.Summary.Topology != "differs" {
		t.Errorf("a coverage change is a topology difference")
	}
}

func family(t *testing.T, r *compare.Result) library.Row {
	t.Helper()
	for _, row := range r.Library.Rows {
		if row.Kind == library.KindFamily {
			return row
		}
	}
	t.Fatal("no family row")
	return library.Row{}
}

// In a case-sensitive comparison (Spectre only), section parameters that
// differ only by case are two rows.
//
// Covers: REQ-CMP-086
func TestSectionParamsCase(t *testing.T) {
	text := "simulator lang=spectre\nlibrary lib\nsection tt\nparameters Vth_n=1 vth_n=2\nmodel n1 bsim4 type=n vth0=Vth_n\nendsection tt\nendlibrary lib\n"
	a := write(t, map[string]string{"m.scs": text})
	b := write(t, map[string]string{"m.scs": strings.Replace(text, "vth_n=2", "vth_n=3", 1)})
	_, r := run(t, filepath.Join(a, "m.scs"), filepath.Join(b, "m.scs"), 2)
	got := differing(r)
	want := []string{"section:tt mismatch", "param:tt:vth_n mismatch"}
	if len(got) != 2 || !strings.HasPrefix(got[0], want[0]) || !strings.HasPrefix(got[1], want[1]) {
		t.Errorf("differences: %q", got)
	}
}

// Bound grouping is bounded by the tolerance: values chained within 1e-9
// of each other but further apart from the first do not merge.
//
// Covers: REQ-CMP-085
func TestBinGroupingNotTransitive(t *testing.T) {
	card := ".model nch.1 nmos level=54 lmin=20n lmax=%s wmin=100n wmax=10u vth0=0.4\n.model nch.2 nmos level=54 lmin=%s lmax=20u wmin=100n wmax=10u vth0=0.4\n"
	a := write(t, map[string]string{"m.lib": fmt.Sprintf(card, "1u", "1u")})
	b := write(t, map[string]string{"m.lib": fmt.Sprintf(card, "1.0000000009u", "1.0000000018u")})
	_, r := run(t, filepath.Join(a, "m.lib"), filepath.Join(b, "m.lib"), 1)
	// nch.1 pairs (1u ≈ 1.0000000009u); nch.2 does not (1.0000000018u is
	// beyond the tolerance from 1u).
	n := 0
	for _, row := range r.Library.Rows {
		if row.Kind == library.KindModel && (row.Status == diff.AOnly || row.Status == diff.BOnly) {
			n++
		}
	}
	if n != 2 {
		t.Errorf("one-sided bins: %d, want 2\n%q", n, differing(r))
	}
}

// writeTree writes files (relative path → text) into dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Encrypted rows are keyed by library path and ordinal: two files with
// the same base name in different folders are two keys, a library moved
// as a whole keeps its keys, and the ordinal counts every block of the
// file, whichever ones a section reaches.
//
// Covers: REQ-CMP-088
func TestEncryptedKeys(t *testing.T) {
	files := map[string]string{
		"top.lib": ".lib tt\n.param fast=0\n.include 'nmos/models.inc'\n.include 'pmos/models.inc'\n.endl tt\n" +
			".lib ff\n.param fast=1\n.include 'nmos/models.inc'\n.include 'pmos/models.inc'\n.endl ff\n",
		"nmos/models.inc": ".model nch nmos level=54\n.if (fast == 1)\n.prot\nRkFTVA==\n.unprot\n.endif\n.prot\nTk1PUw==\n.unprot\n",
		"pmos/models.inc": ".model pch pmos level=54\n.prot\nUE1PUw==\n.unprot\n",
	}
	a, b := t.TempDir(), filepath.Join(t.TempDir(), "moved", "deeper")
	writeTree(t, a, files)
	writeTree(t, b, files)
	_, r := run(t, filepath.Join(a, "top.lib"), filepath.Join(b, "top.lib"), 2)
	if d := differing(r); len(d) > 0 {
		t.Fatalf("moved library differs: %v", d)
	}
	var keys []string
	for _, row := range r.Library.Rows {
		if row.Kind == library.KindEncrypted {
			keys = append(keys, row.ID)
		}
	}
	want := []string{"encrypted:tt:nmos/models.inc#2", "encrypted:tt:pmos/models.inc#1",
		"encrypted:ff:nmos/models.inc#1", "encrypted:ff:nmos/models.inc#2", "encrypted:ff:pmos/models.inc#1"}
	if strings.Join(keys, " ") != strings.Join(want, " ") {
		t.Errorf("keys = %v, want %v", keys, want)
	}
	// One byte changed inside the block that only ff reaches.
	writeTree(t, b, map[string]string{"nmos/models.inc": strings.Replace(files["nmos/models.inc"], "RkFTVA==", "RkFTVB==", 1)})
	_, r = run(t, filepath.Join(a, "top.lib"), filepath.Join(b, "top.lib"), 1)
	if d := differing(r); len(d) != 2 || !strings.HasPrefix(d[1], "encrypted:ff:nmos/models.inc#1 mismatch") {
		t.Errorf("differences = %v", d)
	}
}

// Macro-model subcircuits give subckt rows per section and their devices
// in the device rows with their section; results do not depend on the
// number of workers, and a reclassification gives the same rows.
//
// Covers: REQ-CMP-087, REQ-CMP-089
func TestCellsPerSection(t *testing.T) {
	files := map[string]string{
		"m.lib": ".lib tt\n.param rg0=10\n.include 'c.inc'\n.endl tt\n.lib ff\n.param rg0=10\n.include 'c.inc'\n.endl ff\n",
		"c.inc": ".model nch nmos level=54\n.subckt nch_rf d g s b w=1u l=100n\nm0 d gi s b nch w=w l=l\nrg g gi rg0\n.ends\n",
	}
	a, b := t.TempDir(), t.TempDir()
	writeTree(t, a, files)
	writeTree(t, b, map[string]string{"m.lib": strings.Replace(files["m.lib"], ".param rg0=10\n.include 'c.inc'\n.endl ff", ".param rg0=20\n.include 'c.inc'\n.endl ff", 1), "c.inc": files["c.inc"]})
	var first []byte
	for _, w := range []int{1, 4} {
		lc, r := run(t, filepath.Join(a, "m.lib"), filepath.Join(b, "m.lib"), w)
		got := differing(r)
		if len(got) != 3 || got[2] != "subckt:ff:nch_rf mismatch 1 device difference" {
			t.Fatalf("differences = %v", got)
		}
		var secs []string
		for _, d := range r.Devices {
			secs = append(secs, d.Section+":"+d.A.Path+":"+d.Status)
		}
		if strings.Join(secs, " ") != "tt:nch_rf.m0:identical tt:nch_rf.rg:identical ff:nch_rf.m0:identical ff:nch_rf.rg:mismatch" {
			t.Errorf("devices = %v", secs)
		}
		js, _ := json.Marshal(r)
		again, _ := json.Marshal(lc.Classify("test"))
		if !bytes.Equal(js, again) {
			t.Error("reclassification differs")
		}
		if first == nil {
			first = js
		} else if !bytes.Equal(first, js) {
			t.Error("result with 4 workers differs from 1 worker")
		}
	}
}
