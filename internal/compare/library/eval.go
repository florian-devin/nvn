package library

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse"
)

// value is a parameter value of a section: as written, and evaluated in
// the section's scope when it can be (REQ-CMP-083).
type value struct {
	Name string
	V    ir.Value
	Loc  ir.Loc
}

// model is a model card of a section, its parameters evaluated in the
// section's scope.
type model struct {
	m    *ir.Model
	name string
	key  string
	// family is the key of the bin family, "" for a model that is not a
	// bin; bin is the bin number.
	family     string
	familyName string
	bin        int
	// params are the card parameters by normalised name, sorted, the
	// last definition of a name kept; structural fields (type, level,
	// version) are left out.
	params              []value
	typ, level, version *ir.Value
	src                 string
}

// section is one section of a side, read and evaluated.
type section struct {
	s     *parse.Section
	name  string
	key   string
	order int
	// params are the global parameters of the section by key: the last
	// definition of each name, evaluated with the overrides.
	params map[string]value
	models map[string]*model
	// families are the bins of each family key, in name order.
	families map[string][]*model
	scalm    float64
	spectre  bool
}

// structural are the card fields compared before the parameters.
var structural = map[string]bool{"type": true, "level": true, "version": true}

// newScope builds the evaluation scope of a section: its global
// parameters (the last definition of a name wins, whatever the order),
// then the Parameters boxes (prelude files) and the -D overrides, which
// replace section parameters of the same name.
func newScope(nl *ir.Netlist) *expr.Scope {
	sc := expr.NewScope(nil, true)
	for i := range nl.Funcs {
		if f := nl.Funcs[i].Func; f != nil {
			sc.DefineFunc(f)
		}
	}
	define := func(p ir.ParamDef) {
		switch {
		case p.Default.IsNum:
			sc.DefineValue(p.Name, p.Default.Num)
		case p.Default.Expr != nil:
			sc.Define(p.Name, p.Default.Expr)
		}
	}
	for _, p := range nl.Params {
		if !prelude(nl, p.Loc) {
			define(p)
		}
	}
	for _, p := range nl.Params {
		if prelude(nl, p.Loc) {
			define(p)
		}
	}
	keys := make([]string, 0, len(nl.Options))
	for k := range nl.Options {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if name, ok := strings.CutPrefix(k, "define."); ok {
			define(ir.ParamDef{Name: name, Default: nl.Options[k]})
		}
	}
	return sc
}

// prelude reports whether a location is in a prelude file (the
// Parameters boxes).
func prelude(nl *ir.Netlist, l ir.Loc) bool {
	if l.File < 0 || int(l.File) >= len(nl.Files) {
		return false
	}
	return nl.Files[l.File].Resolution == ir.ResolutionPrelude
}

// eval evaluates a value in a scope; a value that cannot be evaluated is
// kept as written (its expression is then compared as text).
func eval(v ir.Value, sc *expr.Scope) ir.Value {
	if v.IsNum || v.Expr == nil {
		return v
	}
	x, err := expr.Eval(v.Expr, sc)
	if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
		return v
	}
	v.Num, v.IsNum = x, true
	return v
}

// readSection evaluates a section of a side.
func readSection(lib *parse.Library, s *parse.Section, order int, fold bool) *section {
	nl := s.Netlist
	out := &section{s: s, name: s.Name, key: nameKey(s.Name, fold), order: order,
		params: map[string]value{}, models: map[string]*model{}, families: map[string][]*model{}}
	for _, f := range s.Files {
		if lib.Files[f].Dialect == ir.Spectre {
			out.spectre = true
		}
	}
	sc := newScope(nl)
	for _, p := range nl.Params {
		if prelude(nl, p.Loc) {
			continue
		}
		v := p.Default
		if x, err := sc.Param(p.Name); err == nil {
			// The value the section sees: its last definition, or the
			// override.
			v.Num, v.IsNum = x, true
		}
		out.params[ir.Key(p.Name)] = value{Name: p.Name, V: v, Loc: p.Loc}
	}
	if v, ok := nl.Options["scalm"]; ok {
		if e := eval(v, sc); e.IsNum && e.Num > 0 {
			out.scalm = e.Num
		}
	}
	keys := make([]string, 0, len(nl.Models))
	for k := range nl.Models {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m := nl.Models[k]
		md := &model{m: m, name: m.Name, key: nameKey(m.Name, fold),
			src: srcText(nl, m.Loc)}
		if m.BinOf != "" {
			md.family = nameKey(m.BinOf, fold)
			md.familyName = m.BinOf
			md.bin, _ = strconv.Atoi(m.Name[len(m.BinOf)+1:])
		}
		byName := map[string]int{}
		for _, p := range m.Params {
			n := p.Name
			if fold {
				n = strings.ToLower(n)
			}
			ev := eval(p.Value, sc)
			if structural[strings.ToLower(n)] {
				x := ev
				switch strings.ToLower(n) {
				case "type":
					md.typ = &x
				case "level":
					md.level = &x
				case "version":
					md.version = &x
				}
				continue
			}
			if i, ok := byName[n]; ok {
				md.params[i] = value{Name: n, V: ev, Loc: p.Loc}
				continue
			}
			byName[n] = len(md.params)
			md.params = append(md.params, value{Name: n, V: ev, Loc: p.Loc})
		}
		sort.Slice(md.params, func(i, j int) bool { return md.params[i].Name < md.params[j].Name })
		out.models[md.key] = md
		if md.family != "" {
			out.families[md.family] = append(out.families[md.family], md)
		}
	}
	return out
}

// nameKey is the identity key of a name under the name-case rule.
func nameKey(name string, fold bool) string {
	if fold {
		return strings.ToLower(name)
	}
	return name
}

// srcText writes path:line of a location.
func srcText(nl *ir.Netlist, l ir.Loc) string {
	if p := nl.FilePath(l.File); p != "" {
		return p + ":" + strconv.Itoa(int(l.Line))
	}
	return ""
}

// param returns the value of a card parameter.
func (m *model) param(name string) (value, bool) {
	i := sort.Search(len(m.params), func(i int) bool { return m.params[i].Name >= name })
	if i < len(m.params) && m.params[i].Name == name {
		return m.params[i], true
	}
	return value{}, false
}
