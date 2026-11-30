package session

import (
	"sort"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
)

// table is a filterable, sortable store of view rows (Capacitance, Net
// mapping, Subcircuits). Columns are getters over row indexes; filtering
// and facet counting run in parallel over fixed shards, so results do not
// depend on the number of workers (REQ-GEN-023, REQ-GEN-038).
type table struct {
	n      int
	pool   *parallel.Pool
	schema *query.Schema
	fold   bool

	// text, num and boolean read a field of row i on a side (query.Either
	// for both); arg is the field argument (c.a gives side A instead).
	text    map[string]func(i int, side query.Side, y func(string) bool) bool
	num     map[string]func(i int, side query.Side, y func(float64) bool) bool
	boolean map[string]func(i int) bool
	free    func(i int, y func(string) bool) bool
	pair    func(i int) (string, string)
	// less are the ascending orders of the sort keys; ties keep row order.
	less map[string]func(a, b int) bool
	// facets give the facet values of a row and the query fields a facet
	// owns (its clause is removed when counting it, REQ-FLT-003).
	facets map[string]tableFacet

	mu    sync.Mutex
	perms map[string][]int32
}

type tableFacet struct {
	fields func(field string) bool
	values func(i int, add func(string))
}

// argSide maps the argument of a per-side field (c.a) to its side.
func argSide(ref query.Ref) query.Side {
	switch ref.Arg {
	case "a":
		return query.SideA
	case "b":
		return query.SideB
	}
	return ref.Side
}

func (t *table) Text(ref query.Ref) func(int, func(string) bool) bool {
	f := t.text[ref.Field.Name]
	side := argSide(ref)
	if f == nil {
		return func(int, func(string) bool) bool { return false }
	}
	return func(i int, y func(string) bool) bool { return f(i, side, y) }
}

func (t *table) Number(ref query.Ref) func(int, func(float64) bool) bool {
	f := t.num[ref.Field.Name]
	side := argSide(ref)
	if f == nil {
		return func(int, func(float64) bool) bool { return false }
	}
	return func(i int, y func(float64) bool) bool { return f(i, side, y) }
}

func (t *table) Bool(ref query.Ref) func(int) bool {
	if f := t.boolean[ref.Field.Name]; f != nil {
		return f
	}
	return func(int) bool { return false }
}

func (t *table) FreeText() func(int, func(string) bool) bool {
	if t.free == nil {
		return func(int, func(string) bool) bool { return false }
	}
	return t.free
}

func (t *table) Pair(query.Ref) func(int) (string, string) {
	if t.pair == nil {
		return func(int) (string, string) { return "", "" }
	}
	return t.pair
}

// perm returns the row order of a sort key ("" for row order). Orders
// are sorted in parallel (REQ-GEN-038), without holding the lock, and
// cached; two requests for a new key may both sort it.
func (t *table) perm(key string, desc bool) []int32 {
	k := key
	if desc {
		k += ":desc"
	}
	t.mu.Lock()
	if p, ok := t.perms[k]; ok {
		t.mu.Unlock()
		return p
	}
	t.mu.Unlock()
	p := make([]int32, t.n)
	for i := range p {
		p[i] = int32(i)
	}
	if less := t.less[key]; less != nil {
		cmp := func(a, b int32) bool { return less(int(a), int(b)) }
		if desc {
			cmp = func(a, b int32) bool { return less(int(b), int(a)) }
		}
		parallel.SortStable(t.pool, p, cmp)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.perms == nil {
		t.perms = map[string][]int32{}
	}
	if q, ok := t.perms[k]; ok {
		return q
	}
	t.perms[k] = p
	return p
}

// tableListing is a filtered, sorted page of a table.
type tableListing struct {
	total  int
	rows   []int
	facets map[string][]api.FacetValue
	hits   []int32
}

// filter returns the rows matching p in the order of perm.
func (t *table) filter(perm []int32, p query.Predicate) []int32 {
	shards := parallel.Shards(len(perm), shard)
	hits := make([][]int32, len(shards))
	t.pool.For(len(shards), func(si int) {
		var out []int32
		for k := shards[si][0]; k < shards[si][1]; k++ {
			if p(int(perm[k])) {
				out = append(out, perm[k])
			}
		}
		hits[si] = out
	})
	var all []int32
	for _, h := range hits {
		all = append(all, h...)
	}
	return all
}

func (t *table) compile(n query.Node, base query.Predicate) (query.Predicate, error) {
	p, err := query.Compile(n, t.schema, t, query.Options{CaseSensitive: !t.fold})
	if err != nil {
		return nil, err
	}
	if base != nil {
		q := p
		p = func(i int) bool { return base(i) && q(i) }
	}
	return p, nil
}

// list filters with a parsed query (nil for none) and a view predicate
// (nil for none), sorts, pages and counts facets.
func (t *table) list(n query.Node, base query.Predicate, sortKey string, desc bool, offset, limit int, facets []string) (tableListing, error) {
	pred, err := t.compile(n, base)
	if err != nil {
		return tableListing{}, err
	}
	hits := t.filter(t.perm(sortKey, desc), pred)
	l := tableListing{total: len(hits), rows: []int{}, facets: map[string][]api.FacetValue{}, hits: hits}
	for k := offset; k < len(hits) && len(l.rows) < limit; k++ {
		l.rows = append(l.rows, int(hits[k]))
	}
	for _, name := range facets {
		f, ok := t.facets[name]
		if !ok {
			continue
		}
		p, err := t.compile(query.Without(n, f.fields), base)
		if err != nil {
			return tableListing{}, err
		}
		l.facets[name] = t.count(f, p)
	}
	return l, nil
}

// count counts the facet values of the rows matching p.
func (t *table) count(f tableFacet, p query.Predicate) []api.FacetValue {
	shards := parallel.Shards(t.n, shard)
	counts := make([]map[string]int, len(shards))
	t.pool.For(len(shards), func(si int) {
		c := map[string]int{}
		for i := shards[si][0]; i < shards[si][1]; i++ {
			if p(i) {
				f.values(i, func(v string) { c[v]++ })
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

// fieldIs returns a facet field matcher for the given field names.
func fieldIs(names ...string) func(string) bool {
	return func(f string) bool {
		f = strings.ToLower(f)
		for _, n := range names {
			if f == n {
				return true
			}
		}
		return false
	}
}

// eachSide calls y on the sides of a row selected by side; v returns the
// value of side k and whether it exists.
func eachSide[T any](side query.Side, v func(k int) (T, bool), y func(T) bool) bool {
	lo, hi := 0, 2
	switch side {
	case query.SideA:
		hi = 1
	case query.SideB:
		lo = 1
	}
	for k := lo; k < hi; k++ {
		if x, ok := v(k); ok && y(x) {
			return true
		}
	}
	return false
}

// parseQuery parses and checks a listing query. On error, the rows of the
// empty query are listed and the error returned to the UI, which keeps
// the last valid query applied.
func parseQuery(q string, s *query.Schema) (query.Node, *api.QueryError) {
	n, perr := query.Parse(q)
	var qerr *query.Error
	if perr != nil {
		qerr = perr
	} else if errs := query.Check(n, s); len(errs) > 0 {
		qerr = &errs[0]
	}
	if qerr != nil {
		return nil, apiQueryError(q, *qerr)
	}
	return n, nil
}

// pageLimits normalises offset and limit (≤ 1,000, 100 by default).
func pageLimits(offset, limit int) (int, int) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	return offset, limit
}
