package expr

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// UndefinedError reports a name that no scope defines (EXPR-W-UNDEFINED).
type UndefinedError struct {
	Name     string
	Function bool
}

func (e *UndefinedError) Error() string {
	if e.Function {
		return fmt.Sprintf("undefined function %s", e.Name)
	}
	return fmt.Sprintf("undefined parameter %s", e.Name)
}

// CycleError reports parameters that reference each other (EXPR-E-CYCLE).
type CycleError struct{ Name string }

func (e *CycleError) Error() string {
	return fmt.Sprintf("parameter %s references itself through a cycle", e.Name)
}

// Func is a user function (.func name(args) = body).
type Func struct {
	Name string
	Args []string
	Body *Node
	// Case is set for a function written in Spectre: its name and its
	// arguments are case-sensitive.
	Case bool
}

// arg returns the index of the argument called name, -1 when there is
// none.
func (f *Func) arg(name string) int {
	for i, a := range f.Args {
		if a == name || !f.Case && strings.EqualFold(a, name) {
			return i
		}
	}
	return -1
}

// Same reports whether two functions have the same definition.
func (f *Func) Same(g *Func) bool {
	if f.Case != g.Case || len(f.Args) != len(g.Args) || f.Body.Text() != g.Body.Text() {
		return false
	}
	for i := range f.Args {
		if f.Args[i] != g.Args[i] {
			return false
		}
	}
	return true
}

// Env resolves names during evaluation.
type Env interface {
	// Param returns the value of a parameter, an *UndefinedError when it is
	// not defined, or another error when its definition cannot be evaluated.
	Param(name string) (float64, error)
	// Func returns a user function.
	Func(name string) (*Func, bool)
}

// ErrNotFinite is the error of an expression without a finite value: 1/0,
// sqrt(-1), atanh(1).
var ErrNotFinite = errors.New("the result is not a finite number")

// Eval evaluates n in env.
func Eval(n *Node, env Env) (float64, error) {
	e := evaluator{env: env}
	v, err := e.eval(n, 0)
	if err == nil && !finite(v) {
		return 0, ErrNotFinite
	}
	return v, err
}

type evaluator struct {
	env Env
}

// outerEnv is an Env that knows the scope around it (OpOuter).
type outerEnv interface {
	Outer(name string) (float64, error)
	// Overridden reports whether the user of the scope sets name itself
	// (OpBefore).
	Overridden(name string) bool
}

// argEnv binds user function arguments on top of an environment.
type argEnv struct {
	Env
	fn   *Func
	vals []float64
}

func (a argEnv) Param(name string) (float64, error) {
	if i := a.fn.arg(name); i >= 0 {
		return a.vals[i], nil
	}
	return a.Env.Param(name)
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func (e evaluator) eval(n *Node, depth int) (float64, error) {
	if depth > MaxDepth {
		return 0, ErrLimit
	}
	switch n.Op {
	case OpNum:
		return n.Num, nil
	case OpIdent:
		return e.env.Param(n.Name)
	case OpOuter:
		if o, ok := e.env.(outerEnv); ok {
			return o.Outer(n.Name)
		}
		return 0, &UndefinedError{Name: n.Name}
	case OpBefore:
		if o, ok := e.env.(outerEnv); ok && o.Overridden(n.Name) {
			return e.env.Param(n.Name)
		}
		return e.eval(n.Args[0], depth+1)
	case OpCall:
		return e.call(n, depth)
	case OpCond:
		c, err := e.eval(n.Args[0], depth+1)
		if err != nil {
			return 0, err
		}
		if c != 0 {
			return e.eval(n.Args[1], depth+1)
		}
		return e.eval(n.Args[2], depth+1)
	case OpAnd, OpOr:
		a, err := e.eval(n.Args[0], depth+1)
		if err != nil {
			return 0, err
		}
		if n.Op == OpAnd && a == 0 {
			return 0, nil
		}
		if n.Op == OpOr && a != 0 {
			return 1, nil
		}
		b, err := e.eval(n.Args[1], depth+1)
		return b2f(b != 0), err
	}
	a, err := e.eval(n.Args[0], depth+1)
	if err != nil {
		return 0, err
	}
	switch n.Op {
	case OpNeg:
		return -a, nil
	case OpPlus:
		return a, nil
	case OpNot:
		return b2f(a == 0), nil
	}
	b, err := e.eval(n.Args[1], depth+1)
	if err != nil {
		return 0, err
	}
	switch n.Op {
	case OpPow:
		return math.Pow(a, b), nil
	case OpMul:
		return a * b, nil
	case OpDiv:
		return a / b, nil
	case OpAdd:
		return a + b, nil
	case OpSub:
		return a - b, nil
	case OpLT:
		return b2f(a < b), nil
	case OpLE:
		return b2f(a <= b), nil
	case OpGT:
		return b2f(a > b), nil
	case OpGE:
		return b2f(a >= b), nil
	case OpEQ:
		return b2f(a == b), nil
	case OpNE:
		return b2f(a != b), nil
	}
	return 0, fmt.Errorf("unknown operator %d", n.Op)
}

type builtin struct {
	min, max int // argument count; max < 0 = any
	fn       func(a []float64) float64
}

func one(f func(float64) float64) builtin {
	return builtin{1, 1, func(a []float64) float64 { return f(a[0]) }}
}

func sign(x float64) float64 {
	switch {
	case x > 0:
		return 1
	case x < 0:
		return -1
	}
	return 0
}

// nominal returns the nominal value of a statistical function: its first
// argument.
var nominal = builtin{1, -1, func(a []float64) float64 { return a[0] }}

func least(a []float64) float64 {
	m := a[0]
	for _, v := range a[1:] {
		m = math.Min(m, v)
	}
	return m
}

func greatest(a []float64) float64 {
	m := a[0]
	for _, v := range a[1:] {
		m = math.Max(m, v)
	}
	return m
}

// limit is limit(x,min,max), the middle one of the three values, or the
// statistical limit(nominal,variation) of HSPICE and ngspice.
func limit(a []float64) float64 {
	if len(a) == 2 {
		return a[0]
	}
	return math.Max(math.Min(a[0], a[1]), math.Min(math.Max(a[0], a[1]), a[2]))
}

// table is table(x,x1,y1,x2,y2,…): linear interpolation, constant before
// the first and after the last point. It is not a number when a point is
// incomplete or the abscissas decrease.
func table(a []float64) float64 {
	x, pts := a[0], a[1:]
	if len(pts)%2 != 0 {
		return math.NaN()
	}
	for i := 2; i < len(pts); i += 2 {
		if pts[i] < pts[i-2] {
			return math.NaN()
		}
	}
	if x <= pts[0] {
		return pts[1]
	}
	for i := 2; i < len(pts); i += 2 {
		if x <= pts[i] {
			x0, y0, x1, y1 := pts[i-2], pts[i-1], pts[i], pts[i+1]
			if x == x1 {
				return y1
			}
			return y0 + (y1-y0)*(x-x0)/(x1-x0)
		}
	}
	return pts[len(pts)-1]
}

// isChoice reports whether name is a function form of cond ? a : b: only
// the argument chosen is evaluated.
func isChoice(name string) bool {
	switch strings.ToLower(name) {
	case "if", "valif", "ternary_fcn":
		return true
	}
	return false
}

var builtins = map[string]builtin{
	"abs":   one(math.Abs),
	"sqrt":  one(math.Sqrt),
	"exp":   one(math.Exp),
	"log":   one(math.Log),
	"ln":    one(math.Log),
	"log10": one(math.Log10),
	"int":   one(math.Trunc),
	"floor": one(math.Floor),
	"ceil":  one(math.Ceil),
	"round": one(math.Round),
	"nint":  one(math.RoundToEven),
	"trunc": one(math.Trunc),
	"sgn":   one(sign),
	// sign(x,y) is |x| with the sign of y (HSPICE).
	"sign": {1, 2, func(a []float64) float64 {
		if len(a) == 1 {
			return sign(a[0])
		}
		return math.Abs(a[0]) * sign(a[1])
	}},
	"db":      one(func(x float64) float64 { return sign(x) * 20 * math.Log10(math.Abs(x)) }),
	"stp":     one(func(x float64) float64 { return b2f(x > 0) }),
	"uramp":   one(func(x float64) float64 { return math.Max(x, 0) }),
	"asinh":   one(math.Asinh),
	"acosh":   one(math.Acosh),
	"atanh":   one(math.Atanh),
	"arctan":  one(math.Atan),
	"hypot":   {2, 2, func(a []float64) float64 { return math.Hypot(a[0], a[1]) }},
	"fmod":    {2, 2, func(a []float64) float64 { return math.Mod(a[0], a[1]) }},
	"pwrs":    {2, 2, func(a []float64) float64 { return sign(a[0]) * math.Pow(math.Abs(a[0]), a[1]) }},
	"limit":   {2, 3, limit},
	"table":   {3, -1, table},
	"sin":     one(math.Sin),
	"cos":     one(math.Cos),
	"tan":     one(math.Tan),
	"asin":    one(math.Asin),
	"acos":    one(math.Acos),
	"atan":    one(math.Atan),
	"sinh":    one(math.Sinh),
	"cosh":    one(math.Cosh),
	"tanh":    one(math.Tanh),
	"pow":     {2, 2, func(a []float64) float64 { return math.Pow(a[0], a[1]) }},
	"pwr":     {2, 2, func(a []float64) float64 { return sign(a[0]) * math.Pow(math.Abs(a[0]), a[1]) }},
	"atan2":   {2, 2, func(a []float64) float64 { return math.Atan2(a[0], a[1]) }},
	"min":     {1, -1, least},
	"max":     {1, -1, greatest},
	"dmin":    {1, -1, least},
	"dmax":    {1, -1, greatest},
	"agauss":  nominal,
	"gauss":   nominal,
	"aunif":   nominal,
	"unif":    nominal,
	"lognorm": nominal,
}

// IsBuiltin reports whether name is a built-in function (case-insensitive).
func IsBuiltin(name string) bool {
	_, ok := builtins[strings.ToLower(name)]
	return ok || isChoice(name)
}

func (e evaluator) call(n *Node, depth int) (float64, error) {
	f, user := e.env.Func(n.Name)
	if !user && isChoice(n.Name) {
		if len(n.Args) != 3 {
			return 0, fmt.Errorf("function %s: wrong number of arguments (%d)", n.Name, len(n.Args))
		}
		return e.eval(&Node{Op: OpCond, Args: n.Args}, depth)
	}
	args := make([]float64, len(n.Args))
	for i, a := range n.Args {
		v, err := e.eval(a, depth+1)
		if err != nil {
			return 0, err
		}
		args[i] = v
	}
	if user {
		if len(args) != len(f.Args) {
			return 0, fmt.Errorf("function %s takes %d arguments, got %d", f.Name, len(f.Args), len(args))
		}
		// The body sees its own arguments, not those of a calling function.
		env := e.env
		if a, ok := env.(argEnv); ok {
			env = a.Env
		}
		sub := evaluator{env: argEnv{Env: env, fn: f, vals: args}}
		return sub.eval(f.Body, depth+1)
	}
	b, ok := builtins[strings.ToLower(n.Name)]
	if !ok {
		return 0, &UndefinedError{Name: n.Name, Function: true}
	}
	if len(args) < b.min || b.max >= 0 && len(args) > b.max {
		return 0, fmt.Errorf("function %s: wrong number of arguments (%d)", n.Name, len(args))
	}
	v := b.fn(args)
	if math.IsNaN(v) && strings.EqualFold(n.Name, "table") {
		return 0, fmt.Errorf("function %s: the points are not x1,y1,x2,y2,… in increasing order", n.Name)
	}
	return v, nil
}

// IsUndefined reports whether err is (or wraps) an *UndefinedError.
func IsUndefined(err error) bool {
	var u *UndefinedError
	return errors.As(err, &u)
}
