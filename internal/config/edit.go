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

// Edits of the user config made by the UI (specs/ui/screens/settings.md).
// The file is changed line by line, so that comments and the keys nvn
// does not manage are kept: a top-level key is replaced on its line (or
// added after "version"), and the [[saved_filter]] blocks are replaced
// as a whole.

// Edit changes the user config at path (created when missing): set
// gives top-level keys and their TOML values ("" removes the key);
// filters, when not nil, replace every [[saved_filter]].
func Edit(path string, set map[string]string, filters *[]SavedFilter) error {
	return EditFile(path, KindConfig, set, filters)
}

// EditFile is Edit for a file of any kind (a preset file for a rename).
func EditFile(path string, kind Kind, set map[string]string, filters *[]SavedFilter) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data, err = []byte("# nvn user configuration (specs/config/presets-and-config.md).\nversion = 1\n"), nil
	}
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(string(data), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	root, err := toml.Parse(data)
	if err != nil {
		return &Error{File: path, Msg: "cannot edit an invalid file: " + err.Error()}
	}
	if root.Get("version") == nil {
		return &Error{File: path, Line: 1, Msg: "missing version = 1"}
	}
	remove := map[int]bool{} // 0-based line numbers
	replace := map[int]string{}
	var insert []string
	for _, k := range sortedSet(set) {
		v := set[k]
		line := root.KeyLines[k]
		_, top := root.Values[k]
		switch {
		case top && line > 0:
			if !singleLine(root.Values[k], line) {
				return &Error{File: path, Line: line, Msg: k + " spans several lines: edit it by hand"}
			}
			if v == "" {
				remove[line-1] = true
			} else {
				replace[line-1] = toml.Key(k) + " = " + v + "\n"
			}
		case v != "":
			insert = append(insert, toml.Key(k)+" = "+v+"\n")
		}
	}
	if filters != nil {
		if sf := root.Get("saved_filter"); sf != nil {
			if sf.Kind != toml.Array || sf.Str != "[[]]" {
				return &Error{File: path, Line: root.KeyLines["saved_filter"], Msg: "saved_filter is not an array of tables"}
			}
			for _, e := range sf.Array {
				end := nextHeader(lines, e.Line)
				for i := e.Line - 1; i < end; i++ {
					remove[i] = true
				}
			}
		}
	}
	var b strings.Builder
	versionLine := root.KeyLines["version"] - 1
	for i, l := range lines {
		switch {
		case remove[i]:
		case replace[i] != "":
			b.WriteString(replace[i])
		default:
			b.WriteString(l)
			if !strings.HasSuffix(l, "\n") {
				b.WriteByte('\n')
			}
		}
		if i == versionLine {
			for _, s := range insert {
				b.WriteString(s)
			}
		}
	}
	out := strings.TrimRight(b.String(), "\n") + "\n"
	if filters != nil {
		for _, f := range *filters {
			out += fmt.Sprintf("\n[[saved_filter]]\nview = %s\nname = %s\nquery = %s\n", toml.Quote(f.View), toml.Quote(f.Name), toml.Quote(f.Query))
		}
	}
	if _, err := Decode(path, []byte(out), kind); err != nil {
		return fmt.Errorf("internal error: the edited config would not read back: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(out), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func sortedSet(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	// Deterministic order for inserted keys.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// singleLine reports whether a value is written on its key's line.
func singleLine(v *toml.Value, line int) bool {
	switch v.Kind {
	case toml.Array:
		for _, e := range v.Array {
			if e.Line != line || !singleLine(e, line) {
				return false
			}
		}
	case toml.Table:
		for _, e := range v.Table.Values {
			if !singleLine(e, line) {
				return false
			}
		}
	case toml.String:
		return !strings.Contains(v.Str, "\n")
	}
	return v.Line == line
}

// nextHeader returns the 0-based index of the first table header line
// after the 1-based line from, or len(lines).
func nextHeader(lines []string, from int) int {
	for i := from; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "[") {
			return i
		}
	}
	return len(lines)
}
