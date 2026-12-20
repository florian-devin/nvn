package session

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
)

// Saved answers the queries of the result views on a result read back
// from its JSON document (nvn query, REQ-CLI-025), without the
// netlists: the Devices, Capacitance, Net mapping, Subcircuits and
// library views. What needs the netlists is not available: the cell of
// a device, net aliases of side B, sub-nodes of side B, source lines.
// The views are built on first use.
type Saved struct {
	Res  *compare.Result
	pool *parallel.Pool
	fold bool

	once struct{ st, caps, nets, subs, lib, set sync.Once }
	st   *store
	caps *capView
	nets *netView
	subs *table
	lib  *libView
	set  *table
}

// OpenSaved prepares the queries on a result.
func OpenSaved(res *compare.Result, pool *parallel.Pool) *Saved {
	return &Saved{Res: res, pool: pool, fold: res.Options.NameCase != "sensitive"}
}

// Library reports whether the result is a library comparison.
func (s *Saved) Library() bool { return s.Res.Library != nil }

// fileName gives the base name and line of a "file:line:col" location
// of a side, from the files of the document's inputs.
func (s *Saved) fileName(side int, loc string) (string, int) {
	in, ok := s.Res.Inputs[[]string{"a", "b"}[side]]
	parts := strings.SplitN(loc, ":", 3)
	if !ok || len(parts) < 2 {
		return "", 0
	}
	id, err := strconv.Atoi(parts[0])
	if err != nil || id < 0 || id >= len(in.Files) {
		return "", 0
	}
	line, _ := strconv.Atoi(strings.SplitN(parts[1], "-", 2)[0])
	return filepath.Base(in.Files[id].Path), line
}

// Devices lists device rows as the Devices view does: without a status
// clause, only unwaived differences match.
func (s *Saved) Devices(dq DeviceQuery) (api.DevicePage, error) {
	if s.Library() {
		return api.DevicePage{}, errorf(400, "API-E-BAD-REQUEST", "a library comparison has no device rows: use the library view")
	}
	s.once.st.Do(func() { s.st = newStore(s.Res.Devices, s.pool, !s.fold, nil, s.fileName) })
	return devicePage(s.st, 0, dq)
}

// Caps lists capacitance pairs, without merging ground nets.
func (s *Saved) Caps(cq CapQuery) (api.CapPage, error) {
	s.once.caps.Do(func() { s.caps = newCapView(s.pool, s.Res.Capacitance, s.Res.Options) })
	cq.GroundMerge = false
	return capPage(s.caps, 0, cq)
}

// Nets lists net pairs; aliases are known on side A only.
func (s *Saved) Nets(nq NetQuery) (api.NetPage, error) {
	s.once.nets.Do(func() {
		rows := s.Res.Nets
		nv := &netView{rows: rows, method: make([]string, len(rows))}
		fillNetView(nv, s.Res, s.pool, s.fold, func(i, k int) []string {
			if k == 0 {
				return rows[i].Aliases
			}
			return nil
		})
		s.nets = nv
	})
	nv := s.nets
	return netPage(nv, 0, nq, func(i int) api.NetRow {
		out := netAPIRow(i, &nv.rows[i], nv.method[i])
		out.AliasesA = len(nv.rows[i].Aliases)
		return out
	})
}

// SavedSubcktQuery are the parameters of a subcircuit listing of a saved
// result.
type SavedSubcktQuery struct {
	Q      string
	Sort   string
	Desc   bool
	Offset int
	Limit  int
}

// SavedSubcktPage is a page of subcircuit rows of a saved result.
type SavedSubcktPage struct {
	Total  int                 `json:"total"`
	Offset int                 `json:"offset"`
	Rows   []compare.SubcktRow `json:"rows"`
	IDs    []int               `json:"ids"`
}

// savedSubcktSortKeys are the sort keys of Subckts.
var savedSubcktSortKeys = []string{"path", "cell", "differences", "devices"}

func subcktStatus(r *compare.SubcktRow) string {
	switch {
	case r.DevicesA > 0 && r.DevicesB == 0 && r.Differences > 0:
		return "a-only"
	case r.DevicesB > 0 && r.DevicesA == 0 && r.Differences > 0:
		return "b-only"
	case r.Differences > 0 || r.DevicesA != r.DevicesB:
		return "differs"
	}
	return diff.Identical
}

// Subckts lists the subcircuit rows: by default those with differences.
func (s *Saved) Subckts(sq SavedSubcktQuery) (SavedSubcktPage, error) {
	s.once.subs.Do(func() {
		rows := s.Res.Subcircuits
		t := &table{n: len(rows), pool: s.pool, schema: query.SubcktSchema(), fold: s.fold}
		t.text = map[string]func(int, query.Side, func(string) bool) bool{
			"cell":   func(i int, _ query.Side, y func(string) bool) bool { return y(rows[i].Cell) },
			"path":   func(i int, _ query.Side, y func(string) bool) bool { return y(rows[i].Path) },
			"status": func(i int, _ query.Side, y func(string) bool) bool { return y(subcktStatus(&rows[i])) },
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
		}
		t.boolean = map[string]func(int) bool{}
		t.free = func(i int, y func(string) bool) bool { return y(rows[i].Path) || y(rows[i].Cell) }
		t.less = map[string]func(x, y int) bool{
			"path":        func(x, y int) bool { return rows[x].Path < rows[y].Path },
			"cell":        func(x, y int) bool { return rows[x].Cell < rows[y].Cell },
			"differences": func(x, y int) bool { return rows[x].Differences < rows[y].Differences },
			"devices": func(x, y int) bool {
				return rows[x].DevicesA+rows[x].DevicesB < rows[y].DevicesA+rows[y].DevicesB
			},
		}
		s.subs = t
	})
	if sq.Sort == "" {
		sq.Sort = "path"
	}
	if err := checkKeys("sort key", sq.Sort, savedSubcktSortKeys); err != nil {
		return SavedSubcktPage{}, err
	}
	n, qerr := parseQuery(sq.Q, s.subs.schema)
	if qerr != nil {
		return SavedSubcktPage{}, errorf(400, "FLT-E-QUERY", "%s", qerr.Message)
	}
	var base query.Predicate
	if n == nil || !query.HasField(n, func(f string) bool { return f == "status" || f == "differences" }) {
		rows := s.Res.Subcircuits
		base = func(i int) bool { return subcktStatus(&rows[i]) != diff.Identical }
	}
	sq.Offset, sq.Limit = pageLimits(sq.Offset, sq.Limit)
	l, err := s.subs.list(n, base, sq.Sort, sq.Desc, sq.Offset, sq.Limit, nil)
	if err != nil {
		return SavedSubcktPage{}, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	out := SavedSubcktPage{Total: l.total, Offset: sq.Offset, Rows: []compare.SubcktRow{}, IDs: []int{}}
	for _, i := range l.rows {
		out.Rows = append(out.Rows, s.Res.Subcircuits[i])
		out.IDs = append(out.IDs, i)
	}
	return out, nil
}

// LibraryRows lists the library rows (grouped by item by default).
func (s *Saved) LibraryRows(lq LibraryQuery) (api.LibraryPage, error) {
	if !s.Library() {
		return api.LibraryPage{}, errorf(400, "API-E-BAD-REQUEST", "not a library comparison: use the devices view")
	}
	s.once.lib.Do(func() { s.lib = newLibView(s.Res, s.pool) })
	return libraryPage(s.lib, 0, lq)
}

// QueryError returns the message and suggestion of an invalid query of
// a view (devices, caps, nets, subckts, library), or "" when it is
// valid. The views answer an invalid query with the rows of the empty
// query, as the UI does; nvn query refuses it instead.
func (s *Saved) QueryError(view, q string) (msg, suggestion string) {
	var sc *query.Schema
	switch view {
	case "devices":
		s.once.st.Do(func() { s.st = newStore(s.Res.Devices, s.pool, !s.fold, nil, s.fileName) })
		sc = s.st.schema
	case "caps":
		sc = query.CapacitanceSchema()
	case "nets":
		sc = query.NetSchema()
	case "subckts":
		sc = query.SubcktSchema()
	case "settings":
		sc = query.SettingsSchema()
	case "library":
		s.once.lib.Do(func() { s.lib = newLibView(s.Res, s.pool) })
		sc = s.lib.flat.schema
	default:
		return "", ""
	}
	if _, qerr := parseQuery(q, sc); qerr != nil {
		return qerr.Message, qerr.Suggestion
	}
	return "", ""
}
