package parse

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/gen"
	"github.com/florian-devin/nvn/internal/parallel"
)

// renderLibrary reads a case in library mode and returns its summary
// JSON with the case directory replaced by ".".
func renderLibrary(t *testing.T, o Options) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := LoadLibrary(o).Summary().WriteJSON(&b); err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(b.Bytes(), []byte(o.Cwd), []byte("."))
}

// Library golden cases (testdata/library): every case is read in library
// mode with the normal chunk size and one worker, then with 64-byte
// chunks on 4 and 8 workers; all must give expected.json.
//
// Covers: REQ-CMP-080, REQ-CMP-081
func TestLibraryGolden(t *testing.T) {
	cases, _ := filepath.Glob("../../testdata/library/*")
	if len(cases) == 0 {
		t.Fatal("no library golden cases")
	}
	for _, dir := range cases {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		abs, _ := filepath.Abs(dir)
		t.Run(filepath.Base(abs), func(t *testing.T) {
			if _, err := os.Stat(filepath.Join(abs, "README.md")); err != nil {
				t.Errorf("missing README.md")
			}
			o := caseOptions(t, abs, "") // dialects detected unless args.txt forces one
			got := renderLibrary(t, o)
			want := filepath.Join(abs, "expected.json")
			if *update {
				if err := os.WriteFile(want, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			exp, err := os.ReadFile(want)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/parse -update)", err)
			}
			if !bytes.Equal(got, exp) {
				t.Errorf("output differs from expected.json:\n%s", firstDiff(exp, got))
			}
			for _, w := range []int{4, 8} {
				o.ChunkSize = 64
				o.Pool = parallel.New(w)
				if small := renderLibrary(t, o); !bytes.Equal(small, got) {
					t.Errorf("64-byte chunks on %d workers give another result:\n%s", w, firstDiff(got, small))
				}
			}
		})
	}
}

// A generated library (tools/gennetlist -library) lists every section,
// each with every card of the shared model file, and reads the same with
// 1 and 8 workers.
//
// Covers: REQ-CMP-080, REQ-CMP-081
func TestLibraryGenerated(t *testing.T) {
	dir := t.TempDir()
	spec := gen.LibrarySpec{Sections: 12, Families: 3, Bins: 4, Params: 3}
	if err := gen.WriteLibrary(dir, spec); err != nil {
		t.Fatal(err)
	}
	o := DefaultOptions()
	o.Entries = []string{filepath.Join(dir, gen.LibraryEntry)}
	lib := LoadLibrary(o)
	if d := lib.Detect(); !d.Library {
		t.Errorf("not detected as a library: %s", d.Reason)
	}
	if len(lib.Sections) != spec.Sections || len(lib.Files) != 2 {
		t.Fatalf("%d sections over %d files, want %d over 2", len(lib.Sections), len(lib.Files), spec.Sections)
	}
	for i, s := range lib.Sections {
		c := s.Counts()
		if s.Name != gen.SectionName(i) || c.Params != 2 || c.Models != spec.Families*spec.Bins ||
			c.Bins != spec.Families*spec.Bins || c.Families != spec.Families || len(s.Netlist.Diags) != 0 {
			t.Errorf("section %d: %s %+v %v", i, s.Name, c, s.Netlist.Diags)
		}
	}
	var a, b bytes.Buffer
	lib.Summary().WriteJSON(&a)
	o.ChunkSize, o.Pool = 256, parallel.New(8)
	LoadLibrary(o).Summary().WriteJSON(&b)
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Errorf("8 workers give another result:\n%s", firstDiff(a.Bytes(), b.Bytes()))
	}
}

// Sections reaching files in different orders get the same side-wide
// file IDs whatever the number of workers and the scheduling.
//
// Covers: REQ-CMP-081
func TestLibraryFileIDsDeterministic(t *testing.T) {
	dir := t.TempDir()
	const n = 9
	var top strings.Builder
	for i := 0; i < n; i++ {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.inc", i)), []byte(fmt.Sprintf(".model m%d nmos level=1\n.param p%d=%d\n", i, i, i)), 0o644)
		fmt.Fprintf(&top, ".lib s%d\n", i)
		for k := 0; k < 4; k++ {
			fmt.Fprintf(&top, ".include 'f%d.inc'\n", (n-i+k*2)%n)
		}
		fmt.Fprintf(&top, ".endl s%d\n", i)
	}
	os.WriteFile(filepath.Join(dir, "top.lib"), []byte(top.String()), 0o644)
	o := DefaultOptions()
	o.Entries = []string{filepath.Join(dir, "top.lib")}
	var want bytes.Buffer
	LoadLibrary(o).Summary().WriteJSON(&want)
	for run := 0; run < 5; run++ {
		o.ChunkSize, o.Pool = 64, parallel.New(2+run*3)
		var got bytes.Buffer
		lib := LoadLibrary(o)
		lib.Summary().WriteJSON(&got)
		if !bytes.Equal(want.Bytes(), got.Bytes()) {
			t.Fatalf("run %d: another result:\n%s", run, firstDiff(want.Bytes(), got.Bytes()))
		}
		for _, s := range lib.Sections {
			for _, m := range s.Netlist.Models {
				if lib.Files[m.Loc.File].Path != filepath.Join(dir, fmt.Sprintf("f%s.inc", m.Name[1:])) || m.Loc.Line != 1 {
					t.Fatalf("model %s located at %s:%d", m.Name, lib.Files[m.Loc.File].Path, m.Loc.Line)
				}
			}
		}
	}
}

// A prelude file that cannot be read is reported once, for the side, not
// in every section; Spectre sections whose names differ only by case are
// both listed on their file.
//
// Covers: REQ-CMP-081
func TestLibraryPreludeAndSectionCase(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "top.scs"), []byte("simulator lang=spectre\nlibrary l\nsection tt\nparameters a=1\nendsection tt\nsection TT\nparameters a=2\nendsection TT\nendlibrary l\n"), 0o644)
	o := DefaultOptions()
	o.Entries = []string{filepath.Join(dir, "top.scs")}
	o.Prelude = []string{filepath.Join(dir, "missing.param")}
	lib := LoadLibrary(o)
	n := 0
	for _, d := range lib.Diags {
		if d.Code == "IN-E-NOT-FOUND" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("side diagnostics: %v", lib.Diags)
	}
	for _, s := range lib.Sections {
		if len(s.Netlist.Diags) != 0 {
			t.Errorf("section %s: %v", s.Name, s.Netlist.Diags)
		}
	}
	if len(lib.Sections) != 2 || len(lib.Files) != 1 || strings.Join(lib.Files[0].Sections, " ") != "tt TT" {
		t.Errorf("%d sections, files %+v", len(lib.Sections), lib.Files)
	}
}

// Prescreen rules out, from the netlist reading alone, a side that cannot
// be a library, and agrees with Detect on what it decides; it defers to
// library detection otherwise.
//
// Covers: REQ-CMP-080
func TestLibraryPrescreen(t *testing.T) {
	for _, c := range []struct {
		name, text string
		decided    bool
	}{
		{"cells.cdl", ".subckt inv a y vdd vss\nmn y a vss vss nch w=1u l=0.1u\n.ends\n", true},
		{"cells.sp", ".model nch nmos level=54\n.subckt inv a y vdd vss\nmn y a vss vss nch w=1u l=0.1u\n.ends\n", true},
		{"top.sp", ".model nch nmos level=54\nm1 d g s b nch\n", true},
		{"empty.sp", "* nothing\n", true},
		{"models.lib", ".model nch nmos level=54\n.subckt nw d g s b w=1u l=1u\nm1 d g s b nch w=w l=l\n.ends\n", false},
		{"lib.lib", ".lib tt\n.param a=1\n.endl tt\n", false},
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, c.name), []byte(c.text), 0o644)
		o := DefaultOptions()
		o.Entries = []string{filepath.Join(dir, c.name)}
		d, ok := Prescreen(Load(o))
		if ok != c.decided {
			t.Errorf("%s: decided %v, want %v (%s)", c.name, ok, c.decided, d.Reason)
			continue
		}
		if ok {
			// Detect counts top elements per section too: compare the
			// verdict only for them.
			if want := LoadLibrary(o).Detect(); want.Library || want.Reason != d.Reason && c.name != "top.sp" {
				t.Errorf("%s: prescreen %q, detect %+v", c.name, d.Reason, want)
			}
		}
	}
}
