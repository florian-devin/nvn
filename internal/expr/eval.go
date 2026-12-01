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
}

// Env resolves names during evaluation.
type Env interface {
	// Param returns the value of a parameter, an *UndefinedError when it is
	// not defined, or another error when its definition cannot be evaluated.
	Param(name string) (float64, error)
	// Func returns a user function.
	Func(name string) (*Func, bool)
}

// Eval evaluates n in env.
func Eval(n *Node, env Env) (float64, error) {
	e := evaluator{env: env}
	return e.eval(n, 0)
}

type evaluator struct {
	env Env
}

// argEnv binds user function arguments on top of an environment.
type argEnv struct {
	Env
	names []string
	vals  []float64
}

func (a argEnv) Param(name string) (float64, error) {
	for i, n := range a.names {
		if strings.EqualFold(n, name) {
			return a.vals[i], nil
		}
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
	"sgn":   one(sign),
	"sign":  one(sign),
	"sin":   one(math.Sin),
	"cos":   one(math.Cos),
	"tan":   one(math.Tan),
	"asin":  one(math.Asin),
	"acos":  one(math.Acos),
	"atan":  one(math.Atan),
	"sinh":  one(math.Sinh),
	"cosh":  one(math.Cosh),
	"tanh":  one(math.Tanh),
	"pow":   {2, 2, func(a []float64) float64 { return math.Pow(a[0], a[1]) }},
	"pwr":   {2, 2, func(a []float64) float64 { return sign(a[0]) * math.Pow(math.Abs(a[0]), a[1]) }},
	"atan2": {2, 2, func(a []float64) float64 { return math.Atan2(a[0], a[1]) }},
	"min": {1, -1, func(a []float64) float64 {
		m := a[0]
		for _, v := range a[1:] {
			m = math.Min(m, v)
		}
		return m
	}},
	"max": {1, -1, func(a []float64) float64 {
		m := a[0]
		for _, v := range a[1:] {
			m = math.Max(m, v)
		}
		return m
	}},
	"agauss":  nominal,
	"gauss":   nominal,
	"aunif":   nominal,
	"unif":    nominal,
	"lognorm": nominal,
}

// IsBuiltin reports whether name is a built-in function (case-insensitive).
func IsBuiltin(name string) bool {
	_, ok := builtins[strings.ToLower(name)]
	return ok
}

func (e evaluator) call(n *Node, depth int) (float64, error) {
	args := make([]float64, len(n.Args))
	for i, a := range n.Args {
		v, err := e.eval(a, depth+1)
		if err != nil {
			return 0, err
		}
		args[i] = v
	}
	if f, ok := e.env.Func(n.Name); ok {
		if len(args) != len(f.Args) {
			return 0, fmt.Errorf("function %s takes %d arguments, got %d", f.Name, len(f.Args), len(args))
		}
		sub := evaluator{env: argEnv{Env: e.env, names: f.Args, vals: args}}
		return sub.eval(f.Body, depth+1)
	}
	b, ok := builtins[strings.ToLower(n.Name)]
	if !ok {
		return 0, &UndefinedError{Name: n.Name, Function: true}
	}
	if len(args) < b.min || b.max >= 0 && len(args) > b.max {
		return 0, fmt.Errorf("function %s: wrong number of arguments (%d)", n.Name, len(args))
	}
	return b.fn(args), nil
}

// IsUndefined reports whether err is (or wraps) an *UndefinedError.
func IsUndefined(err error) bool {
	var u *UndefinedError
	return errors.As(err, &u)
}
