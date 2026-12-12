package parse

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/units"
)

const corpusDir = "../../testdata/external"

// readTables reads the [[file]] tables of the corpus TOML files. Only the
// subset they use is supported: [[file]] headers, comments, and
// key = "string" | true/false | integer | ["string", …] on one line.
func readTables(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	var cur map[string]any
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "[["):
			cur = map[string]any{}
			if line == "[[file]]" {
				out = append(out, cur)
			}
			continue
		case strings.HasPrefix(line, "["):
			cur = nil
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("%s:%d: cannot read %q", path, n, line)
		}
		if cur == nil {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case strings.HasPrefix(v, "["):
			var list []string
			for _, item := range strings.Split(strings.Trim(v, "[]"), ",") {
				if item = strings.TrimSpace(item); item != "" {
					s, err := strconv.Unquote(item)
					if err != nil {
						t.Fatalf("%s:%d: %v", path, n, err)
					}
					list = append(list, s)
				}
			}
			cur[k] = list
		case strings.HasPrefix(v, `"`):
			s, err := strconv.Unquote(v)
			if err != nil {
				t.Fatalf("%s:%d: %v", path, n, err)
			}
			cur[k] = s
		default:
			cur[k] = v
		}
	}
	return out
}

type corpusFile struct {
	path, dialect, sha string
	bytes              int64
	committed          bool
}

func manifest(t *testing.T) []corpusFile {
	var files []corpusFile
	for _, m := range readTables(t, filepath.Join(corpusDir, "manifest.toml")) {
		n, _ := strconv.ParseInt(fmt.Sprint(m["bytes"]), 10, 64)
		files = append(files, corpusFile{path: m["path"].(string), dialect: m["dialect"].(string),
			sha: m["sha256"].(string), bytes: n, committed: m["committed"] == "true"})
	}
	if len(files) == 0 {
		t.Fatal("empty manifest")
	}
	return files
}

// Covers: REQ-GEN-040
func TestCorpusChecksums(t *testing.T) {
	for _, f := range manifest(t) {
		data, err := os.ReadFile(filepath.Join(corpusDir, f.path))
		if !f.committed {
			continue // fetched on demand, verified by tools/fetchcorpus
		}
		if err != nil {
			t.Errorf("%s: %v", f.path, err)
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != f.sha || int64(len(data)) != f.bytes {
			t.Errorf("%s: checksum or size differs from manifest.toml (corpus files are never edited)", f.path)
		}
		if _, err := os.Stat(filepath.Join(corpusDir, filepath.Dir(f.path), "LICENSE")); err != nil {
			t.Errorf("%s: no LICENSE next to it", f.path)
		}
	}
}

// Dialect detection on the corpus: SPICE family files and Spectre files are
// recognised. (Detection is completed in M3.)
func TestCorpusDetection(t *testing.T) {
	for _, f := range manifest(t) {
		if !f.committed {
			continue
		}
		o := DefaultOptions()
		o.Entries = []string{filepath.Join(corpusDir, f.path)}
		nl := Load(o)
		if got := string(nl.Files[0].Dialect); got != f.dialect {
			t.Errorf("%s: detected %s, manifest says %s", f.path, got, f.dialect)
		}
	}
}

// Parse smoke test (specs/quality/test-corpus.md#how-the-corpus-is-used):
// every corpus file loads with exactly the diagnostics of
// expectations.toml, and gives the same IR with 64-byte chunks on 4
// workers.
//
// Covers: REQ-PAR-052, REQ-INC-002, REQ-INC-006, REQ-GEN-038
func TestCorpusSmoke(t *testing.T) {
	exp := map[string]map[string]any{}
	for _, e := range readTables(t, filepath.Join(corpusDir, "expectations.toml")) {
		exp[e["path"].(string)] = e
	}
	for _, f := range manifest(t) {
		if !f.committed {
			continue
		}
		t.Run(f.path, func(t *testing.T) {
			e, ok := exp[f.path]
			if !ok {
				t.Fatalf("no entry in expectations.toml")
			}
			abs, _ := filepath.Abs(filepath.Join(corpusDir, f.path))
			o := DefaultOptions()
			o.Dialect = ir.Dialect(f.dialect)
			o.Entries = []string{abs}
			if sec, ok := e["section"].(string); ok {
				top := filepath.Join(t.TempDir(), "top.sp")
				os.WriteFile(top, []byte(fmt.Sprintf(".lib '%s' %s\n", abs, sec)), 0o644)
				o.Entries = []string{top}
				o.Dialect = ir.Spice
			}
			if s, ok := e["scale"].(string); ok {
				o.Scale, _ = units.Parse(s, units.SPICE)
			}
			nl := Load(o)
			got := map[string]int{}
			for _, d := range nl.Diags {
				got[d.Code]++
			}
			for c, n := range nl.DiagOverflow {
				got[c] += n
			}
			var gotList []string
			for c, n := range got {
				gotList = append(gotList, fmt.Sprintf("%s %d", c, n))
			}
			sort.Strings(gotList)
			want, _ := e["diagnostics"].([]string)
			sort.Strings(want)
			if strings.Join(gotList, ", ") != strings.Join(want, ", ") {
				t.Errorf("diagnostics:\n  got  %v\n  want %v", gotList, want)
			}
			var a, b bytes.Buffer
			ir.WriteJSON(&a, nl)
			o.ChunkSize, o.Pool = 64, parallel.New(4)
			ir.WriteJSON(&b, Load(o))
			if !bytes.Equal(a.Bytes(), b.Bytes()) {
				t.Errorf("64-byte chunks on 4 workers give another IR:\n%s", firstDiff(a.Bytes(), b.Bytes()))
			}
		})
	}
}

// Corpus libraries list their sections (specs/roadmap.md, 1.2 step 2):
// every corpus file with "sections" in expectations.toml, read in
// library mode, gives those sections in order, is detected as a library,
// and gives the same result with 64-byte chunks on 4 workers.
//
// Covers: REQ-CMP-080, REQ-CMP-081
func TestCorpusLibrarySections(t *testing.T) {
	n := 0
	for _, e := range readTables(t, filepath.Join(corpusDir, "expectations.toml")) {
		want, ok := e["sections"].([]string)
		if !ok {
			continue
		}
		n++
		path := e["path"].(string)
		t.Run(path, func(t *testing.T) {
			abs, _ := filepath.Abs(filepath.Join(corpusDir, path))
			o := DefaultOptions()
			o.Entries = []string{abs}
			lib := LoadLibrary(o)
			var got []string
			for _, s := range lib.Sections {
				got = append(got, s.Name)
			}
			if strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("sections:\n  got  %v\n  want %v", got, want)
			}
			if d := lib.Detect(); !d.Library {
				t.Errorf("not detected as a library: %s", d.Reason)
			}
			var a, b bytes.Buffer
			lib.Summary().WriteJSON(&a)
			o.ChunkSize, o.Pool = 64, parallel.New(4)
			LoadLibrary(o).Summary().WriteJSON(&b)
			if !bytes.Equal(a.Bytes(), b.Bytes()) {
				t.Errorf("64-byte chunks on 4 workers give another result:\n%s", firstDiff(a.Bytes(), b.Bytes()))
			}
		})
	}
	if n == 0 {
		t.Fatal("no corpus library in expectations.toml")
	}
}
