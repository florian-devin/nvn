// Package elab elaborates a parsed netlist against its top cell: it
// chooses the top cell, evaluates parameters per instance, decides black
// boxes and flattens the hierarchy into designed devices on flat nets
// (specs/comparison/hierarchy.md, specs/parsing/intermediate-representation.md#elaborated-design).
package elab

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// MaxDepth limits the hierarchy depth (specs/comparison/hierarchy.md#mode-1-flatten-both-default).
const MaxDepth = 256

// NetID indexes Design.Nets.
type NetID = int32

// NoNet is the net of a pin that is not connected.
const NoNet NetID = -1

// Net is a flat net.
type Net struct {
	Name string `json:"name"` // display form: hierarchical with "." ("XI3.n014")
	// Key identifies the net within its side: the name as written for
	// Spectre, lower case for the SPICE family.
	Key     string   `json:"-"`
	Port    bool     `json:"port,omitempty"`
	Global  bool     `json:"global,omitempty"`
	Ground  bool     `json:"ground,omitempty"`
	Aliases []string `json:"aliases,omitempty"`
	// Internal is set for a net local to an instance (its name has the
	// instance path as prefix).
	Internal bool `json:"-"`
	// Norm is the normalised name, set by normalisation.
	Norm string `json:"-"`
	// Placeholder marks the implicit bulk net of a 3-terminal MOS
	// (REQ-PAR-034): one per device, never a real net.
	Placeholder bool `json:"-"`
	// Res and ResCount are the total resistance of the parasitic
	// resistors folded into the net and their number (REQ-CMP-063).
	Res      ir.ResSum `json:"-"`
	ResCount int64     `json:"-"`
}

// Pin is a device terminal: its role and net.
type Pin struct {
	Role string
	Net  NetID
	// Class is the matching class of a black-box pin declared permutable
	// by pin_swap; "" otherwise (see ClassOf).
	Class string
}

// ClassOf returns the matching class of the pin of a device of kind k:
// permutable pins share one class.
func (p Pin) ClassOf(k ir.DeviceKind) string {
	if p.Class != "" {
		return p.Class
	}
	return PinClass(k, p.Role)
}

// Origin is a source element of a device.
type Origin struct {
	Path string `json:"path"`
	Loc  ir.Loc `json:"loc"`
}

// Param is a device parameter. After normalisation, Name is canonical.
type Param struct {
	Name  string
	Value ir.Value
}

// Device is a designed device of the flat netlist.
type Device struct {
	Path  string        // hierarchical name, "XI3.M0"
	Kind  ir.DeviceKind // nmos, pmos, res, cap, … blackbox
	Model string        // model or black-box cell name as written; "" for plain R/C/L
	Pins  []Pin         // in canonical role order
	// Params are the evaluated parameters; the positional value of R, C,
	// L and sources has the name "" until normalisation.
	Params []Param
	// Spectre is set for a device written in Spectre syntax (its
	// parameter names are case-sensitive).
	Spectre   bool
	Parasitic bool
	// Opaque is set for the instance of a cell that its ports do not
	// describe: it has devices on other nets, so that the instance is
	// not shorted when all its ports are on one net (REQ-CMP-036).
	Opaque bool
	// Merges records how reduction merged other devices into this one
	// (specs/comparison/reduction.md), for the Σ of the summary.
	Merges MergeKind
	Origin []Origin
	// NormPath and ModelKey are set by normalisation: the normalised path
	// and the model key used for matching.
	NormPath string
	ModelKey string
	// Card is the model card selected for the device by normalisation
	// when model cards are compared (REQ-CMP-090): a card number (> 0)
	// of the side's card set, CardNone, or a reason the cards of the
	// device are not compared (CardNoGeometry, …).
	Card int32
}

// Card values of a device that has no selected card.
const (
	// CardNone: no card is loaded for the device's model.
	CardNone int32 = 0
	// CardNoGeometry: the geometry that selects a bin cannot be evaluated.
	CardNoGeometry int32 = -1
	// CardNoBin: no bin of the family contains the geometry.
	CardNoBin int32 = -2
	// CardOverlap: more than one bin contains the geometry.
	CardOverlap int32 = -3
	// CardMixed: the device merges devices with different cards.
	CardMixed int32 = -4
	// CardLocal: the device's model is a card local to a subcircuit,
	// which model card comparison does not cover.
	CardLocal int32 = -5
)

// localModel reports whether a model name resolves to a card defined in
// a subcircuit (cell or an enclosing definition) rather than a global
// one: a model of that name, or a bin of a family of that name.
func localModel(cell *ir.Subckt, name string, spectre bool) bool {
	for c := cell; c != nil; c = c.Parent {
		if len(c.Models) == 0 {
			continue
		}
		if _, ok := c.Models[ir.KeyIn(name, spectre)]; ok {
			return true
		}
		if _, ok := c.Models[ir.Key(name)]; ok {
			return true
		}
		for _, m := range c.Models {
			if m.BinOf != "" && (m.BinOf == name || !m.Spectre && strings.EqualFold(m.BinOf, name)) {
				return true
			}
		}
	}
	return false
}

// MergeKind is a set of reduction merges.
type MergeKind uint8

const (
	// MergedParallel: devices in parallel were merged (w, nf, c or r
	// summed, r as conductances).
	MergedParallel MergeKind = 1 << iota
	// MergedSeries: devices in series were merged (r of series
	// resistors, l of a MOS stack summed).
	MergedSeries
)

// MergeCard records in head the card of a device merged into it.
func MergeCard(head *Device, other *Device) {
	if head.Card != other.Card {
		head.Card = CardMixed
	}
}

// CapPair is the capacitance between two flat nets (Nets[0] < Nets[1],
// or equal for an intra-net pair before it is dropped).
type CapPair struct {
	Nets  [2]NetID
	Sum   ir.CapSum
	Count int64
	Top   []ir.Contributor
}

// SymCap is a parasitic capacitor whose value cannot be evaluated: Coef
// times Factor (REQ-CMP-066).
type SymCap struct {
	Nets   [2]NetID
	Coef   float64
	Factor string
	Name   string
	Loc    ir.Loc
}

// Instance is one expanded subcircuit instance.
type Instance struct {
	Path string `json:"path"`
	Cell string `json:"cell"`
}

// Stats counts what elaboration did.
type Stats struct {
	Instances       int `json:"instances"`
	Devices         int `json:"devices"`
	ExcludedSources int `json:"excluded_sources,omitempty"`
	Mutuals         int `json:"mutual_inductors,omitempty"`
}

// Design is the elaborated, flattened netlist of one side.
type Design struct {
	Side    ir.Side
	Netlist *ir.Netlist
	// Top is the chosen top cell ("" for the implicit top level) and
	// TopReason says which rule chose it (REQ-CMP-020).
	Top       string
	TopReason string
	Nets      []Net
	Devices   []Device
	Caps      []CapPair
	// SymCaps are the parasitic capacitors that Caps cannot hold.
	SymCaps   []SymCap
	Instances []Instance
	// SpiceFamily is set when a file of the side is in a SPICE family
	// dialect (case-insensitive names).
	SpiceFamily bool
	Stats       Stats
	Diags       ir.Diags
	// Fatal is set when the side cannot be compared (ELAB-E-NO-TOP).
	Fatal bool
	// Cancelled is set when Options.Cancelled stopped the elaboration.
	Cancelled bool
}

// Options control elaboration.
type Options struct {
	Top            string // user's top cell; "" = automatic
	ApplyScale     bool
	ExcludeSources bool
	BlackboxCells  []string
	// PinSwap declares permutable pins of black-box cells.
	PinSwap []classify.PinSwap
	// PinSwapOwn marks the PinSwap items this side declared (nil: all).
	// A comparison gives both sides the union of their items; only the
	// side that declared an item reports it when it does nothing.
	PinSwapOwn []bool
	// MOSNames reads the black boxes of these masters (by ir.Key) as
	// transistors of the given kind: ambiguous names that the other side
	// of a comparison reads as transistors.
	MOSNames   map[string]ir.DeviceKind
	Rules      []classify.Rule
	TopContrib int
	Pool       *parallel.Pool
	// Cell, when set, is elaborated as the top cell (per-subcircuit mode).
	Cell *ir.Subckt
	// Leaves keeps the subcircuit instances of the top cell as black-box
	// devices whose model is the path of the instantiated cell
	// (per-subcircuit mode).
	Leaves bool
	// CapHook, when set, is called for every parasitic capacitance pair of
	// a cell body as it is placed: the cell, the part of its body (the index in
	// AllParasitics), the instance path ("" at the
	// top), the pair's local net names and the keys of the flat nets they
	// land on, and the multiplier of the instance. It is called from
	// several workers (capacitance re-scan).
	CapHook func(cell *ir.Subckt, part int, prefix string, local [2]string, flat [2]string, mult float64)
	// ExprHook is called likewise for every parasitic capacitor whose
	// value depends on the parameters of its cell, with the factor of a
	// value that cannot be evaluated.
	ExprHook func(flat [2]string, c ir.Contributor, factor string)
	// NetsOnly does not evaluate the parameters of the transistors, for a
	// reader of the connections alone (nvn trace).
	NetsOnly bool
	// AllCells makes Cells list every definition, walked from
	// every root, instead of the cells below one top cell (REQ-CMP-022).
	AllCells bool
	// NamedCells compares definitions named like a device
	// (nch_rf) as cells instead of black boxes: the macro-model wrappers
	// of a library comparison (REQ-CMP-087).
	NamedCells bool
	// Cancelled, when set, is polled while flattening: once it returns
	// true, Elaborate stops and returns an incomplete design with
	// Cancelled set, which the caller discards (REQ-GEN-025).
	Cancelled func() bool
}

// DefaultOptions returns the defaults of the spec.
func DefaultOptions() Options {
	return Options{ApplyScale: true, ExcludeSources: true, Rules: classify.DefaultRules, TopContrib: 16}
}

// shardElements is the number of top-level elements per flattening task,
// fixed so that results do not depend on the number of workers
// (REQ-GEN-038).
const shardElements = 1024

// Elaborate chooses the top cell of nl and flattens it.
func Elaborate(nl *ir.Netlist, o Options) *Design {
	if o.Pool == nil {
		o.Pool = parallel.New(1)
	}
	if o.TopContrib <= 0 {
		o.TopContrib = 16
	}
	d := &Design{Side: nl.Side, Netlist: nl}
	for _, f := range nl.Files {
		if f.Dialect.SpiceFamily() {
			d.SpiceFamily = true
		}
	}
	e := &elaborator{nl: nl, o: o, d: d}
	e.index()
	var top *ir.Subckt
	if o.Cell != nil {
		top = o.Cell
		d.Top, d.TopReason = o.Cell.Name, "cell"
	} else {
		top = e.chooseTop()
	}
	if top == nil {
		d.Fatal = true
		return d
	}
	e.flatten(top)
	if e.stop.Load() {
		d.Cancelled = true
	}
	return d
}

type elaborator struct {
	nl *ir.Netlist
	o  Options
	d  *Design

	globals map[string]bool // keys of global nets (both spellings)
	scale   float64
	// counts memoises the flattened device count of a cell for top
	// selection; -1 while being counted (recursion).
	counts map[*ir.Subckt]int
	stop   atomic.Bool // cancelled
	// opaqueCells memoises opaque.
	opaqueMu    sync.Mutex
	opaqueCells map[*ir.Subckt]bool
}

// cancelCheck is the number of elements a shard expands between two
// cancellation polls; a shard also polls at its first element.
const cancelCheck = 4096

func (e *elaborator) index() {
	e.globals = map[string]bool{"0": true}
	for _, g := range e.nl.Globals {
		e.globals[g] = true
		e.globals[ir.Key(g)] = true
	}
	e.scale = 1
	if v, ok := e.nl.Options["scale"]; ok && v.IsNum && v.Num > 0 {
		e.scale = v.Num
	}
	if v, ok := e.nl.Options["cdl.scale"]; ok && strings.Contains(strings.ToLower(v.Str+v.Raw), "micron") {
		e.scale = 1e-6
	}
}

// child returns the subcircuit an instance element refers to.
func (e *elaborator) child(s *ir.Subckt, el *ir.Element) *ir.Subckt {
	for c := s; c != nil; c = c.Parent {
		if d := lookupSub(c.Subckts, el.Master, el.Spectre); d != nil {
			return d
		}
	}
	return lookupSub(e.nl.Subckts, el.Master, el.Spectre)
}

func lookupSub(m map[string]*ir.Subckt, name string, spectre bool) *ir.Subckt {
	if spectre {
		if d, ok := m[name]; ok && d.Spectre {
			return d
		}
		if d, ok := m[ir.Key(name)]; ok && !d.Spectre {
			return d
		}
		return nil
	}
	if d, ok := m[ir.Key(name)]; ok {
		return d
	}
	if d, ok := m[name]; ok && d.Spectre {
		return d
	}
	return nil
}

// allSubckts lists every definition (nested ones too) in key order.
func (e *elaborator) allSubckts() []*ir.Subckt {
	var out []*ir.Subckt
	var walk func(m map[string]*ir.Subckt)
	walk = func(m map[string]*ir.Subckt) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, m[k])
			walk(m[k].Subckts)
		}
	}
	walk(e.nl.Subckts)
	return out
}

func (e *elaborator) blackbox(s *ir.Subckt) bool {
	if s.Body != ir.BodyFull || len(s.Elements) == 0 && len(s.Subckts) == 0 && len(s.AllParasitics()) == 0 {
		return true
	}
	if _, ok := classify.KindFromName(e.o.Rules, s.Name); ok && !e.o.NamedCells {
		return true
	}
	return s.Matches(e.o.BlackboxCells)
}

func isSource(k ir.DeviceKind) bool { return k == ir.KindVSrc || k == ir.KindISrc }

// chooseTop applies REQ-CMP-020.
// roots returns the root cells: top-level definitions that no cell
// instantiates and that are not black boxes, in name order.
func (e *elaborator) roots() []*ir.Subckt {
	nl := e.nl
	used := map[*ir.Subckt]bool{}
	all := e.allSubckts()
	for _, s := range append([]*ir.Subckt{nl.Top}, all...) {
		for i := range s.Elements {
			el := &s.Elements[i]
			if el.Kind == ir.KindInstance || el.Kind == ir.KindBlackBox || el.Master != "" {
				if c := e.child(s, el); c != nil && c != s {
					used[c] = true
				}
			}
		}
	}
	var roots []*ir.Subckt
	for _, s := range all {
		if s.Parent == nil && !used[s] && !e.blackbox(s) {
			roots = append(roots, s)
		}
	}
	return roots
}

// decidedTop returns the top cell chosen by the rules that do not depend
// on the roots (user choice, DSPF design, top-level elements), and
// whether one of them applied (REQ-CMP-020 rules 1 to 3).
func (e *elaborator) decidedTop() (*ir.Subckt, bool) {
	nl := e.nl
	if e.o.Top != "" {
		if s := lookupSub(nl.Subckts, e.o.Top, false); s != nil {
			e.d.Top, e.d.TopReason = s.Name, "user"
			return s, true
		}
		if s := lookupSub(nl.Subckts, e.o.Top, true); s != nil {
			e.d.Top, e.d.TopReason = s.Name, "user"
			return s, true
		}
		e.d.Diags.Addf("ELAB-E-NO-TOP", nil, "side %s: top cell %s is not defined", nl.Side, e.o.Top)
		return nil, true
	}
	if nl.DSPF != nil {
		name := strings.Trim(nl.DSPF.Header["DESIGN"], "\" ")
		if s := lookupSub(nl.Subckts, name, false); name != "" && s != nil {
			e.d.Top, e.d.TopReason = s.Name, "dspf-design"
			return s, true
		}
	}
	for _, el := range nl.Top.Elements {
		if !isSource(el.Kind) {
			e.d.Top, e.d.TopReason = "", "implicit"
			return nl.Top, true
		}
	}
	return nil, false
}

// entryStem is the name of the first entry file without its extensions.
func (e *elaborator) entryStem() string {
	for _, f := range e.nl.Files {
		if f.IsEntry() {
			stem := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
			return strings.TrimSuffix(stem, filepath.Ext(stem)) // x.cir.gz
		}
	}
	return ""
}

// NoTop returns the root cells of a side that has no top cell: several
// roots, none named like the entry file, and no user top, DSPF design or
// top-level element to decide (REQ-CMP-022). It returns nil when the side has a top cell.
func NoTop(nl *ir.Netlist, o Options) []string {
	e := &elaborator{nl: nl, o: o, d: &Design{Side: nl.Side, Netlist: nl}}
	e.index()
	if _, ok := e.decidedTop(); ok {
		return nil
	}
	roots := e.roots()
	if len(roots) < 2 {
		return nil
	}
	// A root named like the entry file is its top cell (top.sp defining
	// top and a spare cell).
	if stem := e.entryStem(); stem != "" {
		for _, r := range roots {
			if strings.EqualFold(r.Name, stem) {
				return nil
			}
		}
	}
	names := make([]string, len(roots))
	for i, r := range roots {
		names[i] = r.Name
	}
	return names
}

func (e *elaborator) chooseTop() *ir.Subckt {
	nl := e.nl
	if s, ok := e.decidedTop(); ok {
		return s
	}
	roots := e.roots()
	switch len(roots) {
	case 0:
		e.d.Diags.Addf("ELAB-E-NO-TOP", nil, "side %s: no top cell (no element at the top level and no subcircuit that is not instantiated)", nl.Side)
		return nil
	case 1:
		e.d.Top, e.d.TopReason = roots[0].Name, "only-root"
		return roots[0]
	}
	stem := e.entryStem()
	var best *ir.Subckt
	reason := ""
	for _, s := range roots {
		if strings.EqualFold(s.Name, stem) {
			best, reason = s, "file-stem"
			break
		}
	}
	if best == nil {
		for _, s := range roots {
			if stem != "" && strings.HasPrefix(strings.ToLower(stem), strings.ToLower(s.Name)) ||
				stem != "" && strings.HasPrefix(strings.ToLower(s.Name), strings.ToLower(stem)) {
				best, reason = s, "file-stem-prefix"
				break
			}
		}
	}
	if best == nil {
		e.counts = map[*ir.Subckt]int{}
		bestN := -1
		for _, s := range roots {
			if n := e.count(s, 0); n > bestN {
				best, bestN = s, n
			}
		}
		reason = "most-devices"
	}
	names := make([]string, len(roots))
	for i, r := range roots {
		names[i] = r.Name
	}
	e.d.Diags.Addf("ELAB-W-MULTI-TOP", nil, "side %s: several top cell candidates (%s); %s chosen (%s)", nl.Side, strings.Join(names, ", "), best.Name, reason)
	e.d.Top, e.d.TopReason = best.Name, reason
	return best
}

// count returns the number of flattened devices of a cell (memoised).
func (e *elaborator) count(s *ir.Subckt, depth int) int {
	if n, ok := e.counts[s]; ok {
		return max(n, 0)
	}
	if depth > MaxDepth {
		return 0
	}
	e.counts[s] = -1
	n := 0
	for i := range s.Elements {
		el := &s.Elements[i]
		if el.Kind == ir.KindInstance {
			if c := e.child(s, el); c != nil && e.counts[c] != -1 {
				n += e.count(c, depth+1)
			}
			continue
		}
		n++
	}
	e.counts[s] = n
	return n
}

// global scope, rebuilt from the netlist: parameters, functions and -D
// overrides, as the parser evaluated them.
func (e *elaborator) globalScope() *expr.Scope {
	g := expr.NewScope(nil, true)
	defineFuncs(g, e.nl.Funcs)
	defineValue(g, e.nl.Params)
	e.defineOverrides(g)
	return g
}

// defineOverrides defines the -D parameters.
func (e *elaborator) defineOverrides(g *expr.Scope) {
	for k, v := range e.nl.Options {
		if name, ok := strings.CutPrefix(k, "define."); ok {
			switch {
			case v.IsNum:
				g.DefineValue(name, v.Num)
			case v.Expr != nil:
				g.Define(name, v.Expr)
			}
			g.Override(name)
		}
	}
}

func defineFuncs(s *expr.Scope, defs []ir.FuncDef) {
	for i := range defs {
		if f := defs[i].Func; f != nil {
			s.DefineFunc(f)
		}
	}
}

func defineValue(s *expr.Scope, defs []ir.ParamDef) {
	for _, p := range defs {
		switch {
		case p.Default.IsNum:
			s.DefineValue(p.Name, p.Default.Num)
		case p.Default.Expr != nil:
			s.Define(p.Name, p.Default.Expr)
		}
	}
}

// flatten expands the top cell. Top-level elements are split into fixed
// shards expanded in parallel, each with its own scopes and local net
// table; shards are merged in order, so that net and device order do not
// depend on the number of workers (REQ-GEN-038).
func (e *elaborator) flatten(top *ir.Subckt) {
	shards := parallel.Shards(len(top.Elements), shardElements)
	if len(shards) == 0 {
		shards = [][2]int{{0, 0}}
	}
	outs := make([]*shard, len(shards))
	e.o.Pool.For(len(shards), func(i int) {
		sh := newShard(e)
		scope := e.topScope(sh.global, top)
		ctx := &frame{cell: top, scope: scope, mult: 1}
		if i == 0 {
			for _, p := range top.Ports {
				id := sh.net(ctx, p, top.Spectre)
				sh.nets[id].Port = true
			}
		}
		sh.body(ctx, shards[i][0], shards[i][1], 0, i == 0)
		outs[i] = sh
	})
	e.merge(outs)
}

// topScope is the scope of a cell elaborated as the top cell: its own
// parameters with their defaults, which -D replaces, as nothing else can
// set them. A nested definition (per-subcircuit mode) sees those of the
// cells that enclose it in the same way (REQ-PAR-022).
func (e *elaborator) topScope(global *expr.Scope, c *ir.Subckt) *expr.Scope {
	if c == nil {
		return global
	}
	scope := e.topScope(global, c.Parent)
	if len(c.Params) > 0 || len(c.Funcs) > 0 {
		scope = expr.NewScope(scope, !c.Spectre)
		defineFuncs(scope, c.Funcs)
		defineValue(scope, c.Params)
		e.defineOverrides(scope)
	}
	return scope
}

// frame is one cell being expanded.
type frame struct {
	cell   *ir.Subckt
	prefix string // instance path, "" at the top
	pkey   string // key of the instance path
	ports  map[string]int32
	scope  *expr.Scope
	mult   float64
	// parentFrame is the frame of the instantiating cell (recursion check,
	// enclosing scopes).
	parentFrame *frame
	// nested caches the scopes of the cells defined inside this one that
	// are instantiated without overrides: they see this frame's parameters.
	nested map[*ir.Subckt]*expr.Scope
}

// definer returns the frame of the cell c is defined in, nil for a
// top-level definition. An instance finds a nested definition through the
// cells that enclose it, so that frame is always on the stack, and only
// once as cells are not recursive.
func definer(f *frame, c *ir.Subckt) *frame {
	if c.Parent == nil {
		return nil
	}
	for ; f != nil; f = f.parentFrame {
		if f.cell == c.Parent {
			return f
		}
	}
	return nil
}

func onStack(f *frame, c *ir.Subckt) bool {
	for ; f != nil; f = f.parentFrame {
		if f.cell == c {
			return true
		}
	}
	return false
}

type shard struct {
	e      *elaborator
	global *expr.Scope
	// cache holds the scopes of the top-level definitions instantiated
	// without overrides.
	cache map[*ir.Subckt]*expr.Scope

	netIdx    map[string]int32
	nets      []Net
	devices   []Device
	caps      map[[2]int32]int
	capList   []CapPair
	instances []Instance
	symCaps   []SymCap
	couplings []coupling
	condDiags []condDiag
	stats     Stats
	diags     ir.Diags
	work      int // elements expanded, for cancellation polls
	// unusedSwap records, per pin_swap rule and cell (lower case), the
	// first device whose pins the rule does not find; reported once.
	unusedSwap map[unusedSwap]ir.Loc
	swapOrder  []unusedSwap
}

type unusedSwap struct {
	rule int
	cell string
}

// stopped reports whether elaboration was cancelled, polling the
// cancellation function every cancelCheck elements.
func (sh *shard) stopped() bool {
	e := sh.e
	if e.stop.Load() {
		return true
	}
	sh.work++
	if sh.work%cancelCheck == 1 && e.o.Cancelled != nil && e.o.Cancelled() {
		e.stop.Store(true)
	}
	return e.stop.Load()
}

func newShard(e *elaborator) *shard {
	return &shard{e: e, global: e.globalScope(), cache: map[*ir.Subckt]*expr.Scope{},
		netIdx: map[string]int32{}, caps: map[[2]int32]int{}}
}

func nodeKey(n string, spectre bool) string { return ir.KeyIn(n, spectre) }

// net returns the shard-local net of node n written in frame f.
func (sh *shard) net(f *frame, n string, spectre bool) int32 {
	k := nodeKey(n, spectre)
	if f.ports != nil {
		if id, ok := f.ports[k]; ok {
			return id
		}
	}
	if sh.e.globals[n] || sh.e.globals[k] {
		return sh.intern("\x00"+ir.Key(n), n, true)
	}
	if f.prefix == "" {
		return sh.intern(k, n, false)
	}
	id := sh.intern(f.pkey+"."+k, f.prefix+"."+n, false)
	sh.nets[id].Internal = true
	return id
}

func (sh *shard) intern(key, name string, global bool) int32 {
	if id, ok := sh.netIdx[key]; ok {
		return id
	}
	id := int32(len(sh.nets))
	sh.netIdx[key] = id
	sh.nets = append(sh.nets, Net{Name: name, Key: key, Global: global})
	return id
}

// paramEnv evaluates an element's expressions in the scope of the cell
// that holds it; a name that scope does not define may be another
// parameter of the same element (REQ-PAR-022).
type paramEnv struct {
	params   []ir.Param
	scope    *expr.Scope
	visiting map[string]bool
}

func (p *paramEnv) Param(name string) (float64, error) {
	if p.scope.Defines(name) {
		return p.scope.Param(name)
	}
	for _, q := range p.params {
		if !strings.EqualFold(q.Name, name) {
			continue
		}
		if q.Value.IsNum {
			return q.Value.Num, nil
		}
		if q.Value.Expr == nil || p.visiting[strings.ToLower(name)] {
			break
		}
		if p.visiting == nil {
			p.visiting = map[string]bool{}
		}
		p.visiting[strings.ToLower(name)] = true
		v, err := expr.Eval(q.Value.Expr, p)
		delete(p.visiting, strings.ToLower(name))
		return v, err
	}
	return p.scope.Param(name)
}

// Definition implements expr.Definer.
func (p *paramEnv) Definition(name string) (*expr.Node, expr.Env, bool) {
	if p.scope.Defines(name) {
		return p.scope.Definition(name)
	}
	k := strings.ToLower(name)
	for _, q := range p.params {
		if !strings.EqualFold(q.Name, name) {
			continue
		}
		if q.Value.Expr == nil || p.visiting[k] {
			break
		}
		// Inside its own definition the name is the one of the scope.
		in := &paramEnv{params: p.params, scope: p.scope, visiting: map[string]bool{k: true}}
		for v := range p.visiting {
			in.visiting[v] = true
		}
		return q.Value.Expr, in, true
	}
	return p.scope.Definition(name)
}

func (p *paramEnv) Func(name string) (*expr.Func, bool) { return p.scope.Func(name) }

// eval returns v evaluated in env; values that cannot be evaluated keep
// their text (REQ-PAR-023).
func (sh *shard) eval(v ir.Value, env expr.Env, l ir.Loc, what string) ir.Value {
	if v.IsNum || v.Expr == nil {
		return v
	}
	n, err := expr.Eval(v.Expr, env)
	if err == nil {
		v.Num, v.IsNum = n, true
		return v
	}
	// An undefined bare name is a string value.
	if v.Expr.Op != expr.OpIdent || !expr.IsUndefined(err) {
		sh.diags.Addf("EXPR-W-UNDEFINED", &l, "%s: %v", what, err)
	}
	// The names that are known are replaced by their values, so that
	// k*number compares as 3*number where k is 3 (REQ-PAR-025).
	if x, named := expr.Fold(v.Expr, env); named {
		v.Expr, v.Raw = x, x.Short()
	}
	return v
}

func isMult(name string) bool {
	switch strings.ToLower(name) {
	case "m", "mult", "multi":
		return true
	}
	return false
}

func (sh *shard) element(f *frame, el *ir.Element, depth int) {
	if sh.stopped() {
		return
	}
	switch el.Kind {
	case ir.KindInstance:
		sh.instance(f, el, depth)
		return
	case ir.KindVSrc, ir.KindISrc:
		if sh.e.o.ExcludeSources {
			sh.stats.ExcludedSources++
			return
		}
	case ir.KindMutual:
		sh.stats.Mutuals++
	}
	path := el.Name
	if f.prefix != "" {
		path = f.prefix + "." + el.Name
	}
	dev := Device{Path: path, Kind: el.Kind, Model: el.Master, Spectre: el.Spectre, Parasitic: el.Parasitic,
		Origin: []Origin{{Path: path, Loc: el.Loc}}}
	if dev.Kind == ir.KindNone {
		dev.Kind = ir.KindOther
	}
	if el.Kind == ir.KindBlackBox {
		if k, ok := sh.e.o.MOSNames[ir.Key(el.Master)]; ok {
			dev.Kind = k
		}
	}
	if el.Master != "" && localModel(f.cell, el.Master, el.Spectre) {
		dev.Card = CardLocal
	}
	env := &paramEnv{params: el.Params, scope: f.scope}
	if el.Value != nil {
		dev.Params = append(dev.Params, Param{Name: "", Value: sh.eval(*el.Value, env, el.Loc, el.Name)})
	}
	stimulus := el.Kind == ir.KindVSrc || el.Kind == ir.KindISrc || el.Kind == ir.KindCtrl || el.Kind == ir.KindOther
	hasMult := false
	var coils []string // of a mutual inductance
	params := el.Params
	if sh.e.o.NetsOnly && classify.IsMOS(dev.Kind) {
		params = nil
	}
	for _, p := range params {
		v := p.Value
		if !stimulus && (el.Kind != ir.KindMutual || !isCoil(p.Name)) {
			// A parameter that names itself (w={2*w}) refers to the scope.
			env.visiting = map[string]bool{strings.ToLower(p.Name): true}
			v = sh.eval(v, env, p.Loc, el.Name+" parameter "+p.Name)
			env.visiting = nil
		}
		if el.Kind == ir.KindMutual && isCoil(p.Name) {
			coils = append(coils, p.Value.Raw)
			continue
		}
		if isMult(p.Name) && f.mult != 1 && v.IsNum {
			v.Num *= f.mult
			v.Raw = strconv.FormatFloat(v.Num, 'g', -1, 64)
			hasMult = true
		}
		dev.Params = append(dev.Params, Param{Name: p.Name, Value: v})
	}
	if f.mult != 1 && !hasMult && el.Kind != ir.KindMutual {
		dev.Params = append(dev.Params, Param{Name: "m", Value: ir.Value{Raw: strconv.FormatFloat(f.mult, 'g', -1, 64), Num: f.mult, IsNum: true}})
	}
	if classify.IsMOS(dev.Kind) && sh.e.o.ApplyScale && sh.e.scale != 1 {
		scaleGeometry(dev.Params, sh.e.scale)
	}
	var ports []string
	cell := ""
	if dev.Kind == ir.KindBlackBox {
		if c := sh.e.child(f.cell, el); c != nil {
			ports, cell = c.Ports, c.Path()
		}
	}
	nodes := el.Nodes
	if el.Kind == ir.KindMutual {
		// They name the coupled inductors, not nets.
		coils = append(coils, nodes...)
		nodes = nil
		sh.couplings = append(sh.couplings, coupling{dev: len(sh.devices), prefix: f.prefix, coils: coils})
	}
	roles := Roles(dev.Kind, len(nodes), ports)
	for i, n := range nodes {
		dev.Pins = append(dev.Pins, Pin{Role: roles[i], Net: sh.net(f, n, el.Spectre)})
	}
	if dev.Kind == ir.KindBlackBox && len(sh.e.o.PinSwap) > 0 {
		cl, unused := classify.Classes(sh.e.o.PinSwap, dev.Model, roles)
		for i := range cl {
			dev.Pins[i].Class = cl[i]
		}
		for _, ri := range unused {
			if own := sh.e.o.PinSwapOwn; own != nil && !own[ri] {
				continue
			}
			k := unusedSwap{ri, strings.ToLower(dev.Model)}
			if _, ok := sh.unusedSwap[k]; !ok {
				if sh.unusedSwap == nil {
					sh.unusedSwap = map[unusedSwap]ir.Loc{}
				}
				sh.unusedSwap[k] = el.Loc
				sh.swapOrder = append(sh.swapOrder, k)
			}
		}
	}
	if cell != "" && sh.e.o.Leaves {
		// Two cells of the same name nested in different cells, or one
		// nested and one not, are different cells.
		dev.Model = cell
		dev.Opaque = sh.e.opaque(sh.e.child(f.cell, el))
	}
	if el.Sub != "" {
		switch {
		case el.Kind == ir.KindBJT && len(nodes) == 3:
			dev.Pins = append(dev.Pins, Pin{Role: "s", Net: sh.net(f, el.Sub, el.Spectre)})
		case el.Kind == ir.KindRes || el.Kind == ir.KindCap || el.Kind == ir.KindInd || el.Kind == ir.KindDiode:
			dev.Pins = append(dev.Pins, Pin{Role: RoleSub, Net: sh.net(f, el.Sub, el.Spectre)})
		}
	}
	if classify.IsMOS(dev.Kind) && len(nodes) == 3 {
		// REQ-PAR-034: an implicit bulk on a placeholder net of its own.
		id := sh.intern("\x01"+path, "<unconnected>", false)
		sh.nets[id].Placeholder = true
		dev.Pins = append(dev.Pins, Pin{Role: "b", Net: id})
	}
	sh.devices = append(sh.devices, dev)
	sh.stats.Devices++
}

// isCoil reports whether a parameter of a Spectre mutual_inductor names
// an inductor.
func isCoil(name string) bool { return name == "coil1" || name == "coil2" }

// coupling is a mutual inductance: the inductors it names, in the cell
// instance prefix.
type coupling struct {
	dev    int
	prefix string
	coils  []string
}

// couple gives every mutual inductance one pin per inductor it names. The
// pin and a pin of the inductor share a placeholder net, so that matching
// tells which inductors are coupled (REQ-CMP-047). A name that finds no
// inductor is kept as a parameter.
func (d *Design) couple(cs []coupling) {
	key := func(p string) string { return strings.ToLower(strings.ReplaceAll(p, "/", ".")) }
	want := map[string]int{}
	for _, c := range cs {
		for _, n := range c.coils {
			want[key(join(c.prefix, n))] = -1
		}
	}
	if len(want) == 0 {
		return
	}
	for i := range d.Devices {
		if k := d.Devices[i].Kind; k != ir.KindInd && k != ir.KindBlackBox {
			continue
		}
		k := key(d.Devices[i].Path)
		if j, ok := want[k]; ok && j < 0 {
			want[k] = i
		}
	}
	nets := map[int]NetID{}
	for _, c := range cs {
		dev := &d.Devices[c.dev]
		for i, n := range c.coils {
			li := want[key(join(c.prefix, n))]
			if li < 0 {
				dev.Params = append(dev.Params, Param{Name: "inductor" + strconv.Itoa(i+1), Value: ir.Value{Raw: n, Str: n}})
				continue
			}
			id, ok := nets[li]
			if !ok {
				l := &d.Devices[li]
				id = NetID(len(d.Nets))
				nets[li] = id
				d.Nets = append(d.Nets, Net{Name: l.Path, Key: "\x02" + l.Path, Placeholder: true})
				l.Pins = append(l.Pins, Pin{Role: RoleCoupled, Net: id})
			}
			dev.Pins = append(dev.Pins, Pin{Role: "l" + strconv.Itoa(i+1), Net: id})
		}
	}
}

func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// scaleGeometry applies the scale option to MOS geometry (REQ-PAR-021).
func scaleGeometry(ps []Param, s float64) {
	for i := range ps {
		f := 0.0
		switch strings.ToLower(ps[i].Name) {
		case "w", "l", "pd", "ps":
			f = s
		case "ad", "as":
			f = s * s
		default:
			continue
		}
		if ps[i].Value.IsNum {
			ps[i].Value.Num *= f
		}
	}
}

// opaque reports whether a cell holds something that would remain if all
// its ports were on one net: a device on an internal or global net, or a
// device that is never shorted. A black box shows nothing but its ports.
func (e *elaborator) opaque(c *ir.Subckt) bool {
	e.opaqueMu.Lock()
	defer e.opaqueMu.Unlock()
	if e.opaqueCells == nil {
		e.opaqueCells = map[*ir.Subckt]bool{}
	}
	return e.opaqueCell(c)
}

func (e *elaborator) opaqueCell(c *ir.Subckt) bool {
	if v, ok := e.opaqueCells[c]; ok {
		return v
	}
	if c == nil || e.blackbox(c) {
		return false
	}
	e.opaqueCells[c] = true // a cell that instantiates itself
	ports := make(map[string]bool, len(c.Ports))
	for _, p := range c.Ports {
		ports[nodeKey(p, c.Spectre)] = true
	}
	out := false
	for i := range c.Elements {
		if e.opaqueElement(c, &c.Elements[i], ports) {
			out = true
			break
		}
	}
	for _, p := range c.AllParasitics() {
		for _, cp := range p.CapPairs {
			out = out || !ports[nodeKey(cp.Nets[0], c.Spectre)] || !ports[nodeKey(cp.Nets[1], c.Spectre)]
		}
		for i := range p.Exprs {
			n := p.Exprs[i].Nets
			out = out || !p.Exprs[i].Res && (!ports[nodeKey(n[0], c.Spectre)] || !ports[nodeKey(n[1], c.Spectre)])
		}
	}
	e.opaqueCells[c] = out
	return out
}

func (e *elaborator) opaqueElement(c *ir.Subckt, el *ir.Element, ports map[string]bool) bool {
	if isSource(el.Kind) && e.o.ExcludeSources {
		return false
	}
	if el.Kind == ir.KindMutual || len(el.Nodes) < 2 && el.Kind != ir.KindInstance ||
		classify.IsMOS(el.Kind) && len(el.Nodes) == 3 {
		return true
	}
	for _, n := range el.Nodes {
		if !ports[nodeKey(n, el.Spectre)] {
			return true
		}
	}
	return el.Kind == ir.KindInstance && e.opaqueCell(e.child(c, el))
}

func (sh *shard) instance(f *frame, el *ir.Element, depth int) {
	c := sh.e.child(f.cell, el)
	path := el.Name
	pkey := nodeKey(el.Name, el.Spectre)
	if f.prefix != "" {
		path = f.prefix + "." + el.Name
		pkey = f.pkey + "." + pkey
	}
	if c != nil && sh.e.o.Leaves {
		bb := *el
		bb.Kind = ir.KindBlackBox
		bb.Master = c.Name
		sh.element(f, &bb, depth)
		return
	}
	if c == nil || depth >= MaxDepth || onStack(f, c) {
		l := el.Loc
		if c != nil {
			sh.diags.Addf("ELAB-E-RECURSION", &l, "%s: subcircuit %s instantiates itself or exceeds depth %d; kept as a black box", path, c.Name, MaxDepth)
		}
		bb := *el
		bb.Kind = ir.KindBlackBox
		sh.element(f, &bb, depth)
		return
	}
	env := &paramEnv{params: el.Params, scope: f.scope}
	mult := f.mult
	overrides := false
	for _, p := range el.Params {
		if isMult(p.Name) && !definesParam(c, p.Name) {
			env.visiting = map[string]bool{strings.ToLower(p.Name): true}
			v := sh.eval(p.Value, env, p.Loc, path+" parameter "+p.Name)
			env.visiting = nil
			if v.IsNum {
				mult *= v.Num
			}
			continue
		}
		overrides = true
	}
	// The names c does not define are looked up where it is defined: in
	// the enclosing cell's instance, then globally (REQ-PAR-022).
	enclosing, cache := sh.global, sh.cache
	if df := definer(f, c); df != nil {
		if df.nested == nil {
			df.nested = map[*ir.Subckt]*expr.Scope{}
		}
		enclosing, cache = df.scope, df.nested
	}
	scope := cache[c]
	if overrides || scope == nil {
		scope = expr.NewScope(enclosing, !c.Spectre)
		defineFuncs(scope, c.Funcs)
		defineValue(scope, c.Params)
		for _, p := range el.Params {
			if isMult(p.Name) && !definesParam(c, p.Name) {
				continue
			}
			switch {
			case p.Value.IsNum:
				scope.DefineValue(p.Name, p.Value.Num)
			case p.Value.Expr != nil:
				scope.DefineIn(p.Name, p.Value.Expr, env)
			}
			scope.Override(p.Name)
		}
		if !overrides {
			cache[c] = scope
		}
	}
	ports := make(map[string]int32, len(c.Ports))
	nf := &frame{cell: c, prefix: path, pkey: pkey, ports: ports, scope: scope, mult: mult, parentFrame: f}
	for i, p := range c.Ports {
		k := nodeKey(p, c.Spectre)
		if i < len(el.Nodes) {
			ports[k] = sh.net(f, el.Nodes[i], el.Spectre)
		} else {
			delete(ports, k)
			ports[k] = sh.net(&frame{prefix: path, pkey: pkey}, p, c.Spectre)
		}
	}
	sh.instances = append(sh.instances, Instance{Path: path, Cell: c.Name})
	sh.stats.Instances++
	sh.body(nf, 0, len(c.Elements), depth+1, true)
}

func definesParam(c *ir.Subckt, name string) bool {
	for _, p := range c.Params {
		if strings.EqualFold(p.Name, name) {
			return true
		}
	}
	return false
}

// parasitics adds the capacitance aggregates and the total resistances
// of p, part of the frame's cell body (its index in AllParasitics),
// re-keyed to the shard's nets.
func (sh *shard) parasitics(f *frame, p *ir.Parasitics, part int) {
	// An instance with m = k stands for k copies in parallel.
	mult := f.mult
	for _, n := range p.Nodes {
		sh.net(f, n, f.cell.Spectre)
	}
	for _, nr := range p.NetRes {
		n := &sh.nets[sh.net(f, nr.Net, f.cell.Spectre)]
		if mult > 0 {
			nr.Sum = nr.Sum.Times(1 / mult)
		}
		n.Res.AddSum(nr.Sum)
		n.ResCount += nr.Count
	}
	for _, cp := range p.CapPairs {
		a := sh.net(f, cp.Nets[0], f.cell.Spectre)
		b := sh.net(f, cp.Nets[1], f.cell.Spectre)
		if h := sh.e.o.CapHook; h != nil {
			h(f.cell, part, f.prefix, cp.Nets, [2]string{sh.nets[a].Key, sh.nets[b].Key}, mult)
		}
		top := make([]ir.Contributor, len(cp.Top))
		for i, c := range cp.Top {
			c.Name = join(f.prefix, c.Name)
			c.Value *= mult
			top[i] = c
		}
		sh.addCap(a, b, cp.Sum.Times(mult), cp.Count, top)
	}
	for i := range p.Exprs {
		sh.paraExpr(f, &p.Exprs[i])
	}
}

// paraExpr adds a parasitic element whose value depends on the
// parameters of its cell (REQ-PAR-022, REQ-CMP-060).
func (sh *shard) paraExpr(f *frame, x *ir.ParaExpr) {
	name := join(f.prefix, x.Name)
	v := &expr.Node{Op: expr.OpMul, Args: []*expr.Node{valueNode(x.Value), {Op: expr.OpNum, Num: f.mult}}}
	if x.HasM {
		v = &expr.Node{Op: expr.OpMul, Args: []*expr.Node{v, valueNode(x.M)}}
	}
	if x.Res {
		r, err := expr.Eval(valueNode(x.Value), f.scope)
		m := 1.0
		if err == nil && x.HasM {
			m, err = expr.Eval(valueNode(x.M), f.scope)
		}
		if err != nil {
			l := x.Loc
			if x.Reported {
				return
			}
			sh.diags.Addf("EXPR-W-UNDEFINED", &l, "parasitic resistor %s: %v; left out of the net's total resistance", name, err)
			return
		}
		if m *= f.mult; m > 0 {
			r /= m
		}
		n := &sh.nets[sh.net(f, x.Nets[0], f.cell.Spectre)]
		n.Res.Add(r)
		n.ResCount++
		return
	}
	a, b := sh.net(f, x.Nets[0], f.cell.Spectre), sh.net(f, x.Nets[1], f.cell.Spectre)
	if a == b {
		return
	}
	factor := ""
	c, err := expr.Eval(v, f.scope)
	if err != nil {
		l := x.Loc
		folded, _ := expr.Fold(v, f.scope)
		var ok bool
		if c, factor, ok = expr.Factor(folded); !ok {
			sh.diags.Addf("EXPR-W-UNDEFINED", &l, "parasitic capacitor %s: %v; capacitor ignored", name, err)
			return
		}
		if !x.Reported {
			sh.diags.Addf("EXPR-W-UNDEFINED", &l, "parasitic capacitor %s: %v; compared as a multiple of what is undefined", name, err)
		}
	}
	contrib := ir.Contributor{Name: name, Value: c, Loc: x.Loc}
	if h := sh.e.o.ExprHook; h != nil {
		h([2]string{sh.nets[a].Key, sh.nets[b].Key}, contrib, factor)
	}
	if factor != "" {
		sh.symCaps = append(sh.symCaps, SymCap{Nets: [2]NetID{a, b}, Coef: c, Factor: factor, Name: name, Loc: x.Loc})
		return
	}
	sh.addCap(a, b, ir.CapUnits(c), 1, []ir.Contributor{contrib})
}

// valueNode is a value as an expression.
func valueNode(v ir.Value) *expr.Node {
	if v.IsNum || v.Expr == nil {
		return &expr.Node{Op: expr.OpNum, Num: v.Num}
	}
	return v.Expr
}

func (sh *shard) addCap(a, b int32, sum ir.CapSum, count int64, top []ir.Contributor) {
	if b < a {
		a, b = b, a
	}
	k := [2]int32{a, b}
	i, ok := sh.caps[k]
	if !ok {
		i = len(sh.capList)
		sh.caps[k] = i
		sh.capList = append(sh.capList, CapPair{Nets: k})
	}
	c := &sh.capList[i]
	c.Sum.AddSum(sum)
	c.Count += count
	c.Top = append(c.Top, top...)
}

// TrimTop orders contributors by decreasing |value|, then location and
// name, and keeps the n largest.
func TrimTop(top []ir.Contributor, n int) []ir.Contributor {
	sort.SliceStable(top, func(i, j int) bool {
		ai, aj := abs(top[i].Value), abs(top[j].Value)
		if ai != aj {
			return ai > aj
		}
		li, lj := top[i].Loc, top[j].Loc
		if li.File != lj.File {
			return li.File < lj.File
		}
		if li.Line != lj.Line {
			return li.Line < lj.Line
		}
		return top[i].Name < top[j].Name
	})
	if len(top) > n {
		top = top[:n:n]
	}
	return top
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// merge joins the shards in order: nets are identified by key.
func (e *elaborator) merge(outs []*shard) {
	d := e.d
	idx := map[string]NetID{}
	caps := map[[2]NetID]int{}
	swapSeen := map[unusedSwap]bool{}
	var couplings []coupling
	condSeen := map[ir.Loc]bool{}
	for _, sh := range outs {
		for _, c := range sh.condDiags {
			if !condSeen[c.loc] {
				condSeen[c.loc] = true
				l := c.loc
				d.Diags.Addf(c.code, &l, "%s", c.msg)
			}
		}
		for _, k := range sh.swapOrder {
			if swapSeen[k] {
				continue
			}
			swapSeen[k] = true
			l := sh.unusedSwap[k]
			r := e.o.PinSwap[k.rule]
			d.Diags.Addf("ELAB-W-PIN-SWAP", &l, "pin_swap %s:%s names cell %s but fewer than two of its pins: the rule does nothing for this cell (pins are named by the port names of a defined cell, by number 1…n otherwise)",
				r.Cell, strings.Join(r.Roles, "/"), k.cell)
		}
		remap := make([]NetID, len(sh.nets))
		for i, n := range sh.nets {
			id, ok := idx[n.Key]
			if !ok {
				id = NetID(len(d.Nets))
				idx[n.Key] = id
				d.Nets = append(d.Nets, n)
			} else {
				if n.Port {
					d.Nets[id].Port = true
				}
				d.Nets[id].Res.AddSum(n.Res)
				d.Nets[id].ResCount += n.ResCount
			}
			remap[i] = id
		}
		for _, c := range sh.couplings {
			c.dev += len(d.Devices)
			couplings = append(couplings, c)
		}
		for _, c := range sh.symCaps {
			c.Nets = [2]NetID{remap[c.Nets[0]], remap[c.Nets[1]]}
			d.SymCaps = append(d.SymCaps, c)
		}
		for _, dev := range sh.devices {
			for i := range dev.Pins {
				dev.Pins[i].Net = remap[dev.Pins[i].Net]
			}
			d.Devices = append(d.Devices, dev)
		}
		for _, c := range sh.capList {
			a, b := remap[c.Nets[0]], remap[c.Nets[1]]
			if b < a {
				a, b = b, a
			}
			k := [2]NetID{a, b}
			i, ok := caps[k]
			if !ok {
				i = len(d.Caps)
				caps[k] = i
				d.Caps = append(d.Caps, CapPair{Nets: k})
			}
			p := &d.Caps[i]
			p.Sum.AddSum(c.Sum)
			p.Count += c.Count
			p.Top = append(p.Top, c.Top...)
		}
		d.Instances = append(d.Instances, sh.instances...)
		d.Stats.Instances += sh.stats.Instances
		d.Stats.Devices += sh.stats.Devices
		d.Stats.ExcludedSources += sh.stats.ExcludedSources
		d.Stats.Mutuals += sh.stats.Mutuals
		d.Diags.Append(&sh.diags)
	}
	for i := range d.Caps {
		d.Caps[i].Top = TrimTop(d.Caps[i].Top, e.o.TopContrib)
	}
	SortCaps(d.Caps)
	d.couple(couplings)
}

// SortCaps orders capacitance pairs by net IDs.
func SortCaps(cs []CapPair) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Nets[0] != cs[j].Nets[0] {
			return cs[i].Nets[0] < cs[j].Nets[0]
		}
		return cs[i].Nets[1] < cs[j].Nets[1]
	})
}
