package config

import "strings"

// BuiltinFilters are the saved filters shipped with nvn
// (specs/filtering/overview.md#saved-filters); they can be hidden.
var BuiltinFilters = []SavedFilter{
	{View: "devices", Name: "Size changes > 5 %", Query: "status:mismatch delta>5%"},
	{View: "devices", Name: "Missing transistors", Query: "status:a-only type:mos"},
	{View: "devices", Name: "Extra devices in B", Query: "status:b-only"},
	{View: "devices", Name: "W-only changes", Query: "changed:w -changed:l,nf,m"},
	{View: "devices", Name: "Gate on word lines", Query: "pin.g:WL*"},
}

// FilterKey is the key of a saved filter in hidden_builtin_filters.
func FilterKey(view, name string) string { return view + "/" + name }

// Filters returns the saved filters of a config: the built-in ones that
// are not hidden and not replaced by a user filter of the same name,
// then the user filters. builtin reports which ones are built in.
func Filters(c *File) (out []SavedFilter, builtin []bool) {
	hidden := map[string]bool{}
	user := map[string]bool{}
	var own []SavedFilter
	if c != nil {
		for _, h := range c.HiddenFilters {
			hidden[strings.ToLower(h)] = true
		}
		own = c.SavedFilters
		for _, f := range own {
			user[strings.ToLower(FilterKey(f.View, f.Name))] = true
		}
	}
	for _, f := range BuiltinFilters {
		k := strings.ToLower(FilterKey(f.View, f.Name))
		if !hidden[k] && !user[k] {
			out, builtin = append(out, f), append(builtin, true)
		}
	}
	for _, f := range own {
		out, builtin = append(out, f), append(builtin, false)
	}
	return out, builtin
}

// IsBuiltinFilter reports whether a view and name are a built-in filter.
func IsBuiltinFilter(view, name string) bool {
	for _, f := range BuiltinFilters {
		if f.View == view && strings.EqualFold(f.Name, name) {
			return true
		}
	}
	return false
}
