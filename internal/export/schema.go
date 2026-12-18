package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
)

// SchemaFile is where the JSON Schema of the result is shipped
// (specs/reports/exports.md#json).
const SchemaFile = "docs/schema/nvn.result-1.json"

// JSONSchema returns the JSON Schema (draft 2020-12) of the result
// document, derived from the Go types so that it cannot drift from what
// nvn writes: struct fields with their JSON names, required unless
// omitempty or omitzero; slices and pointers may be null.
func JSONSchema() []byte {
	g := &schemaGen{defs: map[string]any{}}
	root := g.object(reflect.TypeOf(compare.Result{}))
	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	root["$id"] = "nvn.result-1.json"
	root["title"] = "nvn comparison result (" + compare.Schema + ")"
	root["description"] = "Written by nvn compare --json and the JSON export of the UI (specs/reports/exports.md)."
	props := root["properties"].(map[string]any)
	props["schema"] = map[string]any{"const": compare.Schema}
	root["$defs"] = g.defs
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(root); err != nil {
		panic(err)
	}
	return b.Bytes()
}

type schemaGen struct {
	defs map[string]any
}

// special are the types with their own JSON encoding.
var special = map[reflect.Type]map[string]any{
	reflect.TypeOf(ir.Side(0)): {"type": "string", "enum": []string{"", "A", "B"}, "description": "A, B, or empty for both sides"},
	reflect.TypeOf(ir.Loc{}):   {"type": "string", "description": "file:line:col (file indexes the side's input files), or -"},
	reflect.TypeOf(ir.Value{}): {"type": "object", "required": []string{"raw"}, "additionalProperties": false, "properties": map[string]any{
		"raw": map[string]any{"type": "string"}, "num": map[string]any{"type": "number"},
		"expr": map[string]any{"type": "string"}, "str": map[string]any{"type": "string"}}},
	reflect.TypeOf(ir.CapSum{}): {"type": "object", "required": []string{"f", "units_1e-24"}, "additionalProperties": false, "properties": map[string]any{
		"f": map[string]any{"type": "number"}, "units_1e-24": map[string]any{"type": "string", "description": "exact sum as an integer number of 1e-24 F"}}},
}

func defName(t reflect.Type) string {
	pkg := t.PkgPath()
	pkg = pkg[strings.LastIndexByte(pkg, '/')+1:]
	return pkg + "." + t.Name()
}

func (g *schemaGen) of(t reflect.Type) map[string]any {
	if s, ok := special[t]; ok {
		return s
	}
	switch t.Kind() {
	case reflect.Pointer:
		return nullable(g.of(t.Elem()))
	case reflect.Slice, reflect.Array:
		items := g.of(t.Elem())
		s := map[string]any{"type": "array", "items": items}
		if t.Kind() == reflect.Array {
			s["minItems"], s["maxItems"] = t.Len(), t.Len()
			return s
		}
		return nullable(s)
	case reflect.Map:
		return nullable(map[string]any{"type": "object", "additionalProperties": g.of(t.Elem())})
	case reflect.Struct:
		name := defName(t)
		if _, ok := g.defs[name]; !ok {
			g.defs[name] = nil // reserve against recursion
			g.defs[name] = g.object(t)
		}
		return map[string]any{"$ref": "#/$defs/" + name}
	case reflect.Interface:
		return map[string]any{}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	}
	panic(fmt.Sprintf("JSONSchema: unsupported type %v", t))
}

func nullable(s map[string]any) map[string]any {
	if t, ok := s["type"].(string); ok {
		c := map[string]any{}
		for k, v := range s {
			c[k] = v
		}
		c["type"] = []string{t, "null"}
		return c
	}
	return map[string]any{"anyOf": []any{s, map[string]any{"type": "null"}}}
}

// object describes a struct: its JSON fields, embedded structs inlined.
func (g *schemaGen) object(t reflect.Type) map[string]any {
	props := map[string]any{}
	var required []string
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
				walk(f.Type)
				continue
			}
			if name == "" {
				name = f.Name
			}
			props[name] = g.of(f.Type)
			if !strings.Contains(opts, "omitempty") && !strings.Contains(opts, "omitzero") {
				required = append(required, name)
			}
		}
	}
	walk(t)
	sort.Strings(required)
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}
