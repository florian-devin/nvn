package query

import (
	"fmt"
	"sort"
	"strings"
)

// Type is the type of a field.
type Type int

// Field types.
const (
	Text   Type = iota // glob, equality, regular expression
	Number             // numeric comparison and ranges
	Bool               // true/false/yes/no
	Enum               // one of Values (aliases allowed), glob allowed
	List               // a list of texts (e.g. changed parameters)
)

func (t Type) String() string {
	return [...]string{"text", "numeric", "boolean", "enum", "text list"}[t]
}

// Side selects the side of a sided field.
type Side int

// Sides: Either matches when any side matches.
const (
	Either Side = iota
	SideA
	SideB
)

// Field describes a field of a view.
type Field struct {
	Name string
	Type Type
	// Values are the allowed values of an enum; Aliases map other
	// spellings to them; Expand maps a value to several (type:mos).
	Values  []string
	Aliases map[string]string
	Expand  map[string][]string
	// Sided fields accept the a. and b. prefixes.
	Sided bool
	// Arg is set for fields written field.<arg> (pin.g, delta.w); the
	// argument is required.
	Arg bool
	// ArgValues, when set, are the allowed arguments (c.a, c.b).
	ArgValues []string
	// Pair marks the pair field: two values, each matching a different
	// value of the row (pair:X,Y); the binder must be a PairBinder.
	Pair bool
	// Doc is a one-line description for completion.
	Doc string
}

// Schema is the set of fields of a view.
type Schema struct {
	Name   string
	Fields []*Field
	// FieldAliases map other names to fields (kind → type).
	FieldAliases map[string]string
	// Params, when set, are the parameter names that may be used as
	// numeric fields, bare (w) or as param.<name>.
	Params map[string]bool
	// ParamSided makes parameter fields accept a. and b.
	ParamSided bool
	// AnyParam accepts any name that is not close to a field name as a
	// parameter (scope filters checked before the netlists are read).
	AnyParam bool

	byName map[string]*Field
}

// ParamField is the pseudo-field of parameter values.
const ParamField = "param"

// field returns the field of that name, the one written name.<arg> when
// arg is set.
func (s *Schema) field(name string, arg bool) *Field {
	if s.byName == nil {
		s.byName = map[string]*Field{}
		for _, f := range s.Fields {
			k := f.Name
			if f.Arg {
				k += "."
			}
			s.byName[k] = f
		}
	}
	if a, ok := s.FieldAliases[name]; ok {
		name = a
	}
	if arg {
		name += "."
	}
	return s.byName[name]
}

// Ref is a resolved field reference.
type Ref struct {
	Field *Field
	Side  Side
	Arg   string // pin role, parameter name
}

// Resolve resolves a field as written: optional side prefix, field name,
// optional argument. Bare parameter names resolve to the param field.
func (s *Schema) Resolve(name string) (Ref, *Error) {
	lname := strings.ToLower(name)
	r := Ref{}
	rest := lname
	if strings.HasPrefix(rest, "a.") || strings.HasPrefix(rest, "b.") {
		if rest[0] == 'a' {
			r.Side = SideA
		} else {
			r.Side = SideB
		}
		rest = rest[2:]
	}
	head, arg, hasArg := strings.Cut(rest, ".")
	if f := s.field(head, hasArg); f != nil {
		if r.Side != Either && !f.Sided {
			return r, &Error{Message: fmt.Sprintf("`%s` cannot be restricted to one side.", head)}
		}
		if f.ArgValues != nil && !contains(f.ArgValues, arg) {
			return r, &Error{Message: fmt.Sprintf("`%s.%s`: expected %s.", head, arg, strings.Join(prefixed(head, f.ArgValues), " or "))}
		}
		r.Field, r.Arg = f, arg
		return r, nil
	}
	if !hasArg && s.field(head, true) != nil {
		return r, &Error{Message: fmt.Sprintf("`%s` needs an argument: %s.<name>.", head, head)}
	}
	if head == ParamField && hasArg {
		if f := s.param(arg); f != nil {
			r.Field, r.Arg = f, arg
			return r, nil
		}
	}
	if f := s.param(rest); f != nil && (!hasArg || s.field(head, false) == nil) {
		r.Field, r.Arg = f, rest
		return r, nil
	}
	if !hasArg {
		if f := s.param(head); f != nil {
			r.Field, r.Arg = f, head
			return r, nil
		}
	}
	e := &Error{Message: fmt.Sprintf("Unknown field `%s`.", name)}
	if sug := s.suggest(rest); sug != "" {
		e.Message += fmt.Sprintf(" Did you mean `%s`?", sug)
		e.Suggestion = sug
	}
	return r, e
}

var paramField = &Field{Name: ParamField, Type: Number, Sided: true, Arg: true}

func (s *Schema) param(name string) *Field {
	if s.AnyParam && name != "" && !strings.Contains(name, ".") && s.suggest(name) == "" {
		return paramField
	}
	if s.Params == nil {
		return nil
	}
	if s.Params[name] {
		return paramField
	}
	return nil
}

// FieldNames lists the field names, sorted, for completion.
func (s *Schema) FieldNames() []string {
	var out []string
	for _, f := range s.Fields {
		n := f.Name
		if f.Arg {
			n += "."
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (s *Schema) suggest(name string) string {
	best, bestD := "", 3
	try := func(c string) {
		if d := distance(name, c); d < bestD || d == bestD && c < best {
			best, bestD = c, d
		}
	}
	for _, f := range s.Fields {
		try(f.Name)
	}
	for a := range s.FieldAliases {
		try(a)
	}
	for p := range s.Params {
		try(p)
	}
	if bestD > len(name)/2+1 {
		return ""
	}
	return best
}

// distance is the Levenshtein distance.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			c := 1
			if a[i-1] == b[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func prefixed(head string, args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = head + "." + a
	}
	return out
}
