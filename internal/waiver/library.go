package waiver

import (
	"fmt"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/units"
)

// ApplyLibrary applies the waivers of f to a library result
// (specs/comparison/waivers.md#library-targets): a target names a row by
// kind, section (every section when left out) and key; param and expect
// work as for devices on model rows, and expect alone on param rows.
// Library results are small (class S or M), so every waiver scans the
// rows.
func ApplyLibrary(r *compare.Result, f *File) {
	r.WaiversFile = f.Path
	r.Waivers = make([]compare.WaiverState, 0, len(f.Waivers))
	fold, known := r.Library.Fold()
	if !known {
		fold = r.Options.NameCase != "sensitive"
	}
	same := func(a, b string) bool {
		if fold {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	rows := r.Library.Rows
	whole := map[int][]string{}
	params := map[int]map[string][]string{}
	for i := range f.Waivers {
		w := &f.Waivers[i]
		st := compare.WaiverState{ID: w.ID, Line: w.Line}
		switch {
		case w.Query != "":
			st.Status, st.Message = compare.WaiverInvalid, "queries on library rows are not supported yet"
		case w.Target.IsSettings():
			st.Status, st.Message = compare.WaiverInvalid, w.Target.Kind+" targets with a or b apply to netlist comparisons only"
		case !IsLibraryKind(w.Target.Kind):
			st.Status, st.Message = compare.WaiverInvalid, w.Target.Kind+" targets do not apply to a library comparison"
		default:
			st = applyLibraryTarget(r, w, same, whole, params)
		}
		r.Waivers = append(r.Waivers, st)
	}
	for k := range rows {
		row := &rows[k]
		by := append([]string{}, whole[k]...)
		covered := len(whole[k]) > 0
		if ps := params[k]; len(ps) > 0 {
			all := row.Status == diff.Mismatch && len(row.Changed) > 0
			for _, c := range row.Changed {
				if len(ps[strings.ToLower(c)]) == 0 {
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
	r.Recount()
}

func applyLibraryTarget(r *compare.Result, w *Waiver, same func(a, b string) bool, whole map[int][]string, params map[int]map[string][]string) compare.WaiverState {
	st := compare.WaiverState{ID: w.ID, Line: w.Line}
	t := w.Target
	bounds, err := rangeBounds(t.Range)
	if err != nil {
		st.Status, st.Message = compare.WaiverInvalid, err.Error()
		return st
	}
	name := t.Name
	if t.Kind == library.KindSection && name == "" {
		name = t.Section
	}
	// Validity is decided over every matching row first: a waiver whose
	// expect fails on one of them is stale and waives none (REQ-CMP-070).
	key := strings.ToLower(w.Param)
	type hit struct {
		k     int
		whole bool
	}
	var hits []hit
	found, stale := false, ""
	for k := range r.Library.Rows {
		row := &r.Library.Rows[k]
		if row.Kind != t.Kind || !libraryMatches(row, t, name, bounds, same) {
			continue
		}
		found = true
		param := w.Param
		var p *library.Param
		switch {
		case t.Kind == library.KindParam && len(row.Params) > 0:
			p = &row.Params[0]
			if w.Expect != nil {
				param = p.Name
			}
		case param != "":
			for i := range row.Params {
				if strings.EqualFold(row.Params[i].Name, param) {
					p = &row.Params[i]
				}
			}
		}
		if w.Expect != nil {
			rel, abs := tolerance(&r.Options, param)
			var a, b any
			if p != nil {
				a, b = p.A, p.B
			}
			if !expected(w.Expect.A, a, rel, abs) || !expected(w.Expect.B, b, rel, abs) {
				if stale == "" {
					stale = fmt.Sprintf("%s changed: now %s → %s (expected %s → %s)", param, show(a), show(b), orDash(w.Expect.A), orDash(w.Expect.B))
				}
				continue
			}
		}
		switch {
		case w.Param == "" && row.Status != diff.Identical:
			hits = append(hits, hit{k, true})
		case w.Param != "" && row.Status == diff.Mismatch && contains(row.Changed, w.Param):
			hits = append(hits, hit{k, false})
		}
	}
	if found && stale == "" {
		for _, h := range hits {
			if h.whole {
				whole[h.k] = append(whole[h.k], w.ID)
			} else {
				if params[h.k] == nil {
					params[h.k] = map[string][]string{}
				}
				params[h.k][key] = append(params[h.k][key], w.ID)
			}
			st.Rows++
		}
	}
	switch {
	case !found:
		st.Status, st.Message = compare.WaiverStale, libraryTargetText(t)+" not found"
	case stale != "":
		st.Status, st.Message = compare.WaiverStale, stale
	case st.Rows == 0 && w.Param != "":
		st.Status, st.Message = compare.WaiverUnused, w.Param+" does not differ"
	case st.Rows == 0:
		st.Status, st.Message = compare.WaiverUnused, "the "+t.Kind+" has no difference"
	default:
		st.Status = compare.WaiverApplied
	}
	return st
}

// rangeBounds evaluates the bounds of a range target.
func rangeBounds(rs [][2]string) (map[string]float64, error) {
	if len(rs) == 0 {
		return nil, nil
	}
	out := map[string]float64{}
	for _, b := range rs {
		v, ok := units.Parse(strings.TrimSpace(b[1]), units.SPICE)
		if !ok {
			return nil, fmt.Errorf("range.%s: %q is not a value", b[0], b[1])
		}
		out[b[0]] = v
	}
	return out, nil
}

// libraryMatches reports whether a row is the target: same section (any
// when the target names none) and key. A bin is named by its family and
// range, with the bin-pairing rule of REQ-CMP-085: a bound that one of
// them leaves out is its default (0, or unbounded).
func libraryMatches(row *library.Row, t *Target, name string, bounds map[string]float64, same func(a, b string) bool) bool {
	if t.Section != "" && t.Kind != library.KindSection && !same(row.SectionA, t.Section) && !same(row.SectionB, t.Section) {
		return false
	}
	switch t.Kind {
	case library.KindSection:
		return same(row.SectionA, name) || same(row.SectionB, name)
	case library.KindModel:
		if bounds == nil {
			return row.Family == "" && same(row.Name, name)
		}
		if row.Family == "" || !same(row.Family, name) {
			return false
		}
		ord := max(t.Ordinal, 1)
		return row.Ordinal == ord && row.MatchesRange(bounds)
	case library.KindEncrypted:
		// Library paths are file paths: they match as written.
		return row.Name == name && row.Ordinal == max(t.Ordinal, 1)
	case library.KindAHDL:
		return row.Name == name
	}
	return same(row.Name, name)
}

func libraryTargetText(t *Target) string {
	s := t.Kind + " " + t.Name
	if t.Kind == library.KindSection && t.Name == "" {
		s = t.Kind + " " + t.Section
	}
	if len(t.Range) > 0 {
		var parts []string
		for _, b := range t.Range {
			parts = append(parts, b[0]+"="+b[1])
		}
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	if t.Ordinal > 1 {
		s += fmt.Sprintf(" #%d", t.Ordinal)
	}
	if t.Section != "" && t.Kind != library.KindSection {
		s += " in section " + t.Section
	}
	return s
}
