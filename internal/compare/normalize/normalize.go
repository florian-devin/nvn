// Package normalize makes the two sides of a comparison comparable
// without changing the circuits: names, ground aliases, shorts, parameter
// names, units and models (specs/comparison/normalization.md).
package normalize

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// Options are the normalisation options.
type Options struct {
	// Fold makes names case-insensitive (name_case resolved for both sides).
	Fold           bool
	PathSeparators []string
	BusBits        bool
	StripBang      bool
	MergeGround    bool
	GroundAliases  []string
	Shorts         [][2]string
	// ParamAliases maps, per device kind ("any", "mos", "res", …), an alias
	// to its canonical name (param_aliases).
	ParamAliases map[string]map[string]string
	// PerFingerModels are model globs that use the per-finger width
	// convention; PerFinger applies it to every model
	// (mos_width_convention).
	PerFinger       bool
	PerFingerModels []string
	// MOSTotals compares MOS devices through their effective totals (on
	// with merge_parallel_mos), REQ-CMP-032.
	MOSTotals bool
	// ModelMap maps side-A model names to side-B names (model_map).
	ModelMap map[string]string
	// TopContributors is the number of largest capacitors kept per pair.
	TopContributors int
	// Card, when set, selects the model card of a device with a model
	// (REQ-CMP-090). It is called with the instance's parameters
	// normalised and before MOS totals, so that the geometry is the
	// instance's own; perFinger says that its w is per finger.
	Card func(d *elab.Design, dev *elab.Device, perFinger bool) int32
	Pool *parallel.Pool
}

// Name returns the normalised form of a name (REQ-CMP-010): Spectre
// escapes removed, hierarchy separators mapped to ".", bus bits written
// x<3>, a trailing "!" removed, and case folded when names are
// case-insensitive.
func Name(s string, o *Options) string {
	if strings.IndexByte(s, '\\') >= 0 {
		s = strings.ReplaceAll(s, "\\", "")
	}
	for _, sep := range o.PathSeparators {
		if sep != "." && sep != "" {
			s = strings.ReplaceAll(s, sep, ".")
		}
	}
	if o.BusBits && strings.ContainsAny(s, "[(") {
		s = busBits(s)
	}
	if o.StripBang && len(s) > 1 && strings.HasSuffix(s, "!") {
		s = s[:len(s)-1]
	}
	if o.Fold {
		s = strings.ToLower(s)
	}
	return s
}

// busBits rewrites x[3] and x(3) as x<3>.
func busBits(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '[' || c == '(' {
			close := byte(']')
			if c == '(' {
				close = ')'
			}
			j := i + 1
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ':') {
				j++
			}
			if j > i+1 && j < len(s) && s[j] == close {
				b.WriteByte('<')
				b.WriteString(s[i+1 : j])
				b.WriteByte('>')
				i = j
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// NetStats reports what net normalisation merged.
type NetStats struct {
	Ground     []string `json:"ground_aliases,omitempty"`
	Shorts     int      `json:"shorts,omitempty"`
	Collisions int      `json:"name_collisions,omitempty"`
	IntraCaps  int64    `json:"intra_net_caps,omitempty"`
}

// Nets merges shorts and ground aliases (union-find), renumbers the nets
// of d and sets their normalised names. Two nets of one side that only
// differ by normalisation are never merged: they are reported with
// CMP-W-NAME-COLLISION.
func Nets(d *elab.Design, o *Options) NetStats {
	var st NetStats
	n := len(d.Nets)
	parent := make([]elab.NetID, n)
	for i := range parent {
		parent[i] = elab.NetID(i)
	}
	find := func(x elab.NetID) elab.NetID {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b elab.NetID) {
		ra, rb := find(a), find(b)
		if ra == rb {
			return
		}
		if rb < ra {
			ra, rb = rb, ra
		}
		parent[rb] = ra
	}
	byKey := map[string]elab.NetID{}
	for i, nt := range d.Nets {
		if !nt.Internal {
			byKey[nt.Key] = elab.NetID(i)
		}
	}
	lookup := func(name string) (elab.NetID, bool) {
		for _, k := range []string{name, ir.Key(name), "\x00" + ir.Key(name)} {
			if id, ok := byKey[k]; ok {
				return id, true
			}
		}
		return 0, false
	}
	shorts := append(append([][2]string{}, d.Netlist.Shorts...), o.Shorts...)
	for _, s := range shorts {
		a, oka := lookup(s[0])
		b, okb := lookup(s[1])
		if oka && okb && find(a) != find(b) {
			union(a, b)
			st.Shorts++
		}
	}
	ground := elab.NetID(-1)
	if o.MergeGround {
		aliases := map[string]bool{}
		for _, g := range o.GroundAliases {
			aliases[strings.ToLower(Name(g, o))] = true
		}
		dspfGround := ""
		if d.Netlist.DSPF != nil {
			dspfGround = d.Netlist.DSPF.GroundNet
		}
		for i, nt := range d.Nets {
			if nt.Internal || nt.Placeholder {
				continue
			}
			if aliases[strings.ToLower(Name(nt.Name, o))] || dspfGround != "" && strings.EqualFold(nt.Name, dspfGround) {
				st.Ground = append(st.Ground, nt.Name)
				if ground < 0 {
					ground = elab.NetID(i)
				} else {
					union(ground, elab.NetID(i))
				}
			}
		}
		if len(st.Ground) > 1 {
			d.Diags.Addf("CMP-I-GROUND-ALIAS", nil, "side %s: nets %s merged as ground", d.Side, strings.Join(st.Ground, ", "))
		}
	}
	// Renumber in order of first appearance of each representative.
	newID := make([]elab.NetID, n)
	for i := range newID {
		newID[i] = -1
	}
	var nets []elab.Net
	for i := 0; i < n; i++ {
		r := find(elab.NetID(i))
		if newID[r] < 0 {
			newID[r] = elab.NetID(len(nets))
			nets = append(nets, d.Nets[r])
		}
		id := newID[r]
		if elab.NetID(i) != r {
			src := d.Nets[i]
			m := &nets[id]
			m.Aliases = append(m.Aliases, src.Name)
			m.Aliases = append(m.Aliases, src.Aliases...)
			m.Port = m.Port || src.Port
			m.Global = m.Global || src.Global
			m.Internal = m.Internal && src.Internal
			m.Res.AddSum(src.Res)
			m.ResCount += src.ResCount
		}
	}
	if ground >= 0 {
		nets[newID[find(ground)]].Ground = true
	}
	remap := func(x elab.NetID) elab.NetID {
		if x < 0 {
			return x
		}
		return newID[find(x)]
	}
	pool := o.Pool
	if pool == nil {
		pool = parallel.New(1)
	}
	shards := parallel.Shards(len(d.Devices), 4096)
	pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			for j := range d.Devices[i].Pins {
				d.Devices[i].Pins[j].Net = remap(d.Devices[i].Pins[j].Net)
			}
		}
	})
	// Re-key capacitance pairs; pairs that became intra-net are dropped.
	idx := map[[2]elab.NetID]int{}
	var caps []elab.CapPair
	for _, c := range d.Caps {
		a, b := remap(c.Nets[0]), remap(c.Nets[1])
		if a == b {
			st.IntraCaps += c.Count
			continue
		}
		if b < a {
			a, b = b, a
		}
		k := [2]elab.NetID{a, b}
		i, ok := idx[k]
		if !ok {
			i = len(caps)
			idx[k] = i
			caps = append(caps, elab.CapPair{Nets: k})
		}
		p := &caps[i]
		p.Sum.AddSum(c.Sum)
		p.Count += c.Count
		p.Top = append(p.Top, c.Top...)
	}
	for i := range caps {
		caps[i].Top = elab.TrimTop(caps[i].Top, max(1, o.TopContributors))
	}
	elab.SortCaps(caps)
	d.Caps = caps
	for i := range d.SymCaps {
		a, b := remap(d.SymCaps[i].Nets[0]), remap(d.SymCaps[i].Nets[1])
		d.SymCaps[i].Nets = [2]elab.NetID{min(a, b), max(a, b)}
	}
	d.Nets = nets

	seen := map[string]elab.NetID{}
	for i := range d.Nets {
		nt := &d.Nets[i]
		nt.Norm = Name(nt.Name, o)
		if nt.Placeholder {
			continue
		}
		if j, ok := seen[nt.Norm]; ok && j >= 0 {
			st.Collisions++
			d.Diags.Addf("CMP-W-NAME-COLLISION", nil, "side %s: nets %s and %s have the same normalised name %s; they are kept distinct and not anchored by name", d.Side, d.Nets[j].Name, nt.Name, nt.Norm)
			seen[nt.Norm] = -1
			continue
		}
		if _, ok := seen[nt.Norm]; !ok {
			seen[nt.Norm] = elab.NetID(i)
		}
	}
	for k, v := range seen {
		if v < 0 {
			for i := range d.Nets {
				if d.Nets[i].Norm == k {
					d.Nets[i].Norm = "" // not usable as a name anchor
				}
			}
		}
	}
	return st
}

// builtinAliases are the canonical parameter names per kind (REQ-CMP-011).
var builtinAliases = map[string]map[string]string{
	"any":   {"mult": "m", "multi": "m"},
	"mos":   {"nfing": "nf", "fingers": "nf"},
	"res":   {"value": "r", "res": "r", "resistance": "r"},
	"cap":   {"value": "c", "cap": "c", "capacitance": "c"},
	"ind":   {"value": "l", "ind": "l", "inductance": "l"},
	"diode": {"perim": "pj"},
	// The coupling of a K element is positional; the parameter k and the
	// one of a Spectre mutual_inductor have a name.
	"mutual": {"k": "value", "coupling": "value"},
}

// KindGroup is the parameter alias group of a kind.
func KindGroup(k ir.DeviceKind) string {
	if classify.IsMOS(k) {
		return "mos"
	}
	return string(k)
}

// positional is the canonical name of the positional value per kind.
func positional(k ir.DeviceKind) string {
	switch k {
	case ir.KindRes:
		return "r"
	case ir.KindCap:
		return "c"
	case ir.KindInd:
		return "l"
	case ir.KindDiode:
		return "area"
	}
	return "value"
}

// Devices normalises parameter names and models, in parallel over fixed
// shards of devices. side is the side of d (model_map applies to A).
func Devices(d *elab.Design, o *Options) {
	pool := o.Pool
	if pool == nil {
		pool = parallel.New(1)
	}
	modelMap := map[string]string{}
	for k, v := range o.ModelMap {
		modelMap[strings.ToLower(k)] = v
	}
	shards := parallel.Shards(len(d.Devices), 4096)
	pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			dev := &d.Devices[i]
			dev.NormPath = Name(dev.Path, o)
			dev.Params = params(dev, o)
			dev.ModelKey = modelKey(d, dev, modelMap, o)
			if o.Card != nil && dev.Model != "" && dev.Card == elab.CardNone {
				dev.Card = o.Card(d, dev, classify.IsMOS(dev.Kind) && perFinger(dev.Model, o))
			}
			if o.Fold && dev.Kind == ir.KindBlackBox {
				foldRoles(dev)
			}
			if o.MOSTotals && classify.IsMOS(dev.Kind) {
				Totals(dev, perFinger(dev.Model, o))
			}
		}
	})
}

// foldRoles matches the pins of a black box by their port names without
// case, unless two of its ports differ only by case.
func foldRoles(dev *elab.Device) {
	seen := make(map[string]bool, len(dev.Pins))
	for i := range dev.Pins {
		k := strings.ToLower(dev.Pins[i].Role)
		if seen[k] {
			return
		}
		seen[k] = true
	}
	for i := range dev.Pins {
		if p := &dev.Pins[i]; p.Class == "" {
			p.Class = strings.ToLower(p.Role)
		}
	}
}

func params(dev *elab.Device, o *Options) []elab.Param {
	group := KindGroup(dev.Kind)
	out := make([]elab.Param, 0, len(dev.Params))
	have := map[string]bool{}
	for _, p := range dev.Params {
		name := p.Name
		if name == "" {
			name = positional(dev.Kind)
		} else if !dev.Spectre {
			name = strings.ToLower(name)
		}
		for _, g := range []string{group, "any"} {
			if c, ok := o.ParamAliases[g][name]; ok {
				name = c
				break
			}
			if c, ok := builtinAliases[g][name]; ok {
				name = c
				break
			}
		}
		if have[name] {
			continue // a named value overrides (the parser kept one)
		}
		have[name] = true
		out = append(out, elab.Param{Name: name, Value: p.Value})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func modelKey(d *elab.Design, dev *elab.Device, modelMap map[string]string, o *Options) string {
	if dev.Model == "" {
		return ""
	}
	name := dev.Model
	if m := lookupModel(d.Netlist, name, dev.Spectre); m != nil && m.BinOf != "" {
		name = m.BinOf
	}
	key := name
	lower := !dev.Spectre || o.Fold
	if lower {
		key = strings.ToLower(name)
	}
	if d.Side == ir.SideA {
		if v, ok := modelMap[strings.ToLower(key)]; ok {
			// The mapped name is keyed like a model name of side B: SPICE
			// family model keys are always lower case.
			key = v
			if lower {
				key = strings.ToLower(key)
			}
		}
	}
	return key
}

func lookupModel(nl *ir.Netlist, name string, spectre bool) *ir.Model {
	if m, ok := nl.Models[ir.KeyIn(name, spectre)]; ok {
		return m
	}
	return nl.Models[ir.Key(name)]
}

func perFinger(model string, o *Options) bool {
	if o.PerFinger {
		return true
	}
	for _, g := range o.PerFingerModels {
		if ok, _ := path.Match(strings.ToLower(g), strings.ToLower(model)); ok {
			return true
		}
	}
	return false
}

// Get returns the parameter of a device by canonical name.
func Get(dev *elab.Device, name string) (ir.Value, bool) {
	ps := dev.Params
	i := sort.Search(len(ps), func(i int) bool { return ps[i].Name >= name })
	if i < len(ps) && ps[i].Name == name {
		return ps[i].Value, true
	}
	return ir.Value{}, false
}

// otherEnd maps the parameters of the drain of a MOS device to those of
// its source, and the reverse.
var otherEnd = map[string]string{"ad": "as", "as": "ad", "pd": "ps", "ps": "pd", "nrd": "nrs", "nrs": "nrd"}

// SwapEnds returns the name that a parameter of a MOS device has once the
// drain and the source are exchanged: as for ad. Other names are unchanged.
func SwapEnds(name string) string {
	if o, ok := otherEnd[name]; ok {
		return o
	}
	return name
}

// EndsSwapped returns dev with the parameters of the drain and of the
// source exchanged. dev itself is not changed.
func EndsSwapped(dev *elab.Device) *elab.Device {
	found := false
	for _, p := range dev.Params {
		found = found || otherEnd[p.Name] != ""
	}
	if !found {
		return dev
	}
	out := *dev
	out.Params = append([]elab.Param(nil), dev.Params...)
	for i := range out.Params {
		out.Params[i].Name = SwapEnds(out.Params[i].Name)
	}
	sort.Slice(out.Params, func(i, j int) bool { return out.Params[i].Name < out.Params[j].Name })
	return &out
}

// Set sets a numeric parameter, keeping the list sorted.
func Set(dev *elab.Device, name string, v float64) {
	SetValue(dev, name, ir.Value{Raw: strconv.FormatFloat(v, 'g', -1, 64), Num: v, IsNum: true})
}

// SetValue sets a parameter, keeping the list sorted.
func SetValue(dev *elab.Device, name string, val ir.Value) {
	ps := dev.Params
	i := sort.Search(len(ps), func(i int) bool { return ps[i].Name >= name })
	if i < len(ps) && ps[i].Name == name {
		ps[i].Value = val
		return
	}
	dev.Params = append(ps, elab.Param{})
	copy(dev.Params[i+1:], dev.Params[i:])
	dev.Params[i] = elab.Param{Name: name, Value: val}
}

// num returns a numeric parameter, or def when absent; ok is false when
// the parameter is present but not numeric.
func num(dev *elab.Device, name string, def float64) (float64, bool) {
	v, ok := Get(dev, name)
	if !ok {
		return def, true
	}
	return v.Num, v.IsNum
}

// Totals rewrites a MOS device through its effective totals
// (specs/comparison/normalization.md#effective-mos-size): w = w × m (× nf
// with the per-finger convention), nf = nf × m, ad, as, pd, ps × m, and
// m = 1. Nothing changes when a needed value is not numeric.
func Totals(dev *elab.Device, perFinger bool) {
	m, okm := num(dev, "m", 1)
	nf, oknf := num(dev, "nf", 1)
	if !okm || !oknf {
		return
	}
	if w, ok := Get(dev, "w"); ok && w.IsNum {
		wt := w.Num * m
		if perFinger {
			wt *= nf
		}
		Set(dev, "w", wt)
	}
	for _, p := range []string{"ad", "as", "pd", "ps"} {
		if v, ok := Get(dev, p); ok && v.IsNum && m != 1 {
			Set(dev, p, v.Num*m)
		}
	}
	Set(dev, "nf", nf*m)
	Set(dev, "m", 1)
}
