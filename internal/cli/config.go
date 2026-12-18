package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/session"
	"github.com/florian-devin/nvn/internal/toml"
)

// layers are the configuration files of a run
// (specs/config/presets-and-config.md).
type layers struct {
	configDir string
	cfg       *config.File // nil when none
	presets   *config.Presets
	opts      *config.File // project options file, nil when none
	// lastPreset is the preset of the last session (state file); only
	// the interactive mode uses it, batch runs stay reproducible.
	lastPreset string
}

// configError is an invalid configuration file: a usage error that
// already names its file and line.
func configError(err error) error {
	var ce *config.Error
	if errors.As(err, &ce) {
		return usageError{msg: ce.Error()}
	}
	return usageError{msg: err.Error()}
}

// loadLayers reads the user config (--config, else the default location
// when it exists), the user presets and the project options file
// (--options, else ./nvn.toml when it exists). Warnings and notes are
// printed to standard error.
func loadLayers(env Env, o options) (*layers, error) {
	l := &layers{configDir: config.Dir(env.Getenv)}
	path := o.configFile
	if path == "" && l.configDir != "" {
		p := filepath.Join(l.configDir, "config.toml")
		if _, err := os.Stat(p); err == nil {
			path = p
		}
	}
	if path != "" {
		f, err := config.Load(path, config.KindConfig)
		if err != nil {
			return nil, configError(err)
		}
		l.cfg = f
	}
	if l.configDir != "" {
		l.presets = config.LoadPresets(filepath.Join(l.configDir, "presets"))
		for _, err := range l.presets.Errors {
			fmt.Fprintf(env.Stderr, "nvn: warning: %v (preset ignored)\n", err)
		}
	} else {
		l.presets = config.LoadPresets("")
	}
	path = o.optionsFile
	if path == "" {
		p := filepath.Join(env.Cwd, "nvn.toml")
		if _, err := os.Stat(p); err == nil {
			path = p
			fmt.Fprintln(env.Stderr, "Using options from ./nvn.toml")
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, usagef("./nvn.toml: %v", err)
		}
	}
	if path != "" {
		f, err := config.Load(path, config.KindOptions)
		if err != nil {
			return nil, configError(err)
		}
		l.opts = f
	}
	for _, f := range []*config.File{l.cfg, l.opts} {
		if f == nil {
			continue
		}
		for _, w := range f.Warnings {
			fmt.Fprintf(env.Stderr, "nvn: warning: %s\n", w)
		}
	}
	return l, nil
}

// flagSettings are the --set options of the command line.
func flagSettings(o options) ([]config.Setting, error) {
	var out []config.Setting
	for _, s := range o.sets {
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return nil, usagef("invalid --set %q (expected KEY=VALUE)", s)
		}
		out = append(out, config.Setting{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v), Origin: config.Origin{Layer: config.LayerFlags}})
	}
	return out, nil
}

// resolveLayers combines the layers with the command line.
func (l *layers) resolve(o options) (*config.Effective, error) {
	flags, err := flagSettings(o)
	if err != nil {
		return nil, err
	}
	eff, err := config.Resolve(config.Inputs{Config: l.cfg, Presets: l.presets, Preset: o.preset, Options: l.opts, Flags: flags, LastPreset: l.lastPreset})
	if err != nil {
		return nil, configError(err)
	}
	return eff, nil
}

// general returns the general settings of the user config.
func (l *layers) general() config.File {
	if l == nil || l.cfg == nil {
		return config.File{}
	}
	return *l.cfg
}

// presetStore offers the presets in the UI: built-in then user presets,
// each applied on top of the user config (session.PresetStore). Saving
// writes a user preset file and re-reads the presets folder.
type presetStore struct {
	env Env
	l   *layers

	mu   sync.Mutex
	list []session.Preset
}

func newPresetStore(env Env, l *layers) *presetStore {
	p := &presetStore{env: env, l: l}
	p.list = p.compute()
	return p
}

// compute applies every preset; one that cannot be applied is left out
// with a warning.
func (p *presetStore) compute() []session.Preset {
	var out []session.Preset
	add := func(name, desc string, user bool) {
		eff, err := config.Resolve(config.Inputs{Config: p.l.cfg, Presets: p.l.presets, Preset: name})
		var co compare.Options
		if err == nil {
			co, _, err = eff.Apply()
		}
		if err != nil {
			fmt.Fprintf(p.env.Stderr, "nvn: warning: preset %q: %v\n", name, err)
			return
		}
		out = append(out, session.Preset{Name: eff.Preset.Name, Description: desc, User: user, Options: co})
	}
	for _, n := range compare.Presets {
		add(n, "", false)
	}
	for _, n := range p.l.presets.Names() {
		add(n, p.l.presets.Get(n).Description, true)
	}
	return out
}

func (p *presetStore) List() []session.Preset {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.list
}

func (p *presetStore) Save(name, description, from string, o compare.Options, overwrite bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.l.configDir == "" {
		return "", fmt.Errorf("no config directory (set HOME or XDG_CONFIG_HOME)")
	}
	dir := filepath.Join(p.l.configDir, "presets")
	path, err := config.Save(dir, name, description, p.l.presets.BaseOf(from), o, overwrite, p.l.presets)
	if err != nil {
		return "", err
	}
	p.l.presets = config.LoadPresets(dir)
	for _, err := range p.l.presets.Errors {
		fmt.Fprintf(p.env.Stderr, "nvn: warning: %v (preset ignored)\n", err)
	}
	p.list = p.compute()
	return path, nil
}

func (p *presetStore) reload() {
	dir := filepath.Join(p.l.configDir, "presets")
	p.l.presets = config.LoadPresets(dir)
	for _, err := range p.l.presets.Errors {
		fmt.Fprintf(p.env.Stderr, "nvn: warning: %v (preset ignored)\n", err)
	}
	p.list = p.compute()
}

func (p *presetStore) Delete(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	f := p.l.presets.Get(name)
	if f == nil {
		return fmt.Errorf("no user preset %q", name)
	}
	// A preset others are based on stays: they would no longer resolve.
	if deps := p.l.presets.Dependents(f.Name); len(deps) > 0 {
		return fmt.Errorf("%w: %s (change their base first)", config.ErrInUse, strings.Join(deps, ", "))
	}
	if err := os.Remove(f.Path); err != nil {
		return err
	}
	p.reload()
	return nil
}

func (p *presetStore) Rename(name, to string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	f := p.l.presets.Get(name)
	if f == nil {
		return fmt.Errorf("no user preset %q", name)
	}
	// A preset others are based on stays: they would no longer resolve.
	if deps := p.l.presets.Dependents(f.Name); len(deps) > 0 {
		return fmt.Errorf("%w: %s (change their base first)", config.ErrInUse, strings.Join(deps, ", "))
	}
	if err := config.EditFile(f.Path, config.KindPreset, map[string]string{"name": toml.Quote(to)}, nil); err != nil {
		return err
	}
	p.reload()
	return nil
}

func (p *presetStore) Export(name string) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f := p.l.presets.Get(name)
	if f == nil {
		return nil, fmt.Errorf("no user preset %q", name)
	}
	return os.ReadFile(f.Path)
}

func (p *presetStore) Import(fileName string, data []byte, overwrite bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.l.configDir == "" {
		return "", fmt.Errorf("no config directory (set HOME or XDG_CONFIG_HOME)")
	}
	name, err := config.Import(filepath.Join(p.l.configDir, "presets"), fileName, data, overwrite, p.l.presets)
	if err != nil {
		return "", err
	}
	p.reload()
	return name, nil
}

// runPresets implements nvn presets [list | show NAME].
func runPresets(env Env, o options) int {
	l, err := loadLayers(env, o)
	if err != nil {
		return usageFail(env, err)
	}
	sub := "list"
	if len(o.args) > 0 {
		sub = o.args[0]
	}
	switch {
	case sub == "list" && len(o.args) <= 1:
		def := compare.DefaultPreset
		if c := l.general(); c.DefaultPreset != "" {
			def = c.DefaultPreset
		}
		mark := func(name string) string {
			if strings.EqualFold(name, def) {
				return " (default)"
			}
			return ""
		}
		if o.qFormat == "json" {
			type userPreset struct {
				Name        string `json:"name"`
				Description string `json:"description,omitempty"`
			}
			out := struct {
				Default string       `json:"default"`
				Builtin []string     `json:"builtin"`
				User    []userPreset `json:"user"`
				UserDir string       `json:"user_dir,omitempty"`
			}{Default: def, Builtin: compare.Presets, User: []userPreset{}, UserDir: l.presets.Dir}
			for _, n := range l.presets.Names() {
				out.User = append(out.User, userPreset{n, l.presets.Get(n).Description})
			}
			writeJSONLine(env.Stdout, out)
			return ExitOK
		}
		fmt.Fprintln(env.Stdout, "Built-in presets:")
		for _, n := range compare.Presets {
			fmt.Fprintf(env.Stdout, "  %s%s\n", n, mark(n))
		}
		if names := l.presets.Names(); len(names) > 0 {
			fmt.Fprintf(env.Stdout, "User presets (%s):\n", l.presets.Dir)
			for _, n := range names {
				f := l.presets.Get(n)
				line := "  " + n + mark(n)
				if f.Description != "" {
					line += " — " + f.Description
				}
				fmt.Fprintln(env.Stdout, line)
			}
		}
		return ExitOK
	case sub == "show" && len(o.args) == 2:
		chain, err := l.presets.Resolve(o.args[1])
		if err != nil {
			return usageFail(env, configError(err))
		}
		eff := &config.Effective{Preset: chain}
		for _, f := range chain.Files {
			eff.After = append(eff.After, f.Settings...)
		}
		co, _, err := eff.Apply()
		if err != nil {
			return usageFail(env, configError(err))
		}
		fmt.Fprint(env.Stdout, presetTOML(chain, co, eff.Netlist()))
		return ExitOK
	}
	return usageFail(env, usagef("usage: nvn presets [list | show NAME]"))
}

// presetTOML prints a preset with every comparison option it results
// in, as a preset file that can be saved and edited.
func presetTOML(c *config.Chain, co compare.Options, netlist []config.Setting) string {
	var b strings.Builder
	b.WriteString("version = 1\n")
	fmt.Fprintf(&b, "name = %s\n", toml.Quote(c.Name))
	if n := len(c.Files); n > 0 {
		f := c.Files[n-1]
		if f.Description != "" {
			fmt.Fprintf(&b, "description = %s\n", toml.Quote(f.Description))
		}
		fmt.Fprintf(&b, "# file: %s\n", f.Path)
		var bases []string
		for i := n - 2; i >= 0; i-- {
			bases = append(bases, c.Files[i].Name)
		}
		bases = append(bases, c.Builtin)
		fmt.Fprintf(&b, "# based on: %s\n", strings.Join(bases, " → "))
		fmt.Fprintf(&b, "base = %s\n", toml.Quote(c.Builtin))
	} else {
		b.WriteString("# built-in preset; save a copy under another name to change it\n")
		fmt.Fprintf(&b, "base = %s\n", toml.Quote(c.Builtin))
	}
	b.WriteString("\n[options]\n")
	values := config.FormatOptions(co)
	for _, k := range compare.Keys() {
		if v, ok := values[k]; ok {
			fmt.Fprintf(&b, "%s = %s\n", k, v)
		} else if k == "cap_tolerance" || k == "res_tolerance" {
			fmt.Fprintf(&b, "# %s: same as tolerance\n", k)
		}
	}
	if len(netlist) > 0 {
		b.WriteString("\n[netlist]\n")
		for _, s := range netlist {
			v := toml.Quote(s.Value)
			if s.List != nil {
				v = toml.StringArray(s.List)
			}
			fmt.Fprintf(&b, "%s = %s\n", strings.TrimPrefix(s.Key, "netlist."), v)
		}
	}
	return b.String()
}
