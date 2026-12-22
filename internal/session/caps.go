package session

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
)

// views holds the stores of the Capacitance, Net mapping and Subcircuits
// views of one classification, built on first use.
type views struct {
	mu     sync.Mutex
	caps   [2]*capView // [0] as computed, [1] with ground pairs merged
	nets   *netView
	subckt *subcktView
	cells  *table
	lib    *libView
	set    *table
}

// GroundNet is the name of the merged ground net of the Capacitance view.
const GroundNet = "GND"

// capView is the Capacitance view over a list of rows.
type capView struct {
	rows []compare.CapRow
	// parts are the rows of the result that each row sums (several for a
	// pair to the merged ground).
	parts [][]int
	t     *table
	sum   api.CapSummary
}

// capViewOf returns the capacitance view of a run, r.mu held for reading.
func (s *Session) capViewOf(r *run, ground bool) *capView {
	r.vw.mu.Lock()
	defer r.vw.mu.Unlock()
	k := 0
	if ground {
		k = 1
	}
	if r.vw.caps[k] == nil {
		rows := r.res.Capacitance
		var parts [][]int
		if ground {
			rows, parts = mergeGround(rows, r.cmpOptions, cellNames(r.res.Cells), s.cfg.Pool)
		} else {
			parts = make([][]int, len(rows))
			for i := range parts {
				parts[i] = []int{i}
			}
		}
		r.vw.caps[k] = newCapView(s.cfg.Pool, rows, r.cmpOptions)
		r.vw.caps[k].parts = parts
	}
	return r.vw.caps[k]
}

// groundSet returns a test for the ground-like names of cap_ground_names;
// cells are the cell names of a per-subcircuit result.
func groundSet(o compare.Options, cells map[string]bool) func(string) bool {
	set := map[string]bool{}
	for _, n := range o.CapGroundNames {
		set[strings.ToLower(n)] = true
	}
	if o.Hierarchy == "per_subckt" {
		// Nets are prefixed with their cell: "inv.vss".
		return func(n string) bool {
			_, local := cutCell(n, cells)
			return set[strings.ToLower(n)] || set[strings.ToLower(local)]
		}
	}
	return func(n string) bool { return set[strings.ToLower(n)] }
}

// mergeGround sums the pairs of every net with any ground-like net into
// one {net, GND} pair (the *Treat 0 / VSS / gnd! as one* setting). The
// group key of every row and the merged rows are computed in parallel;
// only the assignment of rows to groups, one map insertion per row, runs
// on one worker. parts lists the result rows each row sums.
func mergeGround(rows []compare.CapRow, o compare.Options, cells map[string]bool, pool *parallel.Pool) ([]compare.CapRow, [][]int) {
	isGround := groundSet(o, cells)
	rel, abs := o.EffectiveCapTolerance(), o.CapAbsTolerance
	other := func(s *compare.CapSide) (string, bool) {
		if s == nil {
			return "", false
		}
		g0, g1 := isGround(s.Nets[0]), isGround(s.Nets[1])
		switch {
		case g0 && !g1:
			return s.Nets[1], true
		case g1 && !g0:
			return s.Nets[0], true
		}
		return "", false
	}
	// 1. The group key of every row ("" when the row is kept as it is) and
	// the non-ground net of each side.
	type rowKey struct{ key, na, nb string }
	keys := make([]rowKey, len(rows))
	shards := parallel.Shards(len(rows), shard)
	pool.For(len(shards), func(si int) {
		for ri := shards[si][0]; ri < shards[si][1]; ri++ {
			row := &rows[ri]
			na, okA := other(row.A)
			nb, okB := other(row.B)
			if !okA && !okB || row.A != nil && !okA || row.B != nil && !okB {
				continue
			}
			k := "a:" + na
			if row.A == nil {
				k = "b:" + nb
			}
			// Multiples of a factor are not added to farads (REQ-CMP-066).
			if row.Factor != "" {
				k += "\x00" + row.Factor
			}
			keys[ri] = rowKey{k, na, nb}
		}
	})
	// 2. Groups in order of their first row.
	var parts [][]int
	merged := []bool{}
	index := map[string]int{}
	for ri := range rows {
		k := keys[ri].key
		if k == "" {
			parts = append(parts, []int{ri})
			merged = append(merged, false)
			continue
		}
		i, ok := index[k]
		if !ok {
			i = len(parts)
			index[k] = i
			parts = append(parts, nil)
			merged = append(merged, true)
		}
		parts[i] = append(parts[i], ri)
	}
	// 3. The merged rows.
	out := make([]compare.CapRow, len(parts))
	top := o.TopContributors
	pool.For(len(parts), func(i int) {
		if !merged[i] {
			out[i] = rows[parts[i][0]]
			return
		}
		var a, b *compare.CapSide
		unmatched := false
		add := func(dst **compare.CapSide, src *compare.CapSide, name string) {
			if src == nil {
				return
			}
			if *dst == nil {
				*dst = &compare.CapSide{Nets: [2]string{name, GroundNet}}
			}
			d := *dst
			d.Sum.AddSum(src.Sum)
			d.Count += src.Count
			d.Top = append(d.Top, src.Top...)
		}
		for _, ri := range parts[i] {
			add(&a, rows[ri].A, keys[ri].na)
			add(&b, rows[ri].B, keys[ri].nb)
			unmatched = unmatched || rows[ri].Unmatched
		}
		for _, s := range []*compare.CapSide{a, b} {
			if s == nil {
				continue
			}
			sort.SliceStable(s.Top, func(i, j int) bool { return s.Top[i].Value > s.Top[j].Value })
			if top > 0 && len(s.Top) > top {
				s.Top = s.Top[:top]
			}
		}
		factor, abs := rows[parts[i][0]].Factor, abs
		if factor != "" {
			abs = 0
		}
		out[i] = compare.CapRowOf(a, b, unmatched, true, factor, rel, abs)
	})
	return out, parts
}

// capSortKeys are the sortable columns of the Capacitance view.
var capSortKeys = []string{"delta", "ca", "cb", "pair"}

// capFacets are the facets of the Capacitance view.
var capFacets = []string{"outside", "ground", "net"}

func capNets(r *compare.CapRow) [2]string {
	if r.A != nil {
		return r.A.Nets
	}
	if r.B != nil {
		return r.B.Nets
	}
	return [2]string{}
}

func boolValue(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func newCapView(pool *parallel.Pool, rows []compare.CapRow, o compare.Options) *capView {
	cv := &capView{rows: rows}
	side := func(i, k int) *compare.CapSide {
		if k == 0 {
			return rows[i].A
		}
		return rows[i].B
	}
	absDelta := func(i int) float64 { return math.Abs(rows[i].CB - rows[i].CA) }
	t := &table{n: len(rows), pool: pool, schema: query.CapacitanceSchema(), fold: o.NameCase != "sensitive"}
	t.text = map[string]func(int, query.Side, func(string) bool) bool{
		"net": func(i int, sd query.Side, y func(string) bool) bool {
			return eachSide(sd, func(k int) ([2]string, bool) {
				s := side(i, k)
				if s == nil {
					return [2]string{}, false
				}
				return s.Nets, true
			}, func(n [2]string) bool { return y(n[0]) || y(n[1]) })
		},
	}
	t.text["factor"] = func(i int, _ query.Side, y func(string) bool) bool { return y(rows[i].Factor) }
	t.num = map[string]func(int, query.Side, func(float64) bool) bool{
		"c": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				if k == 0 {
					return rows[i].CA, true
				}
				return rows[i].CB, true
			}, y)
		},
		"count": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				s := side(i, k)
				if s == nil {
					return 0, true
				}
				return float64(s.Count), true
			}, y)
		},
		"delta": func(i int, _ query.Side, y func(float64) bool) bool {
			if rows[i].New {
				return y(math.Inf(1))
			}
			return y(math.Abs(rows[i].Delta))
		},
		"absdelta": func(i int, _ query.Side, y func(float64) bool) bool { return y(absDelta(i)) },
	}
	t.boolean = map[string]func(int) bool{
		"outside":   func(i int) bool { return rows[i].Outside },
		"ground":    func(i int) bool { return rows[i].Ground },
		"unmatched": func(i int) bool { return rows[i].Unmatched },
	}
	t.free = func(i int, y func(string) bool) bool {
		for k := 0; k < 2; k++ {
			if s := side(i, k); s != nil && (y(s.Nets[0]) || y(s.Nets[1])) {
				return true
			}
		}
		return false
	}
	t.pair = func(i int) (string, string) {
		n := capNets(&rows[i])
		return n[0], n[1]
	}
	pairName := func(i int) string {
		n := capNets(&rows[i])
		return n[0] + "\x00" + n[1]
	}
	// Multiples of a factor do not compare with farads: they are below
	// them, so that they are listed after them, largest first.
	byValue := func(v func(int) float64) func(a, b int) bool {
		return func(a, b int) bool {
			if fa, fb := rows[a].Factor != "", rows[b].Factor != ""; fa != fb {
				return fa
			}
			return v(a) < v(b)
		}
	}
	t.less = map[string]func(a, b int) bool{
		// |Δ| in farads, so that new pairs and relative changes compare.
		"delta": byValue(absDelta),
		"ca":    byValue(func(i int) float64 { return rows[i].CA }),
		"cb":    byValue(func(i int) float64 { return rows[i].CB }),
		"pair":  func(a, b int) bool { return pairName(a) < pairName(b) },
	}
	t.facets = map[string]tableFacet{
		"outside": {fields: fieldIs("outside"), values: func(i int, add func(string)) { add(boolValue(rows[i].Outside)) }},
		"ground":  {fields: fieldIs("ground"), values: func(i int, add func(string)) { add(boolValue(rows[i].Ground)) }},
		"net": {fields: fieldIs("net", "a.net", "b.net", "pair"), values: func(i int, add func(string)) {
			n := capNets(&rows[i])
			add(n[0])
			if n[1] != n[0] {
				add(n[1])
			}
		}},
	}
	cv.t = t
	// Summary cards: partial sums per shard, joined in order; capacitance
	// sums are exact integers, so the totals do not depend on the split.
	type part struct {
		outside      int
		capsA, capsB int64
		ta, tb       ir.CapSum
	}
	shards := parallel.Shards(len(rows), shard)
	parts := make([]part, len(shards))
	pool.For(len(shards), func(si int) {
		ps := &parts[si]
		for i := shards[si][0]; i < shards[si][1]; i++ {
			x := &rows[i]
			if x.Outside {
				ps.outside++
			}
			if x.A != nil {
				ps.capsA += x.A.Count
				if x.Factor == "" {
					ps.ta.AddSum(x.A.Sum)
				}
			}
			if x.B != nil {
				ps.capsB += x.B.Count
				if x.Factor == "" {
					ps.tb.AddSum(x.B.Sum)
				}
			}
		}
	})
	var ta, tb ir.CapSum
	for _, ps := range parts {
		cv.sum.Outside += ps.outside
		cv.sum.CapsA += ps.capsA
		cv.sum.CapsB += ps.capsB
		ta.AddSum(ps.ta)
		tb.AddSum(ps.tb)
	}
	cv.sum.Pairs = len(rows)
	cv.sum.TotalA, cv.sum.TotalB = ta.Float64(), tb.Float64()
	cv.sum.Tolerance, cv.sum.AbsTolerance = o.EffectiveCapTolerance(), o.CapAbsTolerance
	return cv
}

// CapQuery are the parameters of a capacitance listing.
type CapQuery struct {
	Q           string
	Sort        string
	Desc        bool
	Offset      int
	Limit       int
	Facets      []string
	GroundMerge bool
	OutsideOnly bool
}

func checkKeys(what, key string, keys []string) error {
	for _, k := range keys {
		if k == key {
			return nil
		}
	}
	return errorf(400, "API-E-BAD-REQUEST", "unknown %s %q (expected %s)", what, key, strings.Join(keys, ", "))
}

// Caps lists the net pairs of the Capacitance view (GET /runs/{run}/caps).
func (s *Session) Caps(id string, cq CapQuery) (api.CapPage, error) {
	r, err := s.netlistRun(id)
	if err != nil {
		return api.CapPage{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return capPage(s.capViewOf(r, cq.GroundMerge), r.version, cq)
}

// capPage lists the rows of a capacitance view.
func capPage(cv *capView, version int, cq CapQuery) (api.CapPage, error) {
	start := time.Now()
	if cq.Sort == "" {
		cq.Sort, cq.Desc = "delta", true
	}
	if err := checkKeys("sort key", cq.Sort, capSortKeys); err != nil {
		return api.CapPage{}, err
	}
	for _, f := range cq.Facets {
		if err := checkKeys("facet", f, capFacets); err != nil {
			return api.CapPage{}, err
		}
	}
	cq.Offset, cq.Limit = pageLimits(cq.Offset, cq.Limit)
	page := api.CapPage{Version: version, Offset: cq.Offset, Rows: []api.CapRow{}, Summary: cv.sum}
	n, qerr := parseQuery(cq.Q, cv.t.schema)
	page.Error = qerr
	var base query.Predicate
	if cq.OutsideOnly {
		base = func(i int) bool { return cv.rows[i].Outside }
	}
	l, err := cv.t.list(n, base, cq.Sort, cq.Desc, cq.Offset, cq.Limit, cq.Facets)
	if err != nil {
		return api.CapPage{}, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	page.Total, page.Facets = l.total, l.facets
	for _, i := range l.rows {
		page.Rows = append(page.Rows, apiCapRow(i, &cv.rows[i]))
	}
	page.ElapsedMicros = time.Since(start).Microseconds()
	return page, nil
}

func apiCapRow(i int, x *compare.CapRow) api.CapRow {
	out := api.CapRow{ID: i, CA: x.CA, CB: x.CB, Delta: x.Delta, AbsDelta: math.Abs(x.CB - x.CA), New: x.New,
		Removed: x.Removed, Outside: x.Outside, Unmatched: x.Unmatched, Ground: x.Ground, Factor: x.Factor}
	if x.A != nil {
		out.NetsA, out.CountA = x.A.Nets, x.A.Count
	}
	if x.B != nil {
		out.NetsB, out.CountB = x.B.Nets, x.B.Count
	}
	return out
}

// CapElements lists the kept contributors of one side of a pair
// (GET /runs/{run}/caps/{pair}/elements).
func (s *Session) CapElements(id string, pair int, side string, ground bool, page ElementQuery) (api.CapElements, error) {
	r, err := s.netlistRun(id)
	if err != nil {
		return api.CapElements{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	k, err := sideIndex(strings.ToLower(side))
	if err != nil {
		return api.CapElements{}, err
	}
	cv := s.capViewOf(r, ground)
	if pair < 0 || pair >= len(cv.rows) {
		return api.CapElements{}, errorf(404, "API-E-NOT-FOUND", "no capacitance pair %d", pair)
	}
	row := &cv.rows[pair]
	cs := row.A
	if k == 1 {
		cs = row.B
	}
	out := api.CapElements{Side: strings.ToLower(side), Elements: []api.CapElement{}, Complete: true}
	if cs == nil {
		return out, nil
	}
	out.Nets, out.Sum, out.Count = cs.Nets, cs.Sum.Float64(), cs.Count
	out.Complete = int64(len(cs.Top)) >= cs.Count
	// A finished re-scan lists every capacitor (REQ-CMP-061).
	if x := r.rescanOf(rescanKey(k, ground, pair)); x != nil {
		r.scans.mu.Lock()
		done, err, els, complete := x.done, x.err, x.elements, x.complete
		out.Job = x.job.pub.ID
		r.scans.mu.Unlock()
		switch {
		case done && err == nil:
			out.Rescanned, out.Complete = true, complete
			return pageElements(out, els, page), nil
		case done:
			out.RescanError = err.Error()
		}
	}
	lk := r.st.lookups(r.cmp)
	byPath := lk.rowOfA
	if k == 1 {
		byPath = lk.rowOfB
	}
	for _, c := range cs.Top {
		e := api.CapElement{Name: c.Name, Value: c.Value, DeviceID: -1, Location: "-"}
		if f, line := fileLine(r.nls[k], c.Source); f != nil {
			e.File, e.Line, e.Location = f.Path, line, fmt.Sprintf("%s:%d", filepath.Base(f.Path), line)
		}
		if d, ok := byPath[c.Name]; ok && r.st.rows[d].typ == "cap" {
			e.DeviceID = d
		}
		out.Elements = append(out.Elements, e)
	}
	return pageElements(out, out.Elements, page), nil
}

// ElementQuery pages and sorts the capacitors of a pair.
type ElementQuery struct {
	Offset, Limit int
	// Sort is value (largest first, the default) or name.
	Sort string
}

func pageElements(out api.CapElements, els []api.CapElement, q ElementQuery) api.CapElements {
	if q.Sort == "name" {
		els = append([]api.CapElement{}, els...)
		sort.SliceStable(els, func(i, j int) bool { return els[i].Name < els[j].Name })
	}
	if q.Limit <= 0 {
		q.Limit = 1000
	}
	q.Offset, q.Limit = pageLimits(q.Offset, q.Limit)
	out.Total, out.Offset = len(els), q.Offset
	lo, hi := min(q.Offset, len(els)), min(q.Offset+q.Limit, len(els))
	out.Elements = append([]api.CapElement{}, els[lo:hi]...)
	return out
}

// fileLine resolves a "file:line:col" location to its file and line.
func fileLine(nl *ir.Netlist, loc string) (*ir.File, int) {
	parts := strings.SplitN(loc, ":", 3)
	if len(parts) < 2 || nl == nil {
		return nil, 0
	}
	id, err := strconv.Atoi(parts[0])
	if err != nil || id < 0 || id >= len(nl.Files) {
		return nil, 0
	}
	line, _ := strconv.Atoi(strings.SplitN(parts[1], "-", 2)[0])
	return nl.Files[id], line
}
