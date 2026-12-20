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

// IsReserved reports whether a name cannot be a user preset: a
// built-in preset, or "import" (the /presets/import route).
func IsReserved(name string) bool {
	return IsBuiltin(name) || strings.EqualFold(strings.TrimSpace(name), "import")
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

// BaseOf returns the built-in preset a preset is based on, or the
// default built-in preset when name is unknown.
func (p *Presets) BaseOf(name string) string {
	if c, err := p.Resolve(name); err == nil {
		return c.Builtin
	}
	return compare.DefaultPreset
}

// builtinKeys are the options a built-in preset sets.
var builtinKeys = []string{"net_names", "ignore_instance_names", "parasitic_resistors", "merge_caps", "merge_parallel_mos", "min_cap", "tolerance", "cap_tolerance", "ignore_params", "ignore_options"}

// Save writes a user preset to dir/<file stem>.toml: its options are
// those of o that differ from the built-in preset base (default: the
// default built-in preset), written with their TOML types, so that the
// preset gives back o. An existing preset of that name is replaced only
// when overwrite is set; its file is kept. It returns the path written.
func Save(dir, name, description, base string, o compare.Options, overwrite bool, existing *Presets) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("a preset needs a name")
	}
	if IsReserved(name) {
		return "", fmt.Errorf("%q is a built-in preset or a reserved name: choose another name", name)
	}
	if base == "" {
		base = compare.DefaultPreset
	}
	if !IsBuiltin(base) {
		return "", fmt.Errorf("base %q is not a built-in preset", base)
	}
	base = builtinName(base)
	if dir == "" {
		return "", fmt.Errorf("no config directory (set HOME or XDG_CONFIG_HOME)")
	}
	path := filepath.Join(dir, FileStem(name)+".toml")
	if f := existing.Get(name); f != nil {
		if !overwrite {
			return "", ErrExists
		}
		path = f.Path
	} else if _, err := os.Stat(path); err == nil {
		// Another preset (or a broken file) uses this file name.
		return "", fmt.Errorf("%s already exists: choose another name", path)
	}
	var b strings.Builder
	b.WriteString("# nvn preset, saved from the UI.\nversion = 1\n")
	fmt.Fprintf(&b, "name = %s\n", toml.Quote(name))
	if description = strings.TrimSpace(description); description != "" {
		fmt.Fprintf(&b, "description = %s\n", toml.Quote(description))
	}
	fmt.Fprintf(&b, "base = %s\n\n[options]\n", toml.Quote(base))
	bo := compare.Defaults()
	_ = bo.ApplyPreset(base)
	want, have := FormatOptions(o), FormatOptions(bo)
	for _, k := range compare.Keys() {
		if v, ok := want[k]; ok && v != have[k] {
			fmt.Fprintf(&b, "%s = %s\n", k, v)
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
		_ = os.Remove(tmp) // best effort: the rename error is the one reported
		return "", err
	}
	return path, nil
}

// Import writes a preset file given as text into dir, after checking it
// (errors name the line in the given file name). The preset keeps its
// name ("name", else the stem of fileName); an existing preset is
// replaced, in its own file, only with overwrite. It returns the name.
func Import(dir, fileName string, data []byte, overwrite bool, existing *Presets) (string, error) {
	f, err := Decode(fileName, data, KindPreset)
	if err != nil {
		return "", err
	}
	if len(f.Warnings) > 0 {
		return "", errors.New(f.Warnings[0])
	}
	name := f.Name
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(fileName), ".toml")
	}
	if strings.TrimSpace(name) == "" || IsReserved(name) {
		return "", fmt.Errorf("%q cannot be the name of a user preset: set name = \"...\" in the file", name)
	}
	if f.Base != "" && !IsBuiltin(f.Base) && existing.Get(f.Base) == nil {
		return "", fmt.Errorf("base preset %q is not known here", f.Base)
	}
	if dir == "" {
		return "", fmt.Errorf("no config directory (set HOME or XDG_CONFIG_HOME)")
	}
	path := filepath.Join(dir, FileStem(name)+".toml")
	if old := existing.Get(name); old != nil {
		if !overwrite {
			return "", ErrExists
		}
		path = old.Path
	} else if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("%s already exists: rename the preset", path)
	}
	if f.Name == "" {
		// Keep the name it was imported under, whatever the file is called.
		data = append([]byte(fmt.Sprintf("name = %s\n", toml.Quote(name))), data...)
		if _, err := Decode(path, data, KindPreset); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // best effort: the rename error is the one reported
		return "", err
	}
	return name, nil
}

// ErrInUse is returned when a preset to delete or rename is the base of
// other user presets.
var ErrInUse = errors.New("the preset is the base of other presets")

// Dependents returns the user presets whose base is name.
func (p *Presets) Dependents(name string) []string {
	var out []string
	for _, n := range p.Names() {
		if f := p.Get(n); f != nil && strings.EqualFold(f.Base, name) && !strings.EqualFold(f.Name, name) {
			out = append(out, f.Name)
		}
	}
	return out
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
