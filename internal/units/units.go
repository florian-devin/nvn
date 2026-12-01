// Package units parses numbers with scale suffixes and formats them back
// (specs/parsing/values-units-expressions.md).
package units

import (
	"math"
	"strconv"
	"strings"
)

// Family selects the suffix table: the SPICE family is case-insensitive and
// reads M as milli; Spectre is case-sensitive and reads M as mega
// (REQ-PAR-020).
type Family uint8

const (
	// SPICE is the SPICE family (spice, hspice, eldo, cdl, dspf).
	SPICE Family = iota
	// HSPICE is the SPICE family plus the X = 1e6 suffix.
	HSPICE
	// Spectre is the Spectre native syntax.
	Spectre
)

// Number is the result of parsing a numeric literal.
type Number struct {
	Value float64
	// Trailing holds the letters after the scale suffix (units such as "ohm"
	// or "F"); they are ignored in the SPICE family.
	Trailing string
	// N is the number of bytes consumed, including the suffix and the
	// trailing letters.
	N int
}

// ParseNumber reads a number at the start of s: mantissa, optional exponent,
// optional scale suffix and optional unit letters. ok is false when s does
// not start with a number.
func ParseNumber(s string, f Family) (n Number, ok bool) {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && isDigit(s[i]) {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isDigit(s[i]) {
			i++
			digits++
		}
	}
	if digits == 0 {
		return n, false
	}
	// Exponent: only when followed by digits ("1e" alone is not one; in
	// Spectre a bare "E" would otherwise be read as a suffix, there is none).
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && isDigit(s[k]) {
			k++
		}
		if k > j {
			i = k
		}
	}
	rest := s[i:]
	factor, sl := suffix(rest, f)
	v, err := scaled(s[:i], factor)
	if err != nil {
		// Out of range: ParseFloat returns ±Inf with an error.
		if ne, isNum := err.(*strconv.NumError); !isNum || ne.Err != strconv.ErrRange {
			return n, false
		}
	}
	end := i + sl
	for end < len(s) && isLetter(s[end]) {
		end++
	}
	return Number{Value: v, Trailing: s[i+sl : end], N: end}, true
}

// scaled returns the mantissa text times a scale factor. Powers of ten are
// applied to the decimal exponent before conversion, so that 10u is
// exactly the double nearest to 1e-5 (not 10 × 1e-6).
func scaled(mant string, factor float64) (float64, error) {
	exp := 0
	switch factor {
	case 1:
		if v, ok := exact(mant, 0); ok {
			return v, nil
		}
		return strconv.ParseFloat(mant, 64)
	case 1e12:
		exp = 12
	case 1e9:
		exp = 9
	case 1e6:
		exp = 6
	case 1e3:
		exp = 3
	case 1e-2:
		exp = -2
	case 1e-3:
		exp = -3
	case 1e-6:
		exp = -6
	case 1e-9:
		exp = -9
	case 1e-12:
		exp = -12
	case 1e-15:
		exp = -15
	case 1e-18:
		exp = -18
	default:
		v, err := strconv.ParseFloat(mant, 64)
		return v * factor, err
	}
	if v, ok := exact(mant, exp); ok {
		return v, nil
	}
	base, e := mant, 0
	if k := strings.IndexAny(mant, "eE"); k >= 0 {
		base = mant[:k]
		var err error
		if e, err = strconv.Atoi(strings.TrimPrefix(mant[k+1:], "+")); err != nil {
			v, perr := strconv.ParseFloat(mant, 64)
			return v * factor, perr
		}
	}
	return strconv.ParseFloat(base+"e"+strconv.Itoa(e+exp), 64)
}

// Parse parses a whole token as a number. ok is false when the token is not
// entirely a number (with suffix and unit letters).
func Parse(s string, f Family) (float64, bool) {
	n, ok := ParseNumber(s, f)
	if !ok || n.N != len(s) {
		return 0, false
	}
	return n.Value, true
}

func suffix(s string, f Family) (factor float64, n int) {
	if s == "" {
		return 1, 0
	}
	if f == Spectre {
		switch s[0] {
		case 'T':
			return 1e12, 1
		case 'G':
			return 1e9, 1
		case 'M':
			return 1e6, 1
		case 'K', 'k':
			return 1e3, 1
		case '%':
			return 1e-2, 1
		case 'c':
			return 1e-2, 1
		case 'm':
			return 1e-3, 1
		case 'u':
			return 1e-6, 1
		case 'n':
			return 1e-9, 1
		case 'p':
			return 1e-12, 1
		case 'f':
			return 1e-15, 1
		case 'a':
			return 1e-18, 1
		}
		return 1, 0
	}
	if len(s) >= 3 && s[0]|0x20 == 'm' {
		switch {
		case s[1]|0x20 == 'e' && s[2]|0x20 == 'g':
			return 1e6, 3
		case s[1]|0x20 == 'i' && s[2]|0x20 == 'l':
			return 25.4e-6, 3
		}
	}
	switch s[0] | 0x20 {
	case 't':
		return 1e12, 1
	case 'g':
		return 1e9, 1
	case 'x':
		if f == HSPICE {
			return 1e6, 1
		}
	case 'k':
		return 1e3, 1
	case 'm':
		return 1e-3, 1
	case 'u':
		return 1e-6, 1
	case 'n':
		return 1e-9, 1
	case 'p':
		return 1e-12, 1
	case 'f':
		return 1e-15, 1
	case 'a':
		return 1e-18, 1
	}
	return 1, 0
}

// pow10 holds the powers of ten that a float64 represents exactly.
var pow10 = [...]float64{1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10,
	1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22}

// exact converts a decimal mantissa ([sign] digits [. digits] [e[sign]
// digits]) times 10^exp without allocating, when the result is exact
// in float64 arithmetic: at most 15 significant digits and a power of ten
// that float64 holds exactly (the fast path of strconv). The result is
// then the correctly rounded value, as strconv.ParseFloat gives. ok is
// false otherwise; the caller falls back to strconv.
func exact(mant string, exp int) (float64, bool) {
	i, neg := 0, false
	if i < len(mant) && (mant[i] == '+' || mant[i] == '-') {
		neg = mant[i] == '-'
		i++
	}
	var m uint64
	digits := 0
	for ; i < len(mant) && isDigit(mant[i]); i++ {
		if m == 0 && mant[i] == '0' {
			continue
		}
		m = m*10 + uint64(mant[i]-'0')
		digits++
	}
	if i < len(mant) && mant[i] == '.' {
		for i++; i < len(mant) && isDigit(mant[i]); i++ {
			exp--
			if m == 0 && mant[i] == '0' {
				continue
			}
			m = m*10 + uint64(mant[i]-'0')
			digits++
		}
	}
	if digits > 15 {
		return 0, false
	}
	if i < len(mant) && (mant[i] == 'e' || mant[i] == 'E') {
		i++
		eneg := false
		if i < len(mant) && (mant[i] == '+' || mant[i] == '-') {
			eneg = mant[i] == '-'
			i++
		}
		e, n := 0, 0
		for ; i < len(mant) && isDigit(mant[i]); i++ {
			if e > 1000 {
				return 0, false
			}
			e = e*10 + int(mant[i]-'0')
			n++
		}
		if n == 0 {
			return 0, false
		}
		if eneg {
			e = -e
		}
		exp += e
	}
	if i != len(mant) {
		return 0, false
	}
	f := float64(m)
	switch {
	case m == 0:
	case exp >= 0 && exp < len(pow10):
		f *= pow10[exp]
	case exp < 0 && -exp < len(pow10):
		f /= pow10[-exp]
	default:
		return 0, false
	}
	if neg {
		f = -f
	}
	return f, true
}

func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

var engSuffixes = []struct {
	exp int
	s   string
}{
	{12, "T"}, {9, "G"}, {6, "meg"}, {3, "k"}, {0, ""},
	{-3, "m"}, {-6, "u"}, {-9, "n"}, {-12, "p"}, {-15, "f"}, {-18, "a"},
}

// Format writes v in engineering notation with SPICE suffixes and at most 4
// significant digits ("420n", "1.6u", "18.4f"); values outside the suffix
// range use exponent notation ("2.1e-21").
func Format(v float64) string {
	if v == 0 {
		return "0"
	}
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	a := math.Abs(v)
	// Round to 4 significant digits first so that 999.96 becomes 1k.
	r, _ := strconv.ParseFloat(strconv.FormatFloat(a, 'g', 4, 64), 64)
	exp := int(math.Floor(math.Log10(r)))
	e3 := exp - ((exp%3)+3)%3
	if e3 > 12 || e3 < -18 {
		return strconv.FormatFloat(v, 'g', 4, 64)
	}
	for _, s := range engSuffixes {
		if s.exp == e3 {
			m := r / math.Pow(10, float64(e3))
			// Keep 4 significant digits and remove binary noise.
			txt := trimNumber(strconv.FormatFloat(m, 'f', max(0, 3-(exp-e3)), 64))
			if v < 0 {
				txt = "-" + txt
			}
			return txt + s.s
		}
	}
	return strconv.FormatFloat(v, 'g', 4, 64)
}

func trimNumber(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	return s
}
