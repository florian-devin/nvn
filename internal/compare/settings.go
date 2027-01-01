package compare

import (
	"path"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
)

// Setting kinds of settings rows.
const (
	SettingOption = "option"
	SettingParam  = "param"
)

// SettingRow is the comparison of one simulator option or global
// parameter (specs/comparison/options-and-parameters.md#settings-row).
type SettingRow struct {
	ID    int    `json:"id"`
	Kind  string `json:"kind"`
	NameA string `json:"name_a"`
	NameB string `json:"name_b"`
	// ValueA and ValueB are the effective values; nil for a flag or on
	// the side that does not define the setting.
	ValueA *SettingValue `json:"value_a,omitempty"`
	ValueB *SettingValue `json:"value_b,omitempty"`
	FlagA  bool          `json:"flag_a,omitempty"`
	FlagB  bool          `json:"flag_b,omitempty"`
	// Delta is (b − a) / |a| when both values are numeric.
	Delta            *float64   `json:"delta,omitempty"`
	Status           string     `json:"status"`
	UnderlyingStatus string     `json:"underlying_status"`
	Waived           bool       `json:"waived,omitempty"`
	WaivedBy         []string   `json:"waived_by,omitempty"`
	Ignored          bool       `json:"ignored,omitempty"`
	LocA             string     `json:"loc_a,omitempty"`
	LocB             string     `json:"loc_b,omitempty"`
	OriginA          string     `json:"origin_a,omitempty"`
	OriginB          string     `json:"origin_b,omitempty"`
	OverriddenA      int        `json:"overridden_a,omitempty"`
	OverriddenB      int        `json:"overridden_b,omitempty"`
	DialectA         ir.Dialect `json:"dialect_a,omitempty"`
	DialectB         ir.Dialect `json:"dialect_b,omitempty"`
	StatementA       string     `json:"statement_a,omitempty"`
	StatementB       string     `json:"statement_b,omitempty"`
	// Library is set when the effective definition of a global parameter
	// is in a model library file on a side.
	Library bool `json:"library,omitempty"`
}

// SettingValue is an effective value: the text as written and its
// number when known (the raw and num members of an IR value).
type SettingValue struct {
	Raw string   `json:"raw"`
	Num *float64 `json:"num,omitempty"`
}

func settingValue(v ir.Value) *SettingValue {
	out := &SettingValue{Raw: v.Raw}
	if v.IsNum {
		n := v.Num
		out.Num = &n
	}
	return out
}

// Differs reports whether the row counts as a difference for the exit
// code: not identical, not waived and not ignored (REQ-CMP-102).
func (s *SettingRow) Differs() bool {
	return !s.Ignored && s.Status != diff.Identical && s.Status != diff.Waived
}

// SettingsSummary counts settings rows (summary member settings).
type SettingsSummary struct {
	// Compared is set when settings were compared; otherwise Reason says
	// why not.
	Compared bool   `json:"compared"`
	Reason   string `json:"reason,omitempty"`
	// Rows counts every row, ignored ones included; the status counts
	// leave ignored rows out.
	Rows      int `json:"rows"`
	Identical int `json:"identical"`
	Mismatch  int `json:"mismatch"`
	AOnly     int `json:"a_only"`
	BOnly     int `json:"b_only"`
	Waived    int `json:"waived"`
	Ignored   int `json:"ignored"`
	// Differences counts the rows that fail --fail-on any, Options and
	// Params split them by kind.
	Differences int `json:"differences"`
	Options     int `json:"options"`
	Params      int `json:"params"`
}

// settingDef is the effective definition of one setting of a side.
type settingDef struct {
	kind, key, name   string
	value             ir.Value
	flag              bool
	dialect           ir.Dialect
	statement, origin string
	loc               ir.Loc
	overridden        int
	library           bool
}

// sideSettings are the settings of one side, kept from the netlist so
// that classification does not need it.
type sideSettings struct {
	options, params []settingDef
	spef            bool
}

func gatherSettings(nl *ir.Netlist) sideSettings {
	var s sideSettings
	if nl == nil {
		return s
	}
	for i := range nl.Files {
		if nl.Files[i].IsEntry() && nl.Files[i].Dialect == ir.SPEF {
			s.spef = true
		}
	}
	for _, o := range nl.OptionSettings() {
		d := o.Def
		s.options = append(s.options, settingDef{kind: SettingOption, key: o.Key, name: d.Name, value: d.Value, flag: d.Flag,
			dialect: d.Dialect, statement: d.Statement, origin: d.Origin, loc: d.Loc, overridden: len(o.Overridden)})
	}
	for _, p := range nl.ParamSettings() {
		d := p.Def
		var dialect ir.Dialect
		if d.Loc.Valid() && int(d.Loc.File) < len(nl.Files) {
			dialect = nl.Files[d.Loc.File].Dialect
		}
		s.params = append(s.params, settingDef{kind: SettingParam, key: p.Key, name: d.Name, value: d.Default,
			dialect: dialect, origin: d.Origin, loc: d.Loc, overridden: len(p.Overridden), library: d.Library})
	}
	return s
}

// globMatch reports whether a lower-case key matches one of the globs,
// compared without case.
func globMatch(globs []string, key string) bool {
	for _, g := range globs {
		if ok, _ := path.Match(strings.ToLower(g), key); ok {
			return true
		}
	}
	return false
}

// settings builds the settings rows and their summary
// (REQ-CMP-100…103). It runs on one worker: rows follow the statements,
// not the devices.
func (c *Compare) settings(r *Result) {
	sum := &SettingsSummary{}
	r.Summary.Settings = sum
	r.Settings = []SettingRow{}
	o := &c.Options
	switch {
	case !o.CompareSettings:
		sum.Reason = "compare_settings = false"
		return
	case c.sides[0].spef || c.sides[1].spef:
		sum.Reason = "a side is read from a SPEF file, which has no settings"
		return
	}
	sum.Compared = true
	// option_map: A name → B name, applied to options only.
	omap := map[string]string{}
	keys := make([]string, 0, len(o.OptionMap))
	for k := range o.OptionMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		omap[ir.SettingKey(k)] = ir.SettingKey(o.OptionMap[k])
	}
	do := o.diffOptions()
	c.pairSettings(r, c.sides[0].options, c.sides[1].options, omap, o.IgnoreOptions, do)
	a, b := c.sides[0].params, c.sides[1].params
	if !o.CompareLibraryParams {
		a, b = libraryFilter(a, b), libraryFilter(b, a)
	}
	c.pairSettings(r, a, b, nil, o.IgnoreGlobalParams, do)
	for i := range r.Settings {
		r.Settings[i].ID = i
	}
	r.recountSettings()
}

// libraryFilter keeps the netlist settings of one side, and its library
// parameters whose name is a netlist setting on the other side.
func libraryFilter(side, other []settingDef) []settingDef {
	net := map[string]bool{}
	for i := range other {
		if !other[i].library {
			net[other[i].key] = true
		}
	}
	var out []settingDef
	for _, d := range side {
		if !d.library || net[d.key] {
			out = append(out, d)
		}
	}
	return out
}

func (c *Compare) pairSettings(r *Result, a, b []settingDef, omap map[string]string, ignore []string, do *diff.Options) {
	// Both lists are sorted by key: the definitions of a cumulative
	// option follow each other, in reading order.
	byB := map[string][]int{}
	for i := range b {
		byB[b[i].key] = append(byB[b[i].key], i)
	}
	used := make([]bool, len(b))
	add := func(pa, pb *settingDef) {
		row := c.settingRow(pa, pb, do)
		row.Ignored = pa != nil && globMatch(ignore, pa.key) || pb != nil && globMatch(ignore, pb.key)
		r.Settings = append(r.Settings, row)
	}
	for i := 0; i < len(a); {
		n := i + 1
		for n < len(a) && a[n].key == a[i].key {
			n++
		}
		k := a[i].key
		if m, ok := omap[k]; ok {
			k = m
		}
		var bs []settingDef
		for _, j := range byB[k] {
			if !used[j] {
				used[j] = true
				bs = append(bs, b[j])
			}
		}
		if ir.CumulativeOption(a[i].key) || ir.CumulativeOption(k) {
			for _, p := range alignCommands(a[i:n], bs) {
				add(p[0], p[1])
			}
		} else {
			var pb *settingDef
			if len(bs) > 0 {
				pb = &bs[0]
			}
			add(&a[i], pb)
		}
		i = n
	}
	for j := range b {
		if !used[j] {
			add(nil, &b[j])
		}
	}
}

func (c *Compare) settingRow(a, b *settingDef, do *diff.Options) SettingRow {
	var row SettingRow
	side := func(d *settingDef, name *string, val **SettingValue, flag *bool, loc, origin *string, over *int, dialect *ir.Dialect, stmt *string) {
		row.Kind = d.kind
		*name, *flag, *origin, *over, *dialect, *stmt = d.name, d.flag, d.origin, d.overridden, d.dialect, d.statement
		if !d.flag {
			*val = settingValue(d.value)
		}
		if d.loc.Valid() {
			*loc = locString(nil, d.loc)
		}
		row.Library = row.Library || d.library
	}
	if a != nil {
		side(a, &row.NameA, &row.ValueA, &row.FlagA, &row.LocA, &row.OriginA, &row.OverriddenA, &row.DialectA, &row.StatementA)
	}
	if b != nil {
		side(b, &row.NameB, &row.ValueB, &row.FlagB, &row.LocB, &row.OriginB, &row.OverriddenB, &row.DialectB, &row.StatementB)
	}
	switch {
	case b == nil:
		row.Status = diff.AOnly
	case a == nil:
		row.Status = diff.BOnly
	default:
		equal, delta := compareSetting(a, b, do)
		row.Delta = delta
		row.Status = diff.Mismatch
		if equal {
			row.Status = diff.Identical
		}
	}
	row.UnderlyingStatus = row.Status
	return row
}

// one is the value of a flag: a flag and name=1 are equal.
var one = ir.Value{Raw: "1", Num: 1, IsNum: true}

// compareSetting compares two effective values (REQ-CMP-101).
func compareSetting(a, b *settingDef, do *diff.Options) (bool, *float64) {
	va, vb := a.value, b.value
	if a.flag && b.flag {
		return true, nil
	}
	if a.flag {
		va = one
	}
	if b.flag {
		vb = one
	}
	p := diff.Param{Name: a.key}
	// A delta from a zero value is absolute (Param.New): left out, as it
	// is not a relative difference.
	delta := func() *float64 {
		if p.New {
			return nil
		}
		return p.Delta
	}
	if a.kind == SettingParam {
		do.CompareValues(&p, va, vb, true, true)
		return p.Equal, delta()
	}
	// Options are not evaluated: literal numbers compare as numbers,
	// anything else as text.
	if va.IsNum && vb.IsNum && va.Expr == nil && vb.Expr == nil {
		do.CompareValues(&p, va, vb, true, true)
		return p.Equal, delta()
	}
	fold := a.dialect.SpiceFamily() || b.dialect.SpiceFamily()
	if ir.CumulativeOption(a.key) || ir.CumulativeOption(b.key) {
		return commandText(va.Raw, fold) == commandText(vb.Raw, fold), nil
	}
	return settingText(va.Raw, fold) == settingText(vb.Raw, fold), nil
}

// settingText normalizes a text value: no white space, no surrounding
// quotes or braces, and lower case when fold is set.
func settingText(s string, fold bool) string {
	return foldText(strings.Join(strings.Fields(unquote(s)), ""), fold)
}

// commandText normalizes a command held by a cumulative option as
// settingText, but keeps its words apart: "0 0.25" is not "00.25".
func commandText(s string, fold bool) string {
	return foldText(strings.Join(strings.Fields(unquote(s)), " "), fold)
}

// SameSettingText reports whether two text values of the setting named
// name are equal without case, compared as REQ-CMP-101 and, for a
// cumulative option, REQ-CMP-104 (waiver expect values).
func SameSettingText(name, a, b string) bool {
	if ir.CumulativeOption(ir.SettingKey(name)) {
		return commandText(a, true) == commandText(b, true)
	}
	return settingText(a, true) == settingText(b, true)
}

func foldText(s string, fold bool) string {
	if fold {
		return strings.ToLower(s)
	}
	return s
}

// unquote removes the surrounding quotes or braces of a text value.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' && s[len(s)-1] == '\'' || s[0] == '"' && s[len(s)-1] == '"' || s[0] == '{' && s[len(s)-1] == '}') {
		s = s[1 : len(s)-1]
	}
	return s
}

// recountSettings recomputes the settings summary from the rows.
func (r *Result) recountSettings() {
	s := r.Summary.Settings
	if s == nil || !s.Compared {
		return
	}
	*s = SettingsSummary{Compared: true, Rows: len(r.Settings)}
	for i := range r.Settings {
		row := &r.Settings[i]
		if row.Ignored {
			s.Ignored++
			continue
		}
		switch row.Status {
		case diff.Identical:
			s.Identical++
		case diff.Mismatch:
			s.Mismatch++
		case diff.AOnly:
			s.AOnly++
		case diff.BOnly:
			s.BOnly++
		case diff.Waived:
			s.Waived++
		}
		if row.Differs() {
			s.Differences++
			if row.Kind == SettingOption {
				s.Options++
			} else {
				s.Params++
			}
		}
	}
}

// SettingsDiffer reports whether settings rows fail --fail-on any.
func (r *Result) SettingsDiffer() bool {
	return r.Summary.Settings != nil && r.Summary.Settings.Differences > 0
}
