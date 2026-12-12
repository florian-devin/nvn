package library

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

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

// card is what a model card gives whatever the section reading it: its
// parameters by normalised name, sorted, the last definition of a name
// kept, and structural fields (type, level, version) apart. Values that
// do not depend on parameters are evaluated once; dep lists the others.
// Sections reaching the same card share it (REQ-CMP-089).
type card struct {
	params              []value
	dep                 []int32
	typ, level, version *ir.Value
	depStructural       bool
}

// cards are the cards of a side by the parameters they were read with:
// sections reaching one statement share its parameter list.
type cards struct {
	mu sync.Mutex
	m  map[*ir.Param]*card
}

func constant(v ir.Value) (ir.Value, bool) {
	if v.IsNum || v.Expr == nil {
		return v, true
	}
	x, err := expr.Eval(v.Expr, emptyEnv{})
	if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
		return v, false
	}
	v.Num, v.IsNum = x, true
	return v, true
}

// emptyEnv defines no name and no function.
type emptyEnv struct{}

func (emptyEnv) Param(name string) (float64, error) { return 0, &expr.UndefinedError{Name: name} }
func (emptyEnv) Func(string) (*expr.Func, bool)     { return nil, false }

// get returns the card of a model, built on first use.
func (cs *cards) get(m *ir.Model, fold bool) *card {
	var key *ir.Param
	if len(m.Params) > 0 {
		key = &m.Params[0]
		cs.mu.Lock()
		c := cs.m[key]
		cs.mu.Unlock()
		if c != nil {
			return c
		}
	}
	c := &card{}
	byName := map[string]int{}
	for _, p := range m.Params {
		n := p.Name
		if fold {
			n = strings.ToLower(n)
		}
		v, ok := constant(p.Value)
		if structural[strings.ToLower(n)] {
			x := v
			c.depStructural = c.depStructural || !ok
			switch strings.ToLower(n) {
			case "type":
				c.typ = &x
			case "level":
				c.level = &x
			case "version":
				c.version = &x
			}
			continue
		}
		if i, ok := byName[n]; ok {
			c.params[i] = value{Name: n, V: v, Loc: p.Loc}
			continue
		}
		byName[n] = len(c.params)
		c.params = append(c.params, value{Name: n, V: v, Loc: p.Loc})
	}
	sort.Slice(c.params, func(i, j int) bool { return c.params[i].Name < c.params[j].Name })
	for i, p := range c.params {
		if p.V.Expr != nil && !p.V.IsNum {
			c.dep = append(c.dep, int32(i))
		}
	}
	if key != nil {
		cs.mu.Lock()
		if prev := cs.m[key]; prev != nil {
			c = prev
		} else {
			cs.m[key] = c
		}
		cs.mu.Unlock()
	}
	return c
}

// model is a model card read by a section: the shared card, and the
// values of its parameters that depend on the section.
type model struct {
	m    *ir.Model
	name string
	key  string
	// family is the key of the bin family, "" for a model that is not a
	// bin; bin is the bin number.
	family     string
	familyName string
	bin        int
	card       *card
	// vals are the values of card.dep in the section; NaN when a value
	// cannot be evaluated (it is then compared as written).
	vals                []float64
	typ, level, version *ir.Value
	src                 string
}

// at returns parameter i of the card as the section sees it.
func (m *model) at(i int) value {
	v := m.card.params[i]
	if len(m.vals) > 0 {
		if k := sort.Search(len(m.card.dep), func(k int) bool { return int(m.card.dep[k]) >= i }); k < len(m.card.dep) && int(m.card.dep[k]) == i {
			if x := m.vals[k]; !math.IsNaN(x) {
				v.V.Num, v.V.IsNum = x, true
			}
		}
	}
	return v
}

// values returns the card parameters as the section sees them, in name
// order (a new slice: it is not kept).
func (m *model) values() []value {
	out := make([]value, len(m.card.params))
	for i := range out {
		out[i] = m.at(i)
	}
	return out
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
func newScope(nl *ir.Netlist, fold bool) *expr.Scope {
	sc := expr.NewScope(nil, fold)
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
func readSection(lib *parse.Library, s *parse.Section, order int, fold bool, cs *cards) *section {
	nl := s.Netlist
	out := &section{s: s, name: s.Name, key: nameKey(s.Name, fold), order: order,
		params: map[string]value{}, models: map[string]*model{}, families: map[string][]*model{}}
	spice := false
	for _, f := range s.Files {
		if lib.Files[f].Dialect == ir.Spectre {
			out.spectre = true
		}
		spice = spice || lib.Files[f].Dialect.SpiceFamily()
	}
	// Names are resolved as the simulator does: case is kept when every
	// file of the section is Spectre.
	sc := newScope(nl, spice || len(s.Files) == 0)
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
		out.params[nameKey(p.Name, fold)] = value{Name: p.Name, V: v, Loc: p.Loc}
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
		md := &model{m: m, name: m.Name, key: nameKey(m.Name, fold), src: srcText(nl, m.Loc)}
		if m.BinOf != "" {
			md.family = nameKey(m.BinOf, fold)
			md.familyName = m.BinOf
			md.bin, _ = strconv.Atoi(m.Name[len(m.BinOf)+1:])
		}
		c := cs.get(m, fold)
		md.card = c
		md.typ, md.level, md.version = c.typ, c.level, c.version
		if c.depStructural {
			for _, f := range []**ir.Value{&md.typ, &md.level, &md.version} {
				if *f != nil {
					x := eval(**f, sc)
					*f = &x
				}
			}
		}
		if len(c.dep) > 0 {
			md.vals = make([]float64, len(c.dep))
			for k, i := range c.dep {
				md.vals[k] = math.NaN()
				if e := eval(c.params[i].V, sc); e.IsNum {
					md.vals[k] = e.Num
				}
			}
		}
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
	ps := m.card.params
	i := sort.Search(len(ps), func(i int) bool { return ps[i].Name >= name })
	if i < len(ps) && ps[i].Name == name {
		return m.at(i), true
	}
	return value{}, false
}
