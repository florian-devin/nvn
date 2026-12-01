package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/florian-devin/nvn/internal/toml"
)

// State is what nvn remembers between sessions
// ($XDG_STATE_HOME/nvn/state.toml, specs/config/presets-and-config.md):
// the recently loaded paths and the last preset compared with. nvn owns
// this file and rewrites it whole.
type State struct {
	Path        string
	LastPreset  string
	RecentPaths []string
}

// MaxRecent is the number of recent paths kept.
const MaxRecent = 20

// StateFile returns the state file ($XDG_STATE_HOME/nvn/state.toml,
// else ~/.local/state/nvn/state.toml), or "" when neither is known.
func StateFile(getenv func(string) string) string {
	if d := getenv("XDG_STATE_HOME"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "nvn", "state.toml")
	}
	if h := getenv("HOME"); h != "" {
		return filepath.Join(h, ".local", "state", "nvn", "state.toml")
	}
	return ""
}

// LoadState reads the state file. A missing file is an empty state; an
// unreadable or invalid one is reported and treated as empty, since the
// state is only a convenience.
func LoadState(path string) (*State, error) {
	st := &State{Path: path}
	if path == "" {
		return st, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	root, err := toml.Parse(data)
	if err != nil {
		return st, fmt.Errorf("%s: %v (ignored)", path, err)
	}
	if v := root.Get("last_preset"); v != nil && v.Kind == toml.String {
		st.LastPreset = v.Str
	}
	if v := root.Get("recent_paths"); v != nil && v.Kind == toml.Array {
		for _, e := range v.Array {
			if e.Kind == toml.String && e.Str != "" && len(st.RecentPaths) < MaxRecent {
				st.RecentPaths = append(st.RecentPaths, e.Str)
			}
		}
	}
	return st, nil
}

// Save writes the state file atomically (creating its folder).
func (st *State) Save() error {
	if st.Path == "" {
		return nil
	}
	var b strings.Builder
	b.WriteString("# nvn state: written by nvn, do not edit (specs/config/presets-and-config.md).\nversion = 1\n")
	if st.LastPreset != "" {
		fmt.Fprintf(&b, "last_preset = %s\n", toml.Quote(st.LastPreset))
	}
	b.WriteString("recent_paths = [\n")
	for _, p := range st.RecentPaths {
		fmt.Fprintf(&b, "  %s,\n", toml.Quote(p))
	}
	b.WriteString("]\n")
	if err := os.MkdirAll(filepath.Dir(st.Path), 0o755); err != nil {
		return err
	}
	tmp := st.Path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, st.Path); err != nil {
		_ = os.Remove(tmp) // best effort: the rename error is the one reported
		return err
	}
	return nil
}
