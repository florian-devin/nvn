package waiver

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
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
func Apply(r *compare.Result, f *File, match Matcher) {
	if f == nil {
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
			for k := range r.Devices {
				if r.Devices[k].Status != diff.Identical && pred(k) {
					whole[k] = append(whole[k], w.ID)
					st.Rows++
				}
			}
			st.Status = compare.WaiverApplied
			if st.Rows == 0 {
				st.Status, st.Message = compare.WaiverUnused, "the query matches no difference"
			}
		case w.Target.Kind == KindDevice:
			st = applyDevice(r, w, same, whole, params)
		case w.Target.Kind == KindCap:
			found := false
			for k := range r.Capacitance {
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
	r.Recount()
}

func applyDevice(r *compare.Result, w *Waiver, same func(a, b string) bool, whole map[int][]string, params map[int]map[string][]string) compare.WaiverState {
	st := compare.WaiverState{ID: w.ID, Line: w.Line}
	t := w.Target
	found, stale := false, ""
	for k := range r.Devices {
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
