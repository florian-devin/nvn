package para

import (
	"cmp"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
)

// Scope is the input of Fold for one subcircuit body.
type Scope struct {
	Name    string
	Runs    []*Run
	Ports   []string
	Globals []string
	Spectre bool // names of the body are case-sensitive
	// Pins maps the keys of DSPF instance pins, ports and sub-nodes that
	// do not follow the naming of their net to the key of their net
	// (REQ-DIA-001); Nets are the keys of the DSPF nets with their names.
	Pins   map[string]string
	Nets   map[string]string
	Ground string // DSPF ground net key, "" if none
	// Eval evaluates the value of a deferred element. ErrLocal means that
	// it depends on the parameters of the cell.
	Eval func(ir.Value) (float64, error)
	// Base is the folding of what encloses the runs, when they belong to a
	// conditional branch (REQ-PAR-027). Its nets are named nets here: a
	// resistor of the branch that joins two of them is kept as a device.
	// Shared are the keys of the nodes that conditional blocks which an
	// instance may take together have in common; they are named nets too.
	Base   *Folding
	Shared map[string]bool
}

// ErrLocal is returned by Scope.Eval for a value that is only known per
// instance of the cell.
var ErrLocal = errors.New("depends on the parameters of the cell")

// Folding is the result of Fold: the nets of the scope's names.
type Folding struct {
	sc     *Scope
	rules  *Rules
	ids    map[string]int32
	keys   []string // by id
	names  []string // spelling, by id
	parent []int32
	named  []bool  // the key is a named net
	pinned []int32 // id of the net a pin maps to, or -1
	rep    []int32 // representative of each root (named net or best member)
	P      *ir.Parasitics
	Kept   []ir.Element // resistors and inductors not folded (REQ-CMP-031)
	Diags  ir.Diags
}

func (f *Folding) key(name string) string {
	if f.sc.Spectre {
		return name
	}
	return lower(name)
}

func (f *Folding) id(k, name string) int32 {
	if i, ok := f.ids[k]; ok {
		return i
	}
	i := int32(len(f.keys))
	f.ids[k] = i
	f.keys = append(f.keys, k)
	f.names = append(f.names, name)
	f.parent = append(f.parent, i)
	f.named = append(f.named, false)
	f.pinned = append(f.pinned, -1)
	if bk, bn, ok := f.sc.Base.net(k); ok {
		if bk == k {
			f.names[i], f.named[i] = bn, true
		} else {
			f.parent[i] = f.id(bk, bn)
		}
	}
	return i
}

// net returns the key and the name of the net of a key in f or, for a
// conditional branch, in what encloses it.
func (f *Folding) net(k string) (key, name string, ok bool) {
	if f == nil {
		return "", "", false
	}
	if _, ok := f.ids[k]; ok {
		r := f.rep[f.find(f.resolve(k))]
		return f.keys[r], f.names[r], true
	}
	return f.sc.Base.net(k)
}

// inBase reports whether what encloses the branch being folded decided the
// net of a key.
func (f *Folding) inBase(k string) bool {
	_, _, ok := f.sc.Base.net(k)
	return ok
}

func (f *Folding) find(i int32) int32 {
	for f.parent[i] != i {
		f.parent[i] = f.parent[f.parent[i]]
		i = f.parent[i]
	}
	return i
}

// pinlike reports whether a node name looks like an instance pin
// (inst:pin with a pin name that is not an index): it is not a named net.
func pinlike(s string) bool {
	i := strings.LastIndexByte(s, ':')
	return i > 0 && i < len(s)-1 && !digits(s[i+1:])
}

// Fold resolves the candidate names of a scope's parasitic elements to
// nets (REQ-CMP-030, REQ-CMP-031) and aggregates the capacitors per net
// pair (REQ-CMP-060, REQ-CMP-062). designed lists the nodes of the scope's
// designed elements, which name nets too.
func Fold(sc *Scope, rules *Rules, designed func(yield func(node string))) *Folding {
	f := &Folding{sc: sc, rules: rules, ids: map[string]int32{}, P: &ir.Parasitics{CapPairs: []ir.CapPair{}}}
	declared := map[string]bool{}
	addNamed := func(name string) {
		k := f.key(name)
		declared[k] = true
		f.named[f.id(k, name)] = true
	}
	for _, p := range sc.Ports {
		addNamed(p)
	}
	for _, g := range sc.Globals {
		addNamed(g)
	}
	for k, n := range sc.Nets {
		declared[k] = true
		f.named[f.id(k, n)] = true
	}
	addNamed("0")
	if sc.Ground != "" {
		addNamed(sc.Ground)
	}
	// Candidate names of the parasitic elements, in source order of
	// their first use. Runs are merged in order; within a run, keys are
	// distinct, so the merge does not depend on map order.
	merged := map[string]*Key{}
	type entry struct {
		k    string
		info *Key
	}
	var order []entry
	for _, r := range sc.Runs {
		f.P.Resistors += r.Resistors
		f.P.Inductors += r.Inductors
		f.P.SameNet += r.SameNet
		f.P.Capacitors += r.Capacitors
		f.P.IntraNet += r.IntraNet
		for k, info := range r.Keys {
			m := merged[k]
			if m == nil {
				c := *info
				merged[k] = &c
				order = append(order, entry{k, &c})
				continue
			}
			m.Raw, m.Base, m.DSPF = m.Raw || info.Raw, m.Base || info.Base, m.DSPF || info.DSPF
			m.InDSPF = m.InDSPF || info.InDSPF
			m.RawEnds += info.RawEnds
			m.BaseEnds += info.BaseEnds
			m.DSPFEnds += info.DSPFEnds
			if locBefore(info.First, m.First) {
				m.First, m.Name = info.First, info.Name
			}
		}
	}
	slices.SortFunc(order, func(x, y entry) int {
		a, b := x.info.First, y.info.First
		switch {
		case a.File != b.File:
			return cmp.Compare(a.File, b.File)
		case a.Line != b.Line:
			return cmp.Compare(a.Line, b.Line)
		case a.Col != b.Col:
			return cmp.Compare(a.Col, b.Col)
		}
		return strings.Compare(x.k, y.k)
	})
	for _, en := range order {
		k, info := en.k, en.info
		i := f.id(k, info.Name)
		if f.inBase(k) {
			continue
		}
		if net, ok := sc.Pins[k]; ok && rules.Fold {
			f.pinned[i] = f.id(net, f.netName(net))
			continue
		}
		// A node that only parasitic elements use is not a net of its
		// own, unless it has sub-nodes (BL with BL:1): it is folded
		// through the resistor network. Without folding, every node is
		// its own net.
		if !rules.Fold || sc.Shared[k] || info.Raw && (info.Base || info.DSPF) && !pinlike(info.Name) {
			f.named[i] = true
		}
	}
	if designed != nil {
		designed(func(node string) {
			k := f.key(node)
			if _, ok := sc.Pins[k]; ok || pinlike(node) {
				return
			}
			if i, ok := f.ids[k]; ok {
				f.named[i] = true
			}
		})
	}

	// Network folding, in source order (REQ-CMP-031).
	for _, r := range sc.Runs {
		for ei := range r.Edges {
			e := &r.Edges[ei]
			a, b := f.find(f.resolve(e.A)), f.find(f.resolve(e.B))
			if a == b {
				continue
			}
			na, nb := f.namedRoot(a), f.namedRoot(b)
			if na >= 0 && nb >= 0 {
				f.keep(e, na, nb)
				continue
			}
			if nb >= 0 || a < b && na < 0 {
				a, b = b, a
			}
			f.parent[b] = a
		}
	}
	f.representatives()
	if rules.NetsOnly {
		keys := make([]string, len(order))
		for i := range order {
			keys[i] = order[i].k
		}
		f.nodes(keys)
	}

	// Strategy counts and unknown DSPF nodes.
	for _, en := range order {
		k, info := en.k, en.info
		i := f.ids[k]
		switch {
		case f.pinned[i] >= 0:
			f.P.Endpoints.Section += info.RawEnds
		case f.named[i]:
			if _, ok := sc.Nets[k]; ok {
				f.P.Endpoints.Section += info.DSPFEnds
			} else {
				f.P.Endpoints.Naming += info.DSPFEnds
			}
			f.P.Endpoints.Naming += info.BaseEnds
		default:
			f.P.Endpoints.Network += info.RawEnds + info.BaseEnds + info.DSPFEnds
			if !f.inBase(k) {
				f.P.NetworkNodes++
			}
		}
		// A node of a DSPF file that no section declares and that is not
		// a net of a designed element. (Whether the element was in a
		// section is not used: a chunk does not always know it.)
		if info.InDSPF && rules.Fold && !declared[k] && f.pinned[i] < 0 && !f.named[i] && !f.inBase(k) {
			l := info.First
			f.Diags.Addf("DSPF-W-UNKNOWN-NODE", &l, "node %s is not declared in a DSPF net section; folded by its name or through the resistor network", info.Name)
		}
	}
	if f.P.NetworkNodes > 0 {
		f.Diags.Addf("CMP-I-FOLD-NETWORK", nil, "%s: network folding resolved %d parasitic nodes (about %d KB); set subnode_pattern if their names follow a scheme",
			scopeName(sc.Name), f.P.NetworkNodes, (f.P.NetworkNodes*64+1023)/1024)
	}

	// Capacitors per net pair.
	pairs := map[[2]int32]*Pair{}
	add := func(a, b string, p *Pair) {
		x, y := f.rep[f.find(f.resolve(a))], f.rep[f.find(f.resolve(b))]
		if x == y {
			f.P.IntraNet += p.Count
			return
		}
		if f.keys[y] < f.keys[x] {
			x, y = y, x
		}
		q := pairs[[2]int32{x, y}]
		if q == nil {
			q = &Pair{}
			pairs[[2]int32{x, y}] = q
		}
		q.Sum.AddSum(p.Sum)
		q.Count += p.Count
		for _, c := range p.Top {
			keepTop(&q.Top, c, rules.Top, false)
		}
	}
	for _, r := range sc.Runs {
		for ab, p := range r.Pairs {
			add(ab[0], ab[1], p)
		}
		for _, d := range r.Deferred {
			if d.Res {
				continue
			}
			c, m, err := f.eval(d.Value, d.M, d.HasM)
			if err != nil {
				x, y := f.rep[f.find(f.resolve(d.A))], f.rep[f.find(f.resolve(d.B))]
				if x == y {
					f.P.IntraNet++
					continue
				}
				f.postpone("capacitor", "capacitor ignored", err, ir.ParaExpr{Name: d.Name, Nets: [2]string{f.names[x], f.names[y]},
					Value: d.Value, M: d.M, HasM: d.HasM, Loc: d.Loc})
				continue
			}
			c *= m
			p := &Pair{Count: 1, Top: []ir.Contributor{{Name: d.Name, Value: c, Loc: d.Loc}}}
			p.Sum.Add(c)
			add(d.A, d.B, p)
			if col := rules.Collect; col != nil && col[f.key(d.A)] && col[f.key(d.B)] {
				r.Collected = append(r.Collected, Collected{A: d.A, B: d.B, C: p.Top[0]})
			}
		}
	}
	f.mirrors(add)
	f.resistance()
	f.probe(rules)
	f.collect(rules)
	ids := make([][2]int32, 0, len(pairs))
	for ab := range pairs {
		ids = append(ids, ab)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := ids[i], ids[j]
		if f.keys[a[0]] != f.keys[b[0]] {
			return f.keys[a[0]] < f.keys[b[0]]
		}
		return f.keys[a[1]] < f.keys[b[1]]
	})
	for _, ab := range ids {
		p := pairs[ab]
		if abs(p.Sum.Float64()) < rules.MinCap {
			f.P.BelowMinCap += p.Count
			continue
		}
		f.P.Aggregated += p.Count
		f.P.CapPairs = append(f.P.CapPairs, ir.CapPair{Nets: [2]string{f.names[ab[0]], f.names[ab[1]]},
			Sum: p.Sum, Count: p.Count, Top: p.Top})
	}
	f.P.Unfolded = len(f.Kept)
	return f
}

// mirrors adds the SPEF coupling capacitors (REQ-DIA-014). The same
// capacitor is usually listed in the sections of both its nets: per pair
// of candidate names, the capacitors are summed per section that lists
// them, and only the section whose net key sorts first is used; the
// others are counted as mirrored.
func (f *Folding) mirrors(add func(a, b string, p *Pair)) {
	type listing struct {
		s string
		p *Pair
	}
	groups := map[[2]string][]listing{}
	for _, r := range f.sc.Runs {
		for k, p := range r.Mirrors {
			ab := [2]string{k[0], k[1]}
			ls := groups[ab]
			found := false
			for i := range ls {
				if ls[i].s == k[2] {
					q := ls[i].p
					q.Sum.AddSum(p.Sum)
					q.Count += p.Count
					for _, c := range p.Top {
						keepTop(&q.Top, c, f.rules.Top, false)
					}
					found = true
					break
				}
			}
			if !found {
				q := &Pair{Sum: p.Sum, Count: p.Count, Top: append([]ir.Contributor(nil), p.Top...)}
				groups[ab] = append(ls, listing{k[2], q})
			}
		}
	}
	keys := make([][2]string, 0, len(groups))
	for ab := range groups {
		keys = append(keys, ab)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	for _, ab := range keys {
		ls := groups[ab]
		sort.Slice(ls, func(i, j int) bool { return ls[i].s < ls[j].s })
		use := ls[0]
		for _, o := range ls[1:] {
			f.P.Mirrored += o.p.Count
			a, b := use.p.Sum.Float64(), o.p.Sum.Float64()
			if abs(a-b) > 1e-3*max(abs(a), abs(b)) {
				var l *ir.Loc
				if len(use.p.Top) > 0 {
					l = &use.p.Top[0].Loc
				}
				d := f.Diags.Addf("SPEF-W-COUPLING-MISMATCH", l, "coupling capacitance between %s and %s is %g F in the section of %s and %g F in the section of %s; %s is used",
					f.netName(ab[0]), f.netName(ab[1]), a, f.netName(use.s), b, f.netName(o.s), f.netName(use.s))
				if d != nil && len(o.p.Top) > 0 {
					d.Related = []ir.Loc{o.p.Top[0].Loc}
				}
			}
		}
		if use.p.Count > 0 {
			add(ab[0], ab[1], use.p)
		}
	}
}

// mirrorSections returns, per candidate pair of the SPEF coupling
// capacitors collected for a re-scan, the section Fold used: the one
// whose key sorts first.
func (f *Folding) mirrorSections() map[[2]string]string {
	use := map[[2]string]string{}
	for _, r := range f.sc.Runs {
		for _, c := range r.Collected {
			if c.S == "" {
				continue
			}
			ab := [2]string{c.A, c.B}
			if s, ok := use[ab]; !ok || c.S < s {
				use[ab] = c.S
			}
		}
	}
	return use
}

// resistance sums the folded resistors per net (REQ-CMP-063): those
// folded in their chunk, deferred ones once evaluated, and the network
// edges whose two ends ended in one component. A kept edge joins two
// components that hold different named nets, which are never merged, so
// its ends stay apart.
func (f *Folding) resistance() {
	if !f.rules.Fold {
		return
	}
	sums := map[int32]*Res{}
	add := func(k string, s ir.ResSum, n int64) {
		x := f.rep[f.find(f.resolve(k))]
		t := sums[x]
		if t == nil {
			t = &Res{}
			sums[x] = t
		}
		t.Sum.AddSum(s)
		t.Count += n
	}
	res := func(net, k, name string, value, m ir.Value, hasM bool, loc ir.Loc) {
		v, mv, err := f.eval(value, m, hasM)
		if err != nil {
			f.postpone("resistor", "left out of the net's total resistance", err, ir.ParaExpr{Name: name, Nets: [2]string{net, net},
				Value: value, M: m, HasM: hasM, Res: true, Loc: loc})
			return
		}
		if mv != 0 {
			v /= mv
		}
		add(k, ir.ResUnits(v), 1)
	}
	for _, r := range f.sc.Runs {
		for k, s := range r.Res {
			add(k, s.Sum, s.Count)
		}
		for ei := range r.Edges {
			e := &r.Edges[ei]
			if e.Inductor || f.rules.NetsOnly && numeric(e.Value, e.M, e.HasM) {
				continue
			}
			x, y := f.rep[f.find(f.resolve(e.A))], f.rep[f.find(f.resolve(e.B))]
			if x != y {
				continue
			}
			if e.Value.Raw != "" || e.Value.Expr != nil || e.Value.IsNum {
				res(f.names[x], e.A, e.Name, e.Value, e.M, e.HasM, e.Loc)
			}
		}
		for _, d := range r.Deferred {
			if !d.Res {
				continue
			}
			res(f.names[f.rep[f.find(f.resolve(d.A))]], d.A, d.Name, d.Value, d.M, d.HasM, d.Loc)
		}
	}
	ids := make([]int32, 0, len(sums))
	for x := range sums {
		ids = append(ids, x)
	}
	sort.Slice(ids, func(i, j int) bool { return f.keys[ids[i]] < f.keys[ids[j]] })
	for _, x := range ids {
		t := sums[x]
		f.P.Summed += t.Count
		f.P.NetRes = append(f.P.NetRes, ir.NetRes{Net: f.names[x], Sum: t.Sum, Count: t.Count})
	}
}

// nodes lists the nets of the parasitic elements, given by the keys of
// their nodes: those of the summed resistors first, then the others, each in
// key order, as elaboration meets them when the values are read.
func (f *Folding) nodes(keys []string) {
	const res, other = 2, 1
	class := make([]uint8, len(f.keys))
	for _, k := range keys {
		r := f.rep[f.find(f.resolve(k))]
		class[r] = max(class[r], other)
	}
	for _, r := range f.sc.Runs {
		for k := range r.Folded {
			class[f.rep[f.find(f.resolve(k))]] = res
		}
		for ei := range r.Edges {
			if e := &r.Edges[ei]; !e.Inductor {
				if x := f.rep[f.find(f.resolve(e.A))]; x == f.rep[f.find(f.resolve(e.B))] {
					class[x] = res
				}
			}
		}
	}
	var ids []int32
	for i, c := range class {
		if c != 0 {
			ids = append(ids, int32(i))
		}
	}
	slices.SortFunc(ids, func(a, b int32) int {
		if class[a] != class[b] {
			return cmp.Compare(class[b], class[a])
		}
		return strings.Compare(f.keys[a], f.keys[b])
	})
	f.P.Nodes = make([]string, len(ids))
	for i, x := range ids {
		f.P.Nodes[i] = f.names[x]
	}
}

// eval evaluates a value and its multiplier (1 without one) with the
// side's parameters.
func (f *Folding) eval(v, m ir.Value, hasM bool) (x, mult float64, err error) {
	one := func(v ir.Value) (float64, error) {
		switch {
		case v.IsNum:
			return v.Num, nil
		case f.sc.Eval == nil || v.Expr == nil:
			return 0, errNoValue
		}
		return f.sc.Eval(v)
	}
	if x, err = one(v); err != nil {
		return 0, 0, err
	}
	mult = 1
	if hasM {
		mult, err = one(m)
	}
	return x, mult, err
}

// errNoValue is the error of an element without a usable value.
var errNoValue = errors.New("no value")

// postpone leaves an element that could not be evaluated to elaboration,
// which knows the parameters of each instance. One that no parameter can
// give a value is reported here.
func (f *Folding) postpone(kind, lost string, err error, x ir.ParaExpr) {
	l := x.Loc
	if errors.Is(err, errNoValue) {
		f.Diags.Addf("EXPR-W-UNDEFINED", &l, "parasitic %s %s: value %q could not be evaluated; %s", kind, x.Name, x.Value.Raw, lost)
		return
	}
	if !errors.Is(err, ErrLocal) {
		x.Reported = true
		if x.Res {
			f.Diags.Addf("EXPR-W-UNDEFINED", &l, "parasitic %s %s: %v; %s", kind, x.Name, err, lost)
		} else {
			f.Diags.Addf("EXPR-W-UNDEFINED", &l, "parasitic %s %s: %v; compared as a multiple of what is undefined", kind, x.Name, err)
		}
	}
	f.P.Exprs = append(f.P.Exprs, x)
}

func scopeName(s string) string {
	if s == "" {
		return "top level"
	}
	return "subcircuit " + s
}

func locBefore(a, b ir.Loc) bool {
	if a.File != b.File {
		return a.File < b.File
	}
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Col < b.Col
}

func (f *Folding) netName(k string) string {
	if n, ok := f.sc.Nets[k]; ok {
		return n
	}
	if i, ok := f.ids[k]; ok {
		return f.names[i]
	}
	return k
}

// resolve maps a key to its id, through the DSPF membership.
func (f *Folding) resolve(k string) int32 {
	i, ok := f.ids[k]
	if !ok {
		i = f.id(k, k)
	}
	if p := f.pinned[i]; p >= 0 {
		return p
	}
	return i
}

// namedRoot returns the named net of a component, or -1. A component holds
// at most one named net, since folding never merges two of them.
func (f *Folding) namedRoot(root int32) int32 {
	if f.named[root] {
		return root
	}
	return -1
}

// representatives chooses the name of every component: its named net, or
// else its shortest member name (then the smallest key).
func (f *Folding) representatives() {
	f.rep = make([]int32, len(f.keys))
	for i := range f.rep {
		f.rep[i] = -1
	}
	for i := range f.keys {
		r := f.find(int32(i))
		cur := f.rep[r]
		switch {
		case f.named[r]:
			f.rep[r] = r
		case cur < 0 || betterName(f.names[i], f.keys[i], f.names[cur], f.keys[cur]):
			f.rep[r] = int32(i)
		}
	}
	for i := range f.keys {
		f.rep[i] = f.rep[f.find(int32(i))]
	}
}

func betterName(n, k, curN, curK string) bool {
	if len(n) != len(curN) {
		return len(n) < len(curN)
	}
	return k < curK
}

// keep turns a resistor that would join two named nets into a device.
func (f *Folding) keep(e *Edge, na, nb int32) {
	l := e.Loc
	f.Diags.Addf("CMP-W-FOLD-MERGES-NETS", &l, "parasitic %s %s joins nets %s and %s; kept as a device (a designed element classified as parasitic?)",
		map[bool]string{true: "inductor", false: "resistor"}[e.Inductor], e.Name, f.names[na], f.names[nb])
	el := ir.Element{Name: e.Name, Prefix: "r", Kind: ir.KindRes, Parasitic: true, Loc: e.Loc,
		Nodes: []string{f.names[na], f.names[nb]}}
	if f.key(e.Nodes[0]) != f.keys[na] || f.key(e.Nodes[1]) != f.keys[nb] {
		el.Written = []string{e.Nodes[0], e.Nodes[1]}
	}
	if e.Inductor {
		el.Prefix, el.Kind = "l", ir.KindInd
	}
	v := e.Value
	el.Value = &v
	f.Kept = append(f.Kept, el)
}

// Net returns the net a node of a designed element belongs to, and
// whether folding changed it. file describes the element's file.
func (f *Folding) Net(node string, file *File) (string, bool) {
	if !f.rules.Fold {
		return node, false
	}
	k := f.key(node)
	if net, ok := f.sc.Pins[k]; ok {
		i := f.resolve(net)
		return f.names[f.rep[f.find(i)]], true
	}
	name, _ := file.Candidate(node, f.rules)
	ck := f.key(name)
	i, ok := f.ids[ck]
	if !ok {
		return node, false
	}
	r := f.rep[f.find(i)]
	if f.keys[r] == k {
		return node, false
	}
	return f.names[r], true
}

// probe lists the candidate keys that resolve to the nets of
// Rules.Probe for this scope (first pass of a re-scan).
func (f *Folding) probe(rules *Rules) {
	nets := rules.Probe[f.sc.Name]
	if len(nets) == 0 {
		return
	}
	for i, k := range f.keys {
		if nets[f.keys[f.rep[f.find(f.resolve(k))]]] {
			f.P.Members = append(f.P.Members, f.keys[i])
		}
	}
	sort.Strings(f.P.Members)
}

// collect resolves the capacitors kept by Rules.Collect to net pairs
// (second pass of a re-scan): every contributor is listed.
func (f *Folding) collect(rules *Rules) {
	if rules.Collect == nil {
		return
	}
	pairs := map[[2]int32]int{}
	use := f.mirrorSections()
	for _, r := range f.sc.Runs {
		for i := range r.Collected {
			c := &r.Collected[i]
			if c.S != "" && use[[2]string{c.A, c.B}] != c.S {
				continue // mirrored (REQ-DIA-014)
			}
			x, y := f.rep[f.find(f.resolve(f.key(c.A)))], f.rep[f.find(f.resolve(f.key(c.B)))]
			if x == y {
				continue
			}
			if f.keys[y] < f.keys[x] {
				x, y = y, x
			}
			i, ok := pairs[[2]int32{x, y}]
			if !ok {
				i = len(f.P.Collected)
				pairs[[2]int32{x, y}] = i
				f.P.Collected = append(f.P.Collected, ir.CapPair{Nets: [2]string{f.names[x], f.names[y]}})
			}
			p := &f.P.Collected[i]
			p.Sum.Add(c.C.Value)
			p.Count++
			p.Top = append(p.Top, c.C)
		}
	}
	for i := range f.P.Collected {
		sort.SliceStable(f.P.Collected[i].Top, func(a, b int) bool {
			return before(f.P.Collected[i].Top[a], f.P.Collected[i].Top[b])
		})
	}
}
