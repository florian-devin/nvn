package session

import (
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
)

// The device store (stage 10): device rows in columns ready for filtering,
// sorting and facet counting on the server (REQ-GEN-023).

// statusRank is the default sort order of statuses.
var statusRank = map[string]uint8{"conn": 0, "mismatch": 1, "a-only": 2, "b-only": 3, "waived": 4, "identical": 5}

// defaultStatuses are the statuses shown when the query has no status
// clause: unwaived differences.
var defaultStatuses = map[uint8]bool{0: true, 1: true, 2: true, 3: true}

type param struct {
	name       string
	a, b       float64
	hasA, hasB bool
	delta      float64
	abs        float64
	hasDelta   bool
}

type end struct {
	path, name, cell, model, file string
	line                          int
	roles, nets                   []string
	merged                        int
	params                        []string // parameter names present
}

type srow struct {
	status  uint8
	typ     string
	method  string
	delta   float64
	changed []string
	waived  bool
	// modelChanged: the model cards of the pair differ (REQ-CMP-090).
	modelChanged bool
	sides        [2]*end
	params       []param
}

// store holds the device rows of one classification.
type store struct {
	rows   []srow
	src    []compare.DeviceRow
	pool   *parallel.Pool
	schema *query.Schema
	fold   bool
	params []string

	mu    sync.Mutex
	perms map[string][]int32

	lookupOnce sync.Once
	lookup     lookups
}

// lookups are the indexes of the detail panel, built on first use.
type lookups struct {
	// bOnly maps the unpaired B rows, in order, to their B devices.
	bOnly []int32
	// rowOfA and rowOfB map a device path to its row (first one).
	rowOfA, rowOfB map[string]int
}

func (st *store) lookups(c *compare.Compare) *lookups {
	st.lookupOnce.Do(func() {
		lk := &st.lookup
		for j, p := range c.Match.DevB {
			if p < 0 {
				lk.bOnly = append(lk.bOnly, int32(j))
			}
		}
		lk.rowOfA, lk.rowOfB = map[string]int{}, map[string]int{}
		for k := range st.src {
			r := &st.src[k]
			if r.A != nil {
				if _, ok := lk.rowOfA[r.A.Path]; !ok {
					lk.rowOfA[r.A.Path] = k
				}
			}
			if r.B != nil {
				if _, ok := lk.rowOfB[r.B.Path]; !ok {
					lk.rowOfB[r.B.Path] = k
				}
			}
		}
	})
	return &st.lookup
}

// shard is the number of rows per filtering task.
const shard = 16384

// cellLookup returns the cell that contains a device path of a side.
type cellLookup func(side int, path string) string

func newStore(rows []compare.DeviceRow, pool *parallel.Pool, caseSensitive bool, cell cellLookup, fileName func(side int, loc string) (string, int)) *store {
	st := &store{src: rows, pool: pool, fold: !caseSensitive, perms: map[string][]int32{}}
	st.rows = make([]srow, len(rows))
	names := make([]map[string]bool, len(parallel.Shards(len(rows), shard)))
	shards := parallel.Shards(len(rows), shard)
	pool.For(len(shards), func(si int) {
		ns := map[string]bool{}
		for k := shards[si][0]; k < shards[si][1]; k++ {
			r := &rows[k]
			sr := srow{status: statusRank[r.Status], typ: query.DeviceType(string(r.Kind)), method: string(r.Method),
				delta: r.DeltaMax, changed: r.Changed, waived: r.Waived, modelChanged: r.ModelChanged}
			if sr.method == "" {
				sr.method = "unmatched"
			}
			for i, ds := range []*compare.DeviceSide{r.A, r.B} {
				if ds == nil {
					continue
				}
				e := &end{path: ds.Path, name: ds.Path[strings.LastIndexByte(ds.Path, '.')+1:], model: ds.Model, merged: max(ds.Merged, 1)}
				if cell != nil {
					e.cell = cell(i, ds.Path)
				}
				e.roles = orderedRoles(ds.Kind, ds.Nets)
				e.nets = make([]string, len(e.roles))
				for j, role := range e.roles {
					e.nets[j] = ds.Nets[role]
				}
				if len(ds.Source) > 0 && fileName != nil {
					e.file, e.line = fileName(i, ds.Source[0])
				}
				sr.sides[i] = e
			}
			for _, p := range r.Params {
				pv := param{name: p.Name}
				if v, ok := p.A.(float64); ok {
					pv.a, pv.hasA = v, true
				}
				if v, ok := p.B.(float64); ok {
					pv.b, pv.hasB = v, true
				}
				if p.A != nil && sr.sides[0] != nil {
					sr.sides[0].params = append(sr.sides[0].params, p.Name)
				}
				if p.B != nil && sr.sides[1] != nil {
					sr.sides[1].params = append(sr.sides[1].params, p.Name)
				}
				if p.Delta != nil && !p.New {
					pv.delta, pv.hasDelta = *p.Delta, true
					if pv.delta < 0 {
						pv.delta = -pv.delta
					}
				}
				if pv.hasA && pv.hasB {
					pv.abs = pv.b - pv.a
					if pv.abs < 0 {
						pv.abs = -pv.abs
					}
				}
				sr.params = append(sr.params, pv)
				if p.Name != "model" {
					ns[p.Name] = true
				}
			}
			st.rows[k] = sr
		}
		names[si] = ns
	})
	all := map[string]bool{}
	for _, ns := range names {
		for n := range ns {
			all[n] = true
		}
	}
	for n := range all {
		st.params = append(st.params, n)
	}
	sort.Strings(st.params)
	st.schema = query.DeviceSchema(all)
	st.sortAll()
	return st
}

// orderedRoles lists the pin roles of a device in canonical order.
func orderedRoles(k ir.DeviceKind, nets map[string]string) []string {
	base := elab.Roles(k, len(nets), nil)
	out := make([]string, 0, len(nets))
	seen := map[string]bool{}
	for _, r := range base {
		if _, ok := nets[r]; ok && !seen[r] {
			out = append(out, r)
			seen[r] = true
		}
	}
	var rest []string
	for r := range nets {
		if !seen[r] {
			rest = append(rest, r)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		a, ea := strconv.Atoi(rest[i])
		b, eb := strconv.Atoi(rest[j])
		if ea == nil && eb == nil {
			return a < b
		}
		return rest[i] < rest[j]
	})
	return append(out, rest...)
}

// ---- query.Binder ----

func (st *store) sidesOf(r *srow, s query.Side) (lo, hi int) {
	switch s {
	case query.SideA:
		return 0, 1
	case query.SideB:
		return 1, 2
	}
	return 0, 2
}

func (st *store) Text(ref query.Ref) func(int, func(string) bool) bool {
	switch ref.Field.Name {
	case "status":
		return func(i int, y func(string) bool) bool { return y(query.Statuses[statusIndex(st.rows[i].status)]) }
	case "method":
		return func(i int, y func(string) bool) bool { return y(st.rows[i].method) }
	case "type":
		return func(i int, y func(string) bool) bool { return y(st.rows[i].typ) }
	case "changed":
		return func(i int, y func(string) bool) bool {
			for _, c := range st.rows[i].changed {
				if y(c) {
					return true
				}
			}
			return false
		}
	}
	name := ref.Field.Name
	arg := ref.Arg
	return func(i int, y func(string) bool) bool {
		r := &st.rows[i]
		lo, hi := st.sidesOf(r, ref.Side)
		for k := lo; k < hi; k++ {
			e := r.sides[k]
			if e == nil {
				continue
			}
			switch name {
			case "name":
				if y(e.name) {
					return true
				}
			case "path":
				if y(e.path) {
					return true
				}
			case "cell":
				if y(e.cell) {
					return true
				}
			case "model":
				if y(e.model) {
					return true
				}
			case "file":
				if y(e.file) {
					return true
				}
			case "net":
				for _, n := range e.nets {
					if y(n) {
						return true
					}
				}
			case "pin":
				for j, role := range e.roles {
					if query.PinMatches(arg, role) && y(e.nets[j]) {
						return true
					}
				}
			case "has":
				for _, p := range e.params {
					if y(p) {
						return true
					}
				}
			}
		}
		return false
	}
}

func statusIndex(rank uint8) int {
	// query.Statuses: identical, mismatch, conn, a-only, b-only, waived.
	switch rank {
	case 0:
		return 2
	case 1:
		return 1
	case 2:
		return 3
	case 3:
		return 4
	case 4:
		return 5
	}
	return 0
}

func (st *store) Number(ref query.Ref) func(int, func(float64) bool) bool {
	arg := ref.Arg
	switch ref.Field.Name {
	case "group":
		return func(i int, y func(float64) bool) bool { return y(float64(st.src[i].Group)) }
	case "delta":
		if arg == "" {
			return func(i int, y func(float64) bool) bool { return y(st.rows[i].delta) }
		}
		return func(i int, y func(float64) bool) bool {
			for _, p := range st.rows[i].params {
				if p.name == arg && p.hasDelta {
					return y(p.delta)
				}
			}
			return false
		}
	case "absdelta":
		return func(i int, y func(float64) bool) bool {
			for _, p := range st.rows[i].params {
				if p.name == arg && p.hasA && p.hasB {
					return y(p.abs)
				}
			}
			return false
		}
	}
	name := ref.Field.Name
	return func(i int, y func(float64) bool) bool {
		r := &st.rows[i]
		lo, hi := st.sidesOf(r, ref.Side)
		for k := lo; k < hi; k++ {
			if r.sides[k] == nil {
				continue
			}
			switch name {
			case "merged":
				if y(float64(r.sides[k].merged)) {
					return true
				}
			case "line":
				if y(float64(r.sides[k].line)) {
					return true
				}
			case query.ParamField:
				for _, p := range r.params {
					if p.name != arg {
						continue
					}
					if k == 0 && p.hasA && y(p.a) || k == 1 && p.hasB && y(p.b) {
						return true
					}
				}
			}
		}
		return false
	}
}

func (st *store) Bool(ref query.Ref) func(int) bool {
	if ref.Field.Name == "modelchanged" {
		return func(i int) bool { return st.rows[i].modelChanged }
	}
	return func(i int) bool { return st.rows[i].waived }
}

func (st *store) FreeText() func(int, func(string) bool) bool {
	return func(i int, y func(string) bool) bool {
		for _, e := range st.rows[i].sides {
			if e == nil {
				continue
			}
			if y(e.path) || y(e.model) {
				return true
			}
			for _, n := range e.nets {
				if y(n) {
					return true
				}
			}
		}
		return false
	}
}

// ---- sorting ----

// SortKeys are the sortable columns.
var SortKeys = []string{"status", "type", "instance", "delta", "id"}

func (st *store) instance(i int) string {
	r := &st.rows[i]
	if r.sides[0] != nil {
		return r.sides[0].path
	}
	if r.sides[1] != nil {
		return r.sides[1].path
	}
	return ""
}

// sortAll computes the ascending order of every sort key in parallel
// when the store is built, so that requests only scan (REQ-GEN-023).
func (st *store) sortAll() {
	// One key after the other, each sorted on every worker (a pool task
	// must not start a loop on the pool).
	for _, k := range SortKeys {
		st.perms[k] = st.sorted(k)
	}
}

// perm returns the row order for a sort key; descending is the reverse
// of ascending.
func (st *store) perm(key string, desc bool) []int32 {
	k := key
	if desc {
		k += ":desc"
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if p, ok := st.perms[k]; ok {
		return p
	}
	asc, ok := st.perms[key]
	if !ok {
		asc = st.sorted(key)
		st.perms[key] = asc
	}
	if !desc {
		return asc
	}
	p := make([]int32, len(asc))
	for i, x := range asc {
		p[len(asc)-1-i] = x
	}
	st.perms[k] = p
	return p
}

// sorted returns the ascending order of a sort key: ties by status order
// (then largest delta), then row ID.
func (st *store) sorted(key string) []int32 {
	p := make([]int32, len(st.rows))
	for i := range p {
		p[i] = int32(i)
	}
	rows := st.rows
	statusLess := func(a, b int) int {
		ra, rb := &rows[a], &rows[b]
		if ra.status != rb.status {
			return int(ra.status) - int(rb.status)
		}
		if ra.delta != rb.delta {
			if ra.delta > rb.delta {
				return -1
			}
			return 1
		}
		return 0
	}
	var cmp func(a, b int) int
	switch key {
	case "type":
		cmp = func(a, b int) int { return strings.Compare(rows[a].typ, rows[b].typ) }
	case "instance":
		cmp = func(a, b int) int { return strings.Compare(st.instance(a), st.instance(b)) }
	case "delta":
		cmp = func(a, b int) int {
			switch {
			case rows[a].delta < rows[b].delta:
				return -1
			case rows[a].delta > rows[b].delta:
				return 1
			}
			return 0
		}
	case "id":
		cmp = func(int, int) int { return 0 }
	default:
		cmp = statusLess
	}
	parallel.SortStable(st.pool, p, func(a, b int32) bool {
		c := cmp(int(a), int(b))
		if c != 0 {
			return c < 0
		}
		if key != "status" {
			if s := statusLess(int(a), int(b)); s != 0 {
				return s < 0
			}
		}
		return a < b
	})
	return p
}

// ---- listing ----

// listing is a filtered, sorted page of rows with facets.
type listing struct {
	total         int
	rows          []int
	facets        map[string][]api.FacetValue
	defaultStatus bool
}

// FacetNames are the facets of the Devices view.
var FacetNames = []string{"status", "type", "model", "hierarchy", "method"}

// match compiles a query of the Devices view as the view applies it:
// without a status clause, only unwaived differences match.
func (st *store) match(q string) (func(int) bool, error) {
	n, perr := query.Parse(q)
	if perr != nil {
		return nil, perr
	}
	if errs := query.Check(n, st.schema); len(errs) > 0 {
		return nil, &errs[0]
	}
	p, err := query.Compile(n, st.schema, st, query.Options{CaseSensitive: !st.fold})
	if err != nil {
		return nil, err
	}
	if query.HasField(n, func(f string) bool { return f == "status" }) {
		return func(i int) bool { return p(i) }, nil
	}
	return func(i int) bool { return defaultStatuses[st.rows[i].status] && p(i) }, nil
}

// list filters with a parsed query (nil for none), sorts and pages.
func (st *store) list(n query.Node, sortKey string, desc bool, offset, limit int, facets []string) (listing, error) {
	isStatus := func(f string) bool { return f == "status" }
	hasStatus := query.HasField(n, isStatus)
	compile := func(x query.Node, withDefault bool) (query.Predicate, error) {
		p, err := query.Compile(x, st.schema, st, query.Options{CaseSensitive: !st.fold})
		if err != nil {
			return nil, err
		}
		if withDefault {
			q := p
			p = func(i int) bool { return defaultStatuses[st.rows[i].status] && q(i) }
		}
		return p, nil
	}
	pred, err := compile(n, !hasStatus)
	if err != nil {
		return listing{}, err
	}
	perm := st.perm(sortKey, desc)
	shards := parallel.Shards(len(perm), shard)
	hits := make([][]int32, len(shards))
	st.pool.For(len(shards), func(si int) {
		var out []int32
		for k := shards[si][0]; k < shards[si][1]; k++ {
			if pred(int(perm[k])) {
				out = append(out, perm[k])
			}
		}
		hits[si] = out
	})
	l := listing{facets: map[string][]api.FacetValue{}, defaultStatus: !hasStatus, rows: []int{}}
	for _, h := range hits {
		for _, i := range h {
			if l.total >= offset && len(l.rows) < limit {
				l.rows = append(l.rows, int(i))
			}
			l.total++
		}
	}
	for _, f := range facets {
		var x query.Node
		withDefault := !hasStatus
		switch f {
		case "status":
			x = query.Without(n, isStatus)
			withDefault = false
		case "hierarchy":
			x = query.Without(n, func(fl string) bool { return strings.HasSuffix(strings.ToLower(fl), "path") })
		case "type":
			x = query.Without(n, func(fl string) bool {
				fl = strings.ToLower(fl)
				return fl == "type" || fl == "kind"
			})
		default:
			x = query.Without(n, func(fl string) bool { return strings.EqualFold(fl, f) })
		}
		p, err := compile(x, withDefault)
		if err != nil {
			return listing{}, err
		}
		l.facets[f] = st.facet(f, p)
	}
	return l, nil
}

// facet counts the values of a facet over the rows matching p.
func (st *store) facet(name string, p query.Predicate) []api.FacetValue {
	shards := parallel.Shards(len(st.rows), shard)
	counts := make([]map[string]int, len(shards))
	st.pool.For(len(shards), func(si int) {
		c := map[string]int{}
		var buf [2]string
		for i := shards[si][0]; i < shards[si][1]; i++ {
			if !p(i) {
				continue
			}
			r := &st.rows[i]
			switch name {
			case "status":
				c[query.Statuses[statusIndex(r.status)]]++
			case "type":
				c[r.typ]++
			case "method":
				c[r.method]++
			case "model", "hierarchy":
				vals := buf[:0]
				for _, e := range r.sides {
					if e == nil {
						continue
					}
					v := e.model
					if name == "hierarchy" {
						k := strings.IndexByte(e.path, '.')
						if k < 0 {
							continue
						}
						v = e.path[:k]
					}
					if v == "" || len(vals) == 1 && vals[0] == v {
						continue
					}
					vals = append(vals, v)
				}
				for _, v := range vals {
					c[v]++
				}
			}
		}
		counts[si] = c
	})
	total := map[string]int{}
	for _, c := range counts {
		for k, v := range c {
			total[k] += v
		}
	}
	out := make([]api.FacetValue, 0, len(total))
	for k, v := range total {
		out = append(out, api.FacetValue{Value: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Value < out[j].Value
	})
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// apiRow converts a row for the API.
func (st *store) apiRow(i int) api.DeviceRow {
	r := &st.src[i]
	sr := &st.rows[i]
	out := api.DeviceRow{ID: r.ID, Status: r.Status, UnderlyingStatus: r.UnderlyingStatus, Type: sr.typ,
		Summary: r.Summary, DeltaMax: r.DeltaMax, Changed: r.Changed, Method: sr.method, Waived: sr.waived, BadRoles: []string{},
		ModelChanged: r.ModelChanged, Group: int(r.Group)}
	if e := r.DeviceMapEntry; e != nil {
		out.DeviceMap = &api.DevicePair{A: e[0], B: e[1]}
	}
	if out.Changed == nil {
		out.Changed = []string{}
	}
	for _, p := range r.Params {
		if p.Delta != nil && !p.New && !p.Ignored && math.Abs(*p.Delta) > math.Abs(out.Delta) {
			out.Delta = *p.Delta
		}
	}
	for k, e := range sr.sides {
		if e == nil {
			continue
		}
		de := &api.DeviceEnd{Path: e.path, Model: e.model, Roles: e.roles, Nets: e.nets, Merged: e.merged}
		if k == 0 {
			out.A = de
		} else {
			out.B = de
		}
	}
	if r.Status == "conn" {
		for _, t := range r.Terminals {
			if !t.Paired {
				out.BadRoles = append(out.BadRoles, t.Role)
			}
		}
	}
	return out
}

// fileOf parses a "file:line:col" location of a netlist.
func fileOf(nl *ir.Netlist, loc string) (string, int) {
	parts := strings.SplitN(loc, ":", 3)
	if len(parts) < 2 || nl == nil {
		return "", 0
	}
	id, err := strconv.Atoi(parts[0])
	if err != nil || id < 0 || id >= len(nl.Files) {
		return "", 0
	}
	line, _ := strconv.Atoi(strings.SplitN(parts[1], "-", 2)[0])
	return filepath.Base(nl.Files[id].Path), line
}
