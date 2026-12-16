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
//
// The data goes to a temporary file in the same folder, which replaces
// the chosen path only once everything is written: a write that fails
// part-way (disk full, I/O error) leaves the chosen path as it was, and
// removes the temporary file.
type chosenFile struct {
	path      string
	overwrite bool
	tmp       *os.File
	err       error
}

// resolveChosen checks a path given for a server-side write: absolute,
// in an existing folder; a folder gets the file name def. A symbolic link
// is followed: the file it points to is written. It answers 409
// API-E-EXISTS, with the path in the details, when the file exists and
// overwrite is false.
func resolveChosen(path string, overwrite bool, def string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", errorf(400, "API-E-PATH", "give an absolute path")
	}
	path = filepath.Clean(path)
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		path = filepath.Join(path, def)
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", errorf(400, "API-E-PATH", "%s: cannot follow the link: %v", path, unwrapPath(err))
		}
		path = target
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
		return "", existsErr(path)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return "", errorf(400, "API-E-PATH", "%v", err)
	}
	return path, nil
}

func existsErr(path string) error {
	return &Error{Status: 409, Code: "API-E-EXISTS", Message: path + " already exists",
		Details: map[string]string{"path": path}}
}

// open creates the temporary file next to the chosen path.
func (c *chosenFile) open() error {
	f, err := os.CreateTemp(filepath.Dir(c.path), "."+filepath.Base(c.path)+".nvn-*")
	if err != nil {
		return errorf(400, "API-E-PATH", "cannot write in %s: %v", filepath.Dir(c.path), unwrapPath(err))
	}
	c.tmp = f
	return nil
}

// Write opens the temporary file on the first write.
func (c *chosenFile) Write(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	if c.tmp == nil {
		if c.err = c.open(); c.err != nil {
			return 0, c.err
		}
	}
	n, err := c.tmp.Write(p)
	if err != nil {
		c.err = errorf(500, "API-E-INTERNAL", "cannot write %s: %v", c.path, unwrapPath(err))
	}
	return n, c.err
}

// finish moves the temporary file to the chosen path when err is nil, and
// removes it otherwise. Without overwrite, a file that appeared at the
// path since resolveChosen is not replaced.
func (c *chosenFile) finish(err error) error {
	if c.tmp == nil && err == nil {
		err = c.open() // an empty file
	}
	if c.tmp == nil {
		return err
	}
	tmp := c.tmp.Name()
	defer func() { _ = os.Remove(tmp) }() // no-op once renamed or linked
	if err == nil {
		err = c.tmp.Sync()
	}
	if cerr := c.tmp.Close(); err == nil && cerr != nil {
		err = cerr
	}
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return err
		}
		return errorf(500, "API-E-INTERNAL", "cannot write %s: %v", c.path, unwrapPath(err))
	}
	// The file keeps the mode of the file it replaces; a new file is
	// readable by others like one a browser downloads.
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(c.path); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return errorf(500, "API-E-INTERNAL", "cannot write %s: %v", c.path, unwrapPath(err))
	}
	if c.overwrite {
		if err := os.Rename(tmp, c.path); err != nil {
			return errorf(500, "API-E-INTERNAL", "cannot write %s: %v", c.path, unwrapPath(err))
		}
		return nil
	}
	// A hard link fails when the path exists, so a file that appeared in
	// the meantime is kept. File systems without hard links fall back to
	// a check and a rename.
	switch err := os.Link(tmp, c.path); {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrExist):
		return existsErr(c.path)
	}
	if _, err := os.Lstat(c.path); err == nil {
		return existsErr(c.path)
	}
	if err := os.Rename(tmp, c.path); err != nil {
		return errorf(500, "API-E-INTERNAL", "cannot write %s: %v", c.path, unwrapPath(err))
	}
	return nil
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
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}
