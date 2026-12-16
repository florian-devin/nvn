// Package window holds what nvn needs to know about the embedded window's
// runtime (specs/cli/embedded-window.md): its MANIFEST, its lookup, and the
// helper's messages. It starts no process and opens no connection: the
// launch code lives in internal/cli.
package window

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// ManifestName is the file name of the manifest in the runtime directory.
const ManifestName = "MANIFEST"

// manifestMagic is the first line of a manifest, with its format number.
const manifestMagic = "nvn-window-runtime 1"

// Manifest describes a window runtime: the nvn version it was built for,
// its architecture, the CEF and Chromium versions, and every file with its
// size (REQ-CLI-012, REQ-CLI-014).
type Manifest struct {
	Version  string
	Arch     string
	CEF      string
	Chromium string
	Files    []File
}

// File is one file of the runtime: its path relative to the runtime
// directory, with forward slashes, and its size in bytes.
type File struct {
	Path string
	Size int64
}

// ParseManifest reads a manifest:
//
//	nvn-window-runtime 1
//	version 1.4.0
//	arch amd64
//	cef 143.0.10+g1234567+chromium-143.0.7499.110
//	chromium 143.0.7499.110
//	file 1302 locales/en-US.pak
//
// Lines starting with # and empty lines are ignored.
func ParseManifest(r io.Reader) (*Manifest, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	m := &Manifest{}
	n, magic := 0, false
	seen := map[string]bool{}
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !magic {
			if line != manifestMagic {
				return nil, fmt.Errorf("line %d: not a window runtime manifest (want %q)", n, manifestMagic)
			}
			magic = true
			continue
		}
		key, rest, _ := strings.Cut(line, " ")
		rest = strings.TrimSpace(rest)
		switch key {
		case "version", "arch", "cef", "chromium":
			if rest == "" || strings.ContainsAny(rest, " \t") {
				return nil, fmt.Errorf("line %d: %s needs one value", n, key)
			}
			if seen[key] {
				return nil, fmt.Errorf("line %d: %s given twice", n, key)
			}
			seen[key] = true
			switch key {
			case "version":
				m.Version = rest
			case "arch":
				m.Arch = rest
			case "cef":
				m.CEF = rest
			default:
				m.Chromium = rest
			}
		case "file":
			size, p, ok := strings.Cut(rest, " ")
			s, err := strconv.ParseInt(size, 10, 64)
			if !ok || err != nil || s < 0 {
				return nil, fmt.Errorf("line %d: expected file SIZE PATH", n)
			}
			if !validPath(p) {
				return nil, fmt.Errorf("line %d: invalid path %q", n, p)
			}
			if seen["file "+p] {
				return nil, fmt.Errorf("line %d: %s listed twice", n, p)
			}
			seen["file "+p] = true
			m.Files = append(m.Files, File{Path: p, Size: s})
		default:
			return nil, fmt.Errorf("line %d: unknown key %q", n, key)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !magic {
		return nil, errors.New("empty manifest")
	}
	for _, k := range []string{"version", "arch", "cef", "chromium"} {
		if !seen[k] {
			return nil, fmt.Errorf("manifest has no %s", k)
		}
	}
	if len(m.Files) == 0 {
		return nil, errors.New("manifest lists no file")
	}
	return m, nil
}

// validPath accepts a clean relative path without spaces.
func validPath(p string) bool {
	return p != "" && fs.ValidPath(p) && p != "." && !strings.ContainsAny(p, " \t\\") && p != ManifestName
}

// WriteTo writes the manifest, files sorted by path.
func (m *Manifest) WriteTo(w io.Writer) (int64, error) {
	var b strings.Builder
	b.WriteString(manifestMagic + "\n")
	fmt.Fprintf(&b, "version %s\narch %s\ncef %s\nchromium %s\n", m.Version, m.Arch, m.CEF, m.Chromium)
	files := append([]File(nil), m.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	for _, f := range files {
		fmt.Fprintf(&b, "file %d %s\n", f.Size, f.Path)
	}
	n, err := io.WriteString(w, b.String())
	return int64(n), err
}

// Scan lists every regular file of a runtime directory except the
// manifest. Any other kind of entry (a symbolic link, a device) is an
// error: the runtime holds copies, never links.
func Scan(fsys fs.FS) ([]File, error) {
	var files []File
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || p == ManifestName {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", p)
		}
		if !validPath(p) {
			return fmt.Errorf("%s: unsupported file name", p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, File{Path: p, Size: info.Size()})
		return nil
	})
	return files, err
}

// IncompleteError names the first file of the manifest that is missing
// or has another size.
type IncompleteError struct{ File string }

func (e *IncompleteError) Error() string { return "window runtime is incomplete: " + e.File }

// Verify checks that every file of the manifest exists in fsys with its
// size (the "complete" check of the availability table).
func (m *Manifest) Verify(fsys fs.FS) error {
	for _, f := range m.Files {
		info, err := fs.Stat(fsys, f.Path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != f.Size {
			return &IncompleteError{File: f.Path}
		}
	}
	return nil
}

// Extra lists the files of fsys that the manifest does not name.
func (m *Manifest) Extra(fsys fs.FS) ([]string, error) {
	files, err := Scan(fsys)
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, f := range m.Files {
		listed[f.Path] = true
	}
	var extra []string
	for _, f := range files {
		if !listed[path.Clean(f.Path)] {
			extra = append(extra, f.Path)
		}
	}
	return extra, nil
}
