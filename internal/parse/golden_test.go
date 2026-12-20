package parse

import (
	"bufio"
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/units"
)

var update = flag.Bool("update", false, "rewrite the expected.json files of the golden tests")

// caseOptions reads the options of a golden case: the dialect from the
// directory name, then the lines of args.txt (one option per line:
// "-D name=value", "-I dir", "--set key=value", "--dialect d", "--entry f",
// "--env NAME=VALUE").
func caseOptions(t *testing.T, dir, dialect string) Options {
	t.Helper()
	o := DefaultOptions()
	o.Side = ir.SideA
	o.Cwd = dir
	if d, ok := ir.ParseDialect(dialect); ok {
		o.Dialect = d
	}
	env := map[string]string{"HOME": "/nonexistent"}
	o.Expander = include.Expander{
		LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		HomeDir:   func(string) (string, error) { return filepath.Join(dir, "home"), nil },
	}
	if f, err := os.Open(filepath.Join(dir, "args.txt")); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, _ := strings.Cut(line, " ")
			v = strings.TrimSpace(v)
			switch k {
			case "-D":
				n, val, _ := strings.Cut(v, "=")
				o.Defines = append(o.Defines, Define{n, val})
			case "-I":
				o.IncludePaths = append(o.IncludePaths, filepath.Join(dir, v))
			case "--dialect":
				if v == "auto" {
					o.Dialect = ""
				} else {
					o.Dialect = ir.Dialect(v)
				}
			case "--entry":
				o.Entries = append(o.Entries, filepath.Join(dir, v))
			case "--env":
				n, val, _ := strings.Cut(v, "=")
				env[n] = strings.ReplaceAll(val, "$CASE", dir)
			case "--set":
				n, val, _ := strings.Cut(v, "=")
				switch n {
				case "title_line":
					o.TitleLine = val
				case "include_once":
					o.IncludeOnce = val == "true"
				case "max_include_depth":
					o.MaxIncludeDepth, _ = strconv.Atoi(val)
				case "model_libraries":
					o.ModelLibraries = ir.ReadMode(val)
				case "duplicate_subckt":
					o.DuplicateSubckt = val
				case "scale":
					o.Scale, _ = units.Parse(val, units.SPICE)
				case "parasitic_resistors":
					o.ParasiticResistors = val
				case "min_cap":
					o.MinCap, _ = units.Parse(val, units.SPICE)
				case "top_contributors":
					o.TopContributors, _ = strconv.Atoi(val)
				case "subnode_pattern":
					o.SubnodePattern = val
				case "parasitic_name_patterns":
					o.ParasiticNamePatterns = strings.Split(val, ",")
				case "recursive":
					o.Recursive = val == "true"
				default:
					t.Fatalf("args.txt: unknown --set %s", n)
				}
			default:
				t.Fatalf("args.txt: unknown option %q", k)
			}
		}
	}
	if len(o.Entries) == 0 {
		matches, _ := filepath.Glob(filepath.Join(dir, "top.*"))
		sort.Strings(matches)
		if len(matches) == 0 {
			t.Fatalf("%s: no top.* entry file", dir)
		}
		o.Entries = matches[:1]
	}
	return o
}

// render loads a case and returns its JSON with the case directory
// replaced by ".".
func render(t *testing.T, o Options) []byte {
	t.Helper()
	nl := Load(o)
	var b bytes.Buffer
	if err := ir.WriteJSON(&b, nl); err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(b.Bytes(), []byte(o.Cwd), []byte("."))
}

// Covers: REQ-PAR-002, REQ-PAR-051, REQ-PAR-052, REQ-GEN-038, REQ-PAR-060, REQ-PAR-061
//
// Every case is parsed with the normal chunk size and one worker, then
// with 64-byte chunks on 4 workers: both must give expected.json.
func TestGolden(t *testing.T) {
	cases, _ := filepath.Glob("../../testdata/parse/*/*")
	if len(cases) == 0 {
		t.Fatal("no golden cases")
	}
	for _, dir := range cases {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		abs, _ := filepath.Abs(dir)
		dialect := filepath.Base(filepath.Dir(abs))
		t.Run(dialect+"/"+filepath.Base(abs), func(t *testing.T) {
			if _, err := os.Stat(filepath.Join(abs, "README.md")); err != nil {
				t.Errorf("missing README.md")
			}
			o := caseOptions(t, abs, dialect)
			got := render(t, o)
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
			o.ChunkSize = 64
			o.Pool = parallel.New(4)
			if small := render(t, o); !bytes.Equal(small, got) {
				t.Errorf("64-byte chunks on 4 workers give another result:\n%s", firstDiff(got, small))
			}
		})
	}
}

func firstDiff(a, b []byte) string {
	al, bl := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := 0; i < len(al) || i < len(bl); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return "line " + itoa(i+1) + ":\n  want: " + x + "\n  got:  " + y
		}
	}
	return "(no difference)"
}

func itoa(i int) string {
	var b [20]byte
	n := len(b)
	for {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
		if i == 0 {
			return string(b[n:])
		}
	}
}
