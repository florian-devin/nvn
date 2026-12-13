package session

import (
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
)

// subcktView is the Subcircuits view in flatten mode: the instance tree
// of side A (or the virtual hierarchy built from the device names of a
// flat side A) with the devices and differences below every node
// (specs/comparison/hierarchy.md#subcircuit-statuses).
type subcktView struct {
	nodes    []subcktNode
	children [][]int32 // sorted: most differences first, then path
	t        *table
	order    []int32 // pre-order of the whole tree
}

type subcktNode struct {
	path, cellA, cellB string
	sep                byte // separator before the last component (0 for the top)
	depth              int
	parent             int32
	devA, devB, diffs  int
	worst              uint8 // statusRank of the worst difference, 255 when none
	virtual            bool
	slash              bool // devices below are named node/…
}

func (n *subcktNode) status() string {
	if n.diffs > 0 {
		return "differs"
	}
	return "identical"
}

func (s *Session) subcktViewOf(r *run) *subcktView {
	r.vw.mu.Lock()
	defer r.vw.mu.Unlock()
	if r.vw.subckt == nil {
		r.vw.subckt = s.newSubcktView(r)
	}
	return r.vw.subckt
}

// splitPath returns the prefixes of a hierarchical name split at "." and
// "/", with the separator that precedes each next component.
func splitPath(p string) (prefixes []string, seps []byte) {
	for i := 0; i < len(p); i++ {
		if p[i] == '.' || p[i] == '/' {
			if i > 0 {
				prefixes = append(prefixes, p[:i])
				seps = append(seps, p[i])
			}
		}
	}
	return
}

func (s *Session) newSubcktView(r *run) *subcktView {
	a, b := r.cmp.A.Design, r.cmp.B.Design
	pool := s.cfg.Pool
	sv := &subcktView{}
	index := map[string]int32{"": 0}
	sv.nodes = append(sv.nodes, subcktNode{cellA: a.Top, cellB: b.Top, parent: -1, worst: 255})
	cellsB := make(map[string]string, len(b.Instances))
	for _, in := range b.Instances {
		cellsB[in.Path] = in.Cell
	}
	lastSep := func(path string) byte {
		if _, seps := splitPath(path); len(seps) > 0 {
			return seps[len(seps)-1]
		}
		return '.'
	}
	// 1. Nodes: the instances of side A, or the name prefixes of a flat
	// side A (virtual hierarchy). Prefixes are found per shard in
	// parallel; only the insertion of new paths runs on one worker.
	if len(a.Instances) > 0 {
		for _, in := range a.Instances {
			if _, ok := index[in.Path]; ok {
				continue
			}
			index[in.Path] = int32(len(sv.nodes))
			sv.nodes = append(sv.nodes, subcktNode{path: in.Path, cellA: in.Cell, worst: 255})
		}
	} else {
		rows := r.res.Devices
		shards := parallel.Shards(len(rows), shard)
		found := make([][]string, len(shards))
		pool.For(len(shards), func(si int) {
			seen := map[string]bool{}
			for ri := shards[si][0]; ri < shards[si][1]; ri++ {
				ds := rows[ri].A
				if ds == nil {
					ds = rows[ri].B
				}
				prefixes, _ := splitPath(ds.Path)
				for _, p := range prefixes {
					if !seen[p] {
						seen[p] = true
						found[si] = append(found[si], p)
					}
				}
			}
		})
		for _, ps := range found {
			for _, p := range ps {
				if _, ok := index[p]; !ok {
					index[p] = int32(len(sv.nodes))
					sv.nodes = append(sv.nodes, subcktNode{path: p, worst: 255, virtual: true})
				}
			}
		}
	}
	nodes := sv.nodes
	n := len(nodes)
	nodeShards := parallel.Shards(n, shard)
	// 2. Parent, separator and B cell of every node (the index is only
	// read from here on), then depths.
	pool.For(len(nodeShards), func(si int) {
		for i := max(nodeShards[si][0], 1); i < nodeShards[si][1]; i++ {
			x := &nodes[i]
			x.sep, x.cellB, x.parent = lastSep(x.path), cellsB[x.path], 0
			prefixes, _ := splitPath(x.path)
			for k := len(prefixes) - 1; k >= 0; k-- {
				if p, ok := index[prefixes[k]]; ok {
					x.parent = p
					break
				}
			}
		}
	})
	pool.For(len(nodeShards), func(si int) {
		for i := nodeShards[si][0]; i < nodeShards[si][1]; i++ {
			d := 0
			for p := nodes[i].parent; p >= 0; p = nodes[p].parent {
				d++
			}
			nodes[i].depth = d
		}
	})
	// 3. Devices and differences of every row on its own node (A paths,
	// then B paths of the rows without an A device), with atomic counters.
	devA := make([]atomic.Int64, n)
	devB := make([]atomic.Int64, n)
	diffs := make([]atomic.Int64, n)
	worst := make([]atomic.Int32, n)
	slash := make([]atomic.Bool, n)
	for i := range worst {
		worst[i].Store(255)
	}
	rows := r.res.Devices
	rowShards := parallel.Shards(len(rows), shard)
	pool.For(len(rowShards), func(si int) {
		for ri := rowShards[si][0]; ri < rowShards[si][1]; ri++ {
			row := &rows[ri]
			path, k := "", 0
			if row.A != nil {
				path = row.A.Path
			} else {
				path, k = row.B.Path, 1
			}
			node := int32(0)
			prefixes, seps := splitPath(path)
			for j := len(prefixes) - 1; j >= 0; j-- {
				if i, ok := index[prefixes[j]]; ok {
					node = i
					if seps[j] == '/' {
						slash[i].Store(true)
					}
					break
				}
			}
			if k == 0 {
				devA[node].Add(1)
				if row.B != nil {
					devB[node].Add(1)
				}
			} else {
				devB[node].Add(1)
			}
			if row.Status != diff.Identical {
				diffs[node].Add(1)
				rank := int32(statusRank[row.Status])
				for {
					cur := worst[node].Load()
					if rank >= cur || worst[node].CompareAndSwap(cur, rank) {
						break
					}
				}
			}
		}
	})
	// 4. Totals below every node: one depth level at a time, deepest
	// first, each level in parallel.
	maxDepth := 0
	for i := range nodes {
		maxDepth = max(maxDepth, nodes[i].depth)
	}
	levels := make([][]int32, maxDepth+1)
	for i := range nodes {
		levels[nodes[i].depth] = append(levels[nodes[i].depth], int32(i))
	}
	for d := maxDepth; d >= 1; d-- {
		lv := levels[d]
		ls := parallel.Shards(len(lv), shard)
		pool.For(len(ls), func(si int) {
			for _, i := range lv[ls[si][0]:ls[si][1]] {
				p := nodes[i].parent
				devA[p].Add(devA[i].Load())
				devB[p].Add(devB[i].Load())
				diffs[p].Add(diffs[i].Load())
				w := worst[i].Load()
				for {
					cur := worst[p].Load()
					if w >= cur || worst[p].CompareAndSwap(cur, w) {
						break
					}
				}
			}
		})
	}
	pool.For(len(nodeShards), func(si int) {
		for i := nodeShards[si][0]; i < nodeShards[si][1]; i++ {
			x := &nodes[i]
			x.devA, x.devB, x.diffs = int(devA[i].Load()), int(devB[i].Load()), int(diffs[i].Load())
			x.worst, x.slash = uint8(worst[i].Load()), slash[i].Load()
		}
	})
	// 5. Children, sorted by differences then path, in parallel.
	sv.children = make([][]int32, n)
	for d := 1; d <= maxDepth; d++ {
		for _, i := range levels[d] {
			p := nodes[i].parent
			sv.children[p] = append(sv.children[p], i)
		}
	}
	pool.For(len(nodeShards), func(si int) {
		for i := nodeShards[si][0]; i < nodeShards[si][1]; i++ {
			ch := sv.children[i]
			sort.SliceStable(ch, func(x, y int) bool {
				nx, ny := &nodes[ch[x]], &nodes[ch[y]]
				if nx.diffs != ny.diffs {
					return nx.diffs > ny.diffs
				}
				return nx.path < ny.path
			})
		}
	})
	// 6. Pre-order: subtree sizes bottom-up, then positions top-down, one
	// level at a time.
	size := make([]int32, n)
	for d := maxDepth; d >= 0; d-- {
		lv := levels[d]
		ls := parallel.Shards(len(lv), shard)
		pool.For(len(ls), func(si int) {
			for _, i := range lv[ls[si][0]:ls[si][1]] {
				sz := int32(1)
				for _, c := range sv.children[i] {
					sz += size[c]
				}
				size[i] = sz
			}
		})
	}
	pos := make([]int32, n)
	for d := 0; d <= maxDepth; d++ {
		lv := levels[d]
		ls := parallel.Shards(len(lv), shard)
		pool.For(len(ls), func(si int) {
			for _, i := range lv[ls[si][0]:ls[si][1]] {
				next := pos[i] + 1
				for _, c := range sv.children[i] {
					pos[c] = next
					next += size[c]
				}
			}
		})
	}
	sv.order = make([]int32, n)
	pool.For(len(nodeShards), func(si int) {
		for i := nodeShards[si][0]; i < nodeShards[si][1]; i++ {
			sv.order[pos[i]] = int32(i)
		}
	})
	t := &table{n: len(nodes), pool: s.cfg.Pool, schema: query.SubcktSchema(), fold: r.cmpOptions.NameCase != "sensitive"}
	t.text = map[string]func(int, query.Side, func(string) bool) bool{
		"cell": func(i int, sd query.Side, y func(string) bool) bool {
			return eachSide(sd, func(k int) (string, bool) {
				if k == 0 {
					return nodes[i].cellA, nodes[i].cellA != ""
				}
				return nodes[i].cellB, nodes[i].cellB != ""
			}, y)
		},
		"path":   func(i int, _ query.Side, y func(string) bool) bool { return y(nodes[i].path) },
		"status": func(i int, _ query.Side, y func(string) bool) bool { return y(nodes[i].status()) },
	}
	t.num = map[string]func(int, query.Side, func(float64) bool) bool{
		"differences": func(i int, _ query.Side, y func(float64) bool) bool { return y(float64(nodes[i].diffs)) },
		"devices": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				if k == 0 {
					return float64(nodes[i].devA), true
				}
				return float64(nodes[i].devB), true
			}, y)
		},
		"instances": func(i int, _ query.Side, y func(float64) bool) bool { return y(float64(len(sv.children[i]))) },
	}
	t.free = func(i int, y func(string) bool) bool {
		return y(nodes[i].path) || y(nodes[i].cellA) || y(nodes[i].cellB)
	}
	t.less = map[string]func(x, y int) bool{"tree": func(x, y int) bool { return pos[x] < pos[y] }}
	t.perms = map[string][]int32{"tree": sv.order}
	t.facets = map[string]tableFacet{
		"status": {fields: fieldIs("status"), values: func(i int, add func(string)) { add(nodes[i].status()) }},
	}
	sv.t = t
	return sv
}

// SubcktQuery are the parameters of a Subcircuits listing.
type SubcktQuery struct {
	Q      string
	Offset int
	Limit  int
	Facets []string
	// ShowAll expands every row; otherwise the top row and the rows with
	// differences are expanded. Toggled paths invert that default.
	ShowAll bool
	Toggled []string
}

// quoteValue writes a query value, quoted when needed.
func quoteValue(v string) string {
	if v == "" || strings.ContainsAny(v, " \t,()\":'|&!<>=~") {
		return `"` + strings.ReplaceAll(v, `"`, `\"`) + `"`
	}
	return v
}

// Subckts lists the Subcircuits rows (GET /runs/{run}/subckts): the
// visible part of the tree in pre-order without a query, the matching
// rows in tree order with one.
func (s *Session) Subckts(id string, sq SubcktQuery) (api.SubcktPage, error) {
	start := time.Now()
	r, err := s.netlistRun(id)
	if err != nil {
		return api.SubcktPage{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, f := range sq.Facets {
		if err := checkKeys("facet", f, []string{"status"}); err != nil {
			return api.SubcktPage{}, err
		}
	}
	sq.Offset, sq.Limit = pageLimits(sq.Offset, sq.Limit)
	if r.res.Cells != nil {
		return s.cellRows(r, sq, start)
	}
	sv := s.subcktViewOf(r)
	page := api.SubcktPage{Version: r.version, Mode: "flatten", Offset: sq.Offset, Rows: []api.SubcktRow{}}
	for i := range sv.nodes {
		if sv.nodes[i].diffs > 0 {
			page.WithDiffs++
		}
	}
	n, qerr := parseQuery(sq.Q, sv.t.schema)
	page.Error = qerr
	toggled := map[string]bool{}
	for _, p := range sq.Toggled {
		toggled[p] = true
	}
	expanded := func(i int32) bool {
		def := sq.ShowAll || sv.nodes[i].diffs > 0 || i == 0
		return def != toggled[sv.nodes[i].path]
	}
	var base query.Predicate
	if n == nil {
		// The visible rows: those whose ancestors are all expanded.
		visible := make([]bool, len(sv.nodes))
		for _, i := range sv.order {
			p := sv.nodes[i].parent
			visible[i] = p < 0 || visible[p] && expanded(p)
		}
		base = func(i int) bool { return visible[i] }
	}
	l, err := sv.t.list(n, base, "tree", false, sq.Offset, sq.Limit, sq.Facets)
	if err != nil {
		return api.SubcktPage{}, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	page.Total, page.Facets = l.total, l.facets
	for _, i := range l.rows {
		x := &sv.nodes[i]
		row := api.SubcktRow{ID: i, Path: x.path, Depth: x.depth, Children: len(sv.children[i]), CellA: x.cellA, CellB: x.cellB,
			Status: x.status(), Differences: x.diffs, DevicesA: x.devA, DevicesB: x.devB, InstancesA: len(sv.children[i]),
			Virtual: x.virtual, Expanded: n == nil && len(sv.children[i]) > 0 && expanded(int32(i))}
		if x.worst != 255 {
			row.Worst = query.Statuses[statusIndex(x.worst)]
		}
		if x.path != "" {
			if x.slash || sv.hasSlash(int32(i)) {
				row.Query = "path:" + quoteValue(x.path+"/*")
			} else {
				row.Query = "path:" + quoteValue(x.path)
			}
		}
		page.Rows = append(page.Rows, row)
	}
	page.ElapsedMicros = time.Since(start).Microseconds()
	return page, nil
}

// hasSlash reports whether the children of a node are separated by "/".
func (sv *subcktView) hasSlash(i int32) bool {
	for _, c := range sv.children[i] {
		return sv.nodes[c].sep == '/'
	}
	return false
}

// cellTable is the Subcircuits view in per-subcircuit mode: one row per
// cell pair, in the order of the result.
func (s *Session) cellTable(r *run) *table {
	r.vw.mu.Lock()
	defer r.vw.mu.Unlock()
	if r.vw.cells != nil {
		return r.vw.cells
	}
	rows := r.res.Cells
	t := &table{n: len(rows), pool: s.cfg.Pool, schema: query.SubcktSchema(), fold: r.cmpOptions.NameCase != "sensitive"}
	t.text = map[string]func(int, query.Side, func(string) bool) bool{
		"cell": func(i int, sd query.Side, y func(string) bool) bool {
			return eachSide(sd, func(k int) (string, bool) {
				if k == 0 {
					return rows[i].CellA, rows[i].CellA != ""
				}
				return rows[i].CellB, rows[i].CellB != ""
			}, y)
		},
		"path":   func(int, query.Side, func(string) bool) bool { return false },
		"status": func(i int, _ query.Side, y func(string) bool) bool { return y(rows[i].Status) },
	}
	t.num = map[string]func(int, query.Side, func(float64) bool) bool{
		"differences": func(i int, _ query.Side, y func(float64) bool) bool { return y(float64(rows[i].Differences)) },
		"devices": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				if k == 0 {
					return float64(rows[i].DevicesA), true
				}
				return float64(rows[i].DevicesB), true
			}, y)
		},
		"instances": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				if k == 0 {
					return float64(rows[i].InstancesA), true
				}
				return float64(rows[i].InstancesB), true
			}, y)
		},
	}
	t.free = func(i int, y func(string) bool) bool { return y(rows[i].CellA) || y(rows[i].CellB) }
	t.facets = map[string]tableFacet{
		"status": {fields: fieldIs("status"), values: func(i int, add func(string)) { add(rows[i].Status) }},
	}
	r.vw.cells = t
	return t
}

// cellQuery is the Devices view query that selects the devices of a
// cell pair.
func cellQuery(a, b string) string {
	switch {
	case a == "" && b == "":
		return ""
	case b == "" || strings.EqualFold(a, b):
		if a == "" {
			return "b.cell=" + quoteValue(b)
		}
		if b == "" {
			return "a.cell=" + quoteValue(a)
		}
		return "cell=" + quoteValue(a)
	case a == "":
		return "b.cell=" + quoteValue(b)
	}
	return "(a.cell=" + quoteValue(a) + " OR b.cell=" + quoteValue(b) + ")"
}

func (s *Session) cellRows(r *run, sq SubcktQuery, start time.Time) (api.SubcktPage, error) {
	t := s.cellTable(r)
	rows := r.res.Cells
	page := api.SubcktPage{Version: r.version, Mode: "per_subckt", Offset: sq.Offset, Rows: []api.SubcktRow{}}
	for i := range rows {
		if rows[i].Differences > 0 {
			page.WithDiffs++
		}
	}
	n, qerr := parseQuery(sq.Q, t.schema)
	page.Error = qerr
	l, err := t.list(n, nil, "", false, sq.Offset, sq.Limit, sq.Facets)
	if err != nil {
		return api.SubcktPage{}, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	page.Total, page.Facets = l.total, l.facets
	for _, i := range l.rows {
		x := &rows[i]
		row := api.SubcktRow{ID: i, CellA: x.CellA, CellB: x.CellB, Status: x.Status, Differences: x.Differences,
			DevicesA: x.DevicesA, DevicesB: x.DevicesB, InstancesA: int(x.InstancesA), InstancesB: int(x.InstancesB),
			Mapped: x.Mapped}
		if x.Status != "unused" {
			row.Query = cellQuery(x.CellA, x.CellB)
		}
		page.Rows = append(page.Rows, row)
	}
	page.ElapsedMicros = time.Since(start).Microseconds()
	return page, nil
}
