// Package query implements the query language used by view filters, scope
// filters and waivers (specs/filtering/query-language.md): a parser to an
// AST, a type check against the schema of a view, and compilation to a
// predicate over the rows of a store.
package query

import (
	"fmt"
	"strings"
)

// Node is a node of the query AST.
type Node interface {
	// Span is the byte range of the node in the query text.
	Span() (start, end int)
	String() string
}

// And is the conjunction of two terms.
type And struct{ L, R Node }

// Or is the disjunction of two terms.
type Or struct{ L, R Node }

// Not negates a term.
type Not struct {
	X     Node
	Start int
}

// Value is one operand value as written.
type Value struct {
	Raw    string // unquoted text; regex body for regexes
	Quoted bool
	Regex  bool
	Flags  string // regex flags ("i")
	Start  int
	End    int
}

// Pred is a predicate "field op operand".
type Pred struct {
	Field      string
	FieldStart int
	FieldEnd   int
	Op         string
	Values     []Value // a list "a,b,c", or the two bounds of a range
	Range      bool
	End        int
}

// Free is a free-text term.
type Free struct{ Value Value }

func (n *And) Span() (int, int) { s, _ := n.L.Span(); _, e := n.R.Span(); return s, e }
func (n *Or) Span() (int, int)  { s, _ := n.L.Span(); _, e := n.R.Span(); return s, e }
func (n *Not) Span() (int, int) { _, e := n.X.Span(); return n.Start, e }
func (n *Pred) Span() (int, int) {
	return n.FieldStart, n.End
}
func (n *Free) Span() (int, int) { return n.Value.Start, n.Value.End }

func (n *And) String() string { return "(and " + n.L.String() + " " + n.R.String() + ")" }
func (n *Or) String() string  { return "(or " + n.L.String() + " " + n.R.String() + ")" }
func (n *Not) String() string { return "(not " + n.X.String() + ")" }
func (n *Free) String() string {
	return "(text " + n.Value.String() + ")"
}
func (n *Pred) String() string {
	vs := make([]string, len(n.Values))
	for i, v := range n.Values {
		vs[i] = v.String()
	}
	sep := ","
	if n.Range {
		sep = ".."
	}
	return fmt.Sprintf("(%s %s %s)", n.Field, n.Op, strings.Join(vs, sep))
}

func (v Value) String() string {
	switch {
	case v.Regex:
		return "/" + v.Raw + "/" + v.Flags
	case v.Quoted:
		return fmt.Sprintf("%q", v.Raw)
	}
	return v.Raw
}

// Error is a parse or type error with its byte range in the query.
type Error struct {
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

func (e *Error) Error() string { return e.Message }

type parser struct {
	s   string
	pos int
}

// Parse parses a query. An empty or blank query gives a nil node.
func Parse(q string) (Node, *Error) {
	p := &parser{s: q}
	p.space()
	if p.pos == len(p.s) {
		return nil, nil
	}
	n, err := p.or()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos < len(p.s) {
		return nil, &Error{Start: p.pos, End: p.pos + 1, Message: fmt.Sprintf("Unexpected %q.", p.s[p.pos:p.pos+1])}
	}
	return n, nil
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func (p *parser) space() {
	for p.pos < len(p.s) && isSpace(p.s[p.pos]) {
		p.pos++
	}
}

// keyword reports whether a keyword (case-insensitive) starts at the
// current position, followed by a space, a parenthesis or the end.
func (p *parser) keyword(k string) bool {
	if len(p.s)-p.pos < len(k) || !strings.EqualFold(p.s[p.pos:p.pos+len(k)], k) {
		return false
	}
	e := p.pos + len(k)
	return e == len(p.s) || isSpace(p.s[e]) || p.s[e] == '(' || p.s[e] == ')'
}

func (p *parser) or() (Node, *Error) {
	l, err := p.and()
	if err != nil {
		return nil, err
	}
	for {
		p.space()
		switch {
		case p.keyword("OR"):
			p.pos += 2
		case p.pos < len(p.s) && p.s[p.pos] == '|':
			p.pos++
		default:
			return l, nil
		}
		r, err := p.and()
		if err != nil {
			return nil, err
		}
		l = &Or{l, r}
	}
}

func (p *parser) and() (Node, *Error) {
	l, err := p.unary()
	if err != nil {
		return nil, err
	}
	for {
		p.space()
		if p.pos == len(p.s) || p.s[p.pos] == ')' || p.s[p.pos] == '|' || p.keyword("OR") {
			return l, nil
		}
		switch {
		case p.keyword("AND"):
			p.pos += 3
		case p.s[p.pos] == '&':
			p.pos++
		}
		r, err := p.unary()
		if err != nil {
			return nil, err
		}
		l = &And{l, r}
	}
}

func (p *parser) unary() (Node, *Error) {
	p.space()
	if p.pos == len(p.s) {
		return nil, &Error{Start: p.pos, End: p.pos, Message: "Expected a term at the end of the query."}
	}
	start := p.pos
	switch {
	case p.keyword("NOT"):
		p.pos += 3
	case (p.s[p.pos] == '-' || p.s[p.pos] == '!') && p.pos+1 < len(p.s) && !isSpace(p.s[p.pos+1]) &&
		(p.s[p.pos] != '-' || !isDigit(p.s[p.pos+1])):
		p.pos++
	default:
		return p.primary()
	}
	x, err := p.unary()
	if err != nil {
		return nil, err
	}
	return &Not{X: x, Start: start}, nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isIdent(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || isDigit(c) || c == '_' || c == '.'
}

func (p *parser) primary() (Node, *Error) {
	c := p.s[p.pos]
	switch c {
	case '(':
		open := p.pos
		p.pos++
		p.space()
		if p.pos < len(p.s) && p.s[p.pos] == ')' {
			return nil, &Error{Start: open, End: p.pos + 1, Message: "Empty parentheses."}
		}
		n, err := p.or()
		if err != nil {
			return nil, err
		}
		p.space()
		if p.pos == len(p.s) || p.s[p.pos] != ')' {
			return nil, &Error{Start: open, End: open + 1, Message: "Missing closing parenthesis."}
		}
		p.pos++
		return n, nil
	case ')':
		return nil, &Error{Start: p.pos, End: p.pos + 1, Message: "Unexpected closing parenthesis."}
	case '"':
		v, err := p.quoted()
		if err != nil {
			return nil, err
		}
		return &Free{Value: v}, nil
	}
	// A field followed by an operator is a predicate; anything else is
	// free text.
	start := p.pos
	i := p.pos
	for i < len(p.s) && isIdent(p.s[i]) {
		i++
	}
	if i > start {
		if op := opAt(p.s, i); op != "" {
			field := p.s[start:i]
			p.pos = i + len(op)
			return p.operand(&Pred{Field: field, FieldStart: start, FieldEnd: i, Op: op})
		}
	}
	v := p.word()
	if v.Raw == "" {
		return nil, &Error{Start: p.pos, End: p.pos + 1, Message: fmt.Sprintf("Unexpected %q.", p.s[p.pos:p.pos+1])}
	}
	return &Free{Value: v}, nil
}

var ops = []string{"!=", "<=", ">=", "!~", ":", "=", "<", ">", "~"}

func opAt(s string, i int) string {
	for _, op := range ops {
		if strings.HasPrefix(s[i:], op) {
			return op
		}
	}
	return ""
}

// word reads an unquoted value: up to a space, a comma or a closing
// parenthesis.
func (p *parser) word() Value {
	start := p.pos
	for p.pos < len(p.s) && !isSpace(p.s[p.pos]) && p.s[p.pos] != ',' && p.s[p.pos] != ')' {
		p.pos++
	}
	return Value{Raw: p.s[start:p.pos], Start: start, End: p.pos}
}

func (p *parser) quoted() (Value, *Error) {
	start := p.pos
	p.pos++
	var b strings.Builder
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == '\\' && p.pos+1 < len(p.s) && (p.s[p.pos+1] == '"' || p.s[p.pos+1] == '\\') {
			b.WriteByte(p.s[p.pos+1])
			p.pos += 2
			continue
		}
		if c == '"' {
			p.pos++
			return Value{Raw: b.String(), Quoted: true, Start: start, End: p.pos}, nil
		}
		b.WriteByte(c)
		p.pos++
	}
	return Value{}, &Error{Start: start, End: len(p.s), Message: "Missing closing quote."}
}

func (p *parser) regex() (Value, *Error) {
	start := p.pos
	p.pos++
	var b strings.Builder
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == '\\' && p.pos+1 < len(p.s) && p.s[p.pos+1] == '/' {
			b.WriteByte('/')
			p.pos += 2
			continue
		}
		if c == '\\' && p.pos+1 < len(p.s) {
			b.WriteString(p.s[p.pos : p.pos+2])
			p.pos += 2
			continue
		}
		if c == '/' {
			p.pos++
			flags := ""
			if p.pos < len(p.s) && p.s[p.pos] == 'i' {
				flags = "i"
				p.pos++
			}
			return Value{Raw: b.String(), Regex: true, Flags: flags, Start: start, End: p.pos}, nil
		}
		b.WriteByte(c)
		p.pos++
	}
	return Value{}, &Error{Start: start, End: len(p.s), Message: "Missing closing / of the regular expression."}
}

func (p *parser) value() (Value, *Error) {
	if p.pos < len(p.s) {
		switch p.s[p.pos] {
		case '"':
			return p.quoted()
		case '/':
			return p.regex()
		}
	}
	return p.word(), nil
}

func (p *parser) operand(pr *Pred) (Node, *Error) {
	if p.pos == len(p.s) || isSpace(p.s[p.pos]) || p.s[p.pos] == ')' {
		return nil, &Error{Start: pr.FieldStart, End: p.pos, Message: fmt.Sprintf("Expected a value after %s%s.", pr.Field, pr.Op)}
	}
	for {
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		if v.Raw == "" && !v.Quoted && !v.Regex {
			return nil, &Error{Start: p.pos, End: p.pos + 1, Message: "Expected a value."}
		}
		// An unquoted a..b is a range.
		if !v.Quoted && !v.Regex && len(pr.Values) == 0 {
			if k := strings.Index(v.Raw, ".."); k > 0 && k+2 < len(v.Raw) {
				lo := Value{Raw: v.Raw[:k], Start: v.Start, End: v.Start + k}
				hi := Value{Raw: v.Raw[k+2:], Start: v.Start + k + 2, End: v.End}
				pr.Values, pr.Range, pr.End = []Value{lo, hi}, true, v.End
				return pr, nil
			}
		}
		pr.Values = append(pr.Values, v)
		pr.End = v.End
		if p.pos < len(p.s) && p.s[p.pos] == ',' {
			p.pos++
			if p.pos == len(p.s) || isSpace(p.s[p.pos]) || p.s[p.pos] == ')' {
				return nil, &Error{Start: p.pos - 1, End: p.pos, Message: "Expected a value after the comma."}
			}
			continue
		}
		return pr, nil
	}
}

// Walk calls f for every node, depth first.
func Walk(n Node, f func(Node)) {
	if n == nil {
		return
	}
	f(n)
	switch x := n.(type) {
	case *And:
		Walk(x.L, f)
		Walk(x.R, f)
	case *Or:
		Walk(x.L, f)
		Walk(x.R, f)
	case *Not:
		Walk(x.X, f)
	}
}

// conjuncts splits the top-level AND terms.
func conjuncts(n Node) []Node {
	if a, ok := n.(*And); ok {
		return append(conjuncts(a.L), conjuncts(a.R)...)
	}
	if n == nil {
		return nil
	}
	return []Node{n}
}

// predField returns the predicate of a term, also under one NOT.
func predField(n Node) *Pred {
	if x, ok := n.(*Not); ok {
		n = x.X
	}
	p, _ := n.(*Pred)
	return p
}

// Without returns the query without its top-level AND terms on the field
// for which match returns true (the facet's own clause, REQ-FLT-003). The
// result is nil when nothing is left.
func Without(n Node, match func(field string) bool) Node {
	var out Node
	for _, c := range conjuncts(n) {
		if p := predField(c); p != nil && match(p.Field) {
			continue
		}
		if out == nil {
			out = c
		} else {
			out = &And{out, c}
		}
	}
	return out
}

// HasField reports whether a top-level AND term is a predicate on a field
// for which match returns true.
func HasField(n Node, match func(field string) bool) bool {
	for _, c := range conjuncts(n) {
		if p := predField(c); p != nil && match(p.Field) {
			return true
		}
	}
	return false
}
