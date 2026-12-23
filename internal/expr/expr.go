// Package expr parses and evaluates parameter expressions
// (specs/parsing/values-units-expressions.md#expressions).
package expr

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/units"
)

// Limits (specs/parsing/values-units-expressions.md#expressions).
const (
	MaxLength     = 64 << 10
	MaxDepth      = 256
	MaxChainDepth = 1000
)

// Op is the kind of a node.
type Op uint8

// Node kinds.
const (
	OpNum Op = iota
	OpIdent
	OpCall
	OpNeg
	OpPlus
	OpNot
	OpPow
	OpMul
	OpDiv
	OpAdd
	OpSub
	OpLT
	OpLE
	OpGT
	OpGE
	OpEQ
	OpNE
	OpAnd
	OpOr
	OpCond
	// OpOuter is the value a name has outside the scope that defines it:
	// what a parameter set in a branch not taken falls back to.
	OpOuter
	// OpBefore is the value a name had, Prev, before a conditional block set
	// it, unless an instance overrides the name.
	OpBefore
)

var opText = [...]string{
	OpNeg: "-", OpPlus: "+", OpNot: "!", OpPow: "**", OpMul: "*", OpDiv: "/",
	OpAdd: "+", OpSub: "-", OpLT: "<", OpLE: "<=", OpGT: ">", OpGE: ">=",
	OpEQ: "==", OpNE: "!=", OpAnd: "&&", OpOr: "||",
}

// Node is an expression tree node.
type Node struct {
	Op   Op
	Num  float64 // OpNum
	Name string  // OpIdent, OpCall: as written
	Args []*Node // operands or call arguments
	// Prev is the definition an OpBefore node stands for. Several nodes may
	// share it, and Idents, Replace and the texts do not look into it.
	Prev *Node
}

// String returns a normalised text of the expression: numbers in shortest
// form, names lower-cased when fold is set, minimal spaces, full
// parenthesisation of binary operators. Two expressions with the same
// normalised text are the same expression.
func (n *Node) String() string { return n.text(true) }

// Short is a readable text of the expression: numbers with SPICE
// suffixes and only the parentheses that are needed (3p*number). Numbers
// are rounded to 4 significant digits.
func (n *Node) Short() string { return n.short(0) }

// prec is the precedence of an operator, higher binds tighter.
func (n *Node) prec() int {
	switch n.Op {
	case OpNum, OpIdent, OpCall, OpOuter, OpBefore:
		return 10
	case OpPow:
		return 9
	case OpNeg, OpPlus, OpNot:
		return 8
	case OpMul, OpDiv:
		return 7
	case OpAdd, OpSub:
		return 6
	}
	return 1 // comparisons, logic and ?: keep their parentheses
}

func (n *Node) short(outer int) string {
	var s string
	switch n.Op {
	case OpNum:
		s = units.Format(n.Num)
		if n.Num < 0 && outer > 0 {
			return "(" + s + ")"
		}
	case OpIdent, OpOuter, OpBefore:
		return n.Name
	case OpCall:
		args := make([]string, len(n.Args))
		for i, a := range n.Args {
			args[i] = a.short(0)
		}
		return n.Name + "(" + strings.Join(args, ",") + ")"
	case OpNeg, OpPlus, OpNot:
		s = opText[n.Op] + n.Args[0].short(9)
	case OpCond:
		s = n.Args[0].short(2) + "?" + n.Args[1].short(2) + ":" + n.Args[2].short(2)
	default:
		p := n.prec()
		l, r := p, p+1
		if n.Op == OpPow || p == 1 {
			l = p + 1
		}
		s = n.Args[0].short(l) + opText[n.Op] + n.Args[1].short(r)
	}
	if n.prec() < outer {
		return "(" + s + ")"
	}
	return s
}

// Text is String with the case of names kept.
func (n *Node) Text() string { return n.text(false) }

func (n *Node) text(fold bool) string {
	var b strings.Builder
	n.write(&b, fold)
	return b.String()
}

func (n *Node) write(b *strings.Builder, fold bool) {
	name := func(s string) string {
		if fold {
			return strings.ToLower(s)
		}
		return s
	}
	switch n.Op {
	case OpNum:
		b.WriteString(strconv.FormatFloat(n.Num, 'g', -1, 64))
	case OpIdent, OpOuter, OpBefore:
		b.WriteString(name(n.Name))
	case OpCall:
		b.WriteString(name(n.Name))
		b.WriteByte('(')
		for i, a := range n.Args {
			if i > 0 {
				b.WriteByte(',')
			}
			a.write(b, fold)
		}
		b.WriteByte(')')
	case OpNeg, OpPlus, OpNot:
		b.WriteString(opText[n.Op])
		n.Args[0].writeOperand(b, fold)
	case OpCond:
		b.WriteByte('(')
		n.Args[0].write(b, fold)
		b.WriteByte('?')
		n.Args[1].write(b, fold)
		b.WriteByte(':')
		n.Args[2].write(b, fold)
		b.WriteByte(')')
	default:
		b.WriteByte('(')
		n.Args[0].write(b, fold)
		b.WriteString(opText[n.Op])
		n.Args[1].write(b, fold)
		b.WriteByte(')')
	}
}

func (n *Node) writeOperand(b *strings.Builder, fold bool) {
	if n.Op == OpNum || n.Op == OpIdent || n.Op == OpCall || n.Op == OpOuter || n.Op == OpBefore {
		n.write(b, fold)
		return
	}
	b.WriteByte('(')
	n.write(b, fold)
	b.WriteByte(')')
}

// Idents calls fn for every identifier (not function names) in the tree.
func (n *Node) Idents(fn func(name string)) {
	if n.Op == OpIdent {
		fn(n.Name)
	}
	for _, a := range n.Args {
		a.Idents(fn)
	}
}

// Uses reports whether fn is true for an identifier of the tree.
func (n *Node) Uses(fn func(name string) bool) bool {
	found := false
	n.Idents(func(name string) { found = found || fn(name) })
	return found
}

// Calls calls fn with the name of each function called in the tree.
func (n *Node) Calls(fn func(name string)) {
	if n.Op == OpCall {
		fn(n.Name)
	}
	for _, a := range n.Args {
		a.Calls(fn)
	}
}

// Replace returns n with each identifier for which fn gives a node replaced
// by that node. n is not changed, and what holds no such identifier is
// shared with it, not copied.
func (n *Node) Replace(fn func(name string) *Node) *Node {
	if n.Op == OpIdent {
		if x := fn(n.Name); x != nil {
			return x
		}
	}
	args := make([]*Node, len(n.Args))
	changed := false
	for i, a := range n.Args {
		args[i] = a.Replace(fn)
		changed = changed || args[i] != a
	}
	if !changed {
		return n
	}
	m := *n
	m.Args = args
	return &m
}

// SyntaxError is returned by Parse.
type SyntaxError struct {
	Pos int
	Msg string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("column %d: %s", e.Pos+1, e.Msg) }

// ErrLimit is returned when an expression exceeds a size or depth limit
// (EXPR-E-LIMIT).
var ErrLimit = errors.New("expression exceeds a size or depth limit")

type parser struct {
	s     string
	pos   int
	fam   units.Family
	depth int
	err   error
}

// Parse parses an expression. Delimiters ('…', {…}, "…") must already be
// removed. fam selects the number suffix rules.
func Parse(s string, fam units.Family) (*Node, error) {
	if len(s) > MaxLength {
		return nil, ErrLimit
	}
	p := &parser{s: s, fam: fam}
	n := p.cond()
	if p.err != nil {
		return nil, p.err
	}
	p.space()
	if p.pos < len(p.s) {
		return nil, &SyntaxError{p.pos, fmt.Sprintf("unexpected %q", p.s[p.pos:p.pos+1])}
	}
	return n, nil
}

func (p *parser) fail(msg string) *Node {
	if p.err == nil {
		p.err = &SyntaxError{p.pos, msg}
	}
	return &Node{Op: OpNum}
}

func (p *parser) space() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t' || p.s[p.pos] == '\n' || p.s[p.pos] == '\r') {
		p.pos++
	}
}

// accept consumes tok when it is next.
func (p *parser) accept(tok string) bool {
	p.space()
	if strings.HasPrefix(p.s[p.pos:], tok) {
		p.pos += len(tok)
		return true
	}
	return false
}

func (p *parser) enter() bool {
	p.depth++
	if p.depth > MaxDepth {
		if p.err == nil {
			p.err = ErrLimit
		}
		return false
	}
	return true
}

func (p *parser) cond() *Node {
	if !p.enter() {
		return &Node{}
	}
	defer func() { p.depth-- }()
	c := p.or()
	if p.err == nil && p.accept("?") {
		a := p.cond()
		if !p.accept(":") {
			return p.fail("expected ':'")
		}
		b := p.cond()
		return &Node{Op: OpCond, Args: []*Node{c, a, b}}
	}
	return c
}

func (p *parser) or() *Node {
	n := p.and()
	for p.err == nil && p.accept("||") {
		n = &Node{Op: OpOr, Args: []*Node{n, p.and()}}
	}
	return n
}

func (p *parser) and() *Node {
	n := p.equality()
	for p.err == nil && p.accept("&&") {
		n = &Node{Op: OpAnd, Args: []*Node{n, p.equality()}}
	}
	return n
}

func (p *parser) equality() *Node {
	n := p.relational()
	for p.err == nil {
		switch {
		case p.accept("=="):
			n = &Node{Op: OpEQ, Args: []*Node{n, p.relational()}}
		case p.accept("!="):
			n = &Node{Op: OpNE, Args: []*Node{n, p.relational()}}
		default:
			return n
		}
	}
	return n
}

func (p *parser) relational() *Node {
	n := p.additive()
	for p.err == nil {
		switch {
		case p.accept("<="):
			n = &Node{Op: OpLE, Args: []*Node{n, p.additive()}}
		case p.accept(">="):
			n = &Node{Op: OpGE, Args: []*Node{n, p.additive()}}
		case p.accept("<"):
			n = &Node{Op: OpLT, Args: []*Node{n, p.additive()}}
		case p.accept(">"):
			n = &Node{Op: OpGT, Args: []*Node{n, p.additive()}}
		default:
			return n
		}
	}
	return n
}

func (p *parser) additive() *Node {
	n := p.multiplicative()
	for p.err == nil {
		switch {
		case p.accept("+"):
			n = &Node{Op: OpAdd, Args: []*Node{n, p.multiplicative()}}
		case p.accept("-"):
			n = &Node{Op: OpSub, Args: []*Node{n, p.multiplicative()}}
		default:
			return n
		}
	}
	return n
}

func (p *parser) multiplicative() *Node {
	n := p.unary()
	for p.err == nil {
		switch {
		case p.accept("*"):
			n = &Node{Op: OpMul, Args: []*Node{n, p.unary()}}
		case p.accept("/"):
			n = &Node{Op: OpDiv, Args: []*Node{n, p.unary()}}
		default:
			return n
		}
	}
	return n
}

func (p *parser) unary() *Node {
	if !p.enter() {
		return &Node{}
	}
	defer func() { p.depth-- }()
	p.space()
	if p.pos < len(p.s) {
		switch c := p.s[p.pos]; {
		case c == '-':
			p.pos++
			return &Node{Op: OpNeg, Args: []*Node{p.unary()}}
		case c == '+':
			p.pos++
			return &Node{Op: OpPlus, Args: []*Node{p.unary()}}
		case c == '!' && !strings.HasPrefix(p.s[p.pos:], "!="):
			p.pos++
			return &Node{Op: OpNot, Args: []*Node{p.unary()}}
		}
	}
	return p.power()
}

// power is right-associative and binds tighter than unary minus on its
// left operand: -2**2 = -(2**2).
func (p *parser) power() *Node {
	base := p.primary()
	if p.err != nil {
		return base
	}
	if p.accept("**") || p.accept("^") {
		return &Node{Op: OpPow, Args: []*Node{base, p.unary()}}
	}
	return base
}

func (p *parser) primary() *Node {
	p.space()
	if p.pos >= len(p.s) {
		return p.fail("unexpected end of expression")
	}
	c := p.s[p.pos]
	switch {
	case c == '(':
		p.pos++
		n := p.cond()
		if !p.accept(")") {
			return p.fail("expected ')'")
		}
		return n
	case c >= '0' && c <= '9' || c == '.':
		num, ok := units.ParseNumber(p.s[p.pos:], p.fam)
		if !ok {
			return p.fail("invalid number")
		}
		p.pos += num.N
		return &Node{Op: OpNum, Num: num.Value}
	case isIdentStart(c):
		start := p.pos
		for p.pos < len(p.s) && isIdentChar(p.s[p.pos]) {
			p.pos++
		}
		name := p.s[start:p.pos]
		p.space()
		if p.pos < len(p.s) && p.s[p.pos] == '(' {
			p.pos++
			call := &Node{Op: OpCall, Name: name}
			if p.accept(")") {
				return call
			}
			for {
				call.Args = append(call.Args, p.cond())
				if p.err != nil {
					return call
				}
				if p.accept(",") {
					continue
				}
				if p.accept(")") {
					return call
				}
				return p.fail("expected ',' or ')'")
			}
		}
		return &Node{Op: OpIdent, Name: name}
	}
	return p.fail(fmt.Sprintf("unexpected %q", string(c)))
}

func isIdentStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}
