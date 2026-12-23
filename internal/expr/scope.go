package expr

import (
	"errors"
	"strings"
)

// Scope is a set of parameter definitions evaluated lazily and memoised,
// chained to an enclosing scope. It implements the resolution order of
// REQ-PAR-022: a scope is searched first, then its parent.
//
// A Scope is not safe for concurrent use.
type Scope struct {
	parent *Scope
	fold   bool
	defs   map[string]*entry
	funcs  map[string]*Func
	before map[*Node]*entry // values of OpBefore nodes
	// active counts the definitions being evaluated, for the chain limit.
	active *int
}

type entry struct {
	name  string
	node  *Node
	env   Env // where the definition is evaluated; nil = the scope itself
	state uint8
	val   float64
	err   error
	// override is set for a value given by the user of the scope: an
	// instance parameter, or -D.
	override bool
}

const (
	unevaluated uint8 = iota
	evaluating
	done
)

// NewScope returns a scope chained to parent (nil for the global scope).
// fold makes names case-insensitive (SPICE family).
func NewScope(parent *Scope, fold bool) *Scope {
	s := &Scope{parent: parent, fold: fold, defs: map[string]*entry{}}
	if parent != nil {
		s.active = parent.active
	} else {
		s.active = new(int)
	}
	return s
}

func (s *Scope) key(name string) string {
	if s.fold {
		return strings.ToLower(name)
	}
	return name
}

// Define adds or replaces a definition evaluated in this scope.
func (s *Scope) Define(name string, n *Node) {
	s.defs[s.key(name)] = &entry{name: name, node: n}
}

// DefineIn adds a definition evaluated in env instead of this scope:
// instance overrides are evaluated in the caller's scope.
func (s *Scope) DefineIn(name string, n *Node, env Env) {
	s.defs[s.key(name)] = &entry{name: name, node: n, env: env}
}

// DefineValue adds a definition with a known value.
func (s *Scope) DefineValue(name string, v float64) {
	s.defs[s.key(name)] = &entry{name: name, state: done, val: v}
}

// DefineFunc adds a user function.
func (s *Scope) DefineFunc(f *Func) {
	if s.funcs == nil {
		s.funcs = map[string]*Func{}
	}
	s.funcs[s.funcKey(f)] = f
}

// funcKey is the key of a function: its name as written when it is
// case-sensitive, marked so that it is not one of the others.
func (s *Scope) funcKey(f *Func) string {
	if f.Case {
		return "\x00" + f.Name
	}
	return s.key(f.Name)
}

// Override marks name as set by the user of the scope.
func (s *Scope) Override(name string) {
	if e := s.defs[s.key(name)]; e != nil {
		e.override = true
	}
}

// Overridden reports whether name was marked by Override.
func (s *Scope) Overridden(name string) bool {
	e := s.defs[s.key(name)]
	return e != nil && e.override
}

// Before returns the value of an OpBefore node, evaluated once.
func (s *Scope) Before(n *Node) (float64, error) {
	if s.Overridden(n.Name) {
		return s.Param(n.Name)
	}
	e := s.before[n]
	if e == nil {
		if s.before == nil {
			s.before = map[*Node]*entry{}
		}
		e = &entry{name: n.Name, node: n.Prev}
		s.before[n] = e
	}
	return s.value(e)
}

// Defines reports whether name is defined in this scope or a parent.
func (s *Scope) Defines(name string) bool {
	for c := s; c != nil; c = c.parent {
		if _, ok := c.defs[c.key(name)]; ok {
			return true
		}
	}
	return false
}

// Param implements Env.
func (s *Scope) Param(name string) (float64, error) {
	for c := s; c != nil; c = c.parent {
		e, ok := c.defs[c.key(name)]
		if ok {
			return c.value(e)
		}
	}
	return 0, &UndefinedError{Name: name}
}

// value evaluates a definition of the scope, once.
func (s *Scope) value(e *entry) (float64, error) {
	switch e.state {
	case done:
		return e.val, e.err
	case evaluating:
		return 0, &CycleError{Name: e.name}
	}
	if *s.active >= MaxChainDepth {
		return 0, ErrLimit
	}
	e.state = evaluating
	*s.active++
	var env Env = s
	if e.env != nil {
		env = e.env
	}
	e.val, e.err = Eval(e.node, env)
	*s.active--
	var cyc *CycleError
	if errors.As(e.err, &cyc) {
		// Report the cycle on every member, not as undefined.
		e.err = &CycleError{Name: e.name}
	}
	e.state = done
	return e.val, e.err
}

// Outer returns the value of name in the enclosing scopes only (OpOuter).
func (s *Scope) Outer(name string) (float64, error) {
	if s.parent == nil {
		return 0, &UndefinedError{Name: name}
	}
	return s.parent.Param(name)
}

// Definition implements Definer.
func (s *Scope) Definition(name string) (*Node, Env, bool) {
	for c := s; c != nil; c = c.parent {
		if e, ok := c.defs[c.key(name)]; ok {
			if e.env != nil {
				return e.node, e.env, e.node != nil
			}
			return e.node, c, e.node != nil
		}
	}
	return nil, nil, false
}

// Func implements Env.
func (s *Scope) Func(name string) (*Func, bool) {
	for c := s; c != nil; c = c.parent {
		if f, ok := c.funcs["\x00"+name]; ok {
			return f, true
		}
		if f, ok := c.funcs[c.key(name)]; ok {
			return f, true
		}
	}
	return nil, false
}
