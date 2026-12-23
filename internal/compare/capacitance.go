package compare

import (
	"math"
	"slices"
	"sort"
	"strconv"

	"github.com/florian-devin/nvn/internal/compare/reduce"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// CapContributor is one of the largest capacitors of a pair.
type CapContributor struct {
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Source string  `json:"source"`
}

// CapSide is one side of a capacitance row.
type CapSide struct {
	Nets  [2]string        `json:"nets"`
	Sum   ir.CapSum        `json:"sum"`
	Count int64            `json:"count"`
	Top   []CapContributor `json:"top"`
}

// CapRow is a row of the Capacitance view (specs/comparison/capacitance.md).
type CapRow struct {
	A         *CapSide `json:"a"`
	B         *CapSide `json:"b"`
	CA        float64  `json:"c_a"`
	CB        float64  `json:"c_b"`
	Delta     float64  `json:"delta"`
	New       bool     `json:"new,omitempty"`
	Removed   bool     `json:"removed,omitempty"`
	Outside   bool     `json:"outside"`
	Unmatched bool     `json:"unmatched,omitempty"`
	Ground    bool     `json:"ground,omitempty"`
	// Waived is set when a waiver covers a pair outside tolerance;
	// Outside is then false.
	Waived bool `json:"waived,omitempty"`
	// Factor is the factor common to the capacitors of the row when their
	// values cannot be evaluated: CA and CB are then its multiples, not
	// farads (3*number and 5*number give 3 and 5, REQ-CMP-066).
	Factor   string   `json:"factor,omitempty"`
	WaivedBy []string `json:"waived_by,omitempty"`
}

// CapSummary are the capacitance cards. The totals do not include the
// rows with a factor.
type CapSummary struct {
	Pairs   int     `json:"pairs"`
	Outside int     `json:"outside"`
	CapsA   int64   `json:"caps_a"`
	CapsB   int64   `json:"caps_b"`
	TotalA  float64 `json:"total_a"`
	TotalB  float64 `json:"total_b"`
}

// factorKey identifies a net pair for one factor.
type factorKey struct {
	nets   [2]elab.NetID
	factor string
}

// factorPair is the aggregate of the capacitors of a net pair whose
// values are multiples of the same factor.
type factorPair struct {
	elab.CapPair
	factor string
}

// capPairs are the aggregates of a side: in farads, and per factor.
type capPairs struct {
	num    []elab.CapPair
	numIdx map[[2]elab.NetID]int
	fac    []factorPair
	facIdx map[factorKey]int
}

// sideCaps aggregates every capacitor of a side per net pair: the
// parasitic aggregates and the designed capacitors (REQ-CMP-060). Values
// that cannot be evaluated are aggregated per factor (REQ-CMP-066).
func sideCaps(d *elab.Design, top int) capPairs {
	fac, facIdx := []factorPair{}, map[factorKey]int{}
	idx := map[[2]elab.NetID]int{}
	pairs := make([]elab.CapPair, 0, len(d.Caps))
	for _, c := range d.Caps {
		idx[c.Nets] = len(pairs)
		pairs = append(pairs, c)
	}
	for _, dev := range d.Devices {
		if dev.Kind != ir.KindCap || !dev.TwoNodes() {
			continue
		}
		val, factor, ok := reduce.CapTerm(&dev)
		if !ok {
			continue
		}
		a, b := dev.Pins[0].Net, dev.Pins[1].Net
		if a == b || a < 0 || b < 0 {
			continue
		}
		if b < a {
			a, b = b, a
		}
		k := [2]elab.NetID{a, b}
		if factor != "" {
			fk := factorKey{k, factor}
			i, ok := facIdx[fk]
			if !ok {
				i = len(fac)
				facIdx[fk] = i
				fac = append(fac, factorPair{elab.CapPair{Nets: k}, factor})
			}
			addCap(&fac[i].CapPair, &dev, val)
			continue
		}
		i, ok := idx[k]
		if !ok {
			i = len(pairs)
			idx[k] = i
			pairs = append(pairs, elab.CapPair{Nets: k})
		}
		addCap(&pairs[i], &dev, val)
	}
	for _, c := range d.SymCaps {
		if c.Nets[0] == c.Nets[1] {
			continue
		}
		fk := factorKey{c.Nets, c.Factor}
		i, ok := facIdx[fk]
		if !ok {
			i = len(fac)
			facIdx[fk] = i
			fac = append(fac, factorPair{elab.CapPair{Nets: c.Nets}, c.Factor})
		}
		p := &fac[i].CapPair
		p.Sum.Add(c.Coef)
		p.Count++
		p.Top = append(p.Top, ir.Contributor{Name: c.Name, Value: c.Coef, Loc: c.Loc})
	}
	for i := range pairs {
		pairs[i].Top = elab.TrimTop(pairs[i].Top, top)
	}
	elab.SortCaps(pairs)
	idx = map[[2]elab.NetID]int{}
	for i, p := range pairs {
		idx[p.Nets] = i
	}
	sort.Slice(fac, func(i, j int) bool {
		x, y := &fac[i], &fac[j]
		if x.Nets != y.Nets {
			return x.Nets[0] < y.Nets[0] || x.Nets[0] == y.Nets[0] && x.Nets[1] < y.Nets[1]
		}
		return x.factor < y.factor
	})
	for i := range fac {
		fac[i].Top = elab.TrimTop(fac[i].Top, top)
		facIdx[factorKey{fac[i].Nets, fac[i].factor}] = i
	}
	return capPairs{pairs, idx, fac, facIdx}
}

// addCap adds a designed capacitor of value val to a pair.
func addCap(p *elab.CapPair, dev *elab.Device, val float64) {
	p.Sum.Add(val)
	p.Count += int64(len(dev.Origin))
	p.Top = append(p.Top, ir.Contributor{Name: dev.Path, Value: val, Loc: dev.Origin[0].Loc})
}

func capSide(d *elab.Design, p *elab.CapPair) *CapSide {
	s := &CapSide{Nets: [2]string{d.Nets[p.Nets[0]].Name, d.Nets[p.Nets[1]].Name}, Sum: p.Sum, Count: p.Count, Top: []CapContributor{}}
	for _, c := range p.Top {
		s.Top = append(s.Top, CapContributor{Name: c.Name, Value: c.Value, Source: locString(d.Netlist, c.Loc)})
	}
	return s
}

// capacitance compares the net pairs of both sides and returns the total
// capacitance of every net per side.
func (c *Compare) capacitance(r *Result) [2][]float64 {
	a, b := c.A.Design, c.B.Design
	pool := c.pool
	if pool == nil {
		pool = parallel.New(1)
	}
	var ca, cb capPairs
	pool.For(2, func(i int) {
		if i == 0 {
			ca = sideCaps(a, c.Options.TopContributors)
		} else {
			cb = sideCaps(b, c.Options.TopContributors)
		}
	})
	pa, pb, ib := ca.num, cb.num, cb.numIdx
	// The net pairs, with those of the nets that only capacitors reach.
	netPairs := c.capOnlyNets(&ca, &cb, pool)
	toB, toA := netPairs[0], netPairs[1]
	totals := [2][]float64{make([]float64, len(a.Nets)), make([]float64, len(b.Nets))}
	var sum CapSummary
	var ta, tb ir.CapSum
	for _, p := range pa {
		f := p.Sum.Float64()
		totals[0][p.Nets[0]] += f
		totals[0][p.Nets[1]] += f
		sum.CapsA += p.Count
		ta.AddSum(p.Sum)
	}
	for _, p := range pb {
		f := p.Sum.Float64()
		totals[1][p.Nets[0]] += f
		totals[1][p.Nets[1]] += f
		sum.CapsB += p.Count
		tb.AddSum(p.Sum)
	}
	rel, abs := c.Options.EffectiveCapTolerance(), c.Options.CapAbsTolerance
	// Each A pair finds its B pair; the rows (A pairs in order, then the
	// B pairs left over) are then built in parallel over fixed shards.
	type job struct {
		a, b      int // pair indexes, -1 when absent
		unmatched bool
		k         [2]elab.NetID // B nets of an A pair without B pair, or A nets of a B pair
	}
	jobs := make([]job, len(pa), len(pa)+len(pb))
	used := make([]bool, len(pb))
	for i := range pa {
		p := &pa[i]
		n0, n1 := toB[p.Nets[0]], toB[p.Nets[1]]
		if n0 < 0 || n1 < 0 {
			jobs[i] = job{a: i, b: -1, unmatched: true}
			continue
		}
		k := [2]elab.NetID{min(n0, n1), max(n0, n1)}
		j, ok := ib[k]
		if !ok {
			j = -1
		} else {
			used[j] = true
		}
		jobs[i] = job{a: i, b: j, k: k}
	}
	for j := range pb {
		if used[j] {
			continue
		}
		p := &pb[j]
		n0, n1 := toA[p.Nets[0]], toA[p.Nets[1]]
		if n0 < 0 || n1 < 0 {
			jobs = append(jobs, job{a: -1, b: j, unmatched: true})
			continue
		}
		jobs = append(jobs, job{a: -1, b: j, k: [2]elab.NetID{min(n0, n1), max(n0, n1)}})
	}
	rows := make([]CapRow, len(jobs))
	shards := parallel.Shards(len(jobs), rowShard)
	pool.For(len(shards), func(si int) {
		for x := shards[si][0]; x < shards[si][1]; x++ {
			jb := jobs[x]
			var ra, rb *CapSide
			ground := false
			if jb.a >= 0 {
				p := &pa[jb.a]
				ra = capSide(a, p)
				ground = a.Nets[p.Nets[0]].Ground || a.Nets[p.Nets[1]].Ground
			}
			if jb.b >= 0 {
				p := &pb[jb.b]
				rb = capSide(b, p)
				ground = ground || jb.a < 0 && (b.Nets[p.Nets[0]].Ground || b.Nets[p.Nets[1]].Ground)
			}
			switch {
			case jb.unmatched:
			case ra == nil:
				ra = &CapSide{Nets: [2]string{a.Nets[jb.k[0]].Name, a.Nets[jb.k[1]].Name}, Top: []CapContributor{}}
			case rb == nil:
				rb = &CapSide{Nets: [2]string{b.Nets[jb.k[0]].Name, b.Nets[jb.k[1]].Name}, Top: []CapContributor{}}
			}
			rows[x] = CapRowOf(ra, rb, jb.unmatched, ground, "", rel, abs)
		}
	})
	rows = c.dropBelowMin(rows)
	rows = append(rows, c.factorRows(ca, cb, toB, toA, rel)...)
	for _, p := range ca.fac {
		sum.CapsA += p.Count
	}
	for _, p := range cb.fac {
		sum.CapsB += p.Count
	}
	for _, x := range rows {
		if x.Outside {
			sum.Outside++
		}
	}
	r.Capacitance = rows
	sum.Pairs = len(rows)
	sum.TotalA, sum.TotalB = ta.Float64(), tb.Float64()
	r.Summary.Capacitance = sum
	return totals
}

// dropBelowMin leaves out the net pairs whose capacitance is below min_cap
// on both sides (REQ-CMP-035); the totals keep them.
func (c *Compare) dropBelowMin(rows []CapRow) []CapRow {
	c.belowMin = [2]int64{}
	lim := c.Options.MinCap
	if lim <= 0 {
		return rows
	}
	return slices.DeleteFunc(rows, func(x CapRow) bool {
		if math.Abs(x.CA) >= lim || math.Abs(x.CB) >= lim {
			return false
		}
		for i, s := range []*CapSide{x.A, x.B} {
			if s != nil {
				c.belowMin[i] += s.Count
			}
		}
		return true
	})
}

// factorRows compares the net pairs whose values cannot be evaluated,
// factor by factor: the pairs of A in order, then those of B only
// (REQ-CMP-066).
func (c *Compare) factorRows(ca, cb capPairs, toB, toA []elab.NetID, rel float64) []CapRow {
	a, b := c.A.Design, c.B.Design
	var rows []CapRow
	used := make([]bool, len(cb.fac))
	// partner returns the nets of the pair on the other side.
	partner := func(n [2]elab.NetID, to []elab.NetID) ([2]elab.NetID, bool) {
		x, y := to[n[0]], to[n[1]]
		return [2]elab.NetID{min(x, y), max(x, y)}, x >= 0 && y >= 0
	}
	ground := func(d *elab.Design, n [2]elab.NetID) bool { return d.Nets[n[0]].Ground || d.Nets[n[1]].Ground }
	empty := func(d *elab.Design, n [2]elab.NetID) *CapSide {
		return &CapSide{Nets: [2]string{d.Nets[n[0]].Name, d.Nets[n[1]].Name}, Top: []CapContributor{}}
	}
	// Equal factors first, then factors equal within the tolerance.
	byNets := map[[2]elab.NetID][]int{}
	for j := range cb.fac {
		byNets[cb.fac[j].Nets] = append(byNets[cb.fac[j].Nets], j)
	}
	pair := make([]int, len(ca.fac))
	for i := range ca.fac {
		pair[i] = -1
		if k, ok := partner(ca.fac[i].Nets, toB); ok {
			if j, found := cb.facIdx[factorKey{k, ca.fac[i].factor}]; found {
				pair[i], used[j] = j, true
			}
		}
	}
	for i := range ca.fac {
		k, ok := partner(ca.fac[i].Nets, toB)
		if pair[i] >= 0 || !ok {
			continue
		}
		for _, j := range byNets[k] {
			if !used[j] && reduce.SameFactor(ca.fac[i].factor, cb.fac[j].factor, rel) {
				pair[i], used[j] = j, true
				break
			}
		}
	}
	for i := range ca.fac {
		p := &ca.fac[i]
		var rb *CapSide
		k, ok := partner(p.Nets, toB)
		if ok {
			if j := pair[i]; j >= 0 {
				rb = capSide(b, &cb.fac[j].CapPair)
			} else {
				rb = empty(b, k)
			}
		}
		rows = append(rows, CapRowOf(capSide(a, &p.CapPair), rb, !ok, ground(a, p.Nets), p.factor, rel, 0))
	}
	for j := range cb.fac {
		if used[j] {
			continue
		}
		p := &cb.fac[j]
		var ra *CapSide
		k, ok := partner(p.Nets, toA)
		if ok {
			ra = empty(a, k)
		}
		rows = append(rows, CapRowOf(ra, capSide(b, &p.CapPair), !ok, ground(b, p.Nets), p.factor, rel, 0))
	}
	return rows
}

// plain rounds a multiple to 12 digits, which hides the binary noise of
// the fixed-point sum: 3, not 3.0000000000000004.
func plain(v float64) float64 {
	r, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 12, 64), 64)
	if err != nil {
		return v
	}
	return r
}

// CapRowOf compares the two sides of a net pair: Δ, new, removed and
// outside tolerance (specs/comparison/capacitance.md#comparison). With a
// factor, abs, in farads, must be 0.
func CapRowOf(ra, rb *CapSide, unmatched, ground bool, factor string, rel, abs float64) CapRow {
	x := CapRow{A: ra, B: rb, Unmatched: unmatched, Ground: ground, Factor: factor}
	if ra != nil {
		x.CA = ra.Sum.Float64()
	}
	if rb != nil {
		x.CB = rb.Sum.Float64()
	}
	if factor != "" {
		x.CA, x.CB = plain(x.CA), plain(x.CB)
	}
	switch {
	case x.CA != 0:
		x.Delta = (x.CB - x.CA) / math.Abs(x.CA)
	default:
		x.Delta, x.New = x.CB, x.CB != 0
	}
	x.Removed = x.CA != 0 && x.CB == 0 && !unmatched
	if factor != "" && rb != nil && rb.Count > 0 {
		x.Removed = false // 3*number → 0*number
	}
	x.Outside = math.Abs(x.CB-x.CA) > math.Max(rel*math.Max(math.Abs(x.CA), math.Abs(x.CB)), abs)
	return x
}
