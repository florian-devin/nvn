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

func TestWriteChosenRemovesFailedFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.html")
	_, err := writeChosen(p, false, "d", func(w io.Writer) error {
		_, _ = w.Write([]byte("partial"))
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("partial file left: %v", err)
	}
	// An empty export still creates the file.
	if got, err := writeChosen(p, false, "d", func(io.Writer) error { return nil }); err != nil || got != p {
		t.Errorf("empty: %q %v", got, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() != 0 {
		t.Errorf("empty file: %v", err)
	}
}
