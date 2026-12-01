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
	after := map[int][]string{} // lines to insert after a line
	newTables := map[string][]string{}
	versionLine := root.KeyLines["version"] - 1
	for _, k := range sortedSet(set) {
		v := set[k]
		// A dotted key is a key of a table: "netlist.a.include_paths".
		tablePath, leaf := "", k
		if i := strings.LastIndexByte(k, '.'); i >= 0 {
			tablePath, leaf = k[:i], k[i+1:]
		}
		t, header := root, versionLine
		if tablePath != "" {
			var err error
			if t, header, err = findTable(root, lines, tablePath); err != nil {
				return &Error{File: path, Msg: err.Error()}
			}
			if t == nil {
				if v != "" {
					newTables[tablePath] = append(newTables[tablePath], toml.Key(leaf)+" = "+v+"\n")
				}
				continue
			}
		}
		line := t.KeyLines[leaf]
		_, ok := t.Values[leaf]
		switch {
		case ok && line > 0:
			if !singleLine(t.Values[leaf], line) {
				return &Error{File: path, Line: line, Msg: k + " spans several lines: edit it by hand"}
			}
			if v == "" {
				remove[line-1] = true
			} else {
				replace[line-1] = toml.Key(leaf) + " = " + v + "\n"
			}
		case v != "":
			after[header] = append(after[header], toml.Key(leaf)+" = "+v+"\n")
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
		for _, s := range after[i] {
			b.WriteString(s)
		}
	}
	out := strings.TrimRight(b.String(), "\n") + "\n"
	for _, t := range sortedKeysOf(newTables) {
		out += "\n[" + t + "]\n" + strings.Join(newTables[t], "")
	}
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
		_ = os.Remove(tmp) // best effort: the rename error is the one reported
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

func sortedKeysOf(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// findTable returns a table defined by a [header] and the 0-based index
// of its header line, or nil when the table does not exist. A table
// written inline or with dotted keys is refused: it is edited by hand.
func findTable(root *toml.Tbl, lines []string, path string) (*toml.Tbl, int, error) {
	t := root
	var v *toml.Value
	for _, seg := range strings.Split(path, ".") {
		v = t.Get(seg)
		if v == nil {
			return nil, 0, nil
		}
		if v.Kind != toml.Table {
			return nil, 0, fmt.Errorf("%s is not a table: edit it by hand", path)
		}
		t = v.Table
	}
	i := v.Line - 1
	if i < 0 || i >= len(lines) {
		return nil, 0, fmt.Errorf("[%s] is not written as a table header: edit it by hand", path)
	}
	head := strings.TrimSpace(lines[i])
	if !strings.HasPrefix(head, "[") {
		return nil, 0, fmt.Errorf("[%s] is not written as a table header: edit it by hand", path)
	}
	if end := strings.IndexByte(head, ']'); end < 0 || strings.ReplaceAll(head[1:end], " ", "") != path {
		// Only a sub-table has a header ([netlist.a] without [netlist]):
		// the table gets its own header at the end of the file.
		return nil, 0, nil
	}
	return t, i, nil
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
