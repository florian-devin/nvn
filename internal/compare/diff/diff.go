// Package diff compares the parameters and terminals of matched devices
// and assigns statuses (specs/comparison/parameter-diff.md). It works on
// a stored matching, so that tolerance and parameter choices can change
// without re-matching (REQ-CMP-002).
package diff

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/compare/reduce"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/units"
)

// Statuses.
const (
	Identical = "identical"
	Mismatch  = "mismatch"
	Conn      = "conn"
	AOnly     = "a-only"
	BOnly     = "b-only"
	// Waived is a difference covered by waivers (stage 9).
	Waived = "waived"
)

// ModelIgnore ignores parameters for models matching a glob
// (ignore_params_for).
type ModelIgnore struct {
	Model  string   `json:"model"`
	Params []string `json:"params"`
}

// Options are the classification options.
type Options struct {
	Tolerance         float64
	TolerancePerParam map[string]float64
	AbsPerParam       map[string]float64
	IgnoreParams      []string
	CompareParams     []string
	IgnoreFor         []ModelIgnore
	// Defaults are the default values per kind group ("any", "mos", …)
	// of parameters absent on one side (param_defaults).
	Defaults map[string]map[string]float64
}

// Param is the comparison of one parameter.
type Param struct {
	Name string `json:"name"`
	// A and B are the values: a number (SI units) when numeric, else the
	// text as written; nil when absent.
	A       any      `json:"a"`
	B       any      `json:"b"`
	Equal   bool     `json:"equal"`
	Ignored bool     `json:"ignored,omitempty"`
	Default bool     `json:"default,omitempty"` // a missing value compared with its default
	Delta   *float64 `json:"delta,omitempty"`   // (b − a) / |a|
	New     bool     `json:"new,omitempty"`     // a = 0: Delta is absolute
}

// Terminal is one pin of a device pair.
type Terminal struct {
	Role   string       `json:"role"`
	A      string       `json:"a,omitempty"`
	B      string       `json:"b,omitempty"`
	Paired bool         `json:"paired"`
	Method match.Method `json:"method,omitempty"`
}

// Row is the comparison of a device pair or of a one-sided device.
type Row struct {
	Status      string   `json:"status"`
	Changed     []string `json:"changed,omitempty"`
	DeltaMax    float64  `json:"delta_max"`
	Summary     string   `json:"summary"`
	Explanation string   `json:"explanation"`
	Params      []Param  `json:"params"`
	// Terminals are listed for rows that are not identical (an identical
	// pair has every pin on paired nets).
	Terminals []Terminal `json:"terminals,omitempty"`
	// ModelChanged is set when the model cards of the pair differ;
	// ModelCard lists the differing card fields and parameters, and
	// ModelCardSummary describes them. CardA and CardB name the compared
	// cards (bins). ModelCardReason says why the cards were not compared
	// (REQ-CMP-090).
	ModelChanged     bool     `json:"model_changed,omitempty"`
	ModelCard        []string `json:"modelcard,omitempty"`
	ModelCardSummary string   `json:"modelcard_summary,omitempty"`
	CardA            string   `json:"card_a,omitempty"`
	CardB            string   `json:"card_b,omitempty"`
	ModelCardReason  string   `json:"modelcard_reason,omitempty"`
}

// Context gives access to the matching for one comparison.
type Context struct {
	A, B *elab.Design
	M    *match.Result
	O    *Options
}

func (c *Context) partnerA(n elab.NetID) elab.NetID {
	if n < 0 || int(n) >= len(c.M.NetA) {
		return -1
	}
	return c.M.NetA[n]
}

func value(v ir.Value) any {
	if v.IsNum {
		return v.Num
	}
	return v.Raw
}

func display(v any) string {
	switch x := v.(type) {
	case float64:
		return units.Format(x)
	case string:
		return x
	}
	return "—"
}

func ptr[T any](v T) *T { return &v }

// Ignored reports whether a parameter is left out of the comparison by
// compare_params, ignore_params or an ignore_params_for entry whose
// model glob matches one of models.
func (o *Options) Ignored(name string, models ...string) bool { return o.ignored(name, models...) }

func (o *Options) ignored(name string, models ...string) bool {
	if len(o.CompareParams) > 0 {
		in := false
		for _, p := range o.CompareParams {
			in = in || strings.EqualFold(p, name)
		}
		if !in {
			return true
		}
	}
	for _, p := range o.IgnoreParams {
		if strings.EqualFold(p, name) {
			return true
		}
	}
	for _, r := range o.IgnoreFor {
		for _, m := range models {
			if ok, _ := path.Match(strings.ToLower(r.Model), strings.ToLower(m)); ok && m != "" {
				for _, p := range r.Params {
					if strings.EqualFold(p, name) {
						return true
					}
				}
			}
		}
	}
	return false
}

// Default is the value of a parameter that a device of kind k does not
// have (param_defaults).
func (o *Options) Default(k ir.DeviceKind, name string) (float64, bool) {
	if v, ok := o.Defaults[normalize.KindGroup(k)][name]; ok {
		return v, true
	}
	v, ok := o.Defaults["any"][name]
	return v, ok
}

// Equal implements REQ-CMP-050.
func Equal(a, b, rel, abs float64) bool {
	return ir.Within(a, b, rel, abs)
}

// tol returns the relative tolerance of a parameter, never less than what
// rounding explains (REQ-CMP-056), and its absolute tolerance.
func (o *Options) tol(name string) (float64, float64) {
	rel := o.Tolerance
	if v, ok := o.TolerancePerParam[name]; ok {
		rel = v
	}
	return math.Max(rel, ir.RoundOff), o.AbsPerParam[name]
}

// Params compares the parameters of a pair (one of a, b may be nil).
func (o *Options) Params(a, b *elab.Device) []Param {
	names := map[string]bool{}
	for _, d := range []*elab.Device{a, b} {
		if d != nil {
			for _, p := range d.Params {
				names[p.Name] = true
			}
		}
	}
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	sort.Strings(list)
	var out []Param
	modelA, modelB := "", ""
	if a != nil {
		modelA = a.Model
	}
	if b != nil {
		modelB = b.Model
	}
	if a != nil && b != nil && a.ModelKey != b.ModelKey {
		out = append(out, Param{Name: "model", A: a.Model, B: b.Model, Ignored: o.ignored("model", modelA, modelB)})
	}
	for _, n := range list {
		p := Param{Name: n, Ignored: o.ignored(n, modelA, modelB)}
		var va, vb ir.Value
		var oka, okb bool
		if a != nil {
			va, oka = normalize.Get(a, n)
		}
		if b != nil {
			vb, okb = normalize.Get(b, n)
		}
		if oka {
			p.A = value(va)
		}
		if okb {
			p.B = value(vb)
		}
		if a == nil || b == nil {
			out = append(out, p)
			continue
		}
		kind := a.Kind
		if !oka || !okb {
			if d, ok := o.Default(kind, n); ok {
				p.Default = true
				if !oka {
					va, oka = ir.Value{Num: d, IsNum: true}, true
				} else {
					vb, okb = ir.Value{Num: d, IsNum: true}, true
				}
			}
		}
		o.CompareValues(&p, va, vb, oka, okb)
		out = append(out, p)
	}
	if a != nil && b != nil {
		for i := range out {
			if out[i].Name == "model" && out[i].A != nil && out[i].B != nil {
				out[i].Equal = false
			}
		}
	}
	return out
}

// Value is the value of a parameter as results show it: a number (SI
// units) when numeric, else the text as written.
func Value(v ir.Value) any { return value(v) }

// CompareValues sets Equal, Delta and New of p for the values va (side
// A) and vb (side B), present when oka and okb (REQ-CMP-050, REQ-CMP-052).
func (o *Options) CompareValues(p *Param, va, vb ir.Value, oka, okb bool) {
	n := p.Name
	switch {
	case !oka || !okb:
		p.Equal = false
	case va.IsNum && vb.IsNum:
		rel, abs := o.tol(n)
		p.Equal = Equal(va.Num, vb.Num, rel, abs)
		if va.Num != 0 {
			p.Delta = ptr(ir.Delta(va.Num, vb.Num))
		} else if vb.Num != 0 {
			p.Delta, p.New = ptr(vb.Num), true
		} else {
			p.Delta = ptr(0.0)
		}
	case va.IsNum != vb.IsNum && (va.Expr == nil && !va.IsNum || vb.Expr == nil && !vb.IsNum):
		p.Equal = false
	default:
		p.Equal = reduce.Text(va) == reduce.Text(vb)
		// Expressions that cannot be evaluated: their relative
		// difference when it does not depend on the undefined names
		// (1p*number → 2p*number is +100 %).
		// (b − a) / |a| as for numbers when the sign of A does not
		// depend on the names either; else B / A − 1 (for a positive A).
		if r, sign, ok := symbolicRatio(va, vb); ok && !p.Equal {
			d := ir.Delta(1, r)
			if sign < 0 {
				d = -d
			}
			rel, _ := o.tol(n)
			p.Delta = ptr(d)
			p.Equal = math.Abs(d) <= rel
		} else if !p.Equal && va.Expr != nil && vb.Expr != nil {
			// 3+number and 3.003+number: the same but for numbers
			// within the tolerance.
			rel, _ := o.tol(n)
			p.Equal = expr.Close(va.Expr, vb.Expr, rel)
		}
	}
}

// Device compares one device pair, or a one-sided device when ia or ib
// is -1.
func (c *Context) Device(ia, ib int32) Row {
	var a, b *elab.Device
	if ia >= 0 {
		a = &c.A.Devices[ia]
	}
	if ib >= 0 {
		b = &c.B.Devices[ib]
	}
	var r Row
	switch {
	case a == nil:
		r.Params = c.O.Params(a, b)
		r.Status, r.Summary = BOnly, "Not found in A"
		for _, p := range b.Terminals() {
			r.Terminals = append(r.Terminals, Terminal{Role: p.Role, B: netName(c.B, p.Net)})
		}
		r.Explanation = onlyIn("B", c.M, c.M.DevGroup(-1, ib))
		return r
	case b == nil:
		r.Params = c.O.Params(a, b)
		r.Status, r.Summary = AOnly, "Not found in B"
		for _, p := range a.Terminals() {
			r.Terminals = append(r.Terminals, Terminal{Role: p.Role, A: netName(c.A, p.Net)})
		}
		r.Explanation = onlyIn("A", c.M, c.M.DevGroup(ia, -1))
		return r
	}
	corr := match.Correspondence(a, b, c.partnerA)
	if endsCrossed(a, b, corr) {
		// The values of B are listed under the roles of A, as its nets.
		r.Params = c.O.Params(a, normalize.EndsSwapped(b))
	} else {
		r.Params = c.O.Params(a, b)
	}
	okPins := 0
	var badRoles []string
	pa, pb := a.Terminals(), b.Terminals()
	for i, p := range pa {
		t := Terminal{Role: p.Role, A: netName(c.A, p.Net)}
		if j := corr[i]; j >= 0 {
			q := b.Pins[j]
			t.B = netName(c.B, q.Net)
			t.Paired = p.Net >= 0 && c.partnerA(p.Net) == q.Net && q.Net >= 0
		}
		if p.Net >= 0 && int(p.Net) < len(c.M.NetMethod) {
			t.Method = c.M.NetMethod[p.Net]
		}
		if t.Paired {
			okPins++
		} else {
			badRoles = append(badRoles, p.Role)
		}
		r.Terminals = append(r.Terminals, t)
	}
	if len(pb) != len(pa) {
		for j := len(pa); j < len(pb); j++ {
			badRoles = append(badRoles, pb[j].Role)
		}
	}
	type ch struct {
		name string
		d    float64
	}
	var chs []ch
	for _, p := range r.Params {
		if p.Delta != nil && !p.New && !p.Ignored {
			r.DeltaMax = math.Max(r.DeltaMax, math.Abs(*p.Delta))
		}
		if !p.Equal && !p.Ignored {
			r.Changed = append(r.Changed, p.Name)
			d := math.Inf(1)
			if p.Delta != nil && !p.New {
				d = math.Abs(*p.Delta)
			}
			chs = append(chs, ch{p.Name, d})
		}
	}
	switch {
	case len(badRoles) > 0:
		r.Status = Conn
	case len(r.Changed) > 0:
		r.Status = Mismatch
	default:
		r.Status = Identical
	}
	sort.SliceStable(chs, func(i, j int) bool { return chs[i].d > chs[j].d })
	merged := max(len(a.Origin), len(b.Origin))
	var parts []string
	sigma := false
	if len(badRoles) > 0 {
		parts = append(parts, "nets differ on "+strings.Join(badRoles, ", "))
	}
	for i, x := range chs {
		if i == 2 {
			parts = append(parts, fmt.Sprintf("+%d more", len(chs)-2))
			break
		}
		part := c.summaryOf(r.Params, x.name, a.Kind, merged, a.Merges|b.Merges)
		sigma = sigma || strings.HasPrefix(part, "Σ")
		parts = append(parts, part)
	}
	r.Summary = strings.Join(parts, ", ")
	if sigma {
		r.Summary += fmt.Sprintf(" (%d merged)", merged)
	}
	r.Explanation = explain(c, ia, a, b, okPins) + Interchangeable(c.M, c.M.DevGroup(ia, ib), "devices")
	if r.Status == Identical {
		r.Terminals = nil
	}
	return r
}

// endsCrossed reports whether the drain of a is the source of b and the
// reverse, for two MOS devices whose pins correspond as corr says.
func endsCrossed(a, b *elab.Device, corr []int) bool {
	if !classify.IsMOS(a.Kind) || !classify.IsMOS(b.Kind) {
		return false
	}
	crossed := 0
	for i, p := range a.Pins {
		if j := corr[i]; j >= 0 && (p.Role == "d" && b.Pins[j].Role == "s" || p.Role == "s" && b.Pins[j].Role == "d") {
			crossed++
		}
	}
	return crossed == 2
}

func netName(d *elab.Design, n elab.NetID) string {
	if n < 0 || int(n) >= len(d.Nets) {
		return ""
	}
	return d.Nets[n].Name
}

var unit = map[string]string{"r": " Ω", "c": " F"}

// summed reports whether a reduction merge summed the parameter
// (specs/comparison/reduction.md): w, nf, c and r of parallel devices,
// r of series resistors and l of MOS stacks.
func summed(name string, k ir.DeviceKind, m elab.MergeKind) bool {
	switch {
	case m&elab.MergedParallel != 0 && (name == "w" || name == "nf" || name == "c" || name == "r"):
		return true
	case m&elab.MergedSeries != 0 && name == "r" && k == ir.KindRes:
		return true
	case m&elab.MergedSeries != 0 && name == "l" && classify.IsMOS(k):
		return true
	}
	return false
}

func (c *Context) summaryOf(ps []Param, name string, k ir.DeviceKind, merged int, m elab.MergeKind) string {
	for _, p := range ps {
		if p.Name != name {
			continue
		}
		a, b := display(p.A), display(p.B)
		u := unit[name]
		if name == "l" && k == ir.KindInd {
			u = " H"
		}
		prefix := ""
		if merged > 1 && summed(name, k, m) {
			prefix = "Σ"
		}
		return fmt.Sprintf("%s%s %s → %s%s", prefix, name, a, b, u)
	}
	return name
}

var methodText = map[match.Method]string{
	match.AnchorName: "Matched by name",
	match.AnchorPort: "Matched as port",
	match.AnchorUser: "Matched by net_map",
	match.Topology:   "Matched by connectivity",
	match.TieBreak:   "Chosen among symmetric candidates",
	match.Partial:    "Partially matched by connectivity",
	match.Manual:     "Paired by hand",
}

// Interchangeable is the sentence that says that nothing tells a device or
// net from the others of its group (REQ-CMP-058), empty without a group.
func Interchangeable(m *match.Result, group int32, what string) string {
	if group == 0 {
		return ""
	}
	n := m.Others(group)
	if n == 1 {
		what = strings.TrimSuffix(what, "s")
	}
	return fmt.Sprintf(" Interchangeable with %d other %s (group %d): which one is paired with which is arbitrary.", n, what, group)
}

func onlyIn(side string, m *match.Result, group int32) string {
	s := "Only in " + side
	if group > 0 {
		s += "." + Interchangeable(m, group, "devices")
	}
	return s
}

func explain(c *Context, ia int32, a, b *elab.Device, okPins int) string {
	meth := c.M.DevMethod[ia]
	s := methodText[meth]
	if s == "" {
		s = "Matched"
	}
	if meth == match.TieBreak {
		s = fmt.Sprintf("Chosen among %d symmetric candidates", c.M.DevClass[ia])
	}
	s += fmt.Sprintf(" — %d/%d terminals", okPins, max(len(a.Terminals()), len(b.Terminals())))
	if a.ModelKey == b.ModelKey {
		s += ", same model."
	} else {
		s += ", model differs."
	}
	if a.NormPath == b.NormPath {
		s += " Same name."
	} else {
		s += " Names differ."
	}
	return s
}
