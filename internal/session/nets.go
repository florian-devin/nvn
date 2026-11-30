package session

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
)

// netView is the Net mapping view: the rows of the result (every active
// A net, then the unpaired B nets) with their design net indexes.
type netView struct {
	rows   []compare.NetRow
	idx    [][2]int32 // A and B net of each row, -1 when absent
	method []string
	t      *table
	sum    api.NetSummary

	pinsOnce sync.Once
	pins     [2]netPins
	rowOfNet [2][]int32
}

// netPins lists the device pins of every net (CSR form).
type netPins struct {
	start []int32
	dev   []int32
	pin   []int32
}

func (np *netPins) of(n int32) (dev, pin []int32) {
	return np.dev[np.start[n]:np.start[n+1]], np.pin[np.start[n]:np.start[n+1]]
}

func buildPins(d *elab.Design) netPins {
	np := netPins{start: make([]int32, len(d.Nets)+1)}
	for _, dev := range d.Devices {
		for _, p := range dev.Pins {
			if p.Net >= 0 {
				np.start[p.Net+1]++
			}
		}
	}
	for i := 1; i < len(np.start); i++ {
		np.start[i] += np.start[i-1]
	}
	n := np.start[len(d.Nets)]
	np.dev, np.pin = make([]int32, n), make([]int32, n)
	fill := append([]int32{}, np.start[:len(d.Nets)]...)
	for di, dev := range d.Devices {
		for pi, p := range dev.Pins {
			if p.Net >= 0 {
				k := fill[p.Net]
				np.dev[k], np.pin[k] = int32(di), int32(pi)
				fill[p.Net]++
			}
		}
	}
	return np
}

// netSortKeys are the sortable columns of the Net mapping view.
var netSortKeys = []string{"a", "b", "method", "pins", "ctotal", "delta"}

// netFacets are the facets of the Net mapping view.
var netFacets = []string{"method", "kind"}

func netMethod(m match.Method) string {
	if m == "" {
		return "unmatched"
	}
	return string(m)
}

// netKind is the value of the Port / global / internal facet.
func netKind(r *compare.NetRow) string {
	switch {
	case r.Global:
		return "global"
	case r.Port:
		return "port"
	}
	return "internal"
}

func netDelta(r *compare.NetRow) float64 {
	if r.CTotalA == 0 {
		return 0
	}
	return (r.CTotalB - r.CTotalA) / r.CTotalA
}

func (s *Session) netViewOf(r *run) *netView {
	r.vw.mu.Lock()
	defer r.vw.mu.Unlock()
	if r.vw.nets == nil {
		r.vw.nets = s.newNetView(r)
	}
	return r.vw.nets
}

func (s *Session) newNetView(r *run) *netView {
	a, b, m := r.cmp.A.Design, r.cmp.B.Design, r.cmp.Match
	rows := r.res.Nets
	nv := &netView{rows: rows, idx: make([][2]int32, 0, len(rows)), method: make([]string, len(rows))}
	// Same order as compare.(*Compare).nets.
	for i := range a.Nets {
		if m.ActiveA[i] && !a.Nets[i].Placeholder {
			nv.idx = append(nv.idx, [2]int32{int32(i), m.NetA[i]})
		}
	}
	for j := range b.Nets {
		if m.ActiveB[j] && !b.Nets[j].Placeholder && m.NetB[j] < 0 {
			nv.idx = append(nv.idx, [2]int32{-1, int32(j)})
		}
	}
	if len(nv.idx) != len(rows) {
		// Defensive: never index past the rows.
		nv.idx = nv.idx[:min(len(nv.idx), len(rows))]
		for len(nv.idx) < len(rows) {
			nv.idx = append(nv.idx, [2]int32{-1, -1})
		}
	}
	aliases := func(i, k int) []string {
		n := nv.idx[i][k]
		if n < 0 {
			return nil
		}
		if k == 0 {
			return a.Nets[n].Aliases
		}
		return b.Nets[n].Aliases
	}
	for i := range rows {
		nv.method[i] = netMethod(rows[i].Method)
		x := &rows[i]
		switch {
		case x.A != "" && x.B != "":
			nv.sum.Paired++
			switch x.Method {
			case match.AnchorName, match.AnchorPort, match.AnchorUser:
				nv.sum.Anchored++
			default:
				nv.sum.Auto++
			}
		case x.A != "":
			nv.sum.UnpairedA++
		default:
			nv.sum.UnpairedB++
		}
	}
	nv.sum.NetsA, nv.sum.NetsB = r.res.Summary.Nets.NetsA, r.res.Summary.Nets.NetsB
	t := &table{n: len(rows), pool: s.cfg.Pool, schema: query.NetSchema(), fold: r.cmpOptions.NameCase != "sensitive"}
	names := func(i, k int) []string {
		x := &rows[i]
		n := x.A
		if k == 1 {
			n = x.B
		}
		if n == "" {
			return nil
		}
		return append([]string{n}, aliases(i, k)...)
	}
	t.text = map[string]func(int, query.Side, func(string) bool) bool{
		"net": func(i int, sd query.Side, y func(string) bool) bool {
			return eachSide(sd, func(k int) ([]string, bool) { return names(i, k), true }, func(ns []string) bool {
				for _, n := range ns {
					if y(n) {
						return true
					}
				}
				return false
			})
		},
		"method": func(i int, _ query.Side, y func(string) bool) bool { return y(nv.method[i]) },
	}
	t.num = map[string]func(int, query.Side, func(float64) bool) bool{
		"pins": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				if k == 0 {
					return float64(rows[i].PinsA), rows[i].A != ""
				}
				return float64(rows[i].PinsB), rows[i].B != ""
			}, y)
		},
		"ctotal": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				if k == 0 {
					return rows[i].CTotalA, rows[i].A != ""
				}
				return rows[i].CTotalB, rows[i].B != ""
			}, y)
		},
		"subnodes": func(i int, _ query.Side, y func(float64) bool) bool {
			return y(float64(len(aliases(i, 0)) + len(aliases(i, 1))))
		},
	}
	t.boolean = map[string]func(int) bool{
		"port":   func(i int) bool { return rows[i].Port },
		"global": func(i int) bool { return rows[i].Global },
	}
	t.free = func(i int, y func(string) bool) bool { return y(rows[i].A) || y(rows[i].B) }
	name := func(i int) string {
		if rows[i].A != "" {
			return rows[i].A
		}
		return rows[i].B
	}
	t.less = map[string]func(x, y int) bool{
		"a": func(x, y int) bool { return name(x) < name(y) },
		"b": func(x, y int) bool {
			if rows[x].B != rows[y].B {
				return rows[x].B < rows[y].B
			}
			return name(x) < name(y)
		},
		"method": func(x, y int) bool { return nv.method[x] < nv.method[y] },
		"pins":   func(x, y int) bool { return rows[x].PinsA+rows[x].PinsB < rows[y].PinsA+rows[y].PinsB },
		"ctotal": func(x, y int) bool {
			return math.Max(rows[x].CTotalA, rows[x].CTotalB) < math.Max(rows[y].CTotalA, rows[y].CTotalB)
		},
		"delta": func(x, y int) bool { return math.Abs(netDelta(&rows[x])) < math.Abs(netDelta(&rows[y])) },
	}
	t.facets = map[string]tableFacet{
		"method": {fields: fieldIs("method"), values: func(i int, add func(string)) { add(nv.method[i]) }},
		"kind": {fields: fieldIs("port", "global"), values: func(i int, add func(string)) {
			add(netKind(&rows[i]))
		}},
	}
	nv.t = t
	return nv
}

// NetQuery are the parameters of a net listing.
type NetQuery struct {
	Q      string
	Sort   string
	Desc   bool
	Offset int
	Limit  int
	Facets []string
	// PortsOnly lists ports and globals only.
	PortsOnly bool
}

// Nets lists the net pairs (GET /runs/{run}/nets).
func (s *Session) Nets(id string, nq NetQuery) (api.NetPage, error) {
	start := time.Now()
	r, err := s.doneRun(id)
	if err != nil {
		return api.NetPage{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if nq.Sort == "" {
		nq.Sort = "a"
	}
	if err := checkKeys("sort key", nq.Sort, netSortKeys); err != nil {
		return api.NetPage{}, err
	}
	for _, f := range nq.Facets {
		if err := checkKeys("facet", f, netFacets); err != nil {
			return api.NetPage{}, err
		}
	}
	nq.Offset, nq.Limit = pageLimits(nq.Offset, nq.Limit)
	nv := s.netViewOf(r)
	page := api.NetPage{Version: r.version, Offset: nq.Offset, Rows: []api.NetRow{}, Summary: nv.sum}
	n, qerr := parseQuery(nq.Q, nv.t.schema)
	page.Error = qerr
	var base query.Predicate
	if nq.PortsOnly {
		base = func(i int) bool { return nv.rows[i].Port || nv.rows[i].Global }
	}
	l, err := nv.t.list(n, base, nq.Sort, nq.Desc, nq.Offset, nq.Limit, nq.Facets)
	if err != nil {
		return api.NetPage{}, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	page.Total, page.Facets = l.total, l.facets
	for _, i := range l.rows {
		page.Rows = append(page.Rows, nv.apiRow(r, i))
	}
	page.ElapsedMicros = time.Since(start).Microseconds()
	return page, nil
}

func (nv *netView) apiRow(r *run, i int) api.NetRow {
	x := &nv.rows[i]
	out := api.NetRow{ID: i, A: x.A, B: x.B, Method: nv.method[i], Port: x.Port, Global: x.Global, Ground: x.Ground,
		PinsA: x.PinsA, PinsB: x.PinsB, CTotalA: x.CTotalA, CTotalB: x.CTotalB, Delta: netDelta(x)}
	if n := nv.idx[i][0]; n >= 0 {
		out.AliasesA = len(r.cmp.A.Design.Nets[n].Aliases)
	}
	if n := nv.idx[i][1]; n >= 0 {
		out.AliasesB = len(r.cmp.B.Design.Nets[n].Aliases)
	}
	return out
}

// deviceRow returns the Devices view row of a device of a side
// (compare.Classify: every A device, then the unpaired B devices).
func deviceRow(c *compare.Compare, st *store, side int, dev int32) int {
	if side == 0 {
		return int(dev)
	}
	if ia := c.Match.DevB[dev]; ia >= 0 {
		return int(ia)
	}
	bOnly := st.lookups(c).bOnly
	k := sort.Search(len(bOnly), func(i int) bool { return bOnly[i] >= dev })
	return len(c.A.Design.Devices) + k
}

// NetDetail returns the detail of a net row (GET /runs/{run}/nets/{id}).
func (s *Session) NetDetail(id string, row int) (api.NetDetail, error) {
	r, err := s.doneRun(id)
	if err != nil {
		return api.NetDetail{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	nv := s.netViewOf(r)
	if row < 0 || row >= len(nv.rows) {
		return api.NetDetail{}, errorf(404, "API-E-NOT-FOUND", "no net row %d", row)
	}
	c := r.cmp
	designs := [2]*elab.Design{c.A.Design, c.B.Design}
	nv.pinsOnce.Do(func() {
		s.cfg.Pool.For(2, func(k int) { nv.pins[k] = buildPins(designs[k]) })
	})
	d := api.NetDetail{Row: nv.apiRow(r, row), Aliases: []string{}, Devices: []api.NetDevice{}, Caps: []api.NetCap{}}
	ia, ib := nv.idx[row][0], nv.idx[row][1]
	for k, n := range []int32{ia, ib} {
		if n < 0 {
			continue
		}
		al := designs[k].Nets[n].Aliases
		d.AliasCount += len(al)
		for _, x := range al {
			if len(d.Aliases) < 20 {
				d.Aliases = append(d.Aliases, x)
			}
		}
	}
	// Connected devices: the pins of the A net, then the pins of the B net
	// on devices not already listed.
	seen := map[int]bool{}
	paired, total := 0, 0
	for k, n := range []int32{ia, ib} {
		if n < 0 {
			continue
		}
		devs, pins := nv.pins[k].of(n)
		for x, dv := range devs {
			rid := deviceRow(c, r.st, k, dv)
			if seen[rid] || rid >= len(r.res.Devices) {
				continue
			}
			seen[rid] = true
			src := &r.res.Devices[rid]
			if k == 0 {
				total++
				if src.B != nil {
					paired++
				}
			}
			d.DeviceCount++
			if len(d.Devices) >= 50 {
				continue
			}
			nd := api.NetDevice{ID: rid, Role: designs[k].Devices[dv].Pins[pins[x]].Role, Status: src.Status}
			if src.A != nil {
				nd.A = src.A.Path
			}
			if src.B != nil {
				nd.B = src.B.Path
			}
			d.Devices = append(d.Devices, nd)
		}
	}
	d.Explanation = netExplanation(&nv.rows[row], paired, total)
	// Largest capacitance pairs involving the net.
	cv := s.capViewOf(r, false)
	type hit struct {
		i int
		c float64
	}
	var hits []hit
	name := [2]string{nv.rows[row].A, nv.rows[row].B}
	for i := range cv.rows {
		x := &cv.rows[i]
		var nets [2]string
		k := 0
		if x.A != nil && name[0] != "" {
			nets = x.A.Nets
		} else if x.B != nil && name[1] != "" {
			nets, k = x.B.Nets, 1
		} else {
			continue
		}
		if nets[0] != name[k] && nets[1] != name[k] {
			continue
		}
		hits = append(hits, hit{i, math.Max(x.CA, x.CB)})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].c > hits[j].c })
	for _, h := range hits[:min(len(hits), 10)] {
		x := &cv.rows[h.i]
		nets := capNets(x)
		other := nets[0]
		if other == name[0] || other == name[1] {
			other = nets[1]
		}
		d.Caps = append(d.Caps, api.NetCap{ID: h.i, Other: other, CA: x.CA, CB: x.CB, Delta: x.Delta})
	}
	return d, nil
}

func netExplanation(x *compare.NetRow, paired, total int) string {
	switch x.Method {
	case match.AnchorName:
		return "Anchored by name: the net has the same name on both sides."
	case match.AnchorPort:
		what := "port"
		if x.Global {
			what = "global net"
		}
		return fmt.Sprintf("Anchored as a %s with the same name on both sides.", what)
	case match.AnchorUser:
		return "Paired by the user's net_map."
	case match.Vote:
		return fmt.Sprintf("Paired by vote: most pins of the paired devices on this net land on %s in B (%d of %d connected devices are paired).", x.B, paired, total)
	case match.TieBreak:
		return fmt.Sprintf("Auto-mapped within a symmetric group (tie-break): %d of %d connected devices are paired.", paired, total)
	case match.Topology, match.Partial:
		return fmt.Sprintf("Auto-mapped: %d of %d connected devices are paired.", paired, total)
	}
	if x.A == "" {
		return "Only in B: no net of A corresponds to this net."
	}
	return fmt.Sprintf("Only in A: no net of B corresponds to this net (%d of %d connected devices are paired).", paired, total)
}
