package session

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
)

// SettingsQuery are the parameters of a settings listing.
type SettingsQuery struct {
	Q string
	// ShowAll lists identical rows too when the query has no status
	// clause.
	ShowAll bool
	Sort    string
	Desc    bool
	Offset  int
	Limit   int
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
// rows that are not identical, as the Devices view.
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
	if !sq.ShowAll && (n == nil || !query.HasField(n, func(f string) bool { return f == "status" })) {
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

// settingsTableOf returns the settings table of a run, built on first
// use for the current classification.
func settingsTableOf(r *run, pool *parallel.Pool) *table {
	r.vw.mu.Lock()
	defer r.vw.mu.Unlock()
	if r.vw.set == nil {
		nls := r.nls
		r.vw.set = settingsTable(r.res.Settings, pool, func(side int, loc string) (string, int) { return fileOf(nls[side], loc) })
	}
	return r.vw.set
}

// RunSettings lists the settings rows of a run (GET /runs/{run}/settings,
// specs/ui/screens/options.md).
func (s *Session) RunSettings(id string, sq SettingsQuery) (api.SettingsPage, error) {
	r, err := s.netlistRun(id)
	if err != nil {
		return api.SettingsPage{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := api.SettingsPage{Version: r.version, Items: []api.SettingRow{}}
	if ss := r.res.Summary.Settings; ss != nil {
		out.Compared, out.Reason, out.Rows = ss.Compared, ss.Reason, ss.Rows
		out.Differences, out.Options, out.Params = ss.Differences, ss.Options, ss.Params
	}
	t := settingsTableOf(r, s.cfg.Pool)
	if _, qerr := parseQuery(sq.Q, t.schema); qerr != nil {
		out.Error = qerr
		sq.Q = ""
	}
	p, err := settingsPage(t, r.res.Settings, sq)
	if err != nil {
		return api.SettingsPage{}, err
	}
	out.Total, out.Offset = p.Total, p.Offset
	for i := range p.Rows {
		out.Items = append(out.Items, apiSettingRow(r, &p.Rows[i]))
	}
	return out, nil
}

// SettingDetail returns one settings row with every definition of each
// side in reading order (GET /runs/{run}/settings/{row}). A row of a
// cumulative option has one definition per side: its own.
func (s *Session) SettingDetail(id string, row int) (api.SettingDetail, error) {
	r, err := s.netlistRun(id)
	if err != nil {
		return api.SettingDetail{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if row < 0 || row >= len(r.res.Settings) {
		return api.SettingDetail{}, errorf(404, "API-E-NOT-FOUND", "no settings row %d", row)
	}
	sr := &r.res.Settings[row]
	out := api.SettingDetail{Row: apiSettingRow(r, sr), DefsA: []api.SettingDef{}, DefsB: []api.SettingDef{}}
	locs, vals := [2]string{sr.LocA, sr.LocB}, [2]*compare.SettingValue{sr.ValueA, sr.ValueB}
	for side, name := range [2]string{sr.NameA, sr.NameB} {
		nl := r.nls[side]
		if name == "" || nl == nil {
			continue
		}
		key := ir.SettingKey(name)
		var defs []api.SettingDef
		if sr.Kind == compare.SettingOption {
			for _, o := range nl.OptionSettings() {
				if o.Key != key {
					continue
				}
				if ir.CumulativeOption(key) {
					// Definitions of one statement share its location.
					v := vals[side]
					if len(defs) > 0 || o.Def.Loc.String() != locs[side] || o.Def.Flag != (v == nil) || v != nil && v.Raw != o.Def.Value.Raw {
						continue
					}
				}
				for _, d := range append(append([]ir.OptionDef{}, o.Overridden...), o.Def) {
					x := api.SettingDef{Flag: d.Flag, Source: settingSource(nl, d.Loc, d.Origin, d.Name), Statement: d.Statement,
						Dialect: string(d.Dialect), Subckt: d.Subckt}
					if !d.Flag {
						x.Value = apiSettingValue(d.Value.Raw, d.Value.IsNum, d.Value.Num)
					}
					defs = append(defs, x)
				}
			}
		} else {
			for _, p := range nl.ParamSettings() {
				if p.Key != key {
					continue
				}
				for _, d := range append(append([]ir.ParamDef{}, p.Overridden...), p.Def) {
					x := api.SettingDef{Value: apiSettingValue(d.Default.Raw, d.Default.IsNum, d.Default.Num),
						Source: settingSource(nl, d.Loc, d.Origin, d.Name), Library: d.Library, Section: d.Section}
					if d.Loc.Valid() && int(d.Loc.File) < len(nl.Files) {
						x.Dialect = string(nl.Files[d.Loc.File].Dialect)
					}
					defs = append(defs, x)
				}
			}
		}
		if len(defs) > 0 {
			defs[len(defs)-1].Effective = true
		}
		if side == 0 {
			out.DefsA = append(out.DefsA, defs...)
		} else {
			out.DefsB = append(out.DefsB, defs...)
		}
	}
	return out, nil
}

func apiSettingValue(raw string, isNum bool, num float64) *api.SettingValue {
	v := &api.SettingValue{Raw: raw}
	if isNum {
		n := num
		v.Num = &n
	}
	return v
}

// settingSource is the location of a definition: its file and line, or
// its origin (-D, --set netlist.NAME).
func settingSource(nl *ir.Netlist, l ir.Loc, origin, name string) api.Origin {
	switch origin {
	case "define":
		return api.Origin{Location: "-D"}
	case "config":
		return api.Origin{Location: "--set netlist." + strings.ToLower(name)}
	}
	if !l.Valid() || nl == nil || int(l.File) >= len(nl.Files) {
		return api.Origin{}
	}
	f := nl.Files[l.File].Path
	return api.Origin{File: f, Line: int(l.Line), Location: filepath.Base(f) + ":" + strconv.Itoa(int(l.Line))}
}

func rowSource(nl *ir.Netlist, loc, origin, name string) api.Origin {
	switch origin {
	case "define":
		return api.Origin{Location: "-D"}
	case "config":
		return api.Origin{Location: "--set netlist." + strings.ToLower(name)}
	}
	var f, l, c int
	if _, err := fmt.Sscanf(loc, "%d:%d:%d", &f, &l, &c); err != nil {
		return api.Origin{}
	}
	return settingSource(nl, ir.Loc{File: ir.FileID(f), Line: int32(l), Col: int32(c)}, "", name)
}

func apiSettingRow(r *run, x *compare.SettingRow) api.SettingRow {
	val := func(v *compare.SettingValue) *api.SettingValue {
		if v == nil {
			return nil
		}
		return &api.SettingValue{Raw: v.Raw, Num: v.Num}
	}
	out := api.SettingRow{ID: x.ID, Kind: x.Kind, NameA: x.NameA, NameB: x.NameB, ValueA: val(x.ValueA), ValueB: val(x.ValueB),
		FlagA: x.FlagA, FlagB: x.FlagB, Delta: x.Delta, Status: x.Status, UnderlyingStatus: x.UnderlyingStatus, Waived: x.Waived,
		WaivedBy: append([]string{}, x.WaivedBy...), Ignored: x.Ignored, OverriddenA: x.OverriddenA, OverriddenB: x.OverriddenB,
		DialectA: string(x.DialectA), DialectB: string(x.DialectB), StatementA: x.StatementA, StatementB: x.StatementB, Library: x.Library}
	if x.Ignored {
		out.IgnoredBy = ignoredBy(r.cmpOptions, x.Kind)
	}
	if x.NameA != "" {
		out.SourceA = rowSource(r.nls[0], x.LocA, x.OriginA, x.NameA)
	}
	if x.NameB != "" {
		out.SourceB = rowSource(r.nls[1], x.LocB, x.OriginB, x.NameB)
	}
	return out
}

// ignoredBy names what ignores a setting row: the preset when the
// ignored options are still those of the run's preset, else the option.
func ignoredBy(o compare.Options, kind string) string {
	if kind == compare.SettingParam {
		return "ignore_global_params"
	}
	p := compare.Defaults()
	if o.Preset != "" && p.ApplyPreset(o.Preset) == nil && len(o.IgnoreOptions) > 0 &&
		slices.Equal(p.IgnoreOptions, o.IgnoreOptions) {
		return "the preset " + o.Preset
	}
	return "ignore_options"
}
