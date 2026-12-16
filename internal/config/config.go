// Package config reads the TOML configuration files of nvn — the user
// config, user presets and project options files — and computes the
// effective options with the layer that set each of them
// (specs/config/presets-and-config.md, REQ-CFG-001, REQ-CFG-002).
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/resources"
	"github.com/florian-devin/nvn/internal/toml"
)

// Layer names where an option value comes from, in increasing priority.
type Layer string

// Layers (REQ-CFG-001).
const (
	LayerDefault Layer = "default"
	LayerConfig  Layer = "config"
	LayerPreset  Layer = "preset"
	LayerOptions Layer = "options"
	LayerFlags   Layer = "flags"
	LayerUI      Layer = "ui"
)

// Origin is where an option value was set.
type Origin struct {
	Layer Layer  `json:"layer"`
	Name  string `json:"name,omitempty"` // preset name
	File  string `json:"file,omitempty"`
	Line  int    `json:"line,omitempty"`
}

func (o Origin) String() string {
	var s string
	switch o.Layer {
	case LayerDefault:
		return "built-in default"
	case LayerConfig:
		s = "user config"
	case LayerPreset:
		s = fmt.Sprintf("preset %q", o.Name)
	case LayerOptions:
		s = "options file"
	case LayerFlags:
		return "command line"
	case LayerUI:
		return "changed in the UI"
	}
	if o.File != "" {
		s += " " + o.File
		if o.Line > 0 {
			s += ":" + strconv.Itoa(o.Line)
		}
	}
	return s
}

// Setting assigns one option in its text form (the value of
// --set KEY=VALUE). Netlist reading options have keys netlist.KEY,
// netlist.a.KEY or netlist.b.KEY.
type Setting struct {
	Key, Value string
	// List holds the items of a list option written as a TOML array
	// (Value joins them with commas, which items may contain).
	List   []string
	Origin Origin
}

// SavedFilter is a named query of a view (specs/filtering/overview.md).
type SavedFilter struct {
	View   string `json:"view"`
	Name   string `json:"name"`
	Query  string `json:"query"`
	Origin Origin `json:"-"`
}

// Kind is the kind of a configuration file.
type Kind int

// File kinds.
const (
	KindConfig  Kind = iota // ~/.config/nvn/config.toml
	KindPreset              // ~/.config/nvn/presets/<name>.toml
	KindOptions             // ./nvn.toml or --options FILE
)

// File is a decoded configuration file.
type File struct {
	Path string
	Kind Kind

	// General settings (config file only); nil or "" when unset.
	Jobs          *int
	MemoryLimit   string
	DefaultPreset string
	IdleTimeout   *time.Duration
	PageSize      int
	// Window is the embedded window mode: "auto", "always" or "never"
	// (REQ-CLI-011); WindowTimeout its start-up timeout.
	Window        string
	WindowTimeout *time.Duration
	// HiddenFilters are the built-in saved filters the user deleted
	// (hidden_builtin_filters, "view/name").
	HiddenFilters []string

	// Preset files: name (default: the file stem), description and base
	// preset (default: the default built-in preset).
	Name, Description, Base string

	// Preset chooses a preset (options files only).
	Preset string

	// Settings are the comparison and netlist options, in file order.
	Settings     []Setting
	SavedFilters []SavedFilter

	// Warnings are the unknown keys, as "file:line: message".
	Warnings []string
}

// Error is an invalid value or syntax error in a file.
type Error struct {
	File string
	Line int
	Msg  string
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
	}
	return fmt.Sprintf("%s: %s", e.File, e.Msg)
}

// Load reads and decodes a file.
func Load(path string, kind Kind) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, &Error{File: path, Msg: "cannot read: " + err.Error()}
	}
	return Decode(path, data, kind)
}

// Decode decodes the content of a file; path is used in messages.
func Decode(path string, data []byte, kind Kind) (*File, error) {
	root, err := toml.Parse(data)
	if err != nil {
		var te *toml.Error
		if errors.As(err, &te) {
			return nil, &Error{File: path, Line: te.Line, Msg: te.Msg}
		}
		return nil, &Error{File: path, Msg: err.Error()}
	}
	d := &decoder{f: &File{Path: path, Kind: kind}}
	if err := d.file(root); err != nil {
		return nil, err
	}
	return d.f, nil
}

type decoder struct {
	f *File
}

func (d *decoder) errorf(line int, format string, a ...any) error {
	return &Error{File: d.f.Path, Line: line, Msg: fmt.Sprintf(format, a...)}
}

func (d *decoder) warnf(line int, format string, a ...any) {
	d.f.Warnings = append(d.f.Warnings, (&Error{File: d.f.Path, Line: line, Msg: fmt.Sprintf(format, a...)}).Error())
}

func (d *decoder) layer() Layer {
	switch d.f.Kind {
	case KindConfig:
		return LayerConfig
	case KindPreset:
		return LayerPreset
	}
	return LayerOptions
}

// compareKeys are the comparison option keys.
var compareKeys = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range compare.Keys() {
		m[k] = true
	}
	return m
}()

var netlistKeys = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range parse.SetKeys() {
		m[k] = true
	}
	return m
}()

func (d *decoder) file(root *toml.Tbl) error {
	v := root.Get("version")
	switch {
	case v == nil:
		return d.errorf(1, "missing version = 1")
	case v.Kind != toml.Integer:
		return d.errorf(v.Line, "version: expected an integer, got a %s", v.Kind)
	case v.Int != 1:
		return d.errorf(v.Line, "version %d is not supported by this nvn (expected 1)", v.Int)
	}
	for _, k := range root.Keys {
		v, line := root.Values[k], root.KeyLines[k]
		var err error
		switch {
		case k == "version":
		case k == "options":
			err = d.options(v, line)
		case k == "netlist":
			err = d.netlist(v, line)
		case d.f.Kind == KindConfig && k == "saved_filter":
			err = d.savedFilters(v, line)
		case d.f.Kind == KindConfig && isGeneral(k):
			err = d.general(k, v, line)
		case d.f.Kind == KindPreset && (k == "name" || k == "description" || k == "base"):
			var s string
			if s, err = d.str(k, v, line); err == nil {
				switch k {
				case "name":
					d.f.Name = s
				case "description":
					d.f.Description = s
				default:
					d.f.Base = s
				}
			}
		case d.f.Kind == KindOptions && k == "preset":
			d.f.Preset, err = d.str(k, v, line)
		case compareKeys[k]:
			d.warnf(line, "unknown key %s (comparison options go under [options])", k)
		default:
			d.warnf(line, "unknown key %s", k)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *decoder) str(k string, v *toml.Value, line int) (string, error) {
	if v.Kind != toml.String {
		return "", d.errorf(line, "%s: expected a string, got a %s", k, v.Kind)
	}
	return v.Str, nil
}

func isGeneral(k string) bool {
	switch k {
	case "jobs", "memory_limit", "default_preset", "idle_timeout", "page_size", "hidden_builtin_filters",
		"window", "window_timeout":
		return true
	}
	return false
}

func (d *decoder) general(k string, v *toml.Value, line int) error {
	switch k {
	case "jobs":
		if v.Kind != toml.Integer || v.Int < 0 {
			return d.errorf(line, "jobs: expected a non-negative integer (0 = all allocated cores)")
		}
		n := int(v.Int)
		d.f.Jobs = &n
	case "memory_limit":
		s, err := d.str(k, v, line)
		if err != nil {
			return err
		}
		if s != "auto" {
			if _, err := resources.ParseSize(s); err != nil {
				return d.errorf(line, "memory_limit: expected a size such as 120G or auto")
			}
		}
		d.f.MemoryLimit = s
	case "default_preset":
		s, err := d.str(k, v, line)
		if err != nil {
			return err
		}
		d.f.DefaultPreset = s
	case "idle_timeout":
		s, err := d.str(k, v, line)
		var t time.Duration
		if err == nil {
			t, err = time.ParseDuration(s)
		}
		if err != nil || t < 0 {
			return d.errorf(line, "idle_timeout: expected a duration such as \"15m\" (\"0\" disables)")
		}
		d.f.IdleTimeout = &t
	case "window":
		s, err := d.str(k, v, line)
		if err != nil || (s != "auto" && s != "always" && s != "never") {
			return d.errorf(line, "window: expected \"auto\", \"always\" or \"never\"")
		}
		d.f.Window = s
	case "window_timeout":
		s, err := d.str(k, v, line)
		var t time.Duration
		if err == nil {
			t, err = time.ParseDuration(s)
		}
		if err != nil || t <= 0 {
			return d.errorf(line, "window_timeout: expected a positive duration such as \"15s\"")
		}
		d.f.WindowTimeout = &t
	case "hidden_builtin_filters":
		if v.Kind != toml.Array {
			return d.errorf(line, "hidden_builtin_filters: expected a list of \"view/name\" strings")
		}
		for _, e := range v.Array {
			if e.Kind != toml.String {
				return d.errorf(line, "hidden_builtin_filters: expected a list of \"view/name\" strings")
			}
			d.f.HiddenFilters = append(d.f.HiddenFilters, e.Str)
		}
	case "page_size":
		if v.Kind != toml.Integer || v.Int < 1 || v.Int > 10000 {
			return d.errorf(line, "page_size: expected an integer between 1 and 10000")
		}
		d.f.PageSize = int(v.Int)
	}
	return nil
}

func (d *decoder) table(k string, v *toml.Value, line int) (*toml.Tbl, error) {
	if v.Kind != toml.Table {
		return nil, d.errorf(line, "%s: expected a table, got a %s", k, v.Kind)
	}
	return v.Table, nil
}

func (d *decoder) options(v *toml.Value, line int) error {
	t, err := d.table("options", v, line)
	if err != nil {
		return err
	}
	for _, k := range t.Keys {
		v, line := t.Values[k], t.KeyLines[k]
		if !compareKeys[k] {
			if netlistKeys[k] {
				d.warnf(line, "unknown key options.%s (netlist options go under [netlist])", k)
			} else {
				d.warnf(line, "unknown key options.%s", k)
			}
			continue
		}
		if err := d.setting("options."+k, k, v, line, func(val string) error {
			o := compare.Defaults()
			if err := o.Set(k, val); err != nil {
				return errors.New(strings.TrimPrefix(err.Error(), k+": "))
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (d *decoder) netlist(v *toml.Value, line int) error {
	t, err := d.table("netlist", v, line)
	if err != nil {
		return err
	}
	for _, k := range t.Keys {
		v, line := t.Values[k], t.KeyLines[k]
		if (k == "a" || k == "b") && v.Kind == toml.Table {
			for _, sk := range v.Table.Keys {
				if err := d.netlistKey("netlist."+k+".", sk, v.Table.Values[sk], v.Table.KeyLines[sk]); err != nil {
					return err
				}
			}
			continue
		}
		if err := d.netlistKey("netlist.", k, v, line); err != nil {
			return err
		}
	}
	return nil
}

func (d *decoder) netlistKey(prefix, k string, v *toml.Value, line int) error {
	if !netlistKeys[k] {
		d.warnf(line, "unknown key %s%s", prefix, k)
		return nil
	}
	list := stringList(v)
	if !parse.IsListKey(k) {
		list = nil
	}
	err := d.setting(prefix+k, k, v, line, func(val string) error {
		if k == "top" {
			if strings.TrimSpace(val) == "" {
				return fmt.Errorf("expected a cell name")
			}
			return nil
		}
		o := parse.DefaultOptions()
		if list != nil {
			if err := o.SetList(k, list); err != nil {
				return err
			}
			return o.Validate()
		}
		return o.Set(k, val)
	})
	if err == nil && list != nil {
		d.f.Settings[len(d.f.Settings)-1].List = list
	}
	return err
}

// setting converts a value to its text form, checks it and records it.
func (d *decoder) setting(full, k string, v *toml.Value, line int, check func(string) error) error {
	val, err := Text(k, v)
	if err == nil {
		err = check(val)
	}
	if err != nil {
		return d.errorf(line, "%s: %v", full, err)
	}
	// Comparison options are stored under their own key, netlist options
	// with their netlist. prefix.
	key := strings.TrimPrefix(full, "options.")
	d.f.Settings = append(d.f.Settings, Setting{Key: key, Value: val, Origin: Origin{Layer: d.layer(), File: d.f.Path, Line: line}})
	return nil
}

func (d *decoder) savedFilters(v *toml.Value, line int) error {
	if v.Kind != toml.Array {
		return d.errorf(line, "saved_filter: expected [[saved_filter]] tables")
	}
	for _, e := range v.Array {
		if e.Kind != toml.Table {
			return d.errorf(e.Line, "saved_filter: expected a table")
		}
		sf := SavedFilter{Origin: Origin{Layer: LayerConfig, File: d.f.Path, Line: e.Line}}
		for _, k := range e.Table.Keys {
			v, line := e.Table.Values[k], e.Table.KeyLines[k]
			switch k {
			case "view", "name", "query":
				s, err := d.str("saved_filter."+k, v, line)
				if err != nil {
					return err
				}
				switch k {
				case "view":
					sf.View = s
				case "name":
					sf.Name = s
				default:
					sf.Query = s
				}
			default:
				d.warnf(line, "unknown key saved_filter.%s", k)
			}
		}
		if sf.Name == "" || sf.Query == "" {
			return d.errorf(e.Line, "saved_filter: name and query are required")
		}
		if sf.View == "" {
			sf.View = "devices"
		}
		d.f.SavedFilters = append(d.f.SavedFilters, sf)
	}
	return nil
}

// Text converts a TOML value to the text form of --set KEY=VALUE:
// scalars as written, arrays joined with commas (";" for exclude, whose
// queries contain commas), tables as NAME=VALUE pairs (KIND.NAME=VALUE
// for nested tables), arrays of pairs as A=B, and arrays of
// {model, params} tables as MODEL=P|P (MODEL=P:V|P:V when params is a
// table).
func Text(key string, v *toml.Value) (string, error) {
	switch v.Kind {
	case toml.String, toml.Datetime:
		return v.Str, nil
	case toml.Integer:
		return strconv.FormatInt(v.Int, 10), nil
	case toml.Float:
		return strconv.FormatFloat(v.Float, 'g', -1, 64), nil
	case toml.Bool:
		return strconv.FormatBool(v.Bool), nil
	case toml.Table:
		var parts []string
		if err := flatten("", v.Table, &parts); err != nil {
			return "", err
		}
		return strings.Join(parts, ","), nil
	}
	sep := ","
	if key == "exclude" {
		sep = ";"
	}
	var parts []string
	for _, e := range v.Array {
		switch e.Kind {
		case toml.Array:
			if len(e.Array) != 2 || !scalar(e.Array[0]) || !scalar(e.Array[1]) {
				return "", fmt.Errorf("expected pairs such as [\"A\", \"B\"]")
			}
			a, _ := Text(key, e.Array[0])
			b, _ := Text(key, e.Array[1])
			parts = append(parts, a+"="+b)
		case toml.Table:
			m, p := e.Table.Get("model"), e.Table.Get("params")
			if m == nil || p == nil || m.Kind != toml.String || p.Kind != toml.Array && p.Kind != toml.Table {
				return "", fmt.Errorf("expected tables such as { model = \"nch*\", params = [\"sa\"] }")
			}
			var ps []string
			if p.Kind == toml.Table {
				// model_param_defaults: { model = "nch*", params = { vth0 = 0.4 } }
				for _, k := range p.Table.Keys {
					x := p.Table.Values[k]
					if !scalar(x) {
						return "", fmt.Errorf("expected values such as params = { vth0 = 0.4 }")
					}
					s, _ := Text(key, x)
					ps = append(ps, k+":"+s)
				}
			}
			for _, x := range p.Array {
				s, _ := Text(key, x)
				ps = append(ps, s)
			}
			parts = append(parts, m.Str+"="+strings.Join(ps, "|"))
		default:
			s, _ := Text(key, e)
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, sep), nil
}

// stringList returns the items of an array of strings, else nil.
func stringList(v *toml.Value) []string {
	if v.Kind != toml.Array {
		return nil
	}
	out := []string{}
	for _, e := range v.Array {
		if e.Kind != toml.String {
			return nil
		}
		out = append(out, e.Str)
	}
	return out
}

func scalar(v *toml.Value) bool { return v.Kind != toml.Array && v.Kind != toml.Table }

func flatten(prefix string, t *toml.Tbl, out *[]string) error {
	for _, k := range t.Keys {
		v := t.Values[k]
		switch v.Kind {
		case toml.Table:
			if err := flatten(prefix+k+".", v.Table, out); err != nil {
				return err
			}
		case toml.Array:
			return fmt.Errorf("unexpected array in table at %s%s", prefix, k)
		default:
			s, _ := Text(k, v)
			*out = append(*out, prefix+k+"="+s)
		}
	}
	return nil
}

// Dir returns the user config directory ($XDG_CONFIG_HOME/nvn, else
// ~/.config/nvn), or "" when neither is known.
func Dir(getenv func(string) string) string {
	if d := getenv("XDG_CONFIG_HOME"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "nvn")
	}
	if h := getenv("HOME"); h != "" {
		return filepath.Join(h, ".config", "nvn")
	}
	return ""
}
