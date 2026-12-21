package config

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/toml"
)

// FormatOptions returns every comparison option as a TOML value, by key.
func FormatOptions(o compare.Options) map[string]string {
	out := map[string]string{}
	for k, v := range optionValues(o) {
		out[k] = tomlValue(v)
	}
	return out
}

// TextOptions returns every comparison option in the --set text form
// (see Text), by key. Tolerances are written as percentages.
func TextOptions(o compare.Options) map[string]string {
	out := map[string]string{}
	for k, v := range optionValues(o) {
		out[k] = textValue(k, v)
	}
	return out
}

// optionValues returns the JSON-decoded value of every comparison option;
// cap_tolerance and res_tolerance are "same" while they follow tolerance.
func optionValues(o compare.Options) map[string]any {
	data, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		panic(err)
	}
	out := map[string]any{}
	for _, k := range compare.Keys() {
		out[k] = m[k]
	}
	if o.CapTolerance < 0 {
		out["cap_tolerance"] = compare.SameTolerance
	}
	if o.ResTolerance < 0 {
		out["res_tolerance"] = compare.SameTolerance
	}
	return out
}

// textValue writes a JSON-decoded option value in the --set text form.
func textValue(key string, v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		switch key {
		case "tolerance", "cap_tolerance", "res_tolerance", "tolerance_per_param":
			return strconv.FormatFloat(x*100, 'g', 12, 64) + "%"
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			switch e := e.(type) {
			case []any: // a pair
				parts[i] = textValue(key, e[0]) + "=" + textValue(key, e[1])
			case map[string]any: // {model, params}
				var ps []string
				switch p := e["params"].(type) {
				case []any:
					for _, n := range p {
						ps = append(ps, textValue(key, n))
					}
				case map[string]any:
					for _, n := range sortedKeys(p) {
						ps = append(ps, n+":"+textValue(key, p[n]))
					}
				}
				parts[i] = textValue(key, e["model"]) + "=" + strings.Join(ps, "|")
			default:
				parts[i] = textValue(key, e)
			}
		}
		if key == "exclude" {
			return strings.Join(parts, ";")
		}
		return strings.Join(parts, ",")
	case map[string]any:
		var parts []string
		for _, k := range sortedKeys(x) {
			if kind, ok := x[k].(map[string]any); ok {
				for _, n := range sortedKeys(kind) {
					parts = append(parts, k+"."+n+"="+textValue(key, kind[n]))
				}
				continue
			}
			parts = append(parts, k+"="+textValue(key, x[k]))
		}
		return strings.Join(parts, ",")
	}
	return fmt.Sprint(v)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// tomlValue writes a JSON-decoded value as TOML.
func tomlValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "[]"
	case string:
		return toml.Quote(x)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = tomlValue(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := sortedKeys(x)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = toml.Key(k) + " = " + tomlValue(x[k])
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	return fmt.Sprint(v)
}
