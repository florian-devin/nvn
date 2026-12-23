package expr

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Definer is an Env that gives the definition of a name and the
// environment it is evaluated in.
type Definer interface {
	Definition(name string) (*Node, Env, bool)
}

// maxFold bounds the nodes that Fold visits: definitions that use a name
// several times grow exponentially when expanded.
const maxFold = 10000

// Fold returns n with every part that env can evaluate replaced by its
// value, and whether a name was replaced: k*number with k = 3 is
// 3*number. A name whose definition uses an undefined name is replaced by
// its definition, folded where it was written (env must be a Definer). A
// call of a user function is replaced by its body, so that two functions
// of the same name with other bodies differ, and a choice whose condition
// is known by the value chosen. The
// arguments of unknown functions, v(out), are kept as written, as they
// may name nets. n is not changed, and is returned as it is when the
// result is too large.
func Fold(n *Node, env Env) (*Node, bool) {
	f := folder{left: maxFold, active: map[*Node]bool{}}
	x, named := f.fold(n, env, 0)
	if f.left < 0 {
		return n, false
	}
	return x, named
}

type folder struct {
	left int
	// active are the definitions being expanded: a cycle hidden behind an
	// undefined name stops at the name.
	active map[*Node]bool
}

func (f *folder) fold(n *Node, env Env, depth int) (*Node, bool) {
	f.left--
	if depth > MaxDepth || f.left < 0 || n.Op == OpNum {
		return n, false
	}
	switch n.Op {
	case OpIdent:
		v, err := env.Param(n.Name)
		if err == nil && finite(v) {
			return &Node{Op: OpNum, Num: v}, true
		}
		var cyc *CycleError
		if d, ok := env.(Definer); ok && err != nil && !errors.As(err, &cyc) {
			if def, in, ok := d.Definition(n.Name); ok && !f.active[def] {
				f.active[def] = true
				x, _ := f.fold(def, in, depth+1)
				delete(f.active, def)
				return x, true
			}
		}
		return n, false
	case OpCall:
		fn, ok := env.Func(n.Name)
		if !ok && !IsBuiltin(n.Name) {
			return n, false
		}
		if ok {
			return f.call(n, fn, env, depth)
		}
	case OpOuter:
		if v, err := Eval(n, env); err == nil && finite(v) {
			return &Node{Op: OpNum, Num: v}, true
		}
		return n, false
	}
	args := make([]*Node, len(n.Args))
	named, known := false, true
	for i, a := range n.Args {
		x, r := f.fold(a, env, depth+1)
		args[i] = x
		named = named || r
		known = known && x.Op == OpNum
	}
	if (n.Op == OpCond || n.Op == OpCall && isChoice(n.Name)) && len(args) == 3 && args[0].Op == OpNum {
		if args[0].Num != 0 {
			return args[1], true
		}
		return args[2], true
	}
	m := &Node{Op: n.Op, Num: n.Num, Name: n.Name, Args: args}
	if known {
		if v, err := Eval(m, env); err == nil && finite(v) {
			return &Node{Op: OpNum, Num: v}, named
		}
	}
	if !named {
		return n, false
	}
	return m, true
}

// call folds the call n of the user function fn: its value, else its body
// with the arguments in place.
func (f *folder) call(n *Node, fn *Func, env Env, depth int) (*Node, bool) {
	if v, err := Eval(n, env); err == nil && finite(v) {
		return &Node{Op: OpNum, Num: v}, true
	}
	if len(n.Args) != len(fn.Args) || fn.Body == nil || f.active[fn.Body] {
		return n, false
	}
	args := make(map[string]*Node, len(n.Args))
	for i, a := range n.Args {
		x, _ := f.fold(a, env, depth+1)
		args[strings.ToLower(fn.Args[i])] = x
	}
	f.active[fn.Body] = true
	x, _ := f.fold(f.subst(fn.Body, args), env, depth+1)
	delete(f.active, fn.Body)
	return x, true
}

// subst returns n with the names in args replaced.
func (f *folder) subst(n *Node, args map[string]*Node) *Node {
	f.left--
	if n.Op == OpIdent {
		if x, ok := args[strings.ToLower(n.Name)]; ok {
			return x
		}
	}
	if len(n.Args) == 0 || f.left < 0 {
		return n
	}
	m := *n
	m.Args = make([]*Node, len(n.Args))
	for i, a := range n.Args {
		m.Args[i] = f.subst(a, args)
	}
	return &m
}

// Close reports whether two expressions are the same but for numbers
// that are equal within the relative tolerance rel.
func Close(a, b *Node, rel float64) bool {
	if a.Op != b.Op || len(a.Args) != len(b.Args) || !strings.EqualFold(a.Name, b.Name) ||
		math.Abs(a.Num-b.Num) > rel*math.Max(math.Abs(a.Num), math.Abs(b.Num)) {
		return false
	}
	for i := range a.Args {
		if !Close(a.Args[i], b.Args[i], rel) {
			return false
		}
	}
	return true
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// Factor splits an expression that cannot be evaluated into a number and
// the rest: 3*number is 3 × number, 2*a/b is 2 × a/b, 3*n + n is 4 × n.
// Two expressions with the same factor differ only by their numbers. The
// factor is a canonical text (names lower-cased, products and sums
// sorted) and "" for a number; 0*number keeps its factor. ok is false when the number is not finite.
func Factor(n *Node) (coef float64, factor string, ok bool) {
	t := factorOf(n, 0)
	if !finite(t.c) {
		return 0, "", false
	}
	return t.c, t.text(), true
}

// product is a number times powers of opaque texts.
type product struct {
	c   float64
	pow map[string]float64
}

func opaque(s string) product { return product{1, map[string]float64{s: 1}} }

func factorOf(n *Node, depth int) product {
	if depth > MaxDepth {
		return opaque(n.String())
	}
	arg := func(i int) product { return factorOf(n.Args[i], depth+1) }
	switch n.Op {
	case OpNum:
		return product{c: n.Num}
	case OpIdent:
		return opaque(strings.ToLower(n.Name))
	case OpPlus:
		return arg(0)
	case OpNeg:
		t := arg(0)
		t.c = -t.c
		return t
	case OpMul:
		return arg(0).times(arg(1), 1)
	case OpDiv:
		return arg(0).times(arg(1), -1)
	case OpPow:
		// Whole powers only: (a*b)**0.5 is not a**0.5 * b**0.5 for
		// negative values.
		a, b := arg(0), arg(1)
		if len(b.pow) == 0 && b.c == math.Trunc(b.c) && b.c != 0 {
			return product{c: 1}.times(a, b.c)
		}
	case OpAdd, OpSub:
		return sum(n, depth)
	}
	return opaque(n.String())
}

// times returns t × u**e.
func (t product) times(u product, e float64) product {
	r := product{c: t.c * math.Pow(u.c, e), pow: map[string]float64{}}
	for k, p := range t.pow {
		r.pow[k] = p
	}
	for k, p := range u.pow {
		if r.pow[k] += p * e; r.pow[k] == 0 {
			delete(r.pow, k)
		}
	}
	return r
}

// text writes the powers: a*b**2/c.
func (t product) text() string {
	keys := make([]string, 0, len(t.pow))
	for k := range t.pow {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var num, den strings.Builder
	for _, k := range keys {
		p := t.pow[k]
		if p > 0 {
			if num.Len() > 0 {
				num.WriteByte('*')
			}
			num.WriteString(k)
		} else {
			den.WriteByte('/')
			den.WriteString(k)
		}
		if a := math.Abs(p); a != 1 {
			s := "**" + strconv.FormatFloat(a, 'g', -1, 64)
			if p > 0 {
				num.WriteString(s)
			} else {
				den.WriteString(s)
			}
		}
	}
	if num.Len() == 0 && den.Len() > 0 {
		return "1" + den.String()
	}
	return num.String() + den.String()
}

// sum factors a chain of additions: terms with the same factor are added,
// and the smallest number of the others is taken out, so that 2*n + 4 is
// 2 × (2+n) and 4*n + 8 is 4 × (2+n).
func sum(n *Node, depth int) product {
	terms := map[string]product{}
	var add func(n *Node, sign float64, depth int)
	add = func(n *Node, sign float64, depth int) {
		if depth <= MaxDepth && (n.Op == OpAdd || n.Op == OpSub) {
			add(n.Args[0], sign, depth+1)
			if n.Op == OpSub {
				add(n.Args[1], -sign, depth+1)
			} else {
				add(n.Args[1], sign, depth+1)
			}
			return
		}
		t := factorOf(n, depth)
		k := t.text()
		t.c = terms[k].c + sign*t.c
		terms[k] = t
	}
	add(n, 1, depth)
	keys := make([]string, 0, len(terms))
	for k, t := range terms {
		if t.c != 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	switch len(keys) {
	case 0:
		return product{}
	case 1:
		return terms[keys[0]]
	}
	out := 0.0
	for _, k := range keys {
		if c := terms[k].c; k != "" && (out == 0 || math.Abs(c) < math.Abs(out)) {
			out = c
		}
	}
	var b strings.Builder
	b.WriteByte('(')
	for i, k := range keys {
		// 12 digits hide the rounding of the division.
		c := strconv.FormatFloat(terms[k].c/out, 'g', 12, 64)
		if i > 0 && c[0] != '-' {
			b.WriteByte('+')
		}
		switch {
		case k == "":
			b.WriteString(c)
		case c == "1":
			b.WriteString(k)
		case c == "-1":
			b.WriteString("-" + k)
		default:
			b.WriteString(c + "*" + k)
		}
	}
	b.WriteByte(')')
	return product{out, map[string]float64{b.String(): 1}}
}
