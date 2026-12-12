package library

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/units"
)

// Bins (specs/comparison/model-libraries.md#bins): bins of a family are
// paired by their range, the box of geometry they are valid for, and
// each family pair compares the area its bins cover on each side.

// rangeTol is the relative tolerance of bin bounds (REQ-CMP-085).
const rangeTol = 1e-9

// maxCells bounds the coverage grid of one family pair.
const maxCells = 1 << 22

// dim is one dimension of bin ranges: a …min/…max pair of
// bin_range_params.
type dim struct {
	min, max string
	label    string
	// lw marks the L and W bounds: scaled by scalm, and unbounded from
	// 1 m (the BSIM default lmax = wmax = 1).
	lw bool
}

// Dims returns the dimensions of bin_range_params, in the order of their
// first name, or an error when a name does not end in min or max or has
// no counterpart.
func Dims(params []string) ([]dim, error) {
	var out []dim
	seen := map[string]int{}
	has := map[string]bool{}
	for _, p := range params {
		p = strings.ToLower(strings.TrimSpace(p))
		has[p] = true
		var prefix string
		switch {
		case strings.HasSuffix(p, "min"):
			prefix = strings.TrimSuffix(p, "min")
		case strings.HasSuffix(p, "max"):
			prefix = strings.TrimSuffix(p, "max")
		default:
			return nil, fmt.Errorf("%s does not end in min or max", p)
		}
		if prefix == "" {
			return nil, fmt.Errorf("%s has no dimension name before min or max", p)
		}
		if _, ok := seen[prefix]; ok {
			continue
		}
		seen[prefix] = len(out)
		out = append(out, dim{min: prefix + "min", max: prefix + "max", label: dimLabel(prefix), lw: prefix == "l" || prefix == "w"})
	}
	for _, d := range out {
		if !has[d.min] {
			return nil, fmt.Errorf("%s comes without %s", d.max, d.min)
		}
		if !has[d.max] {
			return nil, fmt.Errorf("%s comes without %s", d.min, d.max)
		}
	}
	return out, nil
}

func dimLabel(prefix string) string {
	switch prefix {
	case "l":
		return "L"
	case "w":
		return "W"
	case "nfin":
		return "NFIN"
	case "nf":
		return "NF"
	}
	return strings.ToUpper(prefix)
}

// box is the range of a bin in the dimensions of its family pair:
// lo ≤ x < hi in every dimension.
type box struct {
	lo, hi []float64
}

// binBox computes the range of a bin. missing lists the bounds the bin
// does not write and bad those that cannot be evaluated (both take the
// simulator default: 0, or unbounded).
func binBox(m *model, ds []dim, scalm float64) (b box, missing, bad []string) {
	b = box{lo: make([]float64, len(ds)), hi: make([]float64, len(ds))}
	get := func(name string, lw bool) (float64, bool) {
		v, ok := m.param(name)
		if !ok {
			missing = append(missing, name)
			return 0, false
		}
		if !v.V.IsNum {
			bad = append(bad, name)
			return 0, false
		}
		x := v.V.Num
		if lw && scalm > 0 {
			x *= scalm
		}
		return x, true
	}
	for i, d := range ds {
		if x, ok := get(d.min, d.lw); ok {
			b.lo[i] = x
		}
		b.hi[i] = math.Inf(1)
		if x, ok := get(d.max, d.lw); ok && !(d.lw && x >= 1) {
			b.hi[i] = x
		}
	}
	return b, missing, bad
}

// cardParams are the card parameters of a bin compared as parameters:
// all but the range parameters of its family pair, which are its key
// (the range, with defaults for missing bounds and scalm applied).
func cardParams(m *model, ds []dim) []value {
	skip := map[string]bool{}
	for _, d := range ds {
		skip[d.min], skip[d.max] = true, true
	}
	all := m.values()
	out := all[:0]
	for _, p := range all {
		if !skip[strings.ToLower(p.Name)] {
			out = append(out, p)
		}
	}
	return out
}

// near reports whether two finite bounds are equal within rangeTol.
func near(a, b float64) bool {
	return math.Abs(a-b) <= rangeTol*math.Max(math.Abs(a), math.Abs(b))
}

// canon groups the bound values of each dimension, from both sides, so
// that consecutive values within rangeTol fall in one group, and replaces
// every value by the smallest of its group. 0 and unbounded stay
// themselves.
func canon(boxes [][]box, n int) {
	for d := 0; d < n; d++ {
		var vals []float64
		for _, side := range boxes {
			for _, b := range side {
				vals = append(vals, b.lo[d], b.hi[d])
			}
		}
		sort.Float64s(vals)
		rep := map[float64]float64{}
		// Each value is compared with the first of its group, so a group
		// never spans more than the tolerance.
		var first float64
		for i, v := range vals {
			if i == 0 || v == 0 || math.IsInf(v, 0) || first == 0 || math.IsInf(first, 0) || !near(first, v) {
				first = v
			}
			rep[v] = first
		}
		for _, side := range boxes {
			for _, b := range side {
				b.lo[d], b.hi[d] = rep[b.lo[d]], rep[b.hi[d]]
			}
		}
	}
}

// key writes a canonical box exactly, for pairing and row IDs.
func (b box) key(ds []dim) string {
	var parts []string
	for i, d := range ds {
		parts = append(parts, d.min+"="+num(b.lo[i])+","+d.max+"="+num(b.hi[i]))
	}
	return strings.Join(parts, ",")
}

func num(x float64) string {
	if math.IsInf(x, 1) {
		return "inf"
	}
	return strconv.FormatFloat(x, 'g', -1, 64)
}

// text writes a box for people: L [20n, 1u) × W [100n, 10u).
func (b box) text(ds []dim) string {
	var parts []string
	for i, d := range ds {
		parts = append(parts, fmt.Sprintf("%s [%s, %s)", d.label, bound(b.lo[i]), bound(b.hi[i])))
	}
	return strings.Join(parts, " × ")
}

func bound(x float64) string {
	if math.IsInf(x, 1) {
		return "∞"
	}
	return units.Format(x)
}

// less orders canonical boxes: by lower then upper bound, dimension by
// dimension.
func (b box) less(c box) bool {
	for i := range b.lo {
		if b.lo[i] != c.lo[i] {
			return b.lo[i] < c.lo[i]
		}
		if b.hi[i] != c.hi[i] {
			return b.hi[i] < c.hi[i]
		}
	}
	return false
}

func (b box) overlaps(c box) bool {
	for i := range b.lo {
		if math.Max(b.lo[i], c.lo[i]) >= math.Min(b.hi[i], c.hi[i]) {
			return false
		}
	}
	return true
}

// grid is the coverage grid of a family pair: the cells between the
// canonical bounds of each dimension, from both sides.
type grid struct {
	coords [][]float64
	size   []int
	cells  int
}

func newGrid(boxes [][]box, n int) *grid {
	g := &grid{cells: 1}
	for d := 0; d < n; d++ {
		set := map[float64]bool{0: true, math.Inf(1): true}
		for _, side := range boxes {
			for _, b := range side {
				set[b.lo[d]], set[b.hi[d]] = true, true
			}
		}
		var cs []float64
		for v := range set {
			cs = append(cs, v)
		}
		sort.Float64s(cs)
		g.coords = append(g.coords, cs)
		g.size = append(g.size, len(cs)-1)
		if g.cells > maxCells {
			continue
		}
		g.cells *= len(cs) - 1
	}
	return g
}

func (g *grid) index(d int, v float64) int {
	return sort.SearchFloat64s(g.coords[d], v)
}

// cover marks the cells the boxes cover.
func (g *grid) cover(bs []box) []bool {
	out := make([]bool, g.cells)
	n := len(g.size)
	lo, hi, idx := make([]int, n), make([]int, n), make([]int, n)
	for _, b := range bs {
		empty := false
		for d := 0; d < n; d++ {
			lo[d], hi[d] = g.index(d, b.lo[d]), g.index(d, b.hi[d])
			empty = empty || lo[d] >= hi[d]
		}
		if empty {
			continue
		}
		copy(idx, lo)
		for {
			out[g.flat(idx)] = true
			d := n - 1
			for ; d >= 0; d-- {
				idx[d]++
				if idx[d] < hi[d] {
					break
				}
				idx[d] = lo[d]
			}
			if d < 0 {
				break
			}
		}
		if n == 0 {
			break
		}
	}
	return out
}

func (g *grid) flat(idx []int) int {
	k := 0
	for d, i := range idx {
		k = k*g.size[d] + i
	}
	return k
}

func (g *grid) unflat(k int) []int {
	idx := make([]int, len(g.size))
	for d := len(g.size) - 1; d >= 0; d-- {
		idx[d] = k % g.size[d]
		k /= g.size[d]
	}
	return idx
}

// cellBox is the box of a cell.
func (g *grid) cellBox(k int) box {
	idx := g.unflat(k)
	b := box{lo: make([]float64, len(idx)), hi: make([]float64, len(idx))}
	for d, i := range idx {
		b.lo[d], b.hi[d] = g.coords[d][i], g.coords[d][i+1]
	}
	return b
}

// areas lists the cells marked in only as boxes: adjacent cells that
// together form a box are merged (when there are not too many of them),
// at most limit boxes.
func (g *grid) areas(only []bool, ds []dim, limit int) []string {
	var bs []box
	for k := range only {
		if only[k] {
			bs = append(bs, g.cellBox(k))
		}
	}
	if len(bs) <= 512 {
		bs = mergeBoxes(bs)
	}
	var out []string
	for i, b := range bs {
		if i == limit {
			out = append(out, fmt.Sprintf("… %d more", len(bs)-limit))
			break
		}
		out = append(out, b.text(ds))
	}
	return out
}

// mergeBoxes merges, until none is left, two boxes equal in every
// dimension but one where they touch. The order of the result follows
// the first box of each merge.
func mergeBoxes(bs []box) []box {
	for {
		merged := false
		for i := 0; i < len(bs) && !merged; i++ {
			for j := i + 1; j < len(bs) && !merged; j++ {
				if d, ok := touching(bs[i], bs[j]); ok {
					bs[i].lo[d] = min(bs[i].lo[d], bs[j].lo[d])
					bs[i].hi[d] = max(bs[i].hi[d], bs[j].hi[d])
					bs = append(bs[:j], bs[j+1:]...)
					merged = true
				}
			}
		}
		if !merged {
			return bs
		}
	}
}

// touching returns the dimension in which two boxes touch when they are
// equal in every other one.
func touching(a, b box) (int, bool) {
	d := -1
	for i := range a.lo {
		if a.lo[i] == b.lo[i] && a.hi[i] == b.hi[i] {
			continue
		}
		if d >= 0 || a.hi[i] != b.lo[i] && b.hi[i] != a.lo[i] {
			return 0, false
		}
		d = i
	}
	return d, d >= 0
}

// holes lists the cells inside the bounding box of the boxes that none
// of them covers.
func (g *grid) holes(bs []box, covered []bool) []int {
	if len(bs) == 0 {
		return nil
	}
	n := len(g.size)
	lo, hi := make([]int, n), make([]int, n)
	for d := 0; d < n; d++ {
		lo[d], hi[d] = math.MaxInt, -1
		for _, b := range bs {
			lo[d] = min(lo[d], g.index(d, b.lo[d]))
			hi[d] = max(hi[d], g.index(d, b.hi[d]))
		}
	}
	var out []int
	for k := range covered {
		if covered[k] {
			continue
		}
		idx := g.unflat(k)
		in := true
		for d := 0; d < n; d++ {
			in = in && idx[d] >= lo[d] && idx[d] < hi[d]
		}
		if in {
			out = append(out, k)
		}
	}
	return out
}
