package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
)

// validate checks a JSON value against the subset of JSON Schema that
// JSONSchema writes: $ref, type, const, enum, properties, required,
// additionalProperties, items, minItems/maxItems and anyOf.
func validate(root, s map[string]any, v any, path string) error {
	if ref, ok := s["$ref"].(string); ok {
		name := ref[len("#/$defs/"):]
		def, ok := root["$defs"].(map[string]any)[name].(map[string]any)
		if !ok {
			return fmt.Errorf("%s: unknown $ref %s", path, ref)
		}
		return validate(root, def, v, path)
	}
	if alts, ok := s["anyOf"].([]any); ok {
		for _, alt := range alts {
			if validate(root, alt.(map[string]any), v, path) == nil {
				return nil
			}
		}
		return fmt.Errorf("%s: matches no alternative", path)
	}
	if c, ok := s["const"]; ok && c != v {
		return fmt.Errorf("%s: %v is not %v", path, v, c)
	}
	if e, ok := s["enum"].([]any); ok {
		found := false
		for _, x := range e {
			found = found || x == v
		}
		if !found {
			return fmt.Errorf("%s: %v not in %v", path, v, e)
		}
	}
	if t, ok := s["type"]; ok {
		var types []string
		switch x := t.(type) {
		case string:
			types = []string{x}
		case []any:
			for _, y := range x {
				types = append(types, y.(string))
			}
		}
		ok := false
		for _, ty := range types {
			switch val := v.(type) {
			case nil:
				ok = ok || ty == "null"
			case bool:
				ok = ok || ty == "boolean"
			case string:
				ok = ok || ty == "string"
			case float64:
				ok = ok || ty == "number" || ty == "integer" && val == float64(int64(val))
			case []any:
				ok = ok || ty == "array"
			case map[string]any:
				ok = ok || ty == "object"
			}
		}
		if !ok {
			return fmt.Errorf("%s: %T is not %v", path, v, types)
		}
	}
	switch val := v.(type) {
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		for _, r := range asList(s["required"]) {
			if _, ok := val[r]; !ok {
				return fmt.Errorf("%s: missing %s", path, r)
			}
		}
		for k, x := range val {
			if p, ok := props[k]; ok {
				if err := validate(root, p.(map[string]any), x, path+"."+k); err != nil {
					return err
				}
				continue
			}
			switch ap := s["additionalProperties"].(type) {
			case bool:
				if !ap {
					return fmt.Errorf("%s: unexpected property %s", path, k)
				}
			case map[string]any:
				if err := validate(root, ap, x, path+"."+k); err != nil {
					return err
				}
			}
		}
	case []any:
		if n, ok := s["minItems"].(float64); ok && float64(len(val)) < n {
			return fmt.Errorf("%s: fewer than %v items", path, n)
		}
		if n, ok := s["maxItems"].(float64); ok && float64(len(val)) > n {
			return fmt.Errorf("%s: more than %v items", path, n)
		}
		if items, ok := s["items"].(map[string]any); ok {
			for i, x := range val {
				if err := validate(root, items, x, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func asList(v any) []string {
	var out []string
	if l, ok := v.([]any); ok {
		for _, x := range l {
			out = append(out, x.(string))
		}
	}
	return out
}

func loadSchema(t *testing.T) map[string]any {
	t.Helper()
	var s map[string]any
	if err := json.Unmarshal(JSONSchema(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The shipped schema is the generated one.
func TestSchemaFileUpToDate(t *testing.T) {
	cur, err := os.ReadFile(filepath.Join("..", "..", SchemaFile))
	if err != nil || !bytes.Equal(cur, JSONSchema()) {
		t.Fatalf("%s is out of date: run go run ./tools/genschema", SchemaFile)
	}
}

// Every golden result and a result with waivers and run information
// follow the schema.
func TestResultsFollowTheSchema(t *testing.T) {
	s := loadSchema(t)
	files, _ := filepath.Glob("../../testdata/compare/*/expected.json")
	if len(files) == 0 {
		t.Fatal("no golden results")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		if err := validate(s, s, v, "$"); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		// The reduced documents of --json-detail follow it too (REQ-CLI-024).
		var res compare.Result
		if err := json.Unmarshal(data, &res); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, d := range []string{compare.DetailDifferences, compare.DetailSummary} {
			red, _ := json.Marshal(res.Reduce(d, nil, 1))
			var rv any
			_ = json.Unmarshal(red, &rv)
			if err := validate(s, s, rv, "$"); err != nil {
				t.Errorf("%s at detail %s: %v", f, d, err)
			}
		}
	}
	r := sampleResult()
	r.Run.Date = "2026-11-30T09:00:00Z"
	r.Run.Resources = nil
	data, _ := json.Marshal(r)
	var v any
	_ = json.Unmarshal(data, &v)
	// The sample lacks fields of a real result: check its parts.
	obj := v.(map[string]any)
	for _, k := range []string{"run", "waivers", "devices"} {
		sub := s["properties"].(map[string]any)[k].(map[string]any)
		if err := validate(s, sub, obj[k], "$."+k); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	// A wrong document is refused.
	obj["schema"] = "nvn.result/2"
	if validate(s, s, obj, "$") == nil {
		t.Error("a document of another schema validates")
	}
}
