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
// cap_tolerance and res_tolerance are left out while they follow
// tolerance (they have no text form then).
func FormatOptions(o compare.Options) map[string]string {
	data, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		panic(err)
	}
	out := map[string]string{}
	for _, k := range compare.Keys() {
		v, ok := m[k]
		if !ok || k == "cap_tolerance" && o.CapTolerance < 0 || k == "res_tolerance" && o.ResTolerance < 0 {
			continue
		}
		out[k] = tomlValue(v)
	}
	return out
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
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = toml.Key(k) + " = " + tomlValue(x[k])
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	return fmt.Sprint(v)
}
