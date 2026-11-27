package discover

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/parallel"
)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, c := range files {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func opts() Options {
	return Options{Expander: include.Expander{LookupEnv: func(string) (string, bool) { return "", false },
		HomeDir: func(string) (string, error) { return "/nonexistent", nil }}}
}

func roles(r Result, dir string) string {
	var out []string
	for _, f := range r.Folder.Files {
		rel, _ := filepath.Rel(dir, f.Path)
		s := rel + "=" + f.Role
		if f.Reason != "" {
			s += "(" + f.Reason + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func codes(r Result) string {
	var cs []string
	for _, d := range r.Diags.List {
		cs = append(cs, d.Code)
	}
	sort.Strings(cs)
	return strings.Join(cs, " ")
}

// Covers: REQ-IN-004, REQ-IN-001
func TestFolderOneRoot(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"top.sp":         ".include 'cells/inv.inc'\n.lib \"models.lib\" tt\nX1 a b inv\n",
		"cells/inv.inc":  ".subckt inv a y\n.ends\n",
		"models.lib":     ".lib tt\n.model n nmos\n.endl\n",
		"README.txt":     "not a netlist\n",
		"netlist":        "// Virtuoso\nsimulator lang=spectre\nsubckt x (a)\nends x\n",
		".hidden.sp":     "X1 a b c\n",
		"data.bin":       "\x00\x01binary",
		"sub/other.sp":   ".subckt other a\n.ends\n",
		"sub/.git/x.sp":  ".subckt x a\n.ends\n",
		"cells/cell2.sp": ".subckt cell2 a\n.ends\n",
	})
	r := Folder(dir, opts())
	if got := roles(r, dir); got != "models.lib=included netlist=entry top.sp=entry README.txt=ignored(not a netlist) "+
		"cells=ignored(folder (use --recursive)) data.bin=ignored(binary file) sub=ignored(folder (use --recursive))" {
		t.Errorf("roles: %s", got)
	}
	want := []string{filepath.Join(dir, "netlist"), filepath.Join(dir, "top.sp")}
	if strings.Join(r.Entries, ",") != strings.Join(want, ",") {
		t.Errorf("entries: %v", r.Entries)
	}
	if !strings.Contains(codes(r), "IN-W-MULTI-ROOT") {
		t.Errorf("diagnostics: %s", codes(r))
	}

	// Recursive: cells/inv.inc is included by top.sp; cells/cell2.sp and
	// sub/other.sp are roots; hidden folders are skipped.
	o := opts()
	o.Recursive = true
	r = Folder(dir, o)
	want = []string{filepath.Join(dir, "cells/cell2.sp"), filepath.Join(dir, "netlist"), filepath.Join(dir, "sub/other.sp"), filepath.Join(dir, "top.sp")}
	if strings.Join(r.Entries, ",") != strings.Join(want, ",") {
		t.Errorf("recursive entries: %v", r.Entries)
	}
	for _, f := range r.Folder.Files {
		if strings.Contains(f.Path, ".git") || strings.Contains(f.Path, ".hidden") {
			t.Errorf("hidden file listed: %s", f.Path)
		}
		if strings.HasSuffix(f.Path, "inv.inc") && f.Role != "included" {
			t.Errorf("inv.inc: %s", f.Role)
		}
	}
}

func TestFolderSingleRootAndCycles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"top.scs":   "simulator lang=spectre\ninclude \"a.scs\"\n",
		"a.scs":     "include \"b.scs\"\nsubckt a (x)\nends a\n",
		"b.scs":     "subckt b (x)\nends b\n",
		"c1.sp":     ".inc c2.sp\n",
		"c2.sp":     ".inc c1.sp\n",
		"cell10.sp": ".subckt c10 a\n.ends\n",
		"cell9.sp":  ".subckt c9 a\n.ends\n",
	})
	r := Folder(dir, opts())
	got := strings.Join(r.Entries, ",")
	want := strings.Join([]string{filepath.Join(dir, "c1.sp"), filepath.Join(dir, "cell9.sp"), filepath.Join(dir, "cell10.sp"), filepath.Join(dir, "top.scs")}, ",")
	if got != want {
		t.Errorf("entries: %s\nwant %s", got, want)
	}
	// A link loop is not followed twice.
	os.Symlink(dir, filepath.Join(dir, "loop"))
	o := opts()
	o.Recursive = true
	if r := Folder(dir, o); len(r.Entries) != 4 {
		t.Errorf("with a link loop: %v", r.Entries)
	}
	// An empty folder.
	if r := Folder(t.TempDir(), opts()); len(r.Entries) != 0 || codes(r) != "IN-E-NOT-FOUND" {
		t.Errorf("empty: %v %s", r.Entries, codes(r))
	}
}

func TestNaturalLess(t *testing.T) {
	in := []string{"cell10", "cell9", "cell1", "a", "cell09b", "cell9a", "b2", "b02"}
	sort.Slice(in, func(i, j int) bool { return NaturalLess(in[i], in[j]) })
	if got := strings.Join(in, " "); got != "a b2 b02 cell1 cell9 cell9a cell09b cell10" {
		t.Errorf("order: %s", got)
	}
}

// A line longer than any buffer does not stop the pre-scan; two links to
// one file give one candidate; the result does not depend on the workers.
func TestFolderLongLinesLinksAndWorkers(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"top.sp":   "* " + strings.Repeat("x", 3<<20) + "\n.include 'cell.inc'\nX1 a b cell\n",
		"cell.inc": ".subckt cell a b\n.ends\n",
	})
	for i := 0; i < 20; i++ {
		write(t, dir, map[string]string{filepath.Join("many", "f"+strings.Repeat("0", i%3)+string(rune('a'+i))+".sp"): ".subckt c a\n.ends\n"})
	}
	if err := os.Symlink(filepath.Join(dir, "cell.inc"), filepath.Join(dir, "link.inc")); err != nil {
		t.Fatal(err)
	}
	r := Folder(dir, opts())
	if len(r.Entries) != 1 || filepath.Base(r.Entries[0]) != "top.sp" {
		t.Errorf("entries: %v (%s)", r.Entries, codes(r))
	}
	if got := roles(r, dir); !strings.Contains(got, "link.inc=ignored(same file as cell.inc)") {
		t.Errorf("roles: %s", got)
	}
	o := opts()
	o.Recursive = true
	want := roles(Folder(dir, o), dir)
	o.Pool = parallel.New(4)
	if got := roles(Folder(dir, o), dir); got != want {
		t.Errorf("4 workers:\n%s\nwant\n%s", got, want)
	}
}
