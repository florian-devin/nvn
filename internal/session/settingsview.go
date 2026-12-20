package session

import (
	"math"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
)

// SettingsQuery are the parameters of a settings listing.
type SettingsQuery struct {
	Q      string
	Sort   string
	Desc   bool
	Offset int
	Limit  int
}

// SettingsPage is a page of settings rows.
type SettingsPage struct {
	Total  int                  `json:"total"`
	Offset int                  `json:"offset"`
	Rows   []compare.SettingRow `json:"rows"`
}

// settingsSortKeys are the sort keys of the Settings view.
var settingsSortKeys = []string{"id", "name", "kind", "status", "delta"}

func settingName(r *compare.SettingRow) string {
	if r.NameA != "" {
		return strings.ToLower(r.NameA)
	}
	return strings.ToLower(r.NameB)
}

// settingsTable is the query table of settings rows
// (specs/filtering/query-language.md#fields--settings-view); fileName
// gives the base name and line of a location of a side.
func settingsTable(rows []compare.SettingRow, pool *parallel.Pool, fileName func(side int, loc string) (string, int)) *table {
	side := func(r *compare.SettingRow, k int) (name, value, loc string, flag bool, dialect string) {
		if k == 0 {
			name, loc, flag, dialect = r.NameA, r.LocA, r.FlagA, string(r.DialectA)
			if r.ValueA != nil {
				value = r.ValueA.Raw
			}
		} else {
			name, loc, flag, dialect = r.NameB, r.LocB, r.FlagB, string(r.DialectB)
			if r.ValueB != nil {
				value = r.ValueB.Raw
			}
		}
		if flag {
			value = "flag"
		}
		return
	}
	text := func(get func(r *compare.SettingRow, k int) (string, bool)) func(int, query.Side, func(string) bool) bool {
		return func(i int, sd query.Side, y func(string) bool) bool {
			return eachSide(sd, func(k int) (string, bool) { return get(&rows[i], k) }, y)
		}
	}
	t := &table{n: len(rows), pool: pool, schema: query.SettingsSchema(), fold: true}
	t.text = map[string]func(int, query.Side, func(string) bool) bool{
		"status": func(i int, _ query.Side, y func(string) bool) bool { return y(rows[i].Status) },
		"kind":   func(i int, _ query.Side, y func(string) bool) bool { return y(rows[i].Kind) },
		"name": text(func(r *compare.SettingRow, k int) (string, bool) {
			n, _, _, _, _ := side(r, k)
			return n, n != ""
		}),
		"value": text(func(r *compare.SettingRow, k int) (string, bool) {
			n, v, _, _, _ := side(r, k)
			return v, n != ""
		}),
		"dialect": text(func(r *compare.SettingRow, k int) (string, bool) {
			_, _, _, _, d := side(r, k)
			return d, d != ""
		}),
		"file": text(func(r *compare.SettingRow, k int) (string, bool) {
			_, _, loc, _, _ := side(r, k)
			f, _ := fileName(k, loc)
			return f, f != ""
		}),
	}
	t.num = map[string]func(int, query.Side, func(float64) bool) bool{
		"delta": func(i int, _ query.Side, y func(float64) bool) bool {
			return rows[i].Delta != nil && y(math.Abs(*rows[i].Delta))
		},
		"line": func(i int, sd query.Side, y func(float64) bool) bool {
			return eachSide(sd, func(k int) (float64, bool) {
				_, _, loc, _, _ := side(&rows[i], k)
				_, l := fileName(k, loc)
				return float64(l), l > 0
			}, y)
		},
	}
	t.boolean = map[string]func(int) bool{
		"flag":       func(i int) bool { return rows[i].FlagA || rows[i].FlagB },
		"overridden": func(i int) bool { return rows[i].OverriddenA > 0 || rows[i].OverriddenB > 0 },
		"ignored":    func(i int) bool { return rows[i].Ignored },
		"library":    func(i int) bool { return rows[i].Library },
		"waived":     func(i int) bool { return rows[i].Waived },
	}
	t.free = func(i int, y func(string) bool) bool { return y(rows[i].NameA) || y(rows[i].NameB) }
	t.less = map[string]func(x, y int) bool{
		"id":     func(x, y int) bool { return x < y },
		"name":   func(x, y int) bool { return settingName(&rows[x]) < settingName(&rows[y]) },
		"kind":   func(x, y int) bool { return rows[x].Kind < rows[y].Kind },
		"status": func(x, y int) bool { return rows[x].Status < rows[y].Status },
		"delta": func(x, y int) bool {
			d := func(r *compare.SettingRow) float64 {
				if r.Delta == nil {
					return -1
				}
				return math.Abs(*r.Delta)
			}
			return d(&rows[x]) < d(&rows[y])
		},
	}
	return t
}

// settingsPage lists settings rows: without a status clause, only the
// rows that are not identical (REQ-FLT-…, as the Devices view).
func settingsPage(t *table, rows []compare.SettingRow, sq SettingsQuery) (SettingsPage, error) {
	if sq.Sort == "" {
		sq.Sort = "id"
	}
	if err := checkKeys("sort key", sq.Sort, settingsSortKeys); err != nil {
		return SettingsPage{}, err
	}
	n, qerr := parseQuery(sq.Q, t.schema)
	if qerr != nil {
		return SettingsPage{}, errorf(400, "FLT-E-QUERY", "%s", qerr.Message)
	}
	var base query.Predicate
	if n == nil || !query.HasField(n, func(f string) bool { return f == "status" }) {
		base = func(i int) bool { return rows[i].Status != diff.Identical }
	}
	sq.Offset, sq.Limit = pageLimits(sq.Offset, sq.Limit)
	l, err := t.list(n, base, sq.Sort, sq.Desc, sq.Offset, sq.Limit, nil)
	if err != nil {
		return SettingsPage{}, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	out := SettingsPage{Total: l.total, Offset: sq.Offset, Rows: []compare.SettingRow{}}
	for _, i := range l.rows {
		out.Rows = append(out.Rows, rows[i])
	}
	return out, nil
}

// Settings lists the settings rows of a saved result.
func (s *Saved) Settings(sq SettingsQuery) (SettingsPage, error) {
	if s.Library() {
		return SettingsPage{}, errorf(400, "API-E-BAD-REQUEST", "a library comparison has no settings rows")
	}
	s.once.set.Do(func() { s.set = settingsTable(s.Res.Settings, s.pool, s.fileName) })
	return settingsPage(s.set, s.Res.Settings, sq)
}
