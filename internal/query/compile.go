package query

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/florian-devin/nvn/internal/units"
)

// Binder gives access to the values of the rows of a store. Getters call
// yield for every value of the row (both sides for Either) and return true
// as soon as yield does.
type Binder interface {
	Text(r Ref) func(row int, yield func(string) bool) bool
	Number(r Ref) func(row int, yield func(float64) bool) bool
	Bool(r Ref) func(row int) bool
	FreeText() func(row int, yield func(string) bool) bool
}

// PairBinder is implemented by binders of views with a pair field: the
// two names of a row.
type PairBinder interface {
	Pair(r Ref) func(row int) (string, string)
}

// Predicate reports whether a row matches.
type Predicate func(row int) bool

// Options control compilation.
type Options struct {
	// CaseSensitive makes text matching case-sensitive (name_case =
	// sensitive, REQ-FLT-010). Regular expressions are always
	// case-sensitive unless written /…/i.
	CaseSensitive bool
}

// ParseNumber reads a query number: SPICE scale suffixes, unit letters
// ignored, a trailing % divides by 100.
func ParseNumber(s string) (float64, bool) {
	pct := strings.HasSuffix(s, "%")
	s = strings.TrimSuffix(s, "%")
	v, ok := units.Parse(s, units.SPICE)
	if !ok {
		return 0, false
	}
	if pct {
		v /= 100
	}
	return v, true
}

func parseBool(s string) (bool, bool) {
	switch strings.ToLower(s) {
	case "true", "yes":
		return true, true
	case "false", "no":
		return false, true
	}
	return false, false
}

// Check type-checks a query against a schema and returns every error
// (REQ-FLT-011).
func Check(n Node, s *Schema) []Error {
	var errs []Error
	Walk(n, func(x Node) {
		p, ok := x.(*Pred)
		if !ok {
			return
		}
		if e := checkPred(p, s); e != nil {
			errs = append(errs, *e)
		}
	})
	return errs
}

func checkPred(p *Pred, s *Schema) *Error {
	ref, e := s.Resolve(p.Field)
	if e != nil {
		e.Start, e.End = p.FieldStart, p.FieldEnd
		return e
	}
	f := ref.Field
	opErr := func(hint string) *Error {
		return &Error{Start: p.FieldStart, End: p.End, Message: fmt.Sprintf("`%s` is %s: %s.", p.Field, article(f.Type), hint)}
	}
	switch f.Type {
	case Number:
		if p.Op == "~" || p.Op == "!~" {
			return opErr("use <, >, = or a range")
		}
		for _, v := range p.Values {
			if v.Regex {
				return opErr("use <, >, = or a range")
			}
			if _, ok := ParseNumber(v.Raw); !ok {
				return &Error{Start: v.Start, End: v.End, Message: fmt.Sprintf("`%s` is not a number (examples: 420n, 1.6u, 5%%).", v.Raw)}
			}
		}
		if p.Range && p.Op != ":" {
			return &Error{Start: p.FieldStart, End: p.End, Message: "A range is written field:low..high."}
		}
		if len(p.Values) > 1 && !p.Range && p.Op != ":" && p.Op != "=" && p.Op != "!=" {
			return &Error{Start: p.FieldStart, End: p.End, Message: fmt.Sprintf("%s takes one value.", p.Op)}
		}
		return nil
	case Bool:
		if p.Op != ":" && p.Op != "=" && p.Op != "!=" {
			return opErr("use :true or :false")
		}
		for _, v := range p.Values {
			if _, ok := parseBool(v.Raw); !ok || v.Regex {
				return &Error{Start: v.Start, End: v.End, Message: fmt.Sprintf("`%s` is boolean: use true or false.", p.Field)}
			}
		}
	default:
		switch p.Op {
		case "<", "<=", ">", ">=":
			return opErr("use :, =, != or ~")
		}
		if f.Pair && (len(p.Values) != 2 || p.Op != ":" && p.Op != "!=" && p.Op != "=") {
			return &Error{Start: p.FieldStart, End: p.End, Message: fmt.Sprintf("`%s` takes two names: %s:X,Y.", p.Field, p.Field)}
		}
		if p.Range {
			return &Error{Start: p.FieldStart, End: p.End, Message: "Ranges are only for numeric fields."}
		}
		for _, v := range p.Values {
			if v.Regex {
				if p.Op != "~" && p.Op != "!~" {
					return &Error{Start: v.Start, End: v.End, Message: "A regular expression needs the ~ operator."}
				}
				if _, err := compileRegex(v); err != nil {
					return &Error{Start: v.Start, End: v.End, Message: "Invalid regular expression: " + err.Error()}
				}
				continue
			}
			if p.Op == "~" || p.Op == "!~" {
				if _, err := compileRegex(v); err != nil {
					return &Error{Start: v.Start, End: v.End, Message: "Invalid regular expression: " + err.Error()}
				}
				continue
			}
			if f.Type == Enum && !hasWildcard(v.Raw) {
				if _, ok := enumValue(f, v.Raw); !ok {
					e := &Error{Start: v.Start, End: v.End,
						Message: fmt.Sprintf("Unknown %s `%s`. Expected one of: %s.", f.Name, v.Raw, strings.Join(f.Values, ", "))}
					best, bestD := "", 3
					for _, c := range f.Values {
						if d := distance(strings.ToLower(v.Raw), c); d < bestD {
							best, bestD = c, d
						}
					}
					if best != "" {
						e.Message = fmt.Sprintf("Unknown %s `%s`. Did you mean `%s`?", f.Name, v.Raw, best)
						e.Suggestion = best
					}
					return e
				}
			}
		}
	}
	return nil
}

func article(t Type) string {
	switch t {
	case Number:
		return "numeric"
	case Bool:
		return "boolean"
	case List:
		return "a text list"
	case Enum:
		return "an enumeration"
	}
	return "text"
}

func hasWildcard(s string) bool { return strings.ContainsAny(s, "*?[") }

func enumValue(f *Field, v string) ([]string, bool) {
	lv := strings.ToLower(v)
	if a, ok := f.Aliases[lv]; ok {
		lv = a
	}
	if e, ok := f.Expand[lv]; ok {
		return e, true
	}
	for _, x := range f.Values {
		if x == lv {
			return []string{x}, true
		}
	}
	return nil, false
}

func compileRegex(v Value) (*regexp.Regexp, error) {
	src := v.Raw
	if v.Flags == "i" {
		src = "(?i)" + src
	}
	return regexp.Compile(src)
}

// Compile compiles a checked query. A nil query matches every row.
func Compile(n Node, s *Schema, b Binder, o Options) (Predicate, error) {
	if n == nil {
		return func(int) bool { return true }, nil
	}
	if errs := Check(n, s); len(errs) > 0 {
		return nil, &errs[0]
	}
	c := &compiler{s: s, b: b, o: o}
	return c.node(n)
}

type compiler struct {
	s *Schema
	b Binder
	o Options
}

func (c *compiler) node(n Node) (Predicate, error) {
	switch x := n.(type) {
	case *And:
		l, err := c.node(x.L)
		if err != nil {
			return nil, err
		}
		r, err := c.node(x.R)
		if err != nil {
			return nil, err
		}
		return func(i int) bool { return l(i) && r(i) }, nil
	case *Or:
		l, err := c.node(x.L)
		if err != nil {
			return nil, err
		}
		r, err := c.node(x.R)
		if err != nil {
			return nil, err
		}
		return func(i int) bool { return l(i) || r(i) }, nil
	case *Not:
		p, err := c.node(x.X)
		if err != nil {
			return nil, err
		}
		return func(i int) bool { return !p(i) }, nil
	case *Free:
		get := c.b.FreeText()
		m := c.textMatcher(x.Value, true)
		return func(i int) bool { return get(i, m) }, nil
	case *Pred:
		return c.pred(x)
	}
	return nil, fmt.Errorf("unknown node %T", n)
}

func (c *compiler) pred(p *Pred) (Predicate, error) {
	ref, e := c.s.Resolve(p.Field)
	if e != nil {
		return nil, e
	}
	f := ref.Field
	switch f.Type {
	case Number:
		get := c.b.Number(ref)
		vals := make([]float64, len(p.Values))
		for i, v := range p.Values {
			vals[i], _ = ParseNumber(v.Raw)
		}
		var test func(float64) bool
		switch {
		case p.Range:
			lo, hi := vals[0], vals[1]
			test = func(x float64) bool { return x >= lo && x <= hi }
		case p.Op == ":" || p.Op == "=" || p.Op == "!=":
			test = func(x float64) bool {
				for _, v := range vals {
					if numEqual(x, v) {
						return true
					}
				}
				return false
			}
		default:
			v := vals[0]
			switch p.Op {
			case "<":
				test = func(x float64) bool { return x < v }
			case "<=":
				test = func(x float64) bool { return x <= v }
			case ">":
				test = func(x float64) bool { return x > v }
			case ">=":
				test = func(x float64) bool { return x >= v }
			}
		}
		if p.Op == "!=" {
			return func(i int) bool { return !get(i, test) }, nil
		}
		return func(i int) bool { return get(i, test) }, nil
	case Bool:
		get := c.b.Bool(ref)
		want, _ := parseBool(p.Values[0].Raw)
		if p.Op == "!=" {
			want = !want
		}
		return func(i int) bool { return get(i) == want }, nil
	}
	if f.Pair {
		return c.pair(p, ref)
	}
	get := c.b.Text(ref)
	var tests []func(string) bool
	for _, v := range p.Values {
		switch {
		case p.Op == "~" || p.Op == "!~":
			re, err := compileRegex(v)
			if err != nil {
				return nil, err
			}
			tests = append(tests, re.MatchString)
		case f.Type == Enum && !hasWildcard(v.Raw):
			ev, _ := enumValue(f, v.Raw)
			for _, x := range ev {
				x := x
				tests = append(tests, func(s string) bool { return s == x })
			}
		case p.Op == "=" || p.Op == "!=":
			tests = append(tests, c.equal(v.Raw))
		default:
			tests = append(tests, c.glob(v.Raw, f.Name == "path"))
		}
	}
	m := func(s string) bool {
		for _, t := range tests {
			if t(s) {
				return true
			}
		}
		return false
	}
	if p.Op == "!=" || p.Op == "!~" {
		return func(i int) bool { return !get(i, m) }, nil
	}
	return func(i int) bool { return get(i, m) }, nil
}

// pair compiles pair:X,Y: X matches one name of the row and Y the other.
func (c *compiler) pair(p *Pred, ref Ref) (Predicate, error) {
	pb, ok := c.b.(PairBinder)
	if !ok {
		return nil, fmt.Errorf("field %s is not available here", p.Field)
	}
	get := pb.Pair(ref)
	var t [2]func(string) bool
	for i, v := range p.Values {
		if p.Op == "=" || p.Op == "!=" {
			t[i] = c.equal(v.Raw)
		} else {
			t[i] = c.glob(v.Raw, false)
		}
	}
	match := func(i int) bool {
		x, y := get(i)
		return t[0](x) && t[1](y) || t[0](y) && t[1](x)
	}
	if p.Op == "!=" {
		return func(i int) bool { return !match(i) }, nil
	}
	return match, nil
}

func numEqual(a, b float64) bool {
	if a == b {
		return true
	}
	return math.Abs(a-b) <= 1e-9*math.Max(math.Abs(a), math.Abs(b))
}

func (c *compiler) equal(v string) func(string) bool {
	if c.o.CaseSensitive {
		return func(s string) bool { return s == v }
	}
	return func(s string) bool { return strings.EqualFold(s, v) }
}

// glob matches a glob; with subtree, "XI3" also matches "XI3.anything".
func (c *compiler) glob(pat string, subtree bool) func(string) bool {
	fold := !c.o.CaseSensitive
	if subtree {
		return func(s string) bool { return Glob(pat, s, fold) || Glob(pat+".*", s, fold) }
	}
	return func(s string) bool { return Glob(pat, s, fold) }
}

// textMatcher is the free-text matcher: a substring, or a glob when the
// text has wildcards; case-insensitive.
func (c *compiler) textMatcher(v Value, free bool) func(string) bool {
	if hasWildcard(v.Raw) && !v.Quoted {
		pat := "*" + v.Raw + "*"
		return func(s string) bool { return Glob(pat, s, true) }
	}
	needle := v.Raw
	return func(s string) bool { return containsFold(s, needle) }
}

func lower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func containsFold(s, sub string) bool {
	n := len(sub)
	if n == 0 {
		return true
	}
	for i := 0; i+n <= len(s); i++ {
		j := 0
		for j < n && lower(s[i+j]) == lower(sub[j]) {
			j++
		}
		if j == n {
			return true
		}
	}
	return false
}

// Glob matches s against a glob pattern: * (any characters, separators
// included), ? (one character), [abc] (a set, ranges allowed, ! or ^ to
// negate). With fold, ASCII letters compare without case.
func Glob(pat, s string, fold bool) bool {
	px, sx := 0, 0
	nextP, nextS := -1, -1
	eq := func(a, b byte) bool {
		if fold {
			return lower(a) == lower(b)
		}
		return a == b
	}
	for px < len(pat) || sx < len(s) {
		if px < len(pat) {
			switch c := pat[px]; c {
			case '*':
				nextP, nextS = px, sx+1
				px++
				continue
			case '?':
				if sx < len(s) {
					px++
					sx++
					continue
				}
			case '[':
				if sx < len(s) {
					if ok, w := matchSet(pat[px:], s[sx], fold); w > 0 {
						if ok {
							px += w
							sx++
							continue
						}
					} else if eq(c, s[sx]) {
						px++
						sx++
						continue
					}
				}
			default:
				if sx < len(s) && eq(c, s[sx]) {
					px++
					sx++
					continue
				}
			}
		}
		if nextS > 0 && nextS <= len(s) {
			px, sx = nextP, nextS
			continue
		}
		return false
	}
	return true
}

// matchSet matches one character against "[...]"; w is the width of the
// set in the pattern, 0 when it is not closed.
func matchSet(pat string, c byte, fold bool) (bool, int) {
	i := 1
	neg := false
	if i < len(pat) && (pat[i] == '!' || pat[i] == '^') {
		neg = true
		i++
	}
	ok := false
	first := true
	for i < len(pat) && (pat[i] != ']' || first) {
		first = false
		lo := pat[i]
		hi := lo
		if i+2 < len(pat) && pat[i+1] == '-' && pat[i+2] != ']' {
			hi = pat[i+2]
			i += 2
		}
		x := c
		if fold {
			x, lo, hi = lower(x), lower(lo), lower(hi)
		}
		if x >= lo && x <= hi {
			ok = true
		}
		i++
	}
	if i >= len(pat) {
		return false, 0
	}
	return ok != neg, i + 1
}
