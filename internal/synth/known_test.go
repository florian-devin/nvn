package synth_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/synth"
)

const knownDir = "testdata/known-defects"

// The case of every known defect still fails: it is shown as skipped, with
// what nvn answers. A case that passes fails this test, so that the change
// that fixes a defect cannot forget to take it off the list.
//
// A case is a folder named <id> or <id>--<variant>: README.md, the two
// inputs, args.txt (one argument per line, the inputs last) and want.txt,
// same or different.
func TestKnownDefects(t *testing.T) {
	entries, err := os.ReadDir(knownDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // no folder: no known defect
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		id, _, _ := strings.Cut(e.Name(), "--")
		seen[id] = true
		t.Run(e.Name(), func(t *testing.T) {
			about, listed := synth.Known[id]
			if !listed {
				t.Fatalf("%s is not in synth.Known", id)
			}
			dir := filepath.Join(knownDir, e.Name())
			read := func(name string) string {
				b, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(string(b))
			}
			read("README.md")
			c := comparison{want: map[string]func(*outcome) string{"same": same0, "different": changed}[read("want.txt")]}
			if c.want == nil {
				t.Fatal("want.txt must say same or different")
			}
			args := strings.Fields(read("args.txt"))
			n := len(args) - 2
			file := func(name string) synth.Files {
				return synth.Files{Entry: name, Data: map[string]string{name: read(name) + "\n"}}
			}
			c.args, c.a, c.b = args[:n], file(args[n]), file(args[n+1])
			msg := c.compare(t.TempDir(), false)
			switch {
			case msg == "":
				t.Errorf("%s no longer fails: remove it from synth.Known and move its case to testdata/compare", e.Name())
			case strings.HasPrefix(msg, "harness:") || strings.HasPrefix(msg, "no-result:"):
				t.Error(msg)
			default:
				t.Skipf("known defect: %s\n%s", about, msg)
			}
		})
	}
	for id := range synth.Known {
		if !seen[id] {
			t.Errorf("%s has no case in %s", id, knownDir)
		}
	}
}

// Every known defect is avoided somewhere, or declared as covered by its
// case only: the list says what the random tests do not cover.
func TestKnownDefectsAvoided(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	avoided := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`Avoid\("([a-z-]+)"\)`).FindAllStringSubmatch(string(b), -1) {
			avoided[m[1]] = true
		}
	}
	for id := range synth.Known {
		if avoided[id] == synth.CaseOnly[id] {
			t.Errorf("%s: avoided %v, case only %v", id, avoided[id], synth.CaseOnly[id])
		}
	}
	for id := range avoided {
		if _, listed := synth.Known[id]; !listed {
			t.Errorf("%s is avoided and is not in synth.Known", id)
		}
	}
	for id := range synth.CaseOnly {
		if _, listed := synth.Known[id]; !listed {
			t.Errorf("%s is case only and is not in synth.Known", id)
		}
	}
}
