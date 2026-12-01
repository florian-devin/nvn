package config

import (
	"fmt"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
)

// Inputs are the layers to combine.
type Inputs struct {
	Config  *File    // user config, nil when none
	Presets *Presets // user presets
	// Preset is the preset chosen on the command line ("" = the project
	// options file's preset, else default_preset, else the default
	// built-in preset).
	Preset  string
	Options *File // project options file, nil when none
	// Flags are the --set options of the command line.
	Flags []Setting
	// LastPreset is the preset of the last comparison (state file): the
	// starting preset when no layer chooses one. It is skipped when it
	// no longer exists.
	LastPreset string
}

// Effective are the combined layers.
type Effective struct {
	Preset *Chain
	// Before are the settings applied before the built-in preset (the
	// user config) and After those applied after it (user presets,
	// options file, flags), each in order.
	Before, After []Setting
}

// Resolve chooses the preset and orders the settings of every layer
// (REQ-CFG-001).
func Resolve(in Inputs) (*Effective, error) {
	name := in.Preset
	if name == "" && in.Options != nil && in.Options.Preset != "" {
		name = in.Options.Preset
	}
	if name == "" && in.Config != nil && in.Config.DefaultPreset != "" {
		name = in.Config.DefaultPreset
	}
	if name == "" && in.LastPreset != "" {
		if _, err := in.Presets.Resolve(in.LastPreset); err == nil {
			name = in.LastPreset
		}
	}
	if name == "" {
		name = compare.DefaultPreset
	}
	chain, err := in.Presets.Resolve(name)
	if err != nil {
		return nil, err
	}
	e := &Effective{Preset: chain}
	if in.Config != nil {
		e.Before = append(e.Before, in.Config.Settings...)
	}
	for _, f := range chain.Files {
		for _, s := range f.Settings {
			s.Origin.Name = f.Name
			e.After = append(e.After, s)
		}
	}
	if in.Options != nil {
		e.After = append(e.After, in.Options.Settings...)
	}
	e.After = append(e.After, in.Flags...)
	return e, nil
}

// Settings returns every setting in the order of application.
func (e *Effective) Settings() []Setting {
	return append(append([]Setting{}, e.Before...), e.After...)
}

// Netlist returns the netlist settings (netlist.KEY, netlist.a.KEY,
// netlist.b.KEY) in the order of application.
func (e *Effective) Netlist() []Setting {
	var out []Setting
	for _, s := range e.Settings() {
		if strings.HasPrefix(s.Key, "netlist.") {
			out = append(out, s)
		}
	}
	return out
}

// Apply computes the comparison options: built-in defaults, user config,
// built-in preset, user presets, options file and flags. It returns the
// origin of every option that differs from a built-in default or was
// set by a layer.
func (e *Effective) Apply() (compare.Options, map[string]Origin, error) {
	co := compare.Defaults()
	origins := map[string]Origin{}
	set := func(ss []Setting) error {
		for _, s := range ss {
			if strings.HasPrefix(s.Key, "netlist.") {
				continue
			}
			if err := co.Set(s.Key, s.Value); err != nil {
				return withOrigin(s, err)
			}
			origins[s.Key] = s.Origin
		}
		return nil
	}
	if err := set(e.Before); err != nil {
		return co, nil, err
	}
	if err := co.ApplyPreset(e.Preset.Builtin); err != nil {
		return co, nil, err
	}
	for _, k := range builtinKeys {
		origins[k] = Origin{Layer: LayerPreset, Name: e.Preset.Builtin}
	}
	if err := set(e.After); err != nil {
		return co, nil, err
	}
	co.Preset = e.Preset.Name
	return co, origins, nil
}

func withOrigin(s Setting, err error) error {
	if s.Origin.File != "" {
		return &Error{File: s.Origin.File, Line: s.Origin.Line, Msg: err.Error()}
	}
	return fmt.Errorf("%v", err)
}

// TopCells returns the top cells set by netlist.top, netlist.a.top and
// netlist.b.top (the last one wins), "" when unset.
func (e *Effective) TopCells() (a, b string) {
	for _, s := range e.Netlist() {
		switch s.Key {
		case "netlist.top":
			a, b = s.Value, s.Value
		case "netlist.a.top":
			a = s.Value
		case "netlist.b.top":
			b = s.Value
		}
	}
	return a, b
}
