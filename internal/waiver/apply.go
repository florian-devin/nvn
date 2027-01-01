package waiver

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/units"
)

// Matcher compiles a query of the Devices view against the device rows
// of the result; the predicate takes a row index.
type Matcher func(q string) (func(row int) bool, error)

// Apply applies the waivers of f to a freshly classified result
// (REQ-CMP-070): rows they cover get the status waived and keep their
// underlying status, capacitance pairs they cover are no longer outside
// tolerance, and the summary is recounted. The state of every waiver is
// recorded in r.Waivers. Query waivers need match; without it they are
// invalid.
//
// Rows are found through indexes by device path and net pair, built once
// in parallel over fixed shards, and query waivers are evaluated in
// parallel: the cost grows with rows + waivers, not rows × waivers.
func Apply(r *compare.Result, f *File, match Matcher, pool *parallel.Pool) {
	if pool == nil {
		pool = parallel.New(1)
	}
	if f == nil {
		return
	}
	if r.Library != nil {
		ApplyLibrary(r, f)
		return
	}
	r.WaiversFile = f.Path
	r.Waivers = make([]compare.WaiverState, 0, len(f.Waivers))
	if r.Summary.Topology == "error" {
		return
	}
	fold := r.Options.NameCase != "sensitive"
	same := func(a, b string) bool {
		if fold {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	whole := map[int][]string{}             // row → waivers covering the whole row
	params := map[int]map[string][]string{} // row → parameter → waivers
	capBy := map[int][]string{}
	resBy := map[int][]string{}
	setBy := map[int][]string{}
	ix := &index{fold: fold, pool: pool, r: r}

	for i := range f.Waivers {
		w := &f.Waivers[i]
		st := compare.WaiverState{ID: w.ID, Line: w.Line}
		switch {
		case w.Query != "":
			if match == nil {
				st.Status, st.Message = compare.WaiverInvalid, "queries cannot be evaluated here"
				break
			}
			pred, err := match(w.Query)
			if err != nil {
				st.Status, st.Message = compare.WaiverInvalid, "query: "+err.Error()
				break
			}
			for _, k := range ix.matching(func(k int) bool { return r.Devices[k].Status != diff.Identical && pred(k) }) {
				whole[k] = append(whole[k], w.ID)
				st.Rows++
			}
			st.Status = compare.WaiverApplied
			if st.Rows == 0 {
				st.Status, st.Message = compare.WaiverUnused, "the query matches no difference"
			}
		case w.Target.Kind == KindDevice:
			st = applyDevice(r, w, same, ix.devices(w.Target), whole, params)
		case w.Target.Kind == KindCap:
			found := false
			for _, k := range ix.caps(w.Target) {
				c := &r.Capacitance[k]
				if !capMatches(c, w.Target, same) {
					continue
				}
				found = true
				if c.Outside {
					capBy[k] = append(capBy[k], w.ID)
					st.Rows++
				}
			}
			switch {
			case !found:
				st.Status, st.Message = compare.WaiverStale, "net pair "+targetText(w.Target)+" not found"
			case st.Rows == 0:
				st.Status, st.Message = compare.WaiverUnused, "the net pair is within tolerance"
			default:
				st.Status = compare.WaiverApplied
			}
		case w.Target.Kind == KindRes:
			st = applyRes(r, w, same, ix.nets(w.Target), resBy)
		case w.Target.IsSettings():
			st = applySetting(r, w, setBy)
		case IsLibraryKind(w.Target.Kind):
			st.Status, st.Message = compare.WaiverInvalid, w.Target.Kind+" targets apply to library comparisons only"
		default:
			st.Status, st.Message = compare.WaiverInvalid, "net targets are not supported yet"
		}
		r.Waivers = append(r.Waivers, st)
	}

	for k := range r.Devices {
		row := &r.Devices[k]
		by := append([]string{}, whole[k]...)
		covered := len(whole[k]) > 0
		if ps := params[k]; len(ps) > 0 {
			all := row.Status == diff.Mismatch && len(row.Changed) > 0
			for _, c := range row.Changed {
				if len(ps[c]) == 0 {
					all = false
				}
			}
			covered = covered || all
			for _, ids := range ps {
				by = append(by, ids...)
			}
		}
		if len(by) == 0 {
			continue
		}
		row.WaivedBy = unique(by)
		if covered && row.Status != diff.Identical {
			row.Status, row.Waived = diff.Waived, true
		}
	}
	for k, ids := range capBy {
		c := &r.Capacitance[k]
		c.Outside, c.Waived, c.WaivedBy = false, true, unique(ids)
	}
	for k, ids := range resBy {
		n := &r.Nets[k]
		n.ROutside, n.RWaived, n.RWaivedBy = false, true, unique(ids)
	}
	for k, ids := range setBy {
		row := &r.Settings[k]
		row.Status, row.Waived, row.WaivedBy = diff.Waived, true, unique(ids)
	}
	r.Recount()
}

// applySetting applies an option or global parameter waiver: the
// settings row whose A name (or, for a B-only row, B name) it names,
// compared without case (specs/comparison/waivers.md#settings-targets).
func applySetting(r *compare.Result, w *Waiver, setBy map[int][]string) compare.WaiverState {
	st := compare.WaiverState{ID: w.ID, Line: w.Line}
	t := w.Target
	kind := compare.SettingOption
	if t.Kind == "param" {
		kind = compare.SettingParam
	}
	found, current, stale := false, false, ""
	for k := range r.Settings {
		row := &r.Settings[k]
		if row.Kind != kind {
			continue
		}
		if len(t.A) > 0 && !strings.EqualFold(row.NameA, t.A[0]) || len(t.B) > 0 && !strings.EqualFold(row.NameB, t.B[0]) {
			continue
		}
		found = true
		if w.Expect != nil {
			rel, abs := tolerance(&r.Options, strings.ToLower(row.NameA))
			a, b := settingValue(row.ValueA, row.FlagA, row.NameA), settingValue(row.ValueB, row.FlagB, row.NameB)
			if !expectedSetting(row.NameA, w.Expect.A, a, rel, abs) || !expectedSetting(row.NameB, w.Expect.B, b, rel, abs) {
				if ir.CumulativeOption(ir.SettingKey(row.NameA)) || ir.CumulativeOption(ir.SettingKey(row.NameB)) {
					stale = fmt.Sprintf("no command of %s %s has the expected values %s → %s", t.Kind, targetText(t), orDash(w.Expect.A), orDash(w.Expect.B))
					continue
				}
				stale = fmt.Sprintf("%s changed: now %s → %s (expected %s → %s)", t.Kind, show(a), show(b), orDash(w.Expect.A), orDash(w.Expect.B))
				continue
			}
		}
		current = true
		if row.Status != diff.Identical && !row.Ignored {
			setBy[k] = append(setBy[k], w.ID)
			st.Rows++
		}
	}
	switch {
	case !found:
		st.Status, st.Message = compare.WaiverStale, t.Kind+" "+targetText(t)+" not found"
	case stale != "" && !current:
		// A cumulative option has several rows: expect selects some of them.
		st.Status, st.Message = compare.WaiverStale, stale
	case st.Rows == 0:
		st.Status, st.Message = compare.WaiverUnused, "the "+t.Kind+" does not differ or is ignored"
	default:
		st.Status = compare.WaiverApplied
	}
	return st
}

// expectedSetting is expected for a side of a settings row: text
// compares as the values of the setting do.
func expectedSetting(name, text string, v any, rel, abs float64) bool {
	if s, ok := v.(string); ok && strings.TrimSpace(text) != "" {
		return compare.SameSettingText(name, text, s)
	}
	return expected(text, v, rel, abs)
}

// settingValue is the value of one side of a settings row as expect
// compares it: a number, the text as written, "flag" for a flag, or nil
// when the side does not define the setting.
func settingValue(v *compare.SettingValue, flag bool, name string) any {
	switch {
	case name == "":
		return nil
	case flag:
		return "flag"
	case v == nil:
		return nil
	case v.Num != nil:
		return *v.Num
	}
	return v.Raw
}

// applyRes applies a res waiver: the net rows it names whose total
// resistance is outside tolerance.
func applyRes(r *compare.Result, w *Waiver, same func(a, b string) bool, candidates []int, resBy map[int][]string) compare.WaiverState {
	st := compare.WaiverState{ID: w.ID, Line: w.Line}
	t := w.Target
	found := false
	for _, k := range candidates {
		n := &r.Nets[k]
		if len(t.A) > 0 && !same(n.A, t.A[0]) || len(t.B) > 0 && !same(n.B, t.B[0]) {
			continue
		}
		found = true
		if n.ROutside {
			resBy[k] = append(resBy[k], w.ID)
			st.Rows++
		}
	}
	switch {
	case !found:
		st.Status, st.Message = compare.WaiverStale, "net "+targetText(t)+" not found"
	case st.Rows == 0:
		st.Status, st.Message = compare.WaiverUnused, "the net's total resistance is within tolerance or not compared"
	default:
		st.Status = compare.WaiverApplied
	}
	return st
}

func applyDevice(r *compare.Result, w *Waiver, same func(a, b string) bool, candidates []int, whole map[int][]string, params map[int]map[string][]string) compare.WaiverState {
	st := compare.WaiverState{ID: w.ID, Line: w.Line}
	t := w.Target
	found, stale := false, ""
	for _, k := range candidates {
		row := &r.Devices[k]
		if !deviceMatches(row, t, same) {
			continue
		}
		found = true
		if w.Param == "" {
			if row.Status != diff.Identical {
				whole[k] = append(whole[k], w.ID)
				st.Rows++
			}
			continue
		}
		p := findParam(row, w.Param)
		if w.Expect != nil {
			rel, abs := tolerance(&r.Options, w.Param)
			var a, b any
			if p != nil {
				a, b = p.A, p.B
			}
			if !expected(w.Expect.A, a, rel, abs) || !expected(w.Expect.B, b, rel, abs) {
				stale = fmt.Sprintf("%s changed: now %s → %s (expected %s → %s)", w.Param, show(a), show(b), orDash(w.Expect.A), orDash(w.Expect.B))
				continue
			}
		}
		if (row.Status == diff.Mismatch || row.Status == diff.Conn) && contains(row.Changed, w.Param) {
			if params[k] == nil {
				params[k] = map[string][]string{}
			}
			params[k][w.Param] = append(params[k][w.Param], w.ID)
			st.Rows++
		}
	}
	switch {
	case !found:
		st.Status, st.Message = compare.WaiverStale, "device "+targetText(t)+" not found"
	case stale != "":
		st.Status, st.Message = compare.WaiverStale, stale
	case st.Rows == 0 && w.Param != "":
		st.Status, st.Message = compare.WaiverUnused, w.Param+" does not differ"
	case st.Rows == 0:
		st.Status, st.Message = compare.WaiverUnused, "the device has no difference"
	default:
		st.Status = compare.WaiverApplied
	}
	return st
}

func deviceMatches(row *compare.DeviceRow, t *Target, same func(a, b string) bool) bool {
	if len(t.A) > 0 && (row.A == nil || !same(row.A.Path, t.A[0])) {
		return false
	}
	if len(t.B) > 0 && (row.B == nil || !same(row.B.Path, t.B[0])) {
		return false
	}
	return true
}

func capMatches(c *compare.CapRow, t *Target, same func(a, b string) bool) bool {
	pair := func(s *compare.CapSide, names []string) bool {
		if len(names) == 0 {
			return true
		}
		if s == nil {
			return false
		}
		return same(s.Nets[0], names[0]) && same(s.Nets[1], names[1]) ||
			same(s.Nets[0], names[1]) && same(s.Nets[1], names[0])
	}
	return pair(c.A, t.A) && pair(c.B, t.B)
}

func targetText(t *Target) string {
	var parts []string
	if len(t.A) > 0 {
		parts = append(parts, "A "+strings.Join(t.A, "–"))
	}
	if len(t.B) > 0 {
		parts = append(parts, "B "+strings.Join(t.B, "–"))
	}
	return strings.Join(parts, " / ")
}

func findParam(row *compare.DeviceRow, name string) *diff.Param {
	for i := range row.Params {
		if strings.EqualFold(row.Params[i].Name, name) {
			return &row.Params[i]
		}
	}
	return nil
}

func tolerance(o *compare.Options, param string) (rel, abs float64) {
	rel = o.Tolerance
	if t, ok := o.TolerancePerParam[param]; ok {
		rel = t
	}
	return rel, o.AbsTolerancePerParam[param]
}

// expected reports whether a value is the expected one, within the
// tolerance of the parameter. An empty expectation means "absent".
func expected(text string, v any, rel, abs float64) bool {
	text = strings.TrimSpace(text)
	if text == "" || text == "—" {
		return v == nil
	}
	if v == nil {
		return false
	}
	if x, ok := v.(float64); ok {
		e, ok := units.Parse(text, units.SPICE)
		if !ok {
			return false
		}
		scale := math.Max(math.Abs(x), math.Abs(e))
		return math.Abs(x-e) <= math.Max(math.Max(rel*scale, abs), 1e-9*scale)
	}
	return strings.EqualFold(strings.Join(strings.Fields(fmt.Sprint(v)), ""), strings.Join(strings.Fields(text), ""))
}

// ExpectText writes a parameter value for expect: a number with a SPICE
// suffix, the text as written, or "" when absent.
func ExpectText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		// The short form only when it reads back as the same value: a
		// lock must hold with a zero tolerance.
		if t := units.Format(x); t != "" {
			if y, ok := units.Parse(t, units.SPICE); ok && math.Abs(y-x) <= 1e-12*math.Abs(x) {
				return t
			}
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	}
	return fmt.Sprint(v)
}

func show(v any) string { return orDash(ExpectText(v)) }

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func unique(ids []string) []string {
	sort.Strings(ids)
	out := ids[:0]
	for i, id := range ids {
		if i == 0 || id != ids[i-1] {
			out = append(out, id)
		}
	}
	return out
}

// rowShard is the number of rows per task of the indexes.
const rowShard = 65536

// index finds the rows of device and capacitance targets without
// scanning every row for every waiver. Each shard keeps its own maps,
// built in parallel on first use; a lookup visits every shard.
type index struct {
	fold bool
	pool *parallel.Pool
	r    *compare.Result

	devA, devB []map[string][]int // per shard: path → rows
	capMaps    [2][]map[string][]int
	netMaps    [2][]map[string][]int // per shard: net name → net rows
}

func (ix *index) key(s string) string {
	if ix.fold {
		return strings.ToLower(s)
	}
	return s
}

func (ix *index) pairKey(a, b string) string {
	a, b = ix.key(a), ix.key(b)
	if b < a {
		a, b = b, a
	}
	return a + "\x00" + b
}

// matching returns the rows for which keep is true, in row order,
// evaluated in parallel over fixed shards.
func (ix *index) matching(keep func(int) bool) []int {
	shards := parallel.Shards(len(ix.r.Devices), rowShard)
	parts := make([][]int, len(shards))
	ix.pool.For(len(shards), func(si int) {
		for k := shards[si][0]; k < shards[si][1]; k++ {
			if keep(k) {
				parts[si] = append(parts[si], k)
			}
		}
	})
	var out []int
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// devices returns the candidate rows of a device target: those with its
// A path, else its B path.
func (ix *index) devices(t *Target) []int {
	if ix.devA == nil {
		shards := parallel.Shards(len(ix.r.Devices), rowShard)
		ix.devA, ix.devB = make([]map[string][]int, len(shards)), make([]map[string][]int, len(shards))
		ix.pool.For(len(shards), func(si int) {
			a, b := map[string][]int{}, map[string][]int{}
			for k := shards[si][0]; k < shards[si][1]; k++ {
				d := &ix.r.Devices[k]
				if d.A != nil {
					a[ix.key(d.A.Path)] = append(a[ix.key(d.A.Path)], k)
				}
				if d.B != nil {
					b[ix.key(d.B.Path)] = append(b[ix.key(d.B.Path)], k)
				}
			}
			ix.devA[si], ix.devB[si] = a, b
		})
	}
	maps, name := ix.devA, ""
	if len(t.A) > 0 {
		name = t.A[0]
	} else if len(t.B) > 0 {
		maps, name = ix.devB, t.B[0]
	}
	var out []int
	for _, m := range maps {
		out = append(out, m[ix.key(name)]...)
	}
	return out
}

// nets returns the candidate net rows of a res target: those with its A
// net name, else its B net name.
func (ix *index) nets(t *Target) []int {
	if ix.netMaps[0] == nil {
		shards := parallel.Shards(len(ix.r.Nets), rowShard)
		ix.netMaps = [2][]map[string][]int{make([]map[string][]int, len(shards)), make([]map[string][]int, len(shards))}
		ix.pool.For(len(shards), func(si int) {
			a, b := map[string][]int{}, map[string][]int{}
			for k := shards[si][0]; k < shards[si][1]; k++ {
				n := &ix.r.Nets[k]
				if n.A != "" {
					a[ix.key(n.A)] = append(a[ix.key(n.A)], k)
				}
				if n.B != "" {
					b[ix.key(n.B)] = append(b[ix.key(n.B)], k)
				}
			}
			ix.netMaps[0][si], ix.netMaps[1][si] = a, b
		})
	}
	maps, name := ix.netMaps[0], ""
	if len(t.A) > 0 {
		name = t.A[0]
	} else if len(t.B) > 0 {
		maps, name = ix.netMaps[1], t.B[0]
	}
	var out []int
	for _, m := range maps {
		out = append(out, m[ix.key(name)]...)
	}
	return out
}

// caps returns the candidate capacitance rows of a cap target: those
// with its A net pair, else its B net pair.
func (ix *index) caps(t *Target) []int {
	if ix.capMaps[0] == nil {
		shards := parallel.Shards(len(ix.r.Capacitance), rowShard)
		ix.capMaps = [2][]map[string][]int{make([]map[string][]int, len(shards)), make([]map[string][]int, len(shards))}
		ix.pool.For(len(shards), func(si int) {
			a, b := map[string][]int{}, map[string][]int{}
			for k := shards[si][0]; k < shards[si][1]; k++ {
				c := &ix.r.Capacitance[k]
				if c.A != nil {
					key := ix.pairKey(c.A.Nets[0], c.A.Nets[1])
					a[key] = append(a[key], k)
				}
				if c.B != nil {
					key := ix.pairKey(c.B.Nets[0], c.B.Nets[1])
					b[key] = append(b[key], k)
				}
			}
			ix.capMaps[0][si], ix.capMaps[1][si] = a, b
		})
	}
	maps, names := ix.capMaps[0], t.A
	if len(t.A) < 2 {
		maps, names = ix.capMaps[1], t.B
	}
	if len(names) < 2 {
		return nil
	}
	var out []int
	for _, m := range maps {
		out = append(out, m[ix.pairKey(names[0], names[1])]...)
	}
	return out
}
