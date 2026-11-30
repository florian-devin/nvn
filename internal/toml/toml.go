// Package toml decodes TOML 1.0 documents into a tree of values that keep
// the line they were written on, so that configuration errors can point to
// file:line (REQ-CFG-002, ADR-0006). Only decoding is implemented: nvn
// writes TOML with its own small encoder (Encode).
package toml

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is the type of a value.
type Kind int

// Value kinds.
const (
	String Kind = iota
	Integer
	Float
	Bool
	Datetime // offset or local date-time, local date or local time (text kept as written)
	Array
	Table
)

func (k Kind) String() string {
	return [...]string{"string", "integer", "float", "boolean", "datetime", "array", "table"}[k]
}

// Value is one TOML value.
type Value struct {
	Kind  Kind
	Str   string // String and Datetime
	Int   int64
	Float float64
	Bool  bool
	Array []*Value
	Table *Tbl
	Line  int // 1-based line of the value (of the header for tables)
}

// Tbl is a table; keys keep their order of definition.
type Tbl struct {
	Keys   []string
	Values map[string]*Value
	// KeyLines are the lines where each key was written.
	KeyLines map[string]int

	inline   bool // inline tables cannot be extended
	explicit bool // defined by a [header] (cannot be defined twice)
	dotted   bool // created by a dotted key (cannot be reopened by a header)
}

func newTable() *Tbl {
	return &Tbl{Values: map[string]*Value{}, KeyLines: map[string]int{}}
}

// Get returns the value of key, or nil.
func (t *Tbl) Get(key string) *Value {
	if t == nil {
		return nil
	}
	return t.Values[key]
}

func (t *Tbl) set(key string, v *Value, line int) {
	if _, ok := t.Values[key]; !ok {
		t.Keys = append(t.Keys, key)
	}
	t.Values[key] = v
	t.KeyLines[key] = line
}

// Error is a syntax error with its position.
type Error struct {
	Line, Col int
	Msg       string
}

func (e *Error) Error() string { return fmt.Sprintf("%d:%d: %s", e.Line, e.Col, e.Msg) }

// Parse decodes a TOML document.
func Parse(data []byte) (root *Tbl, err error) {
	if !utf8.Valid(data) {
		return nil, &Error{Line: 1, Col: 1, Msg: "file is not valid UTF-8"}
	}
	p := &parser{s: string(data), line: 1, col: 1}
	p.root = newTable()
	p.cur = p.root
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*Error)
			if !ok {
				panic(r)
			}
			root, err = nil, e
		}
	}()
	p.document()
	return p.root, nil
}

type parser struct {
	s         string
	pos       int
	line, col int
	root, cur *Tbl
}

func (p *parser) fail(format string, a ...any) {
	panic(&Error{Line: p.line, Col: p.col, Msg: fmt.Sprintf(format, a...)})
}

func (p *parser) eof() bool { return p.pos >= len(p.s) }

func (p *parser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.s[p.pos]
}

func (p *parser) next() byte {
	c := p.s[p.pos]
	p.pos++
	if c == '\n' {
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	return c
}

func (p *parser) hasPrefix(s string) bool { return strings.HasPrefix(p.s[p.pos:], s) }

func (p *parser) skip(n int) {
	for i := 0; i < n; i++ {
		p.next()
	}
}

// ws skips spaces and tabs.
func (p *parser) ws() {
	for c := p.peek(); c == ' ' || c == '\t'; c = p.peek() {
		p.next()
	}
}

// comment skips a comment up to (not including) the newline.
func (p *parser) comment() {
	if p.peek() != '#' {
		return
	}
	for !p.eof() && p.peek() != '\n' {
		if p.hasPrefix("\r\n") {
			return
		}
		c := p.peek()
		if (c < 0x20 && c != '\t') || c == 0x7f {
			p.fail("control character in comment")
		}
		p.next()
	}
}

// eol expects the end of a line (after optional spaces and comment).
func (p *parser) eol() {
	p.ws()
	p.comment()
	switch {
	case p.eof():
	case p.peek() == '\n':
		p.next()
	case p.hasPrefix("\r\n"):
		p.skip(2)
	default:
		p.fail("expected the end of the line, found %q", p.peek())
	}
}

// blank skips whitespace, newlines and comments (inside arrays).
func (p *parser) blank() {
	for {
		p.ws()
		p.comment()
		switch {
		case p.peek() == '\n':
			p.next()
		case p.hasPrefix("\r\n"):
			p.skip(2)
		default:
			return
		}
	}
}

func (p *parser) document() {
	for {
		p.ws()
		if p.eof() {
			return
		}
		switch c := p.peek(); {
		case c == '#' || c == '\n' || c == '\r':
			p.eol()
		case c == '[':
			p.header()
			p.eol()
		default:
			p.keyValue(p.cur)
			p.eol()
		}
	}
}

func isBare(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// key reads a possibly dotted key.
func (p *parser) key() []string {
	var parts []string
	for {
		p.ws()
		switch c := p.peek(); {
		case c == '"':
			if p.hasPrefix(`"""`) {
				p.fail("multi-line strings cannot be keys")
			}
			parts = append(parts, p.basicString())
		case c == '\'':
			if p.hasPrefix(`'''`) {
				p.fail("multi-line strings cannot be keys")
			}
			parts = append(parts, p.literalString())
		case isBare(c):
			start := p.pos
			for isBare(p.peek()) {
				p.next()
			}
			parts = append(parts, p.s[start:p.pos])
		default:
			p.fail("expected a key")
		}
		p.ws()
		if p.peek() != '.' {
			return parts
		}
		p.next()
	}
}

func (p *parser) header() {
	line := p.line
	p.next() // [
	array := p.peek() == '['
	if array {
		p.next()
	}
	keys := p.key()
	if array {
		if !p.hasPrefix("]]") {
			p.fail("expected ]] after the array of tables name")
		}
		p.skip(2)
	} else {
		if p.peek() != ']' {
			p.fail("expected ] after the table name")
		}
		p.next()
	}
	t := p.root
	for i, k := range keys[:len(keys)-1] {
		t = p.descend(t, k, keys[:i+1], line, false)
	}
	last := keys[len(keys)-1]
	name := strings.Join(keys, ".")
	v := t.Values[last]
	if array {
		switch {
		case v == nil:
			v = &Value{Kind: Array, Line: line, Str: "[[]]"}
			t.set(last, v, line)
		case v.Kind != Array || v.Str != "[[]]":
			p.fail("%s is already defined and is not an array of tables", name)
		}
		nt := newTable()
		nt.explicit = true
		v.Array = append(v.Array, &Value{Kind: Table, Table: nt, Line: line})
		p.cur = nt
		return
	}
	switch {
	case v == nil:
		nt := newTable()
		nt.explicit = true
		t.set(last, &Value{Kind: Table, Table: nt, Line: line}, line)
		p.cur = nt
	case v.Kind == Table && !v.Table.explicit && !v.Table.inline && !v.Table.dotted:
		v.Table.explicit = true
		v.Line = line
		p.cur = v.Table
	default:
		p.fail("%s is defined twice", name)
	}
}

// descend returns the sub-table k of t, creating it implicitly. For a
// header path, an array of tables resolves to its last element.
func (p *parser) descend(t *Tbl, k string, path []string, line int, dotted bool) *Tbl {
	v := t.Values[k]
	switch {
	case v == nil:
		nt := newTable()
		nt.dotted = dotted
		t.set(k, &Value{Kind: Table, Table: nt, Line: line}, line)
		return nt
	case v.Kind == Table && !v.Table.inline:
		if dotted && v.Table.explicit {
			p.fail("%s is a table defined with a header and cannot be extended by a dotted key", strings.Join(path, "."))
		}
		return v.Table
	case v.Kind == Array && v.Str == "[[]]" && !dotted:
		return v.Array[len(v.Array)-1].Table
	}
	p.fail("%s is already defined as a value", strings.Join(path, "."))
	return nil
}

func (p *parser) keyValue(t *Tbl) {
	line := p.line
	keys := p.key()
	if p.peek() != '=' {
		p.fail("expected = after the key")
	}
	p.next()
	p.ws()
	v := p.value()
	for i, k := range keys[:len(keys)-1] {
		t = p.descend(t, k, keys[:i+1], line, true)
	}
	last := keys[len(keys)-1]
	if _, ok := t.Values[last]; ok {
		p.fail("%s is defined twice", strings.Join(keys, "."))
	}
	t.set(last, v, line)
}

func (p *parser) value() *Value {
	line := p.line
	switch c := p.peek(); {
	case c == '"':
		if p.hasPrefix(`"""`) {
			return &Value{Kind: String, Str: p.multiBasic(), Line: line}
		}
		return &Value{Kind: String, Str: p.basicString(), Line: line}
	case c == '\'':
		if p.hasPrefix(`'''`) {
			return &Value{Kind: String, Str: p.multiLiteral(), Line: line}
		}
		return &Value{Kind: String, Str: p.literalString(), Line: line}
	case c == '[':
		return p.array()
	case c == '{':
		return p.inlineTable()
	case p.hasPrefix("true") && !isBare(p.at(4)):
		p.skip(4)
		return &Value{Kind: Bool, Bool: true, Line: line}
	case p.hasPrefix("false") && !isBare(p.at(5)):
		p.skip(5)
		return &Value{Kind: Bool, Line: line}
	case c == '+' || c == '-' || c >= '0' && c <= '9' || c == 'i' || c == 'n':
		return p.numberOrDate()
	case p.eof() || c == '\n' || c == '\r' || c == '#':
		p.fail("missing value")
	}
	p.fail("invalid value starting with %q", p.peek())
	return nil
}

func (p *parser) at(i int) byte {
	if p.pos+i >= len(p.s) {
		return 0
	}
	return p.s[p.pos+i]
}

func (p *parser) array() *Value {
	v := &Value{Kind: Array, Line: p.line, Array: []*Value{}}
	p.next() // [
	for {
		p.blank()
		if p.peek() == ']' {
			p.next()
			return v
		}
		v.Array = append(v.Array, p.value())
		p.blank()
		switch p.peek() {
		case ',':
			p.next()
		case ']':
			p.next()
			return v
		default:
			p.fail("expected , or ] in the array")
		}
	}
}

func (p *parser) inlineTable() *Value {
	t := newTable()
	v := &Value{Kind: Table, Table: t, Line: p.line}
	p.next() // {
	p.ws()
	if p.peek() == '}' {
		p.next()
		t.inline = true
		return v
	}
	for {
		p.ws()
		p.keyValue(t)
		p.ws()
		switch p.peek() {
		case ',':
			p.next()
		case '}':
			p.next()
			markInline(t)
			return v
		default:
			p.fail("expected , or } in the inline table")
		}
	}
}

func markInline(t *Tbl) {
	t.inline = true
	for _, v := range t.Values {
		if v.Kind == Table {
			markInline(v.Table)
		}
	}
}

func (p *parser) basicString() string {
	p.next() // "
	var b strings.Builder
	for {
		if p.eof() || p.peek() == '\n' || p.peek() == '\r' {
			p.fail("unterminated string")
		}
		c := p.next()
		switch {
		case c == '"':
			return b.String()
		case c == '\\':
			p.escape(&b)
		case c < 0x20 && c != '\t' || c == 0x7f:
			p.fail("control character in string")
		default:
			b.WriteByte(c)
		}
	}
}

func (p *parser) escape(b *strings.Builder) {
	if p.eof() {
		p.fail("unterminated string")
	}
	switch c := p.next(); c {
	case 'b':
		b.WriteByte('\b')
	case 't':
		b.WriteByte('\t')
	case 'n':
		b.WriteByte('\n')
	case 'f':
		b.WriteByte('\f')
	case 'r':
		b.WriteByte('\r')
	case 'e':
		b.WriteByte(0x1b)
	case '"', '\\':
		b.WriteByte(c)
	case 'u', 'U':
		n := 4
		if c == 'U' {
			n = 8
		}
		if p.pos+n > len(p.s) {
			p.fail("short unicode escape")
		}
		r, err := strconv.ParseUint(p.s[p.pos:p.pos+n], 16, 32)
		if err != nil || !utf8.ValidRune(rune(r)) {
			p.fail("invalid unicode escape")
		}
		p.skip(n)
		b.WriteRune(rune(r))
	default:
		p.fail("invalid escape \\%c", c)
	}
}

func (p *parser) literalString() string {
	p.next() // '
	start := p.pos
	for {
		if p.eof() || p.peek() == '\n' || p.peek() == '\r' {
			p.fail("unterminated string")
		}
		c := p.next()
		if c == '\'' {
			return p.s[start : p.pos-1]
		}
		if c < 0x20 && c != '\t' || c == 0x7f {
			p.fail("control character in string")
		}
	}
}

// newlineAfterOpen skips the newline right after """ or ”'.
func (p *parser) newlineAfterOpen() {
	if p.peek() == '\n' {
		p.next()
	} else if p.hasPrefix("\r\n") {
		p.skip(2)
	}
}

func (p *parser) multiBasic() string {
	p.skip(3)
	p.newlineAfterOpen()
	var b strings.Builder
	for {
		if p.eof() {
			p.fail("unterminated multi-line string")
		}
		if p.hasPrefix(`"""`) {
			// Up to two quotes may end the content.
			n := 3
			for p.at(n) == '"' && n < 5 {
				n++
			}
			b.WriteString(strings.Repeat(`"`, n-3))
			p.skip(n)
			return b.String()
		}
		c := p.next()
		switch {
		case c == '\\':
			// Line-ending backslash: trim whitespace and newlines.
			save := p.pos
			for p.peek() == ' ' || p.peek() == '\t' {
				p.next()
			}
			if p.peek() == '\n' || p.hasPrefix("\r\n") {
				for p.peek() == ' ' || p.peek() == '\t' || p.peek() == '\n' || p.peek() == '\r' {
					p.next()
				}
				continue
			}
			if p.pos != save {
				p.fail("invalid escape \\ followed by spaces")
			}
			p.escape(&b)
		case c == '\r' && p.peek() == '\n':
			p.next()
			b.WriteByte('\n')
		case c == '\n' || c == '\t':
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			p.fail("control character in string")
		default:
			b.WriteByte(c)
		}
	}
}

func (p *parser) multiLiteral() string {
	p.skip(3)
	p.newlineAfterOpen()
	var b strings.Builder
	for {
		if p.eof() {
			p.fail("unterminated multi-line string")
		}
		if p.hasPrefix(`'''`) {
			n := 3
			for p.at(n) == '\'' && n < 5 {
				n++
			}
			b.WriteString(strings.Repeat(`'`, n-3))
			p.skip(n)
			return b.String()
		}
		c := p.next()
		switch {
		case c == '\r' && p.peek() == '\n':
			p.next()
			b.WriteByte('\n')
		case c == '\n' || c == '\t':
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			p.fail("control character in string")
		default:
			b.WriteByte(c)
		}
	}
}

// numberOrDate reads an integer, a float or a date/time.
func (p *parser) numberOrDate() *Value {
	line := p.line
	start := p.pos
	for {
		c := p.peek()
		if isBare(c) || c == '.' || c == '+' || c == ':' {
			p.next()
			continue
		}
		// A space between a date and a time ("1979-05-27 07:32:00").
		if c == ' ' && p.pos-start == 10 && isDigit(p.at(1)) && p.s[start+4] == '-' {
			p.next()
			continue
		}
		break
	}
	tok := p.s[start:p.pos]
	if v, ok := parseDatetime(tok); ok {
		return &Value{Kind: Datetime, Str: v, Line: line}
	}
	if i, ok := parseInt(tok); ok {
		return &Value{Kind: Integer, Int: i, Line: line}
	}
	if f, ok := parseFloat(tok); ok {
		return &Value{Kind: Float, Float: f, Line: line}
	}
	p.line, p.col = line, p.col-(p.pos-start)
	p.fail("invalid value %q", tok)
	return nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// underscores checks that "_" only separates digits and removes it.
func underscores(s string, digit func(byte) bool) (string, bool) {
	if !strings.Contains(s, "_") {
		return s, true
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '_' && (i == 0 || i == len(s)-1 || !digit(s[i-1]) || !digit(s[i+1])) {
			return "", false
		}
	}
	return strings.ReplaceAll(s, "_", ""), true
}

func parseInt(tok string) (int64, bool) {
	s := tok
	for _, pr := range []struct {
		prefix string
		base   int
		digit  func(byte) bool
	}{
		{"0x", 16, func(c byte) bool { return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }},
		{"0o", 8, func(c byte) bool { return c >= '0' && c <= '7' }},
		{"0b", 2, func(c byte) bool { return c == '0' || c == '1' }},
	} {
		if rest, ok := strings.CutPrefix(s, pr.prefix); ok {
			d, ok := underscores(rest, pr.digit)
			if !ok || d == "" {
				return 0, false
			}
			for i := 0; i < len(d); i++ {
				if !pr.digit(d[i]) {
					return 0, false
				}
			}
			u, err := strconv.ParseUint(d, pr.base, 64)
			if err != nil || u > math.MaxInt64 {
				return 0, false
			}
			return int64(u), true
		}
	}
	sign := ""
	if s != "" && (s[0] == '+' || s[0] == '-') {
		sign, s = s[:1], s[1:]
	}
	d, ok := underscores(s, isDigit)
	if !ok || d == "" || len(d) > 1 && d[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(d); i++ {
		if !isDigit(d[i]) {
			return 0, false
		}
	}
	i, err := strconv.ParseInt(sign+d, 10, 64)
	return i, err == nil
}

func parseFloat(tok string) (float64, bool) {
	s := tok
	sign := 1.0
	if s != "" && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	switch s {
	case "inf":
		return sign * math.Inf(1), true
	case "nan":
		return math.NaN(), true
	}
	d, ok := underscores(s, isDigit)
	if !ok || d == "" || !isDigit(d[0]) {
		return 0, false
	}
	// Leading zeros and a dot must be followed by a digit.
	intPart := d
	if i := strings.IndexAny(d, ".eE"); i >= 0 {
		intPart = d[:i]
		if d[i] == '.' && (i+1 >= len(d) || !isDigit(d[i+1])) {
			return 0, false
		}
	} else {
		return 0, false // an integer, not a float
	}
	if len(intPart) > 1 && intPart[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(d); i++ {
		c := d[i]
		if !(isDigit(c) || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-') {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(d, 64)
	if err != nil {
		return 0, false
	}
	return sign * f, true
}

// parseDatetime recognises RFC 3339 date-times, local dates and local
// times, and returns them normalised (a space separator becomes "T").
func parseDatetime(tok string) (string, bool) {
	digits := func(s string, n int) bool {
		if len(s) < n {
			return false
		}
		for i := 0; i < n; i++ {
			if !isDigit(s[i]) {
				return false
			}
		}
		return true
	}
	time := func(s string) (rest string, ok bool) {
		if !digits(s, 2) || len(s) < 8 || s[2] != ':' || !digits(s[3:], 2) || s[5] != ':' || !digits(s[6:], 2) {
			return "", false
		}
		h, m, sec := atoi2(s), atoi2(s[3:]), atoi2(s[6:])
		if h > 23 || m > 59 || sec > 60 {
			return "", false
		}
		s = s[8:]
		if strings.HasPrefix(s, ".") {
			i := 1
			for i < len(s) && isDigit(s[i]) {
				i++
			}
			if i == 1 {
				return "", false
			}
			s = s[i:]
		}
		return s, true
	}
	if len(tok) >= 10 && digits(tok, 4) && tok[4] == '-' && digits(tok[5:], 2) && tok[7] == '-' && digits(tok[8:], 2) {
		mo, d := atoi2(tok[5:]), atoi2(tok[8:])
		if mo < 1 || mo > 12 || d < 1 || d > 31 {
			return "", false
		}
		if len(tok) == 10 {
			return tok, true
		}
		sep := tok[10]
		if sep != 'T' && sep != 't' && sep != ' ' {
			return "", false
		}
		rest, ok := time(tok[11:])
		if !ok {
			return "", false
		}
		switch {
		case rest == "", rest == "Z", rest == "z":
		case len(rest) == 6 && (rest[0] == '+' || rest[0] == '-') && digits(rest[1:], 2) && rest[3] == ':' && digits(rest[4:], 2):
		default:
			return "", false
		}
		return tok[:10] + "T" + tok[11:], true
	}
	if rest, ok := time(tok); ok && rest == "" {
		return tok, true
	}
	return "", false
}

func atoi2(s string) int { return int(s[0]-'0')*10 + int(s[1]-'0') }
