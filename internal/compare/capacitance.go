package compare

import (
	"math"

	"github.com/florian-devin/nvn/internal/compare/normalize"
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
	Waived   bool     `json:"waived,omitempty"`
	WaivedBy []string `json:"waived_by,omitempty"`
}

// CapSummary are the capacitance cards.
type CapSummary struct {
	Pairs   int     `json:"pairs"`
	Outside int     `json:"outside"`
	CapsA   int64   `json:"caps_a"`
	CapsB   int64   `json:"caps_b"`
	TotalA  float64 `json:"total_a"`
	TotalB  float64 `json:"total_b"`
}

// sideCaps aggregates every capacitor of a side per net pair: the
// parasitic aggregates and the designed capacitors (REQ-CMP-060).
func sideCaps(d *elab.Design, top int) ([]elab.CapPair, map[[2]elab.NetID]int) {
	idx := map[[2]elab.NetID]int{}
	pairs := make([]elab.CapPair, 0, len(d.Caps))
	for _, c := range d.Caps {
		idx[c.Nets] = len(pairs)
		pairs = append(pairs, c)
	}
	for _, dev := range d.Devices {
		if dev.Kind != ir.KindCap || len(dev.Pins) != 2 {
			continue
		}
		v, ok := normalize.Get(&dev, "c")
		if !ok || !v.IsNum {
			continue
		}
		mult := 1.0
		if m, ok := normalize.Get(&dev, "m"); ok && m.IsNum {
			mult = m.Num
		}
		a, b := dev.Pins[0].Net, dev.Pins[1].Net
		if a == b || a < 0 || b < 0 {
			continue
		}
		if b < a {
			a, b = b, a
		}
		k := [2]elab.NetID{a, b}
		i, ok := idx[k]
		if !ok {
			i = len(pairs)
			idx[k] = i
			pairs = append(pairs, elab.CapPair{Nets: k})
		}
		p := &pairs[i]
		val := v.Num * mult
		p.Sum.Add(val)
		p.Count += int64(len(dev.Origin))
		p.Top = append(p.Top, ir.Contributor{Name: dev.Path, Value: val, Loc: dev.Origin[0].Loc})
	}
	for i := range pairs {
		pairs[i].Top = elab.TrimTop(pairs[i].Top, top)
	}
	elab.SortCaps(pairs)
	idx = map[[2]elab.NetID]int{}
	for i, p := range pairs {
		idx[p.Nets] = i
	}
	return pairs, idx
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
	a, b, m := c.A.Design, c.B.Design, c.Match
	pool := c.pool
	if pool == nil {
		pool = parallel.New(1)
	}
	var pa, pb []elab.CapPair
	var ib map[[2]elab.NetID]int
	pool.For(2, func(i int) {
		if i == 0 {
			pa, _ = sideCaps(a, c.Options.TopContributors)
		} else {
			pb, ib = sideCaps(b, c.Options.TopContributors)
		}
	})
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
		n0, n1 := m.NetA[p.Nets[0]], m.NetA[p.Nets[1]]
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
		n0, n1 := m.NetB[p.Nets[0]], m.NetB[p.Nets[1]]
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
			rows[x] = CapRowOf(ra, rb, jb.unmatched, ground, rel, abs)
		}
	})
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

// CapRowOf compares the two sides of a net pair: Δ, new, removed and
// outside tolerance (specs/comparison/capacitance.md#comparison).
func CapRowOf(ra, rb *CapSide, unmatched, ground bool, rel, abs float64) CapRow {
	x := CapRow{A: ra, B: rb, Unmatched: unmatched, Ground: ground}
	if ra != nil {
		x.CA = ra.Sum.Float64()
	}
	if rb != nil {
		x.CB = rb.Sum.Float64()
	}
	switch {
	case x.CA != 0:
		x.Delta = (x.CB - x.CA) / math.Abs(x.CA)
	default:
		x.Delta, x.New = x.CB, x.CB != 0
	}
	x.Removed = x.CA != 0 && x.CB == 0 && !unmatched
	if !unmatched {
		x.Outside = math.Abs(x.CB-x.CA) > math.Max(rel*math.Max(math.Abs(x.CA), math.Abs(x.CB)), abs)
	}
	return x
}
