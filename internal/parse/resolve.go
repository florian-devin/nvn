package parse

import (
	"errors"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/parse/spectre"
	"github.com/florian-devin/nvn/internal/parse/spice"
	"github.com/florian-devin/nvn/internal/units"
)

// shardSize is the number of elements per resolution task; fixed so that
// results do not depend on the number of workers (REQ-GEN-038).
const shardSize = 4096

// errDeferred marks a name that is a subcircuit parameter: its value is
// only known per instance, at elaboration.
var errDeferred = errors.New("deferred")

type elemRef struct {
	s *ir.Subckt
	i int
}

// resolve runs once every file is merged: global parameters, then, in
// parallel over fixed shards of elements, R/C/L value-or-model decisions
// (REQ-PAR-031), expression evaluation (REQ-PAR-023), device kinds
// (REQ-PAR-032, -033, -036) and instance checks.
func (a *assembler) resolve() {
	for _, d := range a.o.Defines {
		_, _ = a.global.Param(d.Name) // evaluate now: the scope is then read-only
	}
	// Global parameters, sequentially: evaluation memoises, after which the
	// global scope is only read.
	// The scope holds the last definition of each name: only that one
	// takes its value, so that an overridden definition keeps its own
	// (REQ-PAR-062).
	last := make(map[string]int, len(a.nl.Params))
	for i, p := range a.nl.Params {
		last[ir.Key(p.Name)] = i
	}
	for i := range a.nl.Params {
		p := &a.nl.Params[i]
		v, err := a.global.Param(p.Name)
		if a.defined[ir.Key(p.Name)] {
			continue
		}
		if err == nil {
			if p.Default.Expr != nil && last[ir.Key(p.Name)] == i {
				p.Default.Num, p.Default.IsNum = v, true
			}
			continue
		}
		if p.Default.Expr != nil && p.Default.Expr.Op == expr.OpIdent && expr.IsUndefined(err) {
			continue // a bare name is a string value (.param corner=tt)
		}
		a.exprDiag(err, p.Loc, "parameter "+p.Name)
	}

	var scopes []*ir.Subckt
	var walk func(m map[string]*ir.Subckt)
	walk = func(m map[string]*ir.Subckt) {
		for _, k := range sortedKeys(m) {
			scopes = append(scopes, m[k])
			walk(m[k].Subckts)
		}
	}
	walk(a.nl.Subckts)
	// Source order, so that diagnostics read like the files.
	sort.SliceStable(scopes, func(i, j int) bool {
		li, lj := scopes[i].Loc, scopes[j].Loc
		if li.File != lj.File {
			return li.File < lj.File
		}
		return li.Line < lj.Line
	})
	scopes = append([]*ir.Subckt{a.nl.Top}, scopes...)

	var refs []elemRef
	for _, s := range scopes {
		for i := range s.Elements {
			refs = append(refs, elemRef{s, i})
		}
	}
	families := map[string]ir.DeviceKind{}
	for _, k := range sortedKeys(a.nl.Models) {
		if m := a.nl.Models[k]; m.BinOf != "" {
			if _, ok := families[ir.Key(m.BinOf)]; !ok {
				families[ir.Key(m.BinOf)] = m.Kind
			}
		}
	}
	amb := a.ambiguities(scopes, refs, families)
	shards := parallel.Shards(len(refs), shardSize)
	out := make([]ir.Diags, len(shards))
	bangs := make([][]string, len(shards))
	a.o.Pool.For(len(shards), func(si int) {
		r := resolver{a: a, diags: &out[si], families: families, amb: amb}
		for _, ref := range refs[shards[si][0]:shards[si][1]] {
			r.element(ref.s, &ref.s.Elements[ref.i])
			if a.o.CDLBangIsGlobal {
				e := &ref.s.Elements[ref.i]
				if a.dialectOf(e.Loc.File) == ir.CDL {
					for _, n := range append(e.Nodes[:len(e.Nodes):len(e.Nodes)], e.Sub) {
						if strings.HasSuffix(n, "!") && len(n) > 1 {
							bangs[si] = append(bangs[si], n)
						}
					}
				}
			}
		}
	})
	for i := range out {
		a.diags.Append(&out[i])
	}
	for _, b := range bangs {
		for _, n := range b {
			a.addGlobal(n)
		}
	}
	a.fold(scopes)
}

// fold resolves the parasitic aggregates of every scope to nets, replaces
// the nodes of designed elements by their nets and adds the resistors
// that could not be folded (REQ-CMP-030, REQ-CMP-031, REQ-CMP-033). Scopes
// are independent and folded in parallel; diagnostics are appended in
// scope order.
func (a *assembler) fold(scopes []*ir.Subckt) {
	var todo []*ir.Subckt
	for _, s := range scopes {
		if a.hasParas(s) || len(a.dspf.insts[s]) > 0 || len(a.dspf.pins) > 0 && len(s.Elements) > 0 {
			todo = append(todo, s)
		}
	}
	ground := ""
	if a.nl.DSPF != nil && a.nl.DSPF.GroundNet != "" {
		ground = ir.Key(a.nl.DSPF.GroundNet)
	}
	// A parameter of the cell hides a global one: the value is then left
	// to elaboration.
	eval := func(s *ir.Subckt) func(ir.Value) (float64, error) {
		return func(v ir.Value) (float64, error) {
			n, err := expr.Eval(v.Expr, &elemEnv{scope: s, global: a.global})
			if errors.Is(err, errDeferred) {
				err = para.ErrLocal
			}
			return n, err
		}
	}
	out := make([]ir.Diags, len(todo))
	a.o.Pool.For(len(todo), func(i int) {
		s := todo[i]
		sc := &para.Scope{Name: s.Name, Runs: a.paras[s], Ports: s.Ports, Globals: a.nl.Globals, Spectre: s.Spectre,
			Pins: a.dspf.pins, Nets: a.dspf.nets, Ground: ground, Eval: eval(s)}
		designed := func(yield func(string)) {
			for j := range s.Elements {
				if e := &s.Elements[j]; e.Kind != ir.KindMutual {
					for _, n := range e.Nodes {
						yield(n)
					}
					if e.Sub != "" {
						yield(e.Sub)
					}
				}
			}
		}
		fd := para.Fold(sc, &a.o.rules, designed)
		// A conditional branch is folded over the nets of what encloses it:
		// its resistors join no nets of the instances that do not take it.
		type branchFold struct {
			br *ir.CondBranch
			fd *para.Folding
		}
		var branches []branchFold
		shared := a.sharedNodes(s)
		var walk func(bs []*ir.CondBlock, base *para.Folding)
		walk = func(bs []*ir.CondBlock, base *para.Folding) {
			for _, b := range bs {
				for _, br := range b.Branches {
					in := base
					if runs := a.condParas[br]; len(runs) > 0 {
						bc := *sc
						bc.Runs, bc.Base, bc.Shared = runs, base, shared
						in = para.Fold(&bc, &a.o.rules, designed)
						br.Parasitics = in.P
						branches = append(branches, branchFold{br, in})
					}
					walk(br.Blocks, in)
				}
			}
		}
		walk(s.Conds, fd)
		if len(sc.Runs) > 0 {
			s.Parasitics = fd.P
		}
		names := map[string]bool{}
		// netOf returns the net that folding gives to a node of element j.
		netOf := func(j int, n string, file *para.File) (string, bool) {
			for bi := len(branches) - 1; bi >= 0; bi-- { // innermost first
				b := branches[bi]
				for _, r := range b.br.Elements {
					if j >= r[0] && j < r[1] {
						if net, ok := b.fd.Net(n, file); ok && net != n {
							return net, true
						}
					}
				}
			}
			return fd.Net(n, file)
		}
		for j := range s.Elements {
			e := &s.Elements[j]
			names[ir.Key(e.Name)] = true
			if e.Kind == ir.KindMutual {
				continue
			}
			info := a.fileInfo[e.Loc.File]
			file := info[0]
			if e.Spectre {
				file = info[1]
			}
			if file == nil {
				continue
			}
			if e.Sub != "" {
				if net, ok := netOf(j, e.Sub, file); ok {
					e.Sub = net
				}
			}
			var nodes []string
			for k, n := range e.Nodes {
				if net, ok := netOf(j, n, file); ok {
					if nodes == nil {
						nodes = append([]string(nil), e.Nodes...)
					}
					nodes[k] = net
				}
			}
			if nodes != nil {
				e.Written, e.Nodes = e.Nodes, nodes
			}
		}
		s.Elements = append(s.Elements, fd.Kept...)
		out[i].Append(&fd.Diags)
		for _, b := range branches {
			if k := len(s.Elements); len(b.fd.Kept) > 0 {
				s.Elements = append(s.Elements, b.fd.Kept...)
				b.br.Elements = append(b.br.Elements, [2]int{k, len(s.Elements)})
			}
			out[i].Append(&b.fd.Diags)
		}
		seen := map[string]bool{}
		for _, in := range a.dspf.insts[s] {
			k := ir.Key(in.inst)
			if names[k] || seen[k] {
				continue
			}
			seen[k] = true
			l := in.loc
			out[i].Addf("DSPF-W-MISSING-INSTANCE", &l, "*|I record refers to instance %s, which is not in the instance section", in.inst)
		}
	})
	for i := range out {
		a.diags.Append(&out[i])
	}
}

func (a *assembler) dialectOf(id ir.FileID) ir.Dialect {
	if id < 0 || int(id) >= len(a.nl.Files) {
		return ""
	}
	return a.nl.Files[id].Dialect
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func (a *assembler) exprDiag(err error, l ir.Loc, what string) {
	addExprDiag(&a.diags, err, l, what)
}

func addExprDiag(ds *ir.Diags, err error, l ir.Loc, what string) {
	var cyc *expr.CycleError
	switch {
	case errors.Is(err, errDeferred):
	case errors.As(err, &cyc):
		ds.Addf("EXPR-E-CYCLE", &l, "%s: %v", what, err)
	case errors.Is(err, expr.ErrLimit):
		ds.Addf("EXPR-E-LIMIT", &l, "%s: %v", what, err)
	default:
		ds.Addf("EXPR-W-UNDEFINED", &l, "%s: %v; the expression is kept as written", what, err)
	}
}

type resolver struct {
	a        *assembler
	diags    *ir.Diags
	families map[string]ir.DeviceKind
	amb      *ambiguity                     // decisions on ambiguous names; read only
	rules    []classify.Rule                // user rules and device_type_rules, built on first use
	byName   map[string]classify.NameResult // device_type_rules results per master
	scale    float64                        // geometry scale, set on first use
}

// ruleKind applies device_type_rules with a per-shard cache.
func (r *resolver) ruleKind(name string) classify.NameResult {
	if v, ok := r.byName[name]; ok {
		return v
	}
	if r.rules == nil {
		r.rules = r.a.o.TypeRules()
	}
	v := classify.Lookup(r.rules, name)
	if r.byName == nil {
		r.byName = map[string]classify.NameResult{}
	}
	r.byName[name] = v
	return v
}

// deviceByName reports whether an instance of master, with definition d
// (nil when it has none), is a device by its name (REQ-PAR-036). An
// ambiguous name is a cell when it is defined with a body, else as the
// side's devices decide (see ambiguity).
func (r *resolver) deviceByName(master string, d *ir.Subckt) (ir.DeviceKind, bool) {
	res := r.ruleKind(master)
	switch {
	case res.OK:
		return res.Kind, true
	case !res.Ambiguous, d != nil && r.a.hasBody(d):
		return ir.KindNone, false
	}
	return res.Kind, r.amb.name(master)
}

// localDefines reports whether a subcircuit scope (or an enclosing one)
// defines a parameter.
func localDefines(s *ir.Subckt, name string) bool {
	for ; s != nil && s.Name != ""; s = s.Parent {
		for _, p := range s.Params {
			if strings.EqualFold(p.Name, name) {
				return true
			}
		}
	}
	return false
}

// elemEnv evaluates an element's expressions: subcircuit parameters
// (deferred), then globals, then other parameters of the same instance
// (REQ-PAR-022).
type elemEnv struct {
	scope    *ir.Subckt
	params   []ir.Param
	global   *expr.Scope
	visiting map[string]bool
}

func (e *elemEnv) Param(name string) (float64, error) {
	if localDefines(e.scope, name) {
		return 0, errDeferred
	}
	if e.global.Defines(name) {
		return e.global.Param(name)
	}
	for _, p := range e.params {
		if !strings.EqualFold(p.Name, name) {
			continue
		}
		if p.Value.IsNum {
			return p.Value.Num, nil
		}
		if p.Value.Expr == nil || e.visiting[ir.Key(name)] {
			break
		}
		if e.visiting == nil {
			e.visiting = map[string]bool{}
		}
		e.visiting[ir.Key(name)] = true
		v, err := expr.Eval(p.Value.Expr, e)
		delete(e.visiting, ir.Key(name))
		return v, err
	}
	return e.global.Param(name)
}

func (e *elemEnv) Func(name string) (*expr.Func, bool) {
	if f := localFunc(e.scope, name); f != nil {
		return f, true
	}
	return e.global.Func(name)
}

// localFunc returns the function that a subcircuit scope, or an enclosing
// one, defines under a name; nil when there is none.
func localFunc(s *ir.Subckt, name string) *expr.Func {
	for ; s != nil && s.Name != ""; s = s.Parent {
		for i := len(s.Funcs) - 1; i >= 0; i-- {
			if f := s.Funcs[i].Func; f != nil && (f.Name == name || !f.Case && strings.EqualFold(f.Name, name)) {
				return f
			}
		}
	}
	return nil
}

// lookup finds a definition by name: Spectre names are case-sensitive
// and SPICE family names are not. A SPICE reference finds a Spectre
// definition written in any case only through its lower-case key; a
// Spectre reference finds a SPICE definition by its lower-case key.
// isSpectre tells which language a definition was written in.
func lookup[V any](m map[string]V, name string, spectre bool, isSpectre func(V) bool) (V, bool) {
	lower := ir.Key(name)
	if spectre {
		if v, ok := m[name]; ok && isSpectre(v) {
			return v, true
		}
		if v, ok := m[lower]; ok && !isSpectre(v) {
			return v, true
		}
	} else {
		if v, ok := m[lower]; ok {
			return v, true
		}
		if v, ok := m[name]; ok && isSpectre(v) {
			return v, true
		}
	}
	var zero V
	return zero, false
}

func modelSpectre(m *ir.Model) bool   { return m.Spectre }
func subcktSpectre(s *ir.Subckt) bool { return s.Spectre }

func (r *resolver) model(s *ir.Subckt, name string) *ir.Model {
	return r.modelIn(s, name, false)
}

func (r *resolver) modelIn(s *ir.Subckt, name string, spectre bool) *ir.Model {
	for c := s; c != nil; c = c.Parent {
		if m, ok := lookup(c.Models, name, spectre, modelSpectre); ok {
			return m
		}
	}
	m, _ := lookup(r.a.nl.Models, name, spectre, modelSpectre)
	return m
}

func (r *resolver) subckt(s *ir.Subckt, name string) *ir.Subckt {
	return r.subcktIn(s, name, false)
}

func (r *resolver) subcktIn(s *ir.Subckt, name string, spectre bool) *ir.Subckt {
	for c := s; c != nil; c = c.Parent {
		if d, ok := lookup(c.Subckts, name, spectre, subcktSpectre); ok {
			return d
		}
	}
	d, _ := lookup(r.a.nl.Subckts, name, spectre, subcktSpectre)
	return d
}

func (r *resolver) known(s *ir.Subckt, name string) bool {
	return localDefines(s, name) || r.a.global.Defines(name)
}

func (r *resolver) eval(env *elemEnv, v *ir.Value, l ir.Loc, elem, param string, bare bool) {
	if v == nil || v.IsNum || v.Expr == nil {
		return
	}
	n, err := expr.Eval(v.Expr, env)
	if err == nil {
		v.Num, v.IsNum = n, true
		return
	}
	if v.Expr.Op == expr.OpIdent && !bare && expr.IsUndefined(err) {
		return // a bare name may be a string value
	}
	what := "element " + elem
	if param != "" {
		what += " parameter " + param
	}
	addExprDiag(r.diags, err, l, what)
}

var valueParams = map[byte][]string{
	'r': {"r", "value", "resistance"},
	'c': {"c", "value", "capacitance"},
	'l': {"l", "value", "inductance"},
}

func (r *resolver) element(s *ir.Subckt, e *ir.Element) {
	if e.Spectre {
		r.spectreElement(s, e)
		return
	}
	env := &elemEnv{scope: s, params: e.Params, global: r.a.global}
	fam := spice.Family(r.a.dialectOf(e.Loc.File))
	prefix := e.Prefix[0]
	l := e.Loc
	if prefix == 'r' || prefix == 'c' || prefix == 'l' {
		r.rcl(s, e, fam)
	}
	switch prefix {
	case 'b', 'e', 'f', 'g', 'h', 'v', 'i':
		// Behavioural expressions and source specifications use node
		// voltages and currents: they are compared as written.
		e.Kind = r.kind(s, e)
		return
	}
	r.eval(env, e.Value, l, e.Name, "", false)
	for i := range e.Params {
		r.eval(env, &e.Params[i].Value, e.Params[i].Loc, e.Name, e.Params[i].Name, true)
	}
	e.Kind = r.kind(s, e)
	switch {
	case classify.IsMOS(e.Kind):
		r.geometry(e)
	case e.Kind == ir.KindOther:
		r.otherModel(s, e)
	}
}

// otherModel takes the model of a switch, a line or a MESFET out of its
// nodes (REQ-PAR-039): the last word when a model of that name is known,
// else the word that follows the nodes of the element.
func (r *resolver) otherModel(s *ir.Subckt, e *ir.Element) {
	n := len(e.Nodes)
	if e.Master != "" || n < 3 {
		return
	}
	nodes := 0 // of the element, when it has a model
	switch e.Prefix {
	case "s", "o", "t":
		nodes = 4
	case "w", "z":
		nodes = 3
	case "u":
		nodes = max(3, n-1)
	default:
		return
	}
	for _, p := range e.Params {
		switch strings.ToLower(p.Name) {
		case "mname", "fqmodel", "rlgcmodel", "tablemodel", "umodel", "smodel", "rlgcfile":
			return // HSPICE S and W elements: every word is a node
		}
	}
	at := -1
	for i := n - 1; i >= 2 && i >= n-2; i-- {
		if r.model(s, e.Nodes[i]) != nil {
			at = i
			break
		}
	}
	if at < 0 && n > nodes && (e.Prefix != "w" || len(e.Params) == 0) {
		at = nodes
	}
	if at < 0 || at < n-2 {
		return
	}
	if at == n-2 {
		// The initial state of a switch, or the area of a MESFET.
		raw := e.Nodes[n-1]
		name := "state"
		if e.Prefix != "s" && e.Prefix != "w" {
			name = "area"
		}
		v, _ := spice.MakeValue(raw, spice.Family(r.a.dialectOf(e.Loc.File)))
		if name == "state" {
			v = ir.Value{Raw: strings.ToLower(raw), Str: strings.ToLower(raw)}
		}
		e.Params = append(e.Params, ir.Param{Name: name, Value: v, Loc: e.Loc})
	}
	e.Master, e.Nodes = e.Nodes[at], e.Nodes[:at:at]
}

// spectreElement resolves the master of a Spectre instance: a subcircuit,
// a model, a primitive, or else a black box (specs/parsing/device-classification.md#spectre-masters).
func (r *resolver) spectreElement(s *ir.Subckt, e *ir.Element) {
	l := e.Loc
	source := false
	switch d := r.subcktIn(s, e.Master, true); {
	case d != nil:
		r.portCount(e, d)
		if k, ok := r.deviceByName(e.Master, d); ok {
			e.Kind = k // PDK device wrapper (REQ-PAR-036)
			break
		}
		e.Kind = ir.KindInstance
		if d.Body != ir.BodyFull || len(d.Elements) == 0 && len(d.Subckts) == 0 && !r.a.hasParas(d) || d.Matches(r.a.o.BlackboxCells) {
			e.Kind = ir.KindBlackBox
		}
	default:
		if m := r.modelIn(s, e.Master, true); m != nil {
			e.Kind = m.Kind
			break
		}
		if k, ok := r.families[ir.Key(e.Master)]; ok {
			e.Kind = k
			break
		}
		if k, ok := spectre.Primitives[e.Master]; ok {
			e.Kind = k
			source = spectre.Sources[e.Master]
			if k == ir.KindRes || k == ir.KindCap || k == ir.KindInd {
				e.Master = "" // the plain primitive, like a SPICE R without model
			}
			break
		}
		if k, ok := r.deviceByName(e.Master, nil); ok {
			e.Kind = k
			break
		}
		r.diags.Addf("PAR-W-UNKNOWN-MASTER", &l, "%s: %s is not a subcircuit, a model or a Spectre primitive; treated as a black box", e.Name, e.Master)
		e.Kind = ir.KindBlackBox
	}
	switch e.Kind {
	case ir.KindRes, ir.KindCap, ir.KindInd:
		r.namedValue(e, e.Kind)
	}
	if source || e.Kind == ir.KindMutual {
		// Stimulus parameters are compared as written; a mutual inductor
		// names its inductors.
		return
	}
	env := &elemEnv{scope: s, params: e.Params, global: r.a.global}
	r.eval(env, e.Value, l, e.Name, "", false)
	for i := range e.Params {
		r.eval(env, &e.Params[i].Value, e.Params[i].Loc, e.Name, e.Params[i].Name, true)
	}
	if classify.IsMOS(e.Kind) {
		r.geometry(e)
	}
}

// namedValue moves the value parameter (r=, c=, l=, value=, …) of a
// resistor, capacitor or inductor into the element value.
func (r *resolver) namedValue(e *ir.Element, k ir.DeviceKind) {
	letter := map[ir.DeviceKind]byte{ir.KindRes: 'r', ir.KindCap: 'c', ir.KindInd: 'l'}[k]
	names := valueParams[letter]
	kept := e.Params[:0]
	for _, p := range e.Params {
		named := false
		for _, n := range names {
			named = named || p.Name == n
		}
		if !named {
			kept = append(kept, p)
			continue
		}
		if e.Value != nil {
			pl := p.Loc
			r.diags.Addf("PAR-W-DUPLICATE-VALUE", &pl, "%s has two value parameters; %s= is used", e.Name, p.Name)
		}
		v := p.Value
		e.Value = &v
	}
	e.Params = kept
}

// rcl decides whether the tokens after the two nodes of R, C and L are a
// value or a model (REQ-PAR-031).
func (r *resolver) rcl(s *ir.Subckt, e *ir.Element, fam units.Family) {
	l := e.Loc
	toks := e.Pending
	e.Pending = nil
	setValue := func(raw string) {
		v, ok := spice.MakeValue(raw, fam)
		if !ok {
			r.diags.Addf("PAR-E-SYNTAX", &l, "invalid value %q for %s", raw, e.Name)
		}
		e.Value = &v
	}
	isValue := func(t string) bool {
		if _, ok := units.Parse(t, fam); ok {
			return true
		}
		return strings.HasPrefix(t, "'") || strings.HasPrefix(t, "{")
	}
	hasGeometry := false
	for _, p := range e.Params {
		switch strings.ToLower(p.Name) {
		case "w", "l":
			hasGeometry = hasGeometry || e.Prefix != "l" || !strings.EqualFold(p.Name, "l")
		}
	}
	i := 0
	if len(toks) > 0 {
		t := toks[0]
		switch {
		case isValue(t):
			setValue(t)
			i = 1
			if len(toks) > 1 && e.Master == "" {
				e.Master = toks[1]
				i = 2
			}
		case r.model(s, t) != nil || r.families[ir.Key(t)] != "":
			if e.Master == "" {
				e.Master = t
			}
			i = 1
			if len(toks) > 1 {
				setValue(toks[1])
				i = 2
			}
		case r.known(s, t):
			setValue(t)
			i = 1
		case len(toks) > 1 || hasGeometry:
			if e.Master == "" {
				e.Master = t
			}
			i = 1
			if len(toks) > 1 {
				setValue(toks[1])
				i = 2
			}
		default:
			setValue(t)
			r.diags.Addf("PAR-W-AMBIGUOUS-VALUE", &l, "%s: %q could be a model or a value; read as a value", e.Name, t)
			i = 1
		}
	}
	if i < len(toks) {
		r.diags.Addf("PAR-E-SYNTAX", &l, "%s: unexpected %q", e.Name, strings.Join(toks[i:], " "))
	}
	// A named value parameter overrides the positional value.
	names := valueParams[e.Prefix[0]]
	kept := e.Params[:0]
	for _, p := range e.Params {
		named := false
		for _, n := range names {
			named = named || strings.EqualFold(p.Name, n)
		}
		if !named {
			kept = append(kept, p)
			continue
		}
		if e.Value != nil {
			pl := p.Loc
			r.diags.Addf("PAR-W-DUPLICATE-VALUE", &pl, "%s has a positional value and %s=; %s= is used", e.Name, p.Name, p.Name)
		}
		v := p.Value
		e.Value = &v
	}
	e.Params = kept
}

// kind classifies an element (specs/parsing/device-classification.md).
func (r *resolver) kind(s *ir.Subckt, e *ir.Element) ir.DeviceKind {
	prefix := e.Prefix[0]
	l := e.Loc
	switch prefix {
	case 'm':
		if m := r.model(s, e.Master); m != nil {
			return m.Kind
		}
		if k, ok := r.families[ir.Key(e.Master)]; ok {
			return k
		}
		d := r.subckt(s, e.Master)
		// An M element is a MOS by its prefix: an ambiguous name still
		// gives the polarity.
		if res := r.ruleKind(e.Master); res.OK || res.Ambiguous {
			if d != nil {
				r.portCount(e, d)
			}
			return res.Kind
		}
		if d != nil {
			r.portCount(e, d) // macro-model of unknown polarity
		}
		r.diags.Addf("PAR-W-UNKNOWN-POLARITY", &l, "%s: MOS model %s has no definition and no naming rule gives its polarity; kind mos", e.Name, e.Master)
		return ir.KindMOS
	case 'x':
		d := r.subckt(s, e.Master)
		if d != nil {
			r.portCount(e, d)
		}
		if k, ok := r.deviceByName(e.Master, d); ok {
			return k // PDK device wrapper (REQ-PAR-036)
		}
		switch {
		case d == nil:
			r.diags.Addf("PAR-W-UNDEFINED-SUBCKT", &l, "%s: subcircuit %s is not defined; treated as a black box", e.Name, e.Master)
			return ir.KindBlackBox
		case d.Body != ir.BodyFull, len(d.Elements) == 0 && len(d.Subckts) == 0 && !r.a.hasParas(d),
			d.Matches(r.a.o.BlackboxCells):
			return ir.KindBlackBox
		}
		return ir.KindInstance
	}
	return classify.PrefixKind(prefix)
}

func (r *resolver) portCount(e *ir.Element, d *ir.Subckt) {
	if len(e.Nodes) != len(d.Ports) {
		l := e.Loc
		dg := r.diags.Addf("PAR-W-PORT-COUNT", &l, "%s has %d nodes but subcircuit %s has %d ports", e.Name, len(e.Nodes), d.Name, len(d.Ports))
		if dg != nil {
			dg.Related = []ir.Loc{d.Loc}
		}
	}
}

// geometry warns about MOS widths and lengths that are implausible after
// scaling, which usually means a scale option is missing (REQ-PAR-024).
// The values themselves are scaled at elaboration (REQ-PAR-021).
func (r *resolver) geometry(e *ir.Element) {
	if r.scale == 0 {
		r.scale = 1
		if v, ok := r.a.nl.Options["scale"]; ok && v.IsNum && v.Num > 0 {
			r.scale = v.Num
		}
		if v, ok := r.a.nl.Options["cdl.scale"]; ok && strings.Contains(v.Str, "micron") {
			r.scale = 1e-6
		}
	}
	scale := r.scale
	for _, p := range e.Params {
		if len(p.Name) != 1 || p.Name[0]|0x20 != 'w' && p.Name[0]|0x20 != 'l' || !p.Value.IsNum {
			continue
		}
		g := p.Value.Num * scale
		if g < 1e-9 || g > 1e-3 {
			l := p.Loc
			r.diags.Addf("VAL-W-SUSPICIOUS-GEOMETRY", &l, "%s: %s=%s is %g m after scaling; a scale option is probably missing (set netlist.scale)", e.Name, p.Name, p.Value.Raw, g)
			return
		}
	}
}
