package export

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/elab"
)

// CSV tables (specs/reports/exports.md#csv): RFC 4180, UTF-8, a header
// row, "." as decimal separator and numbers in SI units without suffix.
// Lists are separated by ";".

// Views are the CSV tables, by view name, with their file names.
var Views = map[string]string{
	"devices":     "devices.csv",
	"capacitance": "capacitance.csv",
	"nets":        "nets.csv",
	"subcircuits": "subcircuits.csv",
	"settings":    "settings.csv",
}

func num(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func value(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		return num(x)
	}
	return fmt.Sprint(v)
}

// sourceText resolves "file:line:col" (file indexes the side's inputs) to
// "path:line".
func sourceText(r *compare.Result, side string, locs []string) string {
	files := r.Inputs[side].Files
	var out []string
	for _, l := range locs {
		parts := strings.SplitN(l, ":", 3)
		if len(parts) < 2 {
			continue
		}
		i, err := strconv.Atoi(parts[0])
		if err != nil || i < 0 || i >= len(files) {
			continue
		}
		out = append(out, files[i].Path+":"+parts[1])
	}
	return strings.Join(out, ";")
}

// netsText writes the nets of a device side as role=net in the canonical
// role order.
func netsText(s *compare.DeviceSide) string {
	if s == nil {
		return ""
	}
	roles := elab.Roles(s.Kind, len(s.Nets), nil)
	seen := map[string]bool{}
	var parts []string
	for _, r := range roles {
		if n, ok := s.Nets[r]; ok && !seen[r] {
			seen[r] = true
			parts = append(parts, r+"="+n)
		}
	}
	var rest []string
	for r := range s.Nets {
		if !seen[r] {
			rest = append(rest, r)
		}
	}
	sort.Strings(rest)
	for _, r := range rest {
		parts = append(parts, r+"="+s.Nets[r])
	}
	return strings.Join(parts, ";")
}

// groupText writes an interchangeable group, empty for none.
func groupText(g int32) string {
	if g == 0 {
		return ""
	}
	return strconv.Itoa(int(g))
}

// WriteDevices writes devices.csv: the rows kept by keep (nil = all), in
// row order, with <param>_a and <param>_b columns for params.
func WriteDevices(w io.Writer, r *compare.Result, keep func(int) bool, params []string) error {
	cw := csv.NewWriter(w)
	head := []string{"status", "underlying_status", "kind", "model_a", "model_b", "path_a", "path_b", "nets_a", "nets_b",
		"changed", "delta_max", "summary", "waived", "method", "merged_a", "merged_b", "source_a", "source_b",
		"model_changed", "modelcard", "group"}
	for _, p := range params {
		head = append(head, p+"_a", p+"_b")
	}
	if err := cw.Write(head); err != nil {
		return err
	}
	rec := make([]string, len(head))
	for i := range r.Devices {
		if keep != nil && !keep(i) {
			continue
		}
		d := &r.Devices[i]
		side := func(s *compare.DeviceSide, f func(*compare.DeviceSide) string) string {
			if s == nil {
				return ""
			}
			return f(s)
		}
		merged := func(s *compare.DeviceSide) string { return strconv.Itoa(max(s.Merged, 1)) }
		rec = rec[:0]
		rec = append(rec, d.Status, d.UnderlyingStatus, string(d.Kind),
			side(d.A, func(s *compare.DeviceSide) string { return s.Model }),
			side(d.B, func(s *compare.DeviceSide) string { return s.Model }),
			side(d.A, func(s *compare.DeviceSide) string { return s.Path }),
			side(d.B, func(s *compare.DeviceSide) string { return s.Path }),
			netsText(d.A), netsText(d.B), strings.Join(d.Changed, ";"), num(d.DeltaMax), d.Summary,
			boolText(d.Waived), string(d.Method), side(d.A, merged), side(d.B, merged),
			side(d.A, func(s *compare.DeviceSide) string { return sourceText(r, "a", s.Source) }),
			side(d.B, func(s *compare.DeviceSide) string { return sourceText(r, "b", s.Source) }),
			boolText(d.ModelChanged), strings.Join(d.ModelCard, ";"), groupText(d.Group))
		for _, p := range params {
			a, b := "", ""
			for _, x := range d.Params {
				if strings.EqualFold(x.Name, p) {
					a, b = value(x.A), value(x.B)
				}
			}
			rec = append(rec, a, b)
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteCapacitance writes capacitance.csv.
func WriteCapacitance(w io.Writer, r *compare.Result, keep func(int) bool) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"net_a1", "net_a2", "net_b1", "net_b2", "c_a", "c_b", "count_a", "count_b", "delta", "outside", "unmatched", "waived", "factor"}); err != nil {
		return err
	}
	for i := range r.Capacitance {
		if keep != nil && !keep(i) {
			continue
		}
		c := &r.Capacitance[i]
		var a1, a2, b1, b2, na, nb string
		if c.A != nil {
			a1, a2, na = c.A.Nets[0], c.A.Nets[1], strconv.FormatInt(c.A.Count, 10)
		}
		if c.B != nil {
			b1, b2, nb = c.B.Nets[0], c.B.Nets[1], strconv.FormatInt(c.B.Count, 10)
		}
		if err := cw.Write([]string{a1, a2, b1, b2, num(c.CA), num(c.CB), na, nb, num(c.Delta),
			boolText(c.Outside), boolText(c.Unmatched), boolText(c.Waived), c.Factor}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteNets writes nets.csv.
func WriteNets(w io.Writer, r *compare.Result, keep func(int) bool) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"net_a", "net_b", "method", "port", "global", "ground", "pins_a", "pins_b", "ctotal_a", "ctotal_b", "aliases_a",
		"rtotal_a", "rtotal_b", "rcount_a", "rcount_b", "r_outside", "r_waived", "group"}); err != nil {
		return err
	}
	for i := range r.Nets {
		if keep != nil && !keep(i) {
			continue
		}
		n := &r.Nets[i]
		if err := cw.Write([]string{n.A, n.B, string(n.Method), boolText(n.Port), boolText(n.Global), boolText(n.Ground),
			strconv.Itoa(n.PinsA), strconv.Itoa(n.PinsB), num(n.CTotalA), num(n.CTotalB), strings.Join(n.Aliases, ";"),
			num(n.RTotalA), num(n.RTotalB), strconv.FormatInt(n.RCountA, 10), strconv.FormatInt(n.RCountB, 10), boolText(n.ROutside), boolText(n.RWaived), groupText(n.Group)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteSubcircuits writes subcircuits.csv: the cell pairs in
// per-subcircuit mode, else the instance paths of side A.
func WriteSubcircuits(w io.Writer, r *compare.Result) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"cell_a", "cell_b", "path", "status", "devices_a", "devices_b", "differences"}); err != nil {
		return err
	}
	if r.Cells != nil {
		for _, c := range r.Cells {
			if err := cw.Write([]string{c.CellA, c.CellB, "", c.Status, strconv.Itoa(c.DevicesA), strconv.Itoa(c.DevicesB), strconv.Itoa(c.Differences)}); err != nil {
				return err
			}
		}
	} else {
		for _, s := range r.Subcircuits {
			status := "identical"
			if s.Differences > 0 {
				status = "differs"
			}
			if err := cw.Write([]string{s.Cell, "", s.Path, status, strconv.Itoa(s.DevicesA), strconv.Itoa(s.DevicesB), strconv.Itoa(s.Differences)}); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteSettings writes settings.csv: the settings rows
// (specs/reports/exports.md#settings).
func WriteSettings(w io.Writer, r *compare.Result) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"kind", "name_a", "name_b", "status", "underlying_status", "value_a", "value_b", "flag_a", "flag_b",
		"delta", "ignored", "waived", "source_a", "source_b", "overridden_a", "overridden_b"}); err != nil {
		return err
	}
	val := func(v *compare.SettingValue) string {
		switch {
		case v == nil:
			return ""
		case v.Num != nil:
			return num(*v.Num)
		}
		return v.Raw
	}
	src := func(side, loc, origin string) string {
		switch {
		case origin == "define":
			return "-D"
		case origin == "config":
			return "--set"
		case loc == "":
			return ""
		}
		return sourceText(r, side, []string{loc})
	}
	for i := range r.Settings {
		s := &r.Settings[i]
		delta := ""
		if s.Delta != nil {
			delta = num(*s.Delta)
		}
		if err := cw.Write([]string{s.Kind, s.NameA, s.NameB, s.Status, s.UnderlyingStatus, val(s.ValueA), val(s.ValueB),
			boolText(s.FlagA), boolText(s.FlagB), delta, boolText(s.Ignored), boolText(s.Waived),
			src("a", s.LocA, s.OriginA), src("b", s.LocB, s.OriginB), strconv.Itoa(s.OverriddenA), strconv.Itoa(s.OverriddenB)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteCSVDir writes the five CSV files into dir (created if needed);
// for a library comparison sections.csv, models.csv and
// model-params.csv. keep filters the device rows, or the library rows
// (nil = all).
func WriteCSVDir(dir string, r *compare.Result, keep func(int) bool, params []string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	write := func(name string, f func(io.Writer) error) error {
		path := filepath.Join(dir, name)
		out, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := f(out); err != nil {
			out.Close()
			return fmt.Errorf("%s: %w", path, err)
		}
		return out.Close()
	}
	type table struct {
		name string
		f    func(io.Writer) error
	}
	if r.Library != nil {
		for _, x := range []table{
			{"sections.csv", func(w io.Writer) error { return WriteSections(w, r) }},
			{"models.csv", func(w io.Writer) error { return WriteModels(w, r, keep) }},
			{"model-params.csv", func(w io.Writer) error { return WriteModelParams(w, r, keep) }},
		} {
			if err := write(x.name, x.f); err != nil {
				return err
			}
		}
		return nil
	}
	for _, x := range []table{
		{"devices.csv", func(w io.Writer) error { return WriteDevices(w, r, keep, params) }},
		{"capacitance.csv", func(w io.Writer) error { return WriteCapacitance(w, r, nil) }},
		{"nets.csv", func(w io.Writer) error { return WriteNets(w, r, nil) }},
		{"subcircuits.csv", func(w io.Writer) error { return WriteSubcircuits(w, r) }},
		{"settings.csv", func(w io.Writer) error { return WriteSettings(w, r) }},
	} {
		if err := write(x.name, x.f); err != nil {
			return err
		}
	}
	return nil
}
