// Package reduce removes electrically irrelevant differences before
// matching: shorted devices, and merges of capacitors, series and
// parallel resistors, parallel MOS devices and series MOS stacks
// (specs/comparison/reduction.md). Parasitic folding is done while
// parsing (internal/parse/para).
package reduce

import (
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/units"
)

// Options select the reductions.
type Options struct {
	DropShorted      bool
	MergeCaps        bool
	MergeSeriesR     bool
	MergeParallelR   bool
	MergeParallelMOS bool
	MergeSeriesMOS   bool
	// Tolerance is the relative tolerance used to decide that parameters
	// of parallel MOS devices are equal.
	Tolerance float64
	Pool      *parallel.Pool
}

// Stats counts the reductions of one side.
type Stats struct {
	Shorted        int `json:"shorted_devices"`
	MergedCaps     int `json:"merged_caps"`
	MergedSeriesR  int `json:"merged_series_r"`
	MergedParallel int `json:"merged_parallel_r"`
	MergedMOS      int `json:"merged_mos"`
	MergedStacks   int `json:"merged_mos_stacks"`
}

// Run applies the reductions to d in the order of the spec.
func Run(d *elab.Design, o Options) Stats {
	if o.Pool == nil {
		o.Pool = parallel.New(1)
	}
	var st Stats
	foldMultipliers(d, o)
	if o.DropShorted {
		st.Shorted = dropShorted(d)
	}
	if o.MergeCaps {
		st.MergedCaps = mergeParallel(d, func(dev *elab.Device) (string, bool) {
			if dev.Kind != ir.KindCap || dev.Parasitic {
				return "", false
			}
			_, factor, ok := CapTerm(dev)
			return factor, ok
		}, mergeCaps)
	}
	if o.MergeSeriesR {
		st.MergedSeriesR = mergeSeries(d)
	}
	if o.MergeParallelR {
		st.MergedParallel = mergeParallel(d, func(dev *elab.Device) (string, bool) { return "", dev.Kind == ir.KindRes && !dev.Parasitic }, mergeRes)
	}
	if o.MergeParallelMOS {
		st.MergedMOS = mergeMOS(d, o)
	}
	if o.MergeSeriesMOS {
		st.MergedStacks = mergeStacks(d, o)
		// Parallel stacks become parallel devices (REQ-CMP-034).
		if st.MergedStacks > 0 && o.MergeParallelMOS {
			st.MergedMOS += mergeMOS(d, o)
		}
	}
	return st
}

// foldMultipliers writes the multiplier of the devices that merging would
// fold into the value of one device, so that a capacitor with m = 2 is
// equal to the two capacitors it stands for even when only one side has
// something to merge: c × m, r / m (REQ-CMP-030, REQ-CMP-031).
func foldMultipliers(d *elab.Design, o Options) {
	shards := parallel.Shards(len(d.Devices), 4096)
	o.Pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			dev := &d.Devices[i]
			if dev.Parasitic {
				continue
			}
			switch dev.Kind {
			case ir.KindCap:
				if v, ok := normalize.Get(dev, "m"); o.MergeCaps && ok && !(v.IsNum && v.Num == 1) {
					mergeCaps([]*elab.Device{dev})
				}
			case ir.KindRes:
				if m, ok := mult(dev); (o.MergeSeriesR || o.MergeParallelR) && ok && m != 1 && m != 0 {
					mergeRes([]*elab.Device{dev})
				}
			}
		}
	})
}

func dropShorted(d *elab.Design) int {
	kept := d.Devices[:0]
	n := 0
	for _, dev := range d.Devices {
		if allSame(&dev) {
			n++
			continue
		}
		kept = append(kept, dev)
	}
	d.Devices = kept
	return n
}

// allSame reports whether the terminals of a device are all on one net.
// The substrate and coupling pins of a two-node device do not count, and
// a black box that holds more than what its ports show is not shorted
// (REQ-CMP-027).
func allSame(dev *elab.Device) bool {
	if dev.Opaque {
		return false
	}
	n, net := 0, elab.NoNet
	for _, p := range dev.Pins {
		if p.Role == elab.RoleCoupled || p.Role == elab.RoleSub && dev.Kind != ir.KindBlackBox {
			continue
		}
		if p.Net < 0 || n > 0 && p.Net != net {
			return false
		}
		net = p.Net
		n++
	}
	return n >= 2
}

func netPair(dev *elab.Device) [2]elab.NetID {
	a, b := dev.Pins[0].Net, dev.Pins[1].Net
	if b < a {
		a, b = b, a
	}
	return [2]elab.NetID{a, b}
}

func pairKey(dev *elab.Device) string {
	p := netPair(dev)
	return dev.ModelKey + "\x00" + strconv.Itoa(int(p[0])) + "," + strconv.Itoa(int(p[1])) + "," + strconv.Itoa(int(dev.Sub()))
}

func value(dev *elab.Device, name string) (float64, bool) {
	v, ok := normalize.Get(dev, name)
	return v.Num, ok && v.IsNum
}

func mult(dev *elab.Device) (float64, bool) {
	v, ok := normalize.Get(dev, "m")
	if !ok {
		return 1, true
	}
	return v.Num, v.IsNum
}

// mergeParallel merges two-terminal devices selected by sel that share
// their model, unordered net pair and the group sel returns, with merge
// computing the result.
func mergeParallel(d *elab.Design, sel func(*elab.Device) (string, bool), merge func([]*elab.Device) bool) int {
	groups := map[string][]int{}
	var order []string
	for i := range d.Devices {
		dev := &d.Devices[i]
		if !dev.TwoNodes() {
			continue
		}
		group, ok := sel(dev)
		if !ok {
			continue
		}
		k := pairKey(dev)
		if group != "" {
			k += "\x00" + group
		}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], i)
	}
	drop := make([]bool, len(d.Devices))
	n := 0
	for _, k := range order {
		g := groups[k]
		if len(g) < 2 {
			continue
		}
		devs := make([]*elab.Device, len(g))
		for i, j := range g {
			devs[i] = &d.Devices[j]
		}
		if !merge(devs) {
			continue
		}
		for _, j := range g[1:] {
			devs[0].Origin = append(devs[0].Origin, d.Devices[j].Origin...)
			devs[0].Merges |= elab.MergedParallel | d.Devices[j].Merges
			elab.MergeCard(devs[0], &d.Devices[j])
			drop[j] = true
			n++
		}
	}
	compact(d, drop)
	return n
}

func compact(d *elab.Design, drop []bool) {
	kept := d.Devices[:0]
	for i := range d.Devices {
		if !drop[i] {
			kept = append(kept, d.Devices[i])
		}
	}
	d.Devices = kept
}

// mergeCaps: c = Σ c × m, m = 1. The values of devs are numbers, or
// multiples of the same factor: 3*number and 2*number give 5*number.
func mergeCaps(devs []*elab.Device) bool {
	var sum ir.FloatSum
	factor := ""
	for _, dev := range devs {
		c, f, ok := CapTerm(dev)
		if !ok {
			return false
		}
		sum.Add(c)
		if f != "" {
			factor = f
		}
	}
	if factor == "" {
		normalize.Set(devs[0], "c", sum.Float64())
	} else {
		x, err := expr.Parse("1*"+factor, units.SPICE)
		if err != nil {
			return false
		}
		// The leftmost operand is the 1.
		one := x
		for len(one.Args) > 0 {
			one = one.Args[0]
		}
		one.Num = sum.Float64()
		normalize.SetValue(devs[0], "c", ir.Value{Raw: x.Short(), Expr: x})
	}
	normalize.Set(devs[0], "m", 1)
	return true
}

// Term splits a value into a number and the factor that could not be
// evaluated ("" for a number): 3*number is 3 × number (REQ-CMP-066).
func Term(v ir.Value) (coef float64, factor string, ok bool) {
	switch {
	case v.IsNum:
		return v.Num, "", true
	case v.Expr != nil:
		return expr.Factor(v.Expr)
	}
	return 0, "", false
}

// SameFactor reports whether two factors are equal, their numbers within
// the relative tolerance rel: 3+number and 3.003+number.
func SameFactor(a, b string, rel float64) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	x, errX := expr.Parse(a, units.SPICE)
	y, errY := expr.Parse(b, units.SPICE)
	return errX == nil && errY == nil && expr.Close(x, y, max(rel, ir.RoundOff))
}

// CapTerm is c × m of a capacitor as a number and a factor. ok is false
// without a usable value.
func CapTerm(dev *elab.Device) (coef float64, factor string, ok bool) {
	c, ok := normalize.Get(dev, "c")
	if !ok {
		return 0, "", false
	}
	m, okm := normalize.Get(dev, "m")
	switch {
	case !okm:
		return Term(c)
	case c.IsNum && m.IsNum:
		return c.Num * m.Num, "", true
	}
	node := func(v ir.Value) *expr.Node {
		if v.IsNum {
			return &expr.Node{Op: expr.OpNum, Num: v.Num}
		}
		return v.Expr
	}
	x, y := node(c), node(m)
	if x == nil || y == nil {
		return 0, "", false
	}
	return expr.Factor(&expr.Node{Op: expr.OpMul, Args: []*expr.Node{x, y}})
}

// mergeRes: r = 1 / Σ(m / rᵢ), m = 1.
func mergeRes(devs []*elab.Device) bool {
	var g ir.FloatSum
	for _, dev := range devs {
		r, ok := value(dev, "r")
		m, okm := mult(dev)
		if !ok || !okm || r == 0 {
			return false
		}
		g.Add(m / r)
	}
	normalize.Set(devs[0], "r", 1/g.Float64())
	normalize.Set(devs[0], "m", 1)
	return true
}

// mergeSeries merges chains of designed resistors with the same model
// joined by internal nets touching exactly two resistor pins and nothing
// else.
func mergeSeries(d *elab.Design) int {
	uses := make([][]int, len(d.Nets))
	for i := range d.Devices {
		for _, p := range d.Devices[i].Pins {
			if p.Net >= 0 {
				uses[p.Net] = append(uses[p.Net], i)
			}
		}
	}
	parent := make([]int, len(d.Devices))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	isR := func(i int) bool {
		dev := &d.Devices[i]
		return dev.Kind == ir.KindRes && !dev.Parasitic && dev.TwoNodes()
	}
	for id, u := range uses {
		nt := &d.Nets[id]
		if len(u) != 2 || nt.Port || nt.Global || nt.Ground || u[0] == u[1] {
			continue
		}
		a, b := u[0], u[1]
		if !isR(a) || !isR(b) || d.Devices[a].ModelKey != d.Devices[b].ModelKey || d.Devices[a].Sub() != d.Devices[b].Sub() {
			continue
		}
		ra, rb := find(a), find(b)
		if ra != rb {
			if rb < ra {
				ra, rb = rb, ra
			}
			parent[rb] = ra
		}
	}
	members := map[int][]int{}
	for i := range d.Devices {
		if isR(i) && find(i) != i {
			members[find(i)] = append(members[find(i)], i)
		}
	}
	var roots []int
	for r := range members {
		roots = append(roots, r)
	}
	sort.Ints(roots)
	drop := make([]bool, len(d.Devices))
	n := 0
	for _, r := range roots {
		all := append([]int{r}, members[r]...)
		sort.Ints(all)
		count := map[elab.NetID]int{}
		var seen []elab.NetID
		var sum ir.FloatSum
		ok := true
		for _, i := range all {
			rv, okr := value(&d.Devices[i], "r")
			m, okm := mult(&d.Devices[i])
			if !okr || !okm || m == 0 {
				ok = false
				break
			}
			sum.Add(rv / m)
			for _, p := range d.Devices[i].Pins[:2] {
				if count[p.Net] == 0 {
					seen = append(seen, p.Net)
				}
				count[p.Net]++
			}
		}
		var ends []elab.NetID
		for _, id := range seen {
			if count[id] == 1 {
				ends = append(ends, id)
			}
		}
		if !ok || len(ends) != 2 {
			continue
		}
		head := &d.Devices[r]
		head.Pins[0].Net, head.Pins[1].Net = ends[0], ends[1]
		normalize.Set(head, "r", sum.Float64())
		normalize.Set(head, "m", 1)
		for _, i := range all[1:] {
			head.Origin = append(head.Origin, d.Devices[i].Origin...)
			head.Merges |= elab.MergedSeries | d.Devices[i].Merges
			elab.MergeCard(head, &d.Devices[i])
			drop[i] = true
			n++
		}
	}
	compact(d, drop)
	return n
}

// mosFixed are the parameters a parallel MOS merge sums or checks
// specially; every other parameter must be equal (REQ-CMP-032).
var mosFixed = map[string]bool{"w": true, "m": true, "nf": true, "ad": true, "as": true, "pd": true, "ps": true}

// mosLayout are the per-finger extraction parameters: they never prevent
// a parallel MOS merge, and the merged device keeps one only when every
// finger has the same value (REQ-CMP-032).
var mosLayout = []string{"nrd", "nrs", "sa", "sb", "sd"}

func isLayout(name string) bool {
	for _, p := range mosLayout {
		if p == name {
			return true
		}
	}
	return false
}

func mosKey(dev *elab.Device) (string, bool) {
	var g, b, e string
	var sd []int
	for _, p := range dev.Pins {
		switch p.Role {
		case "g":
			g = strconv.Itoa(int(p.Net))
		case "b":
			b = strconv.Itoa(int(p.Net))
		case "d", "s":
			sd = append(sd, int(p.Net))
		default:
			e += p.Role + "=" + strconv.Itoa(int(p.Net)) + ";"
		}
	}
	if len(sd) != 2 {
		return "", false
	}
	sort.Ints(sd)
	return string(dev.Kind) + "\x00" + dev.ModelKey + "\x00" + g + "\x00" + b + "\x00" +
		strconv.Itoa(sd[0]) + "," + strconv.Itoa(sd[1]) + "\x00" + e, true
}

// Equal reports whether two values are equal within a relative
// tolerance; non-numeric values compare by normalised text.
func Equal(a, b ir.Value, rel float64) bool {
	if a.IsNum && b.IsNum {
		return ir.Within(a.Num, b.Num, rel, 0)
	}
	if a.IsNum != b.IsNum {
		return false
	}
	return Text(a) == Text(b)
}

// Text is the normalised text of a non-numeric value: the normalised
// expression, case-folded, without white space.
func Text(v ir.Value) string {
	s := v.Raw
	if v.Expr != nil {
		s = v.Expr.String()
	} else if v.Str != "" {
		s = v.Str
	}
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

func compatible(a, b *elab.Device, rel float64) bool {
	return compatibleSkip(a, b, rel, func(name string) bool { return mosFixed[name] || isLayout(name) })
}

// compatibleSkip reports whether every parameter that skip does not
// select is present on both devices and equal within rel.
func compatibleSkip(a, b *elab.Device, rel float64, skip func(string) bool) bool {
	i, j := 0, 0
	pa, pb := a.Params, b.Params
	for i < len(pa) || j < len(pb) {
		switch {
		case i < len(pa) && skip(pa[i].Name):
			i++
		case j < len(pb) && skip(pb[j].Name):
			j++
		case i < len(pa) && j < len(pb) && pa[i].Name == pb[j].Name:
			if !Equal(pa[i].Value, pb[j].Value, rel) {
				return false
			}
			i++
			j++
		default:
			return false // present on one device only
		}
	}
	return true
}

func mergeMOS(d *elab.Design, o Options) int {
	keys := make([]string, len(d.Devices))
	okk := make([]bool, len(d.Devices))
	shards := parallel.Shards(len(d.Devices), 4096)
	o.Pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			dev := &d.Devices[i]
			if classify.IsMOS(dev.Kind) && !dev.Parasitic {
				keys[i], okk[i] = mosKey(dev)
			}
		}
	})
	groups := map[string][]int{}
	var order []string
	for i := range d.Devices {
		if !okk[i] {
			continue
		}
		if _, ok := groups[keys[i]]; !ok {
			order = append(order, keys[i])
		}
		groups[keys[i]] = append(groups[keys[i]], i)
	}
	drop := make([]bool, len(d.Devices))
	n := 0
	for _, k := range order {
		g := groups[k]
		if len(g) < 2 {
			continue
		}
		var clusters [][]int
	next:
		for _, i := range g {
			for c := range clusters {
				if compatible(&d.Devices[clusters[c][0]], &d.Devices[i], o.Tolerance) {
					clusters[c] = append(clusters[c], i)
					continue next
				}
			}
			clusters = append(clusters, []int{i})
		}
		for _, c := range clusters {
			if len(c) < 2 || !sumMOS(d, c, o.Tolerance) {
				continue
			}
			for _, i := range c[1:] {
				d.Devices[c[0]].Origin = append(d.Devices[c[0]].Origin, d.Devices[i].Origin...)
				d.Devices[c[0]].Merges |= elab.MergedParallel | d.Devices[i].Merges
				elab.MergeCard(&d.Devices[c[0]], &d.Devices[i])
				drop[i] = true
				n++
			}
		}
	}
	compact(d, drop)
	return n
}

// sumMOS writes the merged totals into the first device of c. The drain
// and source parameters of a finger drawn the other way round are
// exchanged, so that they are added per net (REQ-CMP-032).
func sumMOS(d *elab.Design, c []int, rel float64) bool {
	var w, nf ir.FloatSum
	ends := map[string]*ir.FloatSum{"ad": {}, "as": {}, "pd": {}, "ps": {}}
	present := map[string]int{}
	drain := pinNet(&d.Devices[c[0]], "d")
	// name is what a parameter of the finger dev is on the merged device.
	name := func(dev *elab.Device, p string) string {
		if pinNet(dev, "d") != drain {
			return normalize.SwapEnds(p)
		}
		return p
	}
	for _, i := range c {
		dev := &d.Devices[i]
		m, ok := mult(dev)
		if !ok {
			return false
		}
		wi, okw := value(dev, "w")
		if !okw {
			return false
		}
		nfi := 1.0
		if v, ok := normalize.Get(dev, "nf"); ok {
			if !v.IsNum {
				return false
			}
			nfi = v.Num
		}
		w.Add(wi * m)
		nf.Add(nfi * m)
		for _, p := range []string{"ad", "as", "pd", "ps"} {
			if v, ok := normalize.Get(dev, p); ok {
				if !v.IsNum {
					return false
				}
				q := name(dev, p)
				ends[q].Add(v.Num * m)
				present[q]++
			}
		}
	}
	head := &d.Devices[c[0]]
	normalize.Set(head, "w", w.Float64())
	normalize.Set(head, "nf", nf.Float64())
	normalize.Set(head, "m", 1)
	for _, p := range []string{"ad", "as", "pd", "ps"} {
		if present[p] == len(c) {
			normalize.Set(head, p, ends[p].Float64())
		}
	}
	// A layout parameter stays only when all fingers agree, so that the
	// merged device does not depend on which finger comes first.
	for _, p := range mosLayout {
		v, ok := normalize.Get(head, p)
		same := true
		for _, i := range c[1:] {
			dev := &d.Devices[i]
			w, okw := normalize.Get(dev, name(dev, p))
			same = same && ok == okw && (!ok || Equal(v, w, rel))
		}
		if !same {
			drop(head, p)
		}
	}
	return true
}

// drop removes a parameter from a device.
func drop(dev *elab.Device, name string) {
	for i, p := range dev.Params {
		if p.Name == name {
			dev.Params = append(dev.Params[:i], dev.Params[i+1:]...)
			return
		}
	}
}
