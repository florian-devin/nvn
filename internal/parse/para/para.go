// Package para classifies parasitic elements and reduces them while their
// chunk is parsed: resistors and inductors are folded into the nets of
// their nodes, capacitors are summed per net pair. The elements themselves
// are never stored (specs/comparison/reduction.md#streaming-reduction,
// ADR-0007).
//
// A chunk only knows candidate names for the nodes it sees: a sub-node is
// replaced by its base name, other nodes are kept as they are. Fold, run
// once the side is parsed, resolves candidates to nets (DSPF membership,
// naming, then a union-find over the remaining resistor network) and
// re-aggregates the capacitors per net pair.
package para

import (
	"regexp"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
)

// Rules are the parasitic options of a side.
type Rules struct {
	// Fold is parasitic_resistors = fold (default); with keep, parasitic
	// resistors and inductors stay elements and nodes are not folded.
	Fold bool
	// MinCap drops the net pairs of a cell whose parasitic capacitance is
	// below this value; a comparison applies min_cap itself, to the pairs
	// of the flat nets (REQ-CMP-035).
	MinCap float64
	// Top is the number of contributors kept per net pair
	// (top_contributors).
	Top int
	// Subnode splits a sub-node into its base name (subnode_pattern).
	Subnode func(string) (string, bool)
	// Magic is set when subnode_pattern is the default: the sub-nodes of
	// the files written by Magic (File.Magic) are recognised too.
	Magic bool
	// Name matches parasitic element names (parasitic_name_patterns).
	Name func(string) bool

	// NetsOnly leaves out the values of the parasitic elements that have a
	// number: only the nets they join are kept (Parasitics.Nodes). It is
	// for a reader of the connections alone, such as nvn trace.
	NetsOnly bool

	// Probe and Collect drive the capacitance re-scan
	// (specs/comparison/capacitance.md#aggregation-per-side), which reads a
	// side twice. Probe maps a scope name ("" for the top level) to the
	// keys of nets: Fold lists in Parasitics.Members every candidate key
	// that resolves to one of them. Collect holds candidate keys: every
	// capacitor whose two candidates are in it is kept, and Fold lists it
	// in Parasitics.Collected, per resolved net pair, with no limit.
	Probe   map[string]map[string]bool
	Collect map[string]bool
}

// Collected is a capacitor kept for the re-scan, by candidate names. S
// is the key of the SPEF section net that lists it, "" elsewhere.
type Collected struct {
	A, B string
	S    string
	C    ir.Contributor
}

// DefaultTop is the default number of contributors kept per pair.
const DefaultTop = 16

// DefaultSubnodePattern is the default subnode_pattern. In a file written
// by Magic, A.n2 is a sub-node too: anywhere else it is the net n2 of the
// instance A of a flattened netlist.
const DefaultSubnodePattern = `^(.+?)[:#](\d+)$`

// DefaultNamePatterns are the default parasitic_name_patterns.
var DefaultNamePatterns = []string{`(?i)^[rc]_par`, `(?i)^[rc]_\d+$`}

// DefaultRules returns the default rules.
func DefaultRules() Rules {
	return Rules{Fold: true, Top: DefaultTop, Subnode: defaultSubnode, Magic: true, Name: defaultName}
}

// defaultSubnode is DefaultSubnodePattern without a regular expression:
// the hot path of the parser never runs one (BL:3, BL#3).
func defaultSubnode(s string) (string, bool) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) || i == 0 {
		return "", false
	}
	if i--; i == 0 || s[i] != ':' && s[i] != '#' {
		return "", false
	}
	return s[:i], true
}

// magicSubnode splits a sub-node of Magic: A.n2.
func magicSubnode(s string) (string, bool) {
	i := strings.LastIndex(s, ".n")
	if i <= 0 || !digits(s[i+2:]) {
		return "", false
	}
	return s[:i], true
}

// defaultName is DefaultNamePatterns without a regular expression.
func defaultName(s string) bool {
	if len(s) < 3 || s[0]|0x20 != 'r' && s[0]|0x20 != 'c' || s[1] != '_' {
		return false
	}
	if len(s) >= 5 && strings.EqualFold(s[2:5], "par") {
		return true
	}
	for i := 2; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// SubnodeMatcher compiles a subnode_pattern: the first group is the base
// name.
func SubnodeMatcher(pattern string) (func(string) (string, bool), error) {
	if pattern == "" || pattern == DefaultSubnodePattern {
		return defaultSubnode, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	return func(s string) (string, bool) {
		m := re.FindStringSubmatch(s)
		if len(m) < 2 || m[1] == "" {
			return "", false
		}
		return m[1], true
	}, nil
}

// NameMatcher compiles parasitic_name_patterns.
func NameMatcher(patterns []string) (func(string) bool, error) {
	if patterns == nil {
		return defaultName, nil
	}
	var res []*regexp.Regexp
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, err
		}
		res = append(res, re)
	}
	return func(s string) bool {
		for _, re := range res {
			if re.MatchString(s) {
				return true
			}
		}
		return false
	}, nil
}

// File is what the chunks of a file need to know about it.
type File struct {
	// Banner is set when the file's leading comments name an extraction
	// tool: its R, C and L elements without a model are parasitic.
	Banner bool
	// Magic is set when that tool is Magic, whose sub-nodes are A.n2.
	Magic bool
	// DSPF is set for a DSPF file; Delim is its delimiter (*|DELIMITER).
	DSPF  bool
	Delim byte
	// Spectre names are case-sensitive.
	Spectre bool
}

// Kinds of candidate names.
const (
	candRaw  uint8 = iota // the node itself
	candBase              // base name by subnode_pattern (naming)
	candDSPF              // base name by the DSPF delimiter: net<delim>index
)

// Candidate returns the candidate net of a node: its base name for a
// sub-node (DSPF naming net<delim>index first in DSPF files, then
// subnode_pattern), the node itself otherwise.
func (f *File) Candidate(node string, rules *Rules) (name string, kind uint8) {
	if f.DSPF {
		if i := strings.LastIndexByte(node, f.Delim); i > 0 && i < len(node)-1 && digits(node[i+1:]) {
			return node[:i], candDSPF
		}
	}
	if rules.Subnode != nil {
		if b, ok := f.subnode(node, rules); ok {
			return b, candBase
		}
	}
	return node, candRaw
}

func (f *File) subnode(node string, rules *Rules) (string, bool) {
	if f.Magic && rules.Magic {
		if b, ok := magicSubnode(node); ok {
			return b, true
		}
	}
	return rules.Subnode(node)
}

// IsSubnode reports whether a node is a sub-node for the parasitic rule:
// it contains the DSPF delimiter, or matches subnode_pattern.
func (f *File) IsSubnode(node string, rules *Rules) bool {
	if f.DSPF && strings.IndexByte(node, f.Delim) > 0 {
		return true
	}
	if rules.Subnode != nil {
		_, ok := f.subnode(node, rules)
		return ok
	}
	return false
}

// key returns the identity key of a name.
func (f *File) key(name string) string {
	if f.Spectre {
		return name
	}
	return lower(name)
}

// lower is strings.ToLower without an allocation for names that are
// already in lower case.
func lower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' || c >= 0x80 {
			return strings.ToLower(s)
		}
	}
	return s
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// NamedLike reports whether a node is named base<delim>index.
func NamedLike(node string, delim byte) bool {
	i := strings.LastIndexByte(node, delim)
	return i > 0 && digits(node[i+1:])
}

// FollowsNaming reports whether node is net<delim>index for the given net
// (DSPF *|S records that follow it need not be remembered).
func FollowsNaming(node, net string, delim byte, spectre bool) bool {
	i := strings.LastIndexByte(node, delim)
	if i <= 0 || !digits(node[i+1:]) {
		return false
	}
	if spectre {
		return node[:i] == net
	}
	return strings.EqualFold(node[:i], net)
}

// Key is what a run knows about one candidate name.
type Key struct {
	Name string // spelling of the first occurrence
	// Raw is set when the name appeared as a node itself; Base (DSPF)
	// when it was the base name of a sub-node by subnode_pattern (by the
	// DSPF delimiter).
	Raw, Base, DSPF bool
	// InDSPF is set when the name appeared in a DSPF file.
	InDSPF bool
	// Endpoints counts element ends by candidate kind.
	RawEnds, BaseEnds, DSPFEnds int64
	First                       ir.Loc
}

// Pair is the aggregate of the capacitors between two candidate names.
type Pair struct {
	Sum   ir.CapSum
	Count int64
	Top   []ir.Contributor
}

// Edge is a parasitic resistor or inductor whose ends have different
// candidate names: it is folded, or kept, once nets are known.
type Edge struct {
	A, B     string // keys
	Name     string
	Nodes    [2]string // as written
	Value    ir.Value
	M        ir.Value
	HasM     bool
	Inductor bool
	Loc      ir.Loc
}

// Res is the total resistance of the resistors folded in a chunk into
// one candidate name (both ends have it), per candidate key.
type Res struct {
	Sum   ir.ResSum
	Count int64
}

// Deferred is a parasitic capacitor, or a resistor folded in its chunk
// (Res), whose value is an expression: it is evaluated when the side's
// parameters are known.
type Deferred struct {
	A, B  string
	Name  string
	Value ir.Value
	M     ir.Value
	HasM  bool
	Res   bool
	Loc   ir.Loc
}

// Run is the aggregate of the parasitic elements of one run of elements.
type Run struct {
	Resistors, Inductors, Capacitors int64
	// SameNet counts resistors and inductors folded in the chunk (both
	// ends have the same candidate); IntraNet the capacitors whose ends
	// have the same candidate.
	SameNet, IntraNet int64
	Keys              map[string]*Key
	Pairs             map[[2]string]*Pair
	// Mirrors aggregates the SPEF coupling capacitors per candidate pair
	// and section net key [a, b, section], a < b (REQ-DIA-014): Fold
	// counts those of one section only when both nets list the pair.
	Mirrors map[[3]string]*Pair
	// Res sums the resistors folded in the chunk per candidate key
	// (REQ-CMP-063).
	Res map[string]*Res
	// Folded holds the keys of Res instead, with Rules.NetsOnly.
	Folded   map[string]bool
	Edges    []Edge
	Deferred []Deferred
	// Collected are the capacitors kept for a re-scan (Rules.Collect).
	Collected []Collected
}

// Empty reports whether the run holds no parasitic element.
func (r *Run) Empty() bool { return r == nil || r.Resistors+r.Inductors+r.Capacitors == 0 }

// Shift adds a line offset to every location of the run (chunk-relative
// locations are fixed up after the parse).
func (r *Run) Shift(fix func(*ir.Loc)) {
	for _, k := range r.Keys {
		fix(&k.First)
	}
	for _, p := range r.Pairs {
		for i := range p.Top {
			fix(&p.Top[i].Loc)
		}
	}
	for _, p := range r.Mirrors {
		for i := range p.Top {
			fix(&p.Top[i].Loc)
		}
	}
	for i := range r.Edges {
		fix(&r.Edges[i].Loc)
	}
	for i := range r.Collected {
		fix(&r.Collected[i].C.Loc)
	}
	for i := range r.Deferred {
		fix(&r.Deferred[i].Loc)
	}
}

// Element is a parasitic element handed to a Reducer.
type Element struct {
	Name  string
	Kind  byte // 'r', 'c', 'l'
	Nodes [2]string
	Value ir.Value // c, r or l
	M     ir.Value // multiplier, when HasM
	HasM  bool
	Loc   ir.Loc
	// Section is the name of the SPEF net whose section lists a
	// capacitor, "" elsewhere (REQ-DIA-014).
	Section string
}

// Reducer reduces the parasitic elements of a chunk into runs.
type Reducer struct {
	Rules *Rules
	File  *File
}

// Parasitic applies the parasitic rules (REQ-PAR-035) that do not depend
// on the DSPF section: banner, sub-node and name rules. noModel tells
// whether the element has no model.
func (rd *Reducer) Parasitic(name string, nodes []string, noModel bool) bool {
	if rd.File.Banner && noModel {
		return true
	}
	for _, n := range nodes {
		if rd.File.IsSubnode(n, rd.Rules) {
			return true
		}
	}
	return noModel && rd.Rules.Name != nil && rd.Rules.Name(name)
}

func (rd *Reducer) cand(r *Run, node string, e *Element) string {
	name, kind := node, candRaw
	if rd.Rules.Fold {
		name, kind = rd.File.Candidate(node, rd.Rules)
	}
	k := rd.File.key(name)
	info := r.Keys[k]
	if info == nil {
		if r.Keys == nil {
			r.Keys = map[string]*Key{}
		}
		k = strings.Clone(k)
		info = &Key{Name: strings.Clone(name), First: e.Loc}
		r.Keys[k] = info
	}
	switch kind {
	case candRaw:
		info.Raw = true
		info.RawEnds++
	case candBase:
		info.Base = true
		info.BaseEnds++
	case candDSPF:
		info.DSPF = true
		info.DSPFEnds++
	}
	info.InDSPF = info.InDSPF || rd.File.DSPF
	return k
}

// Add reduces a parasitic element into a run.
func (rd *Reducer) Add(r *Run, e *Element) {
	a := rd.cand(r, e.Nodes[0], e)
	b := rd.cand(r, e.Nodes[1], e)
	switch e.Kind {
	case 'c':
		r.Capacitors++
		if !e.Value.IsNum || e.HasM && !e.M.IsNum {
			r.Deferred = append(r.Deferred, Deferred{A: a, B: b, Name: strings.Clone(e.Name),
				Value: cloneValue(e.Value), M: cloneValue(e.M), HasM: e.HasM, Loc: e.Loc})
			return
		}
		if rd.Rules.NetsOnly && e.Section == "" {
			return // SPEF sections are still checked against each other
		}
		c := e.Value.Num
		if e.HasM {
			c *= e.M.Num
		}
		if e.Section != "" && a != b {
			rd.addMirror(r, a, b, rd.File.key(e.Section), e.Name, c, e.Loc)
			return
		}
		rd.addCap(r, a, b, e.Name, c, e.Loc)
	default:
		if e.Kind == 'l' {
			r.Inductors++
		} else {
			r.Resistors++
		}
		if a == b {
			r.SameNet++
			if e.Kind == 'r' {
				rd.addRes(r, a, e)
			}
			return
		}
		r.Edges = append(r.Edges, Edge{A: a, B: b, Name: strings.Clone(e.Name),
			Nodes: [2]string{strings.Clone(e.Nodes[0]), strings.Clone(e.Nodes[1])},
			Value: cloneValue(e.Value), M: cloneValue(e.M), HasM: e.HasM, Inductor: e.Kind == 'l', Loc: e.Loc})
	}
}

// ResValue is the resistance a parasitic resistor adds to its net: r / m
// (REQ-CMP-063). ok is false when a value is not numeric.
func ResValue(v, m ir.Value, hasM bool) (r float64, ok bool) {
	if !v.IsNum || hasM && !m.IsNum {
		return 0, false
	}
	r = v.Num
	if hasM && m.Num != 0 {
		r /= m.Num
	}
	return r, true
}

func numeric(v, m ir.Value, hasM bool) bool {
	_, ok := ResValue(v, m, hasM)
	return ok
}

// addRes adds a resistor whose two ends have the candidate a to its
// resistance sum; an expression value is deferred.
func (rd *Reducer) addRes(r *Run, a string, e *Element) {
	v, ok := ResValue(e.Value, e.M, e.HasM)
	if !ok {
		if e.Value.Raw != "" || e.Value.Expr != nil {
			r.Deferred = append(r.Deferred, Deferred{A: a, B: a, Name: strings.Clone(e.Name),
				Value: cloneValue(e.Value), M: cloneValue(e.M), HasM: e.HasM, Res: true, Loc: e.Loc})
		}
		return
	}
	if rd.Rules.NetsOnly {
		if r.Folded == nil {
			r.Folded = map[string]bool{}
		}
		r.Folded[a] = true
		return
	}
	if r.Res == nil {
		r.Res = map[string]*Res{}
	}
	s := r.Res[a]
	if s == nil {
		s = &Res{}
		r.Res[a] = s
	}
	s.Sum.Add(v)
	s.Count++
}

func cloneValue(v ir.Value) ir.Value {
	v.Raw = strings.Clone(v.Raw)
	v.Str = strings.Clone(v.Str)
	return v
}

// addCap adds a capacitor of value c between candidates a and b.
func (rd *Reducer) addCap(r *Run, a, b, name string, c float64, loc ir.Loc) {
	if a == b {
		r.IntraNet++
		return
	}
	if b < a {
		a, b = b, a
	}
	if r.Pairs == nil {
		r.Pairs = map[[2]string]*Pair{}
	}
	p := r.Pairs[[2]string{a, b}]
	if p == nil {
		p = &Pair{}
		r.Pairs[[2]string{a, b}] = p
	}
	p.Sum.Add(c)
	p.Count++
	keepTop(&p.Top, ir.Contributor{Name: name, Value: c, Loc: loc}, rd.Rules.Top, true)
	if col := rd.Rules.Collect; col != nil && col[rd.File.key(a)] && col[rd.File.key(b)] {
		r.Collected = append(r.Collected, Collected{A: strings.Clone(a), B: strings.Clone(b),
			C: ir.Contributor{Name: strings.Clone(name), Value: c, Loc: loc}})
	}
}

// addMirror adds a SPEF coupling capacitor listed in the section of the
// net with key s.
func (rd *Reducer) addMirror(r *Run, a, b, s, name string, c float64, loc ir.Loc) {
	if b < a {
		a, b = b, a
	}
	if r.Mirrors == nil {
		r.Mirrors = map[[3]string]*Pair{}
	}
	k := [3]string{a, b, s}
	p := r.Mirrors[k]
	if p == nil {
		k[2] = strings.Clone(s)
		p = &Pair{}
		r.Mirrors[k] = p
	}
	p.Sum.Add(c)
	p.Count++
	keepTop(&p.Top, ir.Contributor{Name: name, Value: c, Loc: loc}, rd.Rules.Top, true)
	if col := rd.Rules.Collect; col != nil && col[rd.File.key(a)] && col[rd.File.key(b)] {
		r.Collected = append(r.Collected, Collected{A: strings.Clone(a), B: strings.Clone(b), S: k[2],
			C: ir.Contributor{Name: strings.Clone(name), Value: c, Loc: loc}})
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// before orders contributors: larger |value| first, then source order.
func before(x, y ir.Contributor) bool {
	if ax, ay := abs(x.Value), abs(y.Value); ax != ay {
		return ax > ay
	}
	if x.Loc.File != y.Loc.File {
		return x.Loc.File < y.Loc.File
	}
	if x.Loc.Line != y.Loc.Line {
		return x.Loc.Line < y.Loc.Line
	}
	return x.Name < y.Name
}

// keepTop inserts c into the sorted list of the n largest contributors.
// clone copies the name of a contributor that is kept.
func keepTop(top *[]ir.Contributor, c ir.Contributor, n int, clone bool) {
	t := *top
	if n <= 0 || len(t) == n && !before(c, t[n-1]) {
		return
	}
	if clone {
		c.Name = strings.Clone(c.Name)
	}
	i := sort.Search(len(t), func(i int) bool { return before(c, t[i]) })
	if len(t) < n {
		t = append(t, ir.Contributor{})
	}
	copy(t[i+1:], t[i:len(t)-1])
	t[i] = c
	*top = t
}
