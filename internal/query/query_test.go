package query

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files of testdata/query")

const dir = "../../testdata/query"

type side struct {
	Path   string             `json:"path"`
	Cell   string             `json:"cell"`
	Type   string             `json:"type"`
	Model  string             `json:"model"`
	Nets   map[string]string  `json:"nets"`
	Params map[string]float64 `json:"params"`
	File   string             `json:"file"`
	Line   float64            `json:"line"`
	Merged float64            `json:"merged"`
}

type row struct {
	ID        string             `json:"id"`
	Status    string             `json:"status"`
	A         *side              `json:"a"`
	B         *side              `json:"b"`
	Changed   []string           `json:"changed"`
	Delta     float64            `json:"delta"`
	Deltas    map[string]float64 `json:"deltas"`
	AbsDeltas map[string]float64 `json:"absdeltas"`
	Method    string             `json:"method"`
	Waived    bool               `json:"waived"`
}

// toy is a Binder over rows.json, used to test evaluation.
type toy []row

func (t toy) sides(i int, s Side) []*side {
	var out []*side
	if s != SideB && t[i].A != nil {
		out = append(out, t[i].A)
	}
	if s != SideA && t[i].B != nil {
		out = append(out, t[i].B)
	}
	return out
}

func (t toy) Text(r Ref) func(int, func(string) bool) bool {
	return func(i int, y func(string) bool) bool {
		switch r.Field.Name {
		case "status":
			return y(t[i].Status)
		case "method":
			return y(t[i].Method)
		case "changed":
			for _, c := range t[i].Changed {
				if y(c) {
					return true
				}
			}
			return false
		}
		for _, s := range t.sides(i, r.Side) {
			var vals []string
			switch r.Field.Name {
			case "type":
				vals = []string{s.Type}
			case "name":
				vals = []string{s.Path[strings.LastIndexByte(s.Path, '.')+1:]}
			case "path":
				vals = []string{s.Path}
			case "cell":
				vals = []string{s.Cell}
			case "model":
				vals = []string{s.Model}
			case "file":
				vals = []string{s.File}
			case "net", "pin":
				for role, n := range s.Nets {
					if r.Field.Name == "net" || role == r.Arg || r.Arg == "sd" && (role == "s" || role == "d") {
						vals = append(vals, n)
					}
				}
			case "has":
				for p := range s.Params {
					vals = append(vals, p)
				}
			}
			for _, v := range vals {
				if y(v) {
					return true
				}
			}
		}
		return false
	}
}

func (t toy) Number(r Ref) func(int, func(float64) bool) bool {
	return func(i int, y func(float64) bool) bool {
		switch r.Field.Name {
		case "delta":
			if r.Arg == "" {
				return y(t[i].Delta)
			}
			v, ok := t[i].Deltas[r.Arg]
			return ok && y(v)
		case "absdelta":
			v, ok := t[i].AbsDeltas[r.Arg]
			return ok && y(v)
		}
		for _, s := range t.sides(i, r.Side) {
			switch r.Field.Name {
			case "line":
				if y(s.Line) {
					return true
				}
			case "merged":
				if y(s.Merged) {
					return true
				}
			case ParamField:
				if v, ok := s.Params[r.Arg]; ok && y(v) {
					return true
				}
			}
		}
		return false
	}
}

func (t toy) Bool(r Ref) func(int) bool { return func(i int) bool { return t[i].Waived } }

func (t toy) FreeText() func(int, func(string) bool) bool {
	return func(i int, y func(string) bool) bool {
		for _, s := range t.sides(i, Either) {
			if y(s.Path) || y(s.Model) {
				return true
			}
			for _, n := range s.Nets {
				if y(n) {
					return true
				}
			}
		}
		return false
	}
}

func loadToy(t *testing.T) (toy, *Schema) {
	data, err := os.ReadFile(filepath.Join(dir, "rows.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows toy
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	params := map[string]bool{}
	for _, r := range rows {
		for _, s := range rows.sides(0, Either) {
			_ = s
		}
		for _, s := range []*side{r.A, r.B} {
			if s != nil {
				for p := range s.Params {
					params[p] = true
				}
			}
		}
	}
	return rows, DeviceSchema(params)
}

// golden runs f on every "q:" line of a file and compares the following
// lines with its output (or rewrites them with -update).
func golden(t *testing.T, name string, f func(q string) string) {
	t.Helper()
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.HasPrefix(l, "q: ") {
			if strings.HasPrefix(l, "#") || l == "" {
				out.WriteString(l + "\n")
			}
			continue
		}
		q := strings.TrimPrefix(l, "q: ")
		got := f(q)
		var want []string
		for i+1 < len(lines) && !strings.HasPrefix(lines[i+1], "q: ") && !strings.HasPrefix(lines[i+1], "#") && lines[i+1] != "" {
			i++
			want = append(want, lines[i])
		}
		out.WriteString(l + "\n" + got + "\n")
		if !*update && got != strings.Join(want, "\n") {
			t.Errorf("%s: %s\n got: %s\nwant: %s", name, q, got, strings.Join(want, "\n"))
		}
	}
	if *update {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestParseGolden(t *testing.T) {
	golden(t, "parse.txt", func(q string) string {
		n, err := Parse(q)
		if err != nil {
			return fmt.Sprintf("error: %d-%d %s", err.Start, err.End, err.Message)
		}
		return "ast: " + n.String()
	})
}

// Covers: REQ-FLT-011
func TestErrorsGolden(t *testing.T) {
	_, schema := loadToy(t)
	golden(t, "errors.txt", func(q string) string {
		n, perr := Parse(q)
		if perr != nil {
			return fmt.Sprintf("error: %d-%d %s", perr.Start, perr.End, perr.Message)
		}
		errs := Check(n, schema)
		if len(errs) == 0 {
			return "ok"
		}
		var parts []string
		for _, e := range errs {
			s := fmt.Sprintf("error: %d-%d %s", e.Start, e.End, e.Message)
			if e.Suggestion != "" {
				s += " [suggest " + e.Suggestion + "]"
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, "\n")
	})
}

// Covers: REQ-FLT-010
func TestEvalGolden(t *testing.T) {
	rows, schema := loadToy(t)
	golden(t, "eval.txt", func(q string) string {
		n, perr := Parse(q)
		if perr != nil {
			return "error: " + perr.Message
		}
		p, err := Compile(n, schema, rows, Options{})
		if err != nil {
			return "error: " + err.Error()
		}
		var ids []string
		for i := range rows {
			if p(i) {
				ids = append(ids, rows[i].ID)
			}
		}
		return "rows: " + strings.Join(ids, " ")
	})
}

// Covers: REQ-FLT-010
func TestCaseSensitive(t *testing.T) {
	rows, schema := loadToy(t)
	n, _ := Parse("model:NCH_*")
	p, err := Compile(n, schema, rows, Options{CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		if p(i) {
			t.Errorf("row %s matches model:NCH_* with name_case = sensitive", rows[i].ID)
		}
	}
}

// Covers: REQ-FLT-003
func TestWithout(t *testing.T) {
	n, _ := Parse("status:mismatch type:nmos -status:waived (status:conn OR x)")
	got := Without(n, func(f string) bool { return f == "status" })
	if got.String() != "(and (type : nmos) (or (status : conn) (text x)))" {
		t.Errorf("Without = %s", got)
	}
	if Without(nil, func(string) bool { return true }) != nil {
		t.Error("Without(nil) != nil")
	}
	one, _ := Parse("status:conn")
	if Without(one, func(f string) bool { return f == "status" }) != nil {
		t.Error("Without of the only clause is not nil")
	}
}

func TestGlob(t *testing.T) {
	cases := []struct {
		pat, s string
		fold   bool
		want   bool
	}{
		{"XI3.*", "XI3.M0", false, true},
		{"*", "", false, true},
		{"a?c", "abc", false, true},
		{"a[bx]c", "axc", false, true},
		{"a[!b]c", "abc", false, false},
		{"a[0-9]", "a7", false, true},
		{"nch_*", "NCH_SVT", true, true},
		{"nch_*", "NCH_SVT", false, false},
		{"*pex*", "pex_out/top.pex", false, true},
		{"a*b*c", "aXbYbZc", false, true},
		{"[", "[", false, true},
	}
	for _, c := range cases {
		if got := Glob(c.pat, c.s, c.fold); got != c.want {
			t.Errorf("Glob(%q, %q, %v) = %v", c.pat, c.s, c.fold, got)
		}
	}
}

func TestComplete(t *testing.T) {
	_, schema := loadToy(t)
	c := Complete(schema, "type:nmos mod", 13, nil)
	if c.Start != 10 || len(c.Candidates) != 2 || c.Candidates[0].Text != "model" || c.Candidates[1].Text != "modelchanged" {
		t.Errorf("field completion = %+v", c)
	}
	c = Complete(schema, "-status:a", 9, nil)
	var got []string
	for _, x := range c.Candidates {
		got = append(got, x.Text)
	}
	sort.Strings(got)
	if c.Start != 8 || strings.Join(got, ",") != "a-only" {
		t.Errorf("enum completion = %+v", c)
	}
	c = Complete(schema, "model:n", 7, func(Ref) []string { return []string{"nch_svt", "pch", "NCH_LVT"} })
	if len(c.Candidates) != 2 {
		t.Errorf("value completion = %+v", c)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"type:nmos", "(a OR b", `name~/x/i`, "w:1u..2u", `"a\"b"`, "-x", "a,b"} {
		f.Add(s)
	}
	_, schema := loadToy(&testing.T{})
	f.Fuzz(func(t *testing.T, q string) {
		n, err := Parse(q)
		if err != nil {
			if err.Start < 0 || err.End > len(q) || err.Start > err.End {
				t.Fatalf("bad error range %d-%d for %q", err.Start, err.End, q)
			}
			return
		}
		_ = Check(n, schema)
	})
}
