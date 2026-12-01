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
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/parallel"
)

// Digests caches the SHA-256 of files by path, size and modification
// time, so that a session hashes each input once. It is safe for
// concurrent use.
type Digests struct {
	mu sync.Mutex
	m  map[digestKey]string
}

type digestKey struct {
	path string
	size int64
	mod  int64
}

// get returns the digest of a file, from the cache while the file is
// unchanged.
func (c *Digests) get(path string, fi os.FileInfo) string {
	if c == nil || fi == nil {
		return digest(path)
	}
	k := digestKey{path, fi.Size(), fi.ModTime().UnixNano()}
	c.mu.Lock()
	d, ok := c.m[k]
	c.mu.Unlock()
	if ok {
		return d
	}
	d = digest(path)
	if d != "" {
		c.mu.Lock()
		if c.m == nil {
			c.m = map[digestKey]string{}
		}
		c.m[k] = d
		c.mu.Unlock()
	}
	return d
}

// HashInputs fills the SHA-256 digest of every input file of both sides,
// one file per task in parallel, and their modification times when
// withTimes is set (times change from one checkout to the next, so they
// are left out of reproducible outputs). A file that cannot be read any
// more keeps an empty digest. cache, when not nil, keeps the digests of
// unchanged files between calls.
func HashInputs(r *compare.Result, pool *parallel.Pool, withTimes bool, cache *Digests) {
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
		fi, err := os.Stat(f.Path)
		if err != nil {
			fi = nil
		}
		if f.SHA256 == "" {
			f.SHA256 = cache.get(f.Path, fi)
		}
		if withTimes && fi != nil {
			f.Modified = fi.ModTime().UTC().Format(time.RFC3339)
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
