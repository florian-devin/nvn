package toml

import (
	"math"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) *Tbl {
	t.Helper()
	root, err := Parse([]byte(s))
	if err != nil {
		t.Fatalf("Parse: %v\n%s", err, s)
	}
	return root
}

func TestScalars(t *testing.T) {
	root := mustParse(t, `
# comment
version = 1
s = "a\tb \"q\" \u00e9"
lit = 'C:\path'
hex = 0xff
oct = 0o17
bin = 0b101
neg = -1_000
f = 3.25e-2
ninf = -inf
nan = nan
yes = true
no = false
date = 2026-11-26
dt = 1979-05-27 07:32:00Z
tm = 07:32:00.5
"quoted key" = 1
`)
	check := func(k string, kind Kind, want any) {
		t.Helper()
		v := root.Get(k)
		if v == nil || v.Kind != kind {
			t.Fatalf("%s: got %+v, want kind %v", k, v, kind)
		}
		var got any
		switch kind {
		case String, Datetime:
			got = v.Str
		case Integer:
			got = v.Int
		case Float:
			got = v.Float
		case Bool:
			got = v.Bool
		}
		if got != want {
			t.Errorf("%s = %v, want %v", k, got, want)
		}
	}
	check("version", Integer, int64(1))
	check("s", String, "a\tb \"q\" é")
	check("lit", String, `C:\path`)
	check("hex", Integer, int64(255))
	check("oct", Integer, int64(15))
	check("bin", Integer, int64(5))
	check("neg", Integer, int64(-1000))
	check("f", Float, 0.0325)
	check("ninf", Float, math.Inf(-1))
	check("yes", Bool, true)
	check("no", Bool, false)
	check("date", Datetime, "2026-11-26")
	check("dt", Datetime, "1979-05-27T07:32:00Z")
	check("tm", Datetime, "07:32:00.5")
	check("quoted key", Integer, int64(1))
	if v := root.Get("nan"); !math.IsNaN(v.Float) {
		t.Errorf("nan = %v", v.Float)
	}
	if root.KeyLines["version"] != 3 || root.Get("s").Line != 4 {
		t.Errorf("lines: version %d, s %d", root.KeyLines["version"], root.Get("s").Line)
	}
}

func TestMultilineStrings(t *testing.T) {
	root := mustParse(t, "a = \"\"\"\nline1\n  line2 \\\n   cont\"\"\"\nb = '''\nraw \\n'''\nc = \"\"\"q\"\"\"\"\"\nd = 1\n")
	if got := root.Get("a").Str; got != "line1\n  line2 cont" {
		t.Errorf("a = %q", got)
	}
	if got := root.Get("b").Str; got != `raw \n` {
		t.Errorf("b = %q", got)
	}
	if got := root.Get("c").Str; got != `q""` {
		t.Errorf("c = %q", got)
	}
	if v := root.Get("d"); v.Line != 8 {
		t.Errorf("d line %d, want 8", v.Line)
	}
}

func TestTablesAndArrays(t *testing.T) {
	root := mustParse(t, `
version = 1
list = [
  "a", # comment
  "b",
]
net_map = { "VDDA" = "VDD", x.y = 2 }
a.b.c = 1
a.b.d = 2

[netlist]
include_paths = ["/pdk"]

[netlist.a]
top = "TOP"

[[saved_filter]]
name = "one"
[[saved_filter]]
name = "two"
[saved_filter.sub]
k = 1
`)
	if l := root.Get("list"); len(l.Array) != 2 || l.Array[1].Str != "b" {
		t.Errorf("list = %+v", l)
	}
	nm := root.Get("net_map").Table
	if nm.Get("VDDA").Str != "VDD" || nm.Get("x").Table.Get("y").Int != 2 {
		t.Errorf("net_map = %+v", nm)
	}
	if root.Get("a").Table.Get("b").Table.Get("d").Int != 2 {
		t.Error("dotted keys")
	}
	nl := root.Get("netlist").Table
	if nl.Get("a").Table.Get("top").Str != "TOP" || nl.Get("include_paths").Array[0].Str != "/pdk" {
		t.Errorf("netlist = %+v", nl)
	}
	sf := root.Get("saved_filter")
	if len(sf.Array) != 2 || sf.Array[1].Table.Get("name").Str != "two" || sf.Array[1].Table.Get("sub").Table.Get("k").Int != 1 {
		t.Errorf("saved_filter = %+v", sf)
	}
	if sf.Array[1].Line != 19 {
		t.Errorf("second saved_filter line %d, want 19", sf.Array[1].Line)
	}
	if strings.Join(root.Keys, ",") != "version,list,net_map,a,netlist,saved_filter" {
		t.Errorf("key order %v", root.Keys)
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		doc, msg string
		line     int
	}{
		{"a = 1\na = 2", "defined twice", 2},
		{"[t]\n[t]", "defined twice", 2},
		{"a = ", "missing value", 1},
		{"a = 01", "invalid value", 1},
		{"a = 1.", "invalid value", 1},
		{"a = 1_", "invalid value", 1},
		{"a = \"x", "unterminated string", 1},
		{"a = \"\\q\"", "invalid escape", 1},
		{"x\n= 1", "expected =", 1},
		{"a = 1 b = 2", "end of the line", 1},
		{"a = { b = 1 }\na.c = 2", "already defined", 2},
		{"a = [1, 2", "expected , or ]", 1},
		{"a = 1\n[a]", "defined twice", 2},
		{"[a]\nb = 1\n[a.b]", "defined twice", 3},
		{"a = 2026-13-01", "invalid value", 1},
		{"\xff = 1", "UTF-8", 1},
	} {
		_, err := Parse([]byte(tc.doc))
		e, ok := err.(*Error)
		if !ok {
			t.Errorf("%q: got %v, want an error", tc.doc, err)
			continue
		}
		if !strings.Contains(e.Msg, tc.msg) || e.Line != tc.line {
			t.Errorf("%q: got %v, want line %d %q", tc.doc, e, tc.line, tc.msg)
		}
	}
}

func TestQuoteRoundTrip(t *testing.T) {
	for _, s := range []string{"", "plain", `q"uo\te`, "tab\tnl\n", "\x01", "é"} {
		root := mustParse(t, Key("k "+s)+" = "+Quote(s))
		if got := root.Get("k " + s); got == nil || got.Str != s {
			t.Errorf("%q: round trip gave %+v", s, got)
		}
	}
	if got := StringArray([]string{"a", "b c"}); got != `["a", "b c"]` {
		t.Errorf("StringArray = %s", got)
	}
}

// FuzzParse checks that no input makes the decoder panic.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"a = 1", "[t]\nk = [1, {x = 'y'}]", "s = \"\"\"\nx\\\n y\"\"\"", "d = 1979-05-27 07:32:00+01:00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { _, _ = Parse([]byte(s)) })
}
