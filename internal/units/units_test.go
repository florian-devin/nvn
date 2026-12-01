package units

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

func near(a, b float64) bool {
	if a == b {
		return true
	}
	return math.Abs(a-b) <= 1e-12*math.Max(math.Abs(a), math.Abs(b))
}

func TestParseSPICE(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"1", 1}, {"-2.5", -2.5}, {".5", 0.5}, {"5.", 5}, {"+3", 3},
		{"1e3", 1e3}, {"1E-3", 1e-3}, {"1e+06u", 1},
		{"1T", 1e12}, {"1g", 1e9}, {"1MEG", 1e6}, {"5meg", 5e6}, {"1Meg", 1e6},
		{"1k", 1e3}, {"1kohm", 1e3}, {"1m", 1e-3}, {"1M", 1e-3},
		{"1mil", 25.4e-6}, {"1u", 1e-6}, {"0.42u", 0.42e-6}, {"420n", 420e-9},
		{"10p", 10e-12}, {"10pF", 10e-12}, {"1f", 1e-15}, {"1F", 1e-15},
		{"3a", 3e-18}, {"650000u", 0.65}, {"1.5e+06u", 1.5}, {"10ohm", 10},
		{"1x", 1}, // X is a suffix in HSPICE only; here it is a unit letter
	}
	for _, c := range cases {
		got, ok := Parse(c.in, SPICE)
		if !ok || !near(got, c.want) {
			t.Errorf("Parse(%q, SPICE) = %g, %v; want %g", c.in, got, ok, c.want)
		}
	}
	for _, bad := range []string{"", "abc", "e3", "-", ".", "1n2", "1.2.3", "u1"} {
		if v, ok := Parse(bad, SPICE); ok {
			t.Errorf("Parse(%q) = %g, want not a number", bad, v)
		}
	}
}

func TestSuffixesAreExact(t *testing.T) {
	for in, want := range map[string]float64{"10u": 1e-5, "0.42u": 0.42e-6, "10f": 1e-14, "1.5e+06u": 1.5, "3.3e-1m": 3.3e-4} {
		if got, _ := Parse(in, SPICE); got != want {
			t.Errorf("Parse(%s) = %v, want exactly %v", in, got, want)
		}
	}
}

func TestParseHSPICEX(t *testing.T) {
	if v, ok := Parse("2x", HSPICE); !ok || !near(v, 2e6) {
		t.Errorf("Parse(2x, HSPICE) = %g, %v", v, ok)
	}
}

// Covers: REQ-PAR-020
func TestMegaVersusMilli(t *testing.T) {
	if v, _ := Parse("1M", SPICE); !near(v, 1e-3) {
		t.Errorf("SPICE 1M = %g, want milli", v)
	}
	if v, _ := Parse("1M", Spectre); !near(v, 1e6) {
		t.Errorf("Spectre 1M = %g, want mega", v)
	}
	if v, _ := Parse("1m", Spectre); !near(v, 1e-3) {
		t.Errorf("Spectre 1m = %g, want milli", v)
	}
	n, ok := ParseNumber("10pF", Spectre)
	if !ok || !near(n.Value, 10e-12) || n.Trailing != "F" {
		t.Errorf("Spectre 10pF = %+v", n)
	}
	if v, _ := Parse("5%", Spectre); !near(v, 0.05) {
		t.Errorf("Spectre 5%% = %g", v)
	}
}

func TestFormat(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"}, {420e-9, "420n"}, {1.6e-6, "1.6u"}, {18.4e-15, "18.4f"},
		{1, "1"}, {1000, "1k"}, {999.96, "1k"}, {1234567, "1.235meg"},
		{-2.5e-3, "-2.5m"}, {2.1e-21, "2.1e-21"}, {0.42e-6, "420n"},
		{12.345e-12, "12.35p"},
	}
	for _, c := range cases {
		if got := Format(c.in); got != c.want {
			t.Errorf("Format(%g) = %q, want %q", c.in, got, c.want)
		}
	}
}

func FuzzParseNumber(f *testing.F) {
	for _, s := range []string{"1meg", "1e+06u", "-.5", "1.2.3", "9e999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, fam := range []Family{SPICE, HSPICE, Spectre} {
			if n, ok := ParseNumber(s, fam); ok && (n.N <= 0 || n.N > len(s)) {
				t.Fatalf("ParseNumber(%q) consumed %d bytes", s, n.N)
			}
		}
	})
}

// slowScaled is the reference conversion: strconv on the rewritten text.
func slowScaled(mant string, exp int) (float64, error) {
	base, e := mant, 0
	if k := strings.IndexAny(mant, "eE"); k >= 0 {
		base = mant[:k]
		e, _ = strconv.Atoi(strings.TrimPrefix(mant[k+1:], "+"))
	}
	return strconv.ParseFloat(base+"e"+strconv.Itoa(e+exp), 64)
}

// The allocation-free fast path gives the bits of strconv (REQ-PAR-020).
func TestExactMatchesStrconv(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	cases := []string{"0", "-0", "0.65", "1.234e-16", "12.5", "+3", "007.10", "999999999999999", "1e22", "1e-22", "123456.789e-3"}
	for i := 0; i < 200000; i++ {
		var b strings.Builder
		if r.IntN(4) == 0 {
			b.WriteByte('-')
		}
		b.WriteString(strconv.FormatUint(r.Uint64N(1_000_000_000), 10))
		if r.IntN(2) == 0 {
			b.WriteByte('.')
			b.WriteString(strconv.FormatUint(r.Uint64N(1_000_000), 10))
		}
		if r.IntN(3) == 0 {
			b.WriteString("e" + strconv.Itoa(r.IntN(40)-20))
		}
		cases = append(cases, b.String())
	}
	for _, c := range cases {
		for _, exp := range []int{0, 3, -6, -15, 12} {
			got, ok := exact(c, exp)
			if !ok {
				continue
			}
			want, _ := slowScaled(c, exp)
			if math.Float64bits(got) != math.Float64bits(want) {
				t.Fatalf("exact(%q, %d) = %v, strconv gives %v", c, exp, got, want)
			}
		}
	}
}
