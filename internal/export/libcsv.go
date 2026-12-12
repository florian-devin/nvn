package export

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/library"
)

// Library CSV tables (specs/reports/exports.md#library-mode).

// LibraryViews are the CSV tables of a library comparison.
var LibraryViews = map[string]string{
	"sections":     "sections.csv",
	"models":       "models.csv",
	"model-params": "model-params.csv",
}

// WriteSections writes sections.csv: one row per section pair.
func WriteSections(w io.Writer, r *compare.Result) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"section_a", "section_b", "status", "params_changed", "models_a", "models_b", "differences"}); err != nil {
		return err
	}
	for i := range r.Library.Rows {
		row := &r.Library.Rows[i]
		if row.Kind != library.KindSection {
			continue
		}
		c := row.Counts
		if err := cw.Write([]string{row.SectionA, row.SectionB, row.Status, strconv.Itoa(c.ParamsChanged),
			strconv.Itoa(c.ModelsA), strconv.Itoa(c.ModelsB), strconv.Itoa(c.Differences)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteModels writes models.csv: the item rows (parameters, models and
// families) kept by keep (nil = all), in row order.
func WriteModels(w io.Writer, r *compare.Result, keep func(int) bool) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"section_a", "section_b", "kind", "name_a", "name_b", "family", "range_a", "range_b", "ordinal",
		"status", "underlying_status", "type_a", "type_b", "structural", "changed", "delta_max", "summary", "waived",
		"source_a", "source_b"}); err != nil {
		return err
	}
	for i := range r.Library.Rows {
		row := &r.Library.Rows[i]
		if row.Kind == library.KindSection || keep != nil && !keep(i) {
			continue
		}
		ord := ""
		if row.Ordinal > 0 {
			ord = strconv.Itoa(row.Ordinal)
		}
		if err := cw.Write([]string{row.SectionA, row.SectionB, row.Kind, row.NameA, row.NameB, row.Family, row.RangeA, row.RangeB, ord,
			row.Status, row.UnderlyingStatus, row.TypeA, row.TypeB, boolText(row.Structural), strings.Join(row.Changed, ";"),
			num(row.DeltaMax), row.Summary, boolText(row.Waived), row.SourceA, row.SourceB}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteModelParams writes model-params.csv: one row per parameter that
// differs, or whose expression changed, in the item rows kept by keep.
func WriteModelParams(w io.Writer, r *compare.Result, keep func(int) bool) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"section_a", "section_b", "kind", "name_a", "name_b", "param", "expr_a", "value_a", "expr_b", "value_b",
		"delta", "equal", "expr_changed", "ignored"}); err != nil {
		return err
	}
	for i := range r.Library.Rows {
		row := &r.Library.Rows[i]
		if row.Kind == library.KindSection || keep != nil && !keep(i) {
			continue
		}
		for _, p := range row.Params {
			if p.Equal && !p.ExprChanged {
				continue
			}
			delta := ""
			if p.Delta != nil {
				delta = num(*p.Delta)
			}
			if err := cw.Write([]string{row.SectionA, row.SectionB, row.Kind, row.NameA, row.NameB, p.Name, p.ExprA, value(p.A),
				p.ExprB, value(p.B), delta, boolText(p.Equal), boolText(p.ExprChanged), boolText(p.Ignored)}); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}
