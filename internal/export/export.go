// Package export writes the exports of a comparison result: the input
// digests, the CSV tables and the self-contained HTML report
// (specs/reports/exports.md). The JSON document is the result itself.
package export

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/parallel"
)

// HashInputs fills the SHA-256 digest of every input file of both sides,
// one file per task in parallel, and their modification times when
// withTimes is set (times change from one checkout to the next, so they
// are left out of reproducible outputs). A file that cannot be read any
// more keeps an empty digest.
func HashInputs(r *compare.Result, pool *parallel.Pool, withTimes bool) {
	if pool == nil {
		pool = parallel.New(1)
	}
	var files []*compare.FileInfo
	for _, side := range []string{"a", "b"} {
		in, ok := r.Inputs[side]
		if !ok {
			continue
		}
		for i := range in.Files {
			files = append(files, &in.Files[i])
		}
	}
	pool.For(len(files), func(i int) {
		f := files[i]
		if f.SHA256 == "" {
			f.SHA256 = digest(f.Path)
		}
		if withTimes {
			if fi, err := os.Stat(f.Path); err == nil {
				f.Modified = fi.ModTime().UTC().Format(time.RFC3339)
			}
		}
	})
}

func digest(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Stem is the file stem of the first entry file of a side, for default
// export names.
func Stem(r *compare.Result, side string) string {
	in := r.Inputs[side]
	for _, f := range in.Files {
		if f.Entry {
			base := f.Path[strings.LastIndexByte(f.Path, '/')+1:]
			if i := strings.LastIndexByte(base, '.'); i > 0 {
				base = base[:i]
			}
			return base
		}
	}
	return side
}

// FileName is the default export file name:
// nvn-<A stem>-vs-<B stem>-<YYYYMMDD-HHMM>.<ext>.
func FileName(r *compare.Result, t time.Time, ext string) string {
	clean := func(s string) string {
		return strings.Map(func(c rune) rune {
			if c < 0x20 || c == '"' || c == '/' || c == '\\' {
				return '_'
			}
			return c
		}, s)
	}
	return fmt.Sprintf("nvn-%s-vs-%s-%s.%s", clean(Stem(r, "a")), clean(Stem(r, "b")), t.Format("20060102-1504"), ext)
}
