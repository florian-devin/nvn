package session

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/server/api"
)

// filePresets is a preset store with one user preset, "Mine", that
// records imports.
type filePresets struct {
	StaticPresets
	imported map[string]string
}

func (m *filePresets) Export(name string) ([]byte, error) {
	return []byte("# preset " + name + "\nversion = 1\n"), nil
}

func (m *filePresets) Import(fileName string, data []byte, overwrite bool) (string, error) {
	if _, ok := m.imported[fileName]; ok && !overwrite {
		return "", config.ErrExists
	}
	m.imported[fileName] = string(data)
	return fileName, nil
}

func newPresetSession() (*Session, *filePresets) {
	m := &filePresets{StaticPresets: StaticPresets(append(BuiltinPresets(), Preset{Name: "Mine", User: true})),
		imported: map[string]string{}}
	return &Session{cfg: Config{Presets: m}}, m
}

func apiCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Covers: REQ-API-002
func TestPresetExportToPath(t *testing.T) {
	s, _ := newPresetSession()
	dir := t.TempDir()
	// A folder gets the default file name.
	res, err := s.ExportPresetTo("mine", api.PresetExportRequest{Path: dir})
	if err != nil || res.Path != filepath.Join(dir, "mine.toml") {
		t.Fatalf("export to folder: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(res.Path); !strings.Contains(string(b), "# preset Mine") {
		t.Errorf("content %q", b)
	}
	// An existing file is not replaced without overwrite.
	_, err = s.ExportPresetTo("Mine", api.PresetExportRequest{Path: res.Path})
	var e *Error
	if !errors.As(err, &e) || e.Status != 409 || e.Code != "API-E-EXISTS" || e.Details["path"] != res.Path {
		t.Errorf("existing file: %v", err)
	}
	if _, err := s.ExportPresetTo("Mine", api.PresetExportRequest{Path: res.Path, Overwrite: true}); err != nil {
		t.Errorf("overwrite: %v", err)
	}
	named := filepath.Join(dir, "other.toml")
	if res, err := s.ExportPresetTo("Mine", api.PresetExportRequest{Path: named}); err != nil || res.Path != named {
		t.Errorf("named file: %+v %v", res, err)
	}
	for _, bad := range []string{"", "rel/x.toml", filepath.Join(dir, "missing", "x.toml")} {
		if _, err := s.ExportPresetTo("Mine", api.PresetExportRequest{Path: bad}); apiCode(err) != "API-E-PATH" {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := s.ExportPresetTo("Cross-simulator", api.PresetExportRequest{Path: dir}); apiCode(err) != "CFG-E-PRESET-NAME" {
		t.Errorf("built-in preset: %v", err)
	}
}

// Covers: REQ-API-002
func TestPresetImportFromPath(t *testing.T) {
	s, m := newPresetSession()
	dir := t.TempDir()
	p := filepath.Join(dir, "team.toml")
	if err := os.WriteFile(p, []byte("version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportPreset(api.PresetImport{Path: p}); err != nil || m.imported["team.toml"] != "version = 1\n" {
		t.Fatalf("import: %v %v", err, m.imported)
	}
	if _, err := s.ImportPreset(api.PresetImport{Path: p}); apiCode(err) != "CFG-E-PRESET-EXISTS" {
		t.Errorf("existing preset: %v", err)
	}
	if _, err := s.ImportPreset(api.PresetImport{Path: p, Overwrite: true}); err != nil {
		t.Errorf("overwrite: %v", err)
	}
	big := filepath.Join(dir, "big.toml")
	_ = os.WriteFile(big, make([]byte, 1<<20+1), 0o644)
	for _, bad := range []string{"team.toml", filepath.Join(dir, "none.toml"), dir, big} {
		if _, err := s.ImportPreset(api.PresetImport{Path: bad}); apiCode(err) != "CFG-E-PRESET-FILE" {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestWriteChosenFailureKeepsTheFolderClean(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.html")
	_, err := writeChosen(p, false, "d", func(w io.Writer) error {
		_, _ = w.Write([]byte("partial"))
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("no error")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("files left: %v", ents)
	}
	// An empty export still creates the file.
	if got, err := writeChosen(p, false, "d", func(io.Writer) error { return nil }); err != nil || got != p {
		t.Errorf("empty: %q %v", got, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() != 0 || fi.Mode().Perm() != 0o644 {
		t.Errorf("empty file: %v %v", fi, err)
	}
}

// Covers: REQ-API-002 (a failed overwrite keeps the user's file)
func TestWriteChosenOverwriteFailureKeepsTheFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "report.html")
	if err := os.WriteFile(p, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := writeChosen(p, true, "d", func(w io.Writer) error {
		_, _ = w.Write([]byte("half of the new"))
		return errors.New("disk full")
	})
	if err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(p); string(b) != "original" {
		t.Errorf("file after a failed overwrite: %q", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("temporary file left: %v", ents)
	}
	// A successful overwrite replaces it and keeps its mode.
	if _, err := writeChosen(p, true, "d", func(w io.Writer) error { _, err := w.Write([]byte("new")); return err }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Errorf("overwritten file: %q", b)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("files: %v", ents)
	}
}

// A symbolic link is followed: the file it points to is written and the
// link stays.
func TestWriteChosenFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.csv")
	link := filepath.Join(dir, "link.csv")
	_ = os.WriteFile(target, []byte("old"), 0o644)
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	if _, err := writeChosen(link, false, "d", func(io.Writer) error { return nil }); apiCode(err) != "API-E-EXISTS" {
		t.Errorf("existing target: %v", err)
	}
	got, err := writeChosen(link, true, "d", func(w io.Writer) error { _, err := w.Write([]byte("new")); return err })
	if err != nil || got != target {
		t.Fatalf("%q %v", got, err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target %q", b)
	}
}
