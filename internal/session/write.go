package session

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// chosenFile is a file that the user chose in nvn's file browser in save
// mode (REQ-UI-023, REQ-API-002). It is the only kind of path, with the
// waiver file, that nvn writes outside its own directories (REQ-GEN-014).
type chosenFile struct {
	path      string
	overwrite bool
	f         *os.File
	created   bool
	err       error
}

// resolveChosen checks a path given for a server-side write: absolute,
// in an existing folder; a folder gets the file name def. It answers
// 409 API-E-EXISTS, with the path in the details, when the file exists
// and overwrite is false.
func resolveChosen(path string, overwrite bool, def string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", errorf(400, "API-E-PATH", "give an absolute path")
	}
	path = filepath.Clean(path)
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		path = filepath.Join(path, def)
	}
	dir := filepath.Dir(path)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", errorf(400, "API-E-PATH", "folder %s does not exist", dir)
	}
	fi, err := os.Stat(path)
	switch {
	case err == nil && fi.IsDir():
		return "", errorf(400, "API-E-PATH", "%s is a folder", path)
	case err == nil && !fi.Mode().IsRegular():
		return "", errorf(400, "API-E-PATH", "%s is not a regular file", path)
	case err == nil && !overwrite:
		return "", &Error{Status: 409, Code: "API-E-EXISTS", Message: path + " already exists",
			Details: map[string]string{"path": path}}
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return "", errorf(400, "API-E-PATH", "%v", err)
	}
	return path, nil
}

// open creates or truncates the file. Without overwrite the file is
// created exclusively, so a file that appeared since resolveChosen is
// not replaced.
func (c *chosenFile) open() error {
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if c.overwrite {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(c.path, flags, 0o666)
	switch {
	case errors.Is(err, fs.ErrExist):
		return &Error{Status: 409, Code: "API-E-EXISTS", Message: c.path + " already exists",
			Details: map[string]string{"path": c.path}}
	case err != nil:
		return errorf(400, "API-E-PATH", "cannot write %s: %v", c.path, unwrapPath(err))
	}
	c.f, c.created = f, true
	return nil
}

// Write opens the file on the first write.
func (c *chosenFile) Write(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	if c.f == nil {
		if c.err = c.open(); c.err != nil {
			return 0, c.err
		}
	}
	n, err := c.f.Write(p)
	if err != nil {
		c.err = errorf(500, "API-E-INTERNAL", "cannot write %s: %v", c.path, unwrapPath(err))
	}
	return n, c.err
}

// finish closes the file; on error it removes what was written, so that
// no partial export is left at the chosen path.
func (c *chosenFile) finish(err error) error {
	if c.f == nil && err == nil {
		err = c.open() // an empty file
	}
	if c.f != nil {
		if cerr := c.f.Close(); err == nil && cerr != nil {
			err = errorf(500, "API-E-INTERNAL", "cannot write %s: %v", c.path, unwrapPath(cerr))
		}
	}
	if err != nil && c.created {
		_ = os.Remove(c.path)
	}
	return err
}

// writeChosen writes data at a chosen path and answers the path written.
func writeChosen(path string, overwrite bool, def string, write func(io.Writer) error) (string, error) {
	p, err := resolveChosen(path, overwrite, def)
	if err != nil {
		return "", err
	}
	c := &chosenFile{path: p, overwrite: overwrite}
	if err := c.finish(write(c)); err != nil {
		return "", err
	}
	return p, nil
}

// unwrapPath drops the operation and path of an *fs.PathError, which the
// message already names.
func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
