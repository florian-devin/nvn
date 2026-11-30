package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/toml"
)

// Presets are the user presets of a directory.
type Presets struct {
	Dir string
	// Files by lower-case name, and the names in display order.
	files map[string]*File
	names []string
	// Errors are the preset files that could not be read; a broken
	// preset is reported but does not prevent using the others.
	Errors []error
}

// LoadPresets reads every *.toml file of dir. A missing directory has no
// presets.
func LoadPresets(dir string) *Presets {
	p := &Presets{Dir: dir, files: map[string]*File{}}
	if dir == "" {
		return p
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			p.Errors = append(p.Errors, &Error{File: dir, Msg: "cannot read the presets folder: " + err.Error()})
		}
		return p
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		f, err := Load(filepath.Join(dir, e.Name()), KindPreset)
		if err != nil {
			p.Errors = append(p.Errors, err)
			continue
		}
		if err := p.add(f); err != nil {
			p.Errors = append(p.Errors, err)
		}
	}
	return p
}

func (p *Presets) add(f *File) error {
	if f.Name == "" {
		f.Name = strings.TrimSuffix(filepath.Base(f.Path), ".toml")
	}
	key := strings.ToLower(f.Name)
	if IsBuiltin(f.Name) {
		return &Error{File: f.Path, Msg: fmt.Sprintf("preset %q has the name of a built-in preset", f.Name)}
	}
	if o, ok := p.files[key]; ok {
		return &Error{File: f.Path, Msg: fmt.Sprintf("preset %q is also defined in %s", f.Name, o.Path)}
	}
	p.files[key] = f
	p.names = append(p.names, f.Name)
	sort.Slice(p.names, func(i, j int) bool { return strings.ToLower(p.names[i]) < strings.ToLower(p.names[j]) })
	return nil
}

// Names returns the user preset names in display order.
func (p *Presets) Names() []string { return append([]string{}, p.names...) }

// Get returns a user preset by name (case-insensitive), or nil.
func (p *Presets) Get(name string) *File {
	if p == nil {
		return nil
	}
	return p.files[strings.ToLower(name)]
}

// IsBuiltin reports whether name is a built-in preset.
func IsBuiltin(name string) bool {
	for _, b := range compare.Presets {
		if strings.EqualFold(b, name) {
			return true
		}
	}
	return false
}

func builtinName(name string) string {
	for _, b := range compare.Presets {
		if strings.EqualFold(b, name) {
			return b
		}
	}
	return name
}

// isPath reports whether a --preset value names a file.
func isPath(s string) bool {
	return strings.ContainsRune(s, '/') || strings.HasSuffix(s, ".toml")
}

// Chain is a resolved preset: its built-in base and the user presets
// layered on it, base first.
type Chain struct {
	Name    string
	Builtin string
	Files   []*File
}

// Resolve finds a preset by name, or reads it from a file when name is a
// path (contains "/" or ends with .toml), and follows its base presets.
func (p *Presets) Resolve(name string) (*Chain, error) {
	c := &Chain{}
	seen := map[string]bool{}
	for i := 0; ; i++ {
		if IsBuiltin(name) {
			c.Builtin = builtinName(name)
			break
		}
		var f *File
		if i == 0 && isPath(name) {
			var err error
			if f, err = Load(name, KindPreset); err != nil {
				return nil, err
			}
			if f.Name == "" {
				f.Name = strings.TrimSuffix(filepath.Base(name), ".toml")
			}
		} else if f = p.Get(name); f == nil {
			return nil, fmt.Errorf("unknown preset %q (%s)", name, p.available())
		}
		key := strings.ToLower(f.Name)
		if seen[key] {
			return nil, &Error{File: f.Path, Msg: fmt.Sprintf("preset %q is its own base", f.Name)}
		}
		seen[key] = true
		c.Files = append([]*File{f}, c.Files...)
		name = f.Base
		if name == "" {
			name = compare.DefaultPreset
		}
	}
	c.Name = c.Builtin
	if n := len(c.Files); n > 0 {
		c.Name = c.Files[n-1].Name
	}
	return c, nil
}

func (p *Presets) available() string {
	s := "built-in presets: " + strings.Join(compare.Presets, ", ")
	if p != nil && len(p.names) > 0 {
		s += "; user presets: " + strings.Join(p.names, ", ")
	}
	return s
}

// builtinKeys are the options a built-in preset sets.
var builtinKeys = []string{"net_names", "ignore_instance_names", "parasitic_resistors", "merge_caps", "merge_parallel_mos", "min_cap", "tolerance", "cap_tolerance", "ignore_params"}

// Save writes a user preset with the given settings (in --set text form)
// to dir/<file name>.toml, replacing an existing file of that preset
// only when overwrite is set. It returns the path written.
func Save(dir, name, description, base string, settings []Setting, overwrite bool, existing *Presets) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("a preset needs a name")
	}
	if IsBuiltin(name) {
		return "", fmt.Errorf("%q is a built-in preset: choose another name", name)
	}
	if dir == "" {
		return "", fmt.Errorf("no config directory (set HOME or XDG_CONFIG_HOME)")
	}
	path := filepath.Join(dir, FileStem(name)+".toml")
	if f := existing.Get(name); f != nil {
		if !overwrite {
			return "", ErrExists
		}
		path = f.Path
	} else if _, err := os.Stat(path); err == nil && !overwrite {
		return "", ErrExists
	}
	var b strings.Builder
	b.WriteString("# nvn preset, saved from the UI.\nversion = 1\n")
	fmt.Fprintf(&b, "name = %s\n", toml.Quote(name))
	if description != "" {
		fmt.Fprintf(&b, "description = %s\n", toml.Quote(description))
	}
	if base != "" {
		fmt.Fprintf(&b, "base = %s\n", toml.Quote(base))
	}
	var opts, nl []Setting
	for _, s := range settings {
		if strings.HasPrefix(s.Key, "netlist.") {
			nl = append(nl, s)
		} else {
			opts = append(opts, s)
		}
	}
	if len(opts) > 0 {
		b.WriteString("\n[options]\n")
		for _, s := range opts {
			fmt.Fprintf(&b, "%s = %s\n", toml.Key(s.Key), toml.Quote(s.Value))
		}
	}
	if len(nl) > 0 {
		b.WriteString("\n[netlist]\n")
		for _, s := range nl {
			fmt.Fprintf(&b, "%s = %s\n", strings.TrimPrefix(s.Key, "netlist."), toml.Quote(s.Value))
		}
	}
	// Check that the file reads back before replacing anything.
	if _, err := Decode(path, []byte(b.String()), KindPreset); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// ErrExists is returned by Save when the preset exists and overwrite is
// not set.
var ErrExists = errors.New("a preset with this name already exists")

// FileStem turns a preset name into a file name: lower case, runs of
// other characters than letters, digits, "-" and "_" become "-".
func FileStem(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if s == "" {
		s = "preset"
	}
	return s
}
