package ir

import (
	"sort"
	"strings"
)

// OptionSetting is an option of a side: its effective definition (the
// last one in reading order) and the earlier, overridden ones
// (REQ-PAR-062, specs/comparison/options-and-parameters.md).
type OptionSetting struct {
	Key        string
	Def        OptionDef
	Overridden []OptionDef
}

// ParamSetting is a global parameter of a side: its effective definition
// (the last file definition, or a -D override) and the overridden ones.
type ParamSetting struct {
	Key        string
	Def        ParamDef
	Overridden []ParamDef
}

// SettingKey is the identity of a setting name: names are compared
// without case in every dialect (REQ-PAR-062).
func SettingKey(name string) string { return strings.ToLower(name) }

// cumulativeOptions are the options, by setting key, whose definitions
// add up in the simulator: each .option xa_cmd="…" passes one more
// command to XA (REQ-PAR-063).
var cumulativeOptions = map[string]bool{"xa_cmd": true}

// CumulativeOption reports whether every definition of the option with
// this setting key is in effect, rather than the last one only.
func CumulativeOption(key string) bool { return cumulativeOptions[key] }

// OptionSettings groups the option definitions by name, sorted by key.
// Each definition of a cumulative option is a setting of its own; they
// keep their reading order.
func (nl *Netlist) OptionSettings() []OptionSetting {
	idx := map[string]int{}
	var out []OptionSetting
	for _, d := range nl.OptionDefs {
		k := SettingKey(d.Name)
		i, ok := idx[k]
		if !ok || CumulativeOption(k) {
			idx[k] = len(out)
			out = append(out, OptionSetting{Key: k, Def: d})
			continue
		}
		s := &out[i]
		s.Overridden = append(s.Overridden, s.Def)
		s.Def = d
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// ParamSettings groups the top-level parameter definitions and the -D
// overrides by name, sorted by key; a -D override is the effective
// definition of its name.
func (nl *Netlist) ParamSettings() []ParamSetting {
	idx := map[string]int{}
	var out []ParamSetting
	add := func(d ParamDef) {
		k := SettingKey(d.Name)
		i, ok := idx[k]
		if !ok {
			idx[k] = len(out)
			out = append(out, ParamSetting{Key: k, Def: d})
			return
		}
		s := &out[i]
		s.Overridden = append(s.Overridden, s.Def)
		s.Def = d
	}
	for _, d := range nl.Params {
		add(d)
	}
	for _, d := range nl.Defines {
		add(d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// SameSettingValue reports whether two values of a setting are the same
// as written: equal numbers, or equal text without case, white space and
// surrounding quotes.
func SameSettingValue(a, b Value) bool {
	if a.IsNum && b.IsNum && a.Expr == nil && b.Expr == nil {
		return a.Num == b.Num
	}
	return normSettingText(a.Raw) == normSettingText(b.Raw)
}

func normSettingText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' && s[len(s)-1] == '\'' || s[0] == '"' && s[len(s)-1] == '"' || s[0] == '{' && s[len(s)-1] == '}') {
		s = s[1 : len(s)-1]
	}
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

// OverriddenDiags raises PAR-I-OVERRIDDEN once per option or global
// parameter that the files define more than once with different values,
// at the effective definition with the overridden ones as related
// locations (REQ-PAR-062). Definitions that do not come from a file (-D,
// --set netlist.scale) and parameters defined only in model library files
// are left out.
func (nl *Netlist) OverriddenDiags(ds *Diags) {
	for _, s := range nl.OptionSettings() {
		defs := append(append([]OptionDef(nil), s.Overridden...), s.Def)
		var locs []Loc
		var vals []Value
		var flags []bool
		for _, d := range defs {
			if d.Origin != "" || !d.Loc.Valid() {
				continue
			}
			locs, vals, flags = append(locs, d.Loc), append(vals, d.Value), append(flags, d.Flag)
		}
		differ := false
		for i := 1; i < len(vals); i++ {
			if flags[i] != flags[0] || !flags[i] && !SameSettingValue(vals[i], vals[0]) {
				differ = true
			}
		}
		if differ {
			last := locs[len(locs)-1]
			d := ds.Addf("PAR-I-OVERRIDDEN", &last, "option %s is defined %d times with different values; the last one (%s) is used",
				s.Def.Name, len(locs), settingText(vals[len(vals)-1], flags[len(flags)-1]))
			if d != nil {
				d.Related = append(d.Related, locs[:len(locs)-1]...)
			}
		}
	}
	for _, s := range nl.ParamSettings() {
		defs := append(append([]ParamDef(nil), s.Overridden...), s.Def)
		var locs []Loc
		var vals []Value
		lib := true
		for _, d := range defs {
			if d.Origin != "" || !d.Loc.Valid() {
				continue
			}
			lib = lib && d.Library
			locs, vals = append(locs, d.Loc), append(vals, d.Default)
		}
		if lib {
			continue
		}
		differ := false
		for i := 1; i < len(vals); i++ {
			if !SameSettingValue(vals[i], vals[0]) {
				differ = true
			}
		}
		if differ {
			last := locs[len(locs)-1]
			d := ds.Addf("PAR-I-OVERRIDDEN", &last, "parameter %s is defined %d times with different values; the last one (%s) is used",
				s.Def.Name, len(locs), vals[len(vals)-1].Raw)
			if d != nil {
				d.Related = append(d.Related, locs[:len(locs)-1]...)
			}
		}
	}
}

func settingText(v Value, flag bool) string {
	if flag {
		return "flag"
	}
	return v.Raw
}
