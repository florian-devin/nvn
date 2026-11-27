package parse

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/detect"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/spice"
	"github.com/florian-devin/nvn/internal/source"
)

// fileResult is the context-free parse of one file: per-chunk items with
// chunk-relative locations.
type fileResult struct {
	path       string
	dialect    ir.Dialect
	confidence ir.Confidence
	scores     []detect.Score
	size       int64
	modTime    time.Time
	gzip       bool
	err        error
	chunks     []chunkResult

	fixOnce     sync.Once
	lines       int64
	checkpoints []ir.Checkpoint
}

type chunkResult struct {
	start int64
	empty bool
	items []*item.Item
	lines source.Lines
	base  int64 // 1-based line of the chunk's first line, set by fixup
	// openLine is set when the chunk does not end with '\n'.
	openLine bool
}

// fileKey identifies a parse: the same file read with another dialect or
// title rule is another parse.
type fileKey struct {
	path    string
	dialect ir.Dialect // forced or inherited dialect
	forced  bool
	entry   bool // entry files may have a title line
}

type future struct {
	done chan struct{}
	res  *fileResult
}

// files caches file parses; with several workers, parses start in the
// background as soon as an include is seen (prefetch).
type files struct {
	o     *Options
	mu    sync.Mutex
	cache map[fileKey]*future
}

func (fs *files) get(k fileKey) *fileResult {
	return fs.start(k, false).wait(fs, k)
}

// prefetch starts parsing a file in the background when several workers
// are available.
func (fs *files) prefetch(k fileKey) {
	if fs.o.Pool.Sequential() {
		return
	}
	fs.start(k, true)
}

func (fs *files) start(k fileKey, background bool) *future {
	fs.mu.Lock()
	f, ok := fs.cache[k]
	if !ok {
		f = &future{done: make(chan struct{})}
		fs.cache[k] = f
	}
	fs.mu.Unlock()
	if !ok && background {
		go func() {
			f.res = readFile(fs.o, k)
			close(f.done)
		}()
	} else if !ok {
		f.res = readFile(fs.o, k)
		close(f.done)
	}
	return f
}

func (f *future) wait(*files, fileKey) *fileResult {
	<-f.done
	return f.res
}

// readFile opens, detects and parses a file in parallel chunks.
func readFile(o *Options, k fileKey) *fileResult {
	r := &fileResult{path: k.path}
	sf, err := source.Open(k.path)
	if err != nil {
		r.err = err
		return r
	}
	defer func() { _ = sf.Close() }()
	if st, err := os.Stat(k.path); err == nil {
		r.modTime = st.ModTime()
	}
	r.size, r.gzip = sf.Size, sf.Gzip
	head, err := sf.Head(detect.HeadSize)
	if err != nil {
		r.err = err
		return r
	}
	det := detect.Detect(head, k.path)
	r.scores = det.Scores
	switch {
	case k.forced:
		r.dialect, r.confidence = k.dialect, ir.Forced
	case det.Confidence == ir.Detected:
		r.dialect, r.confidence = det.Dialect, ir.Detected
	case k.dialect != "":
		// Not confident: inherit the dialect of the including statement.
		r.dialect, r.confidence = k.dialect, ir.Assumed
	default:
		r.dialect, r.confidence = det.Dialect, ir.Assumed
	}
	if !r.dialect.SpiceFamily() || r.dialect == ir.DSPF {
		return r // read from M3; reported by the assembler
	}

	parseChunk := func(c source.Chunk) chunkResult {
		cr := chunkResult{start: c.Start, empty: len(c.Data) == 0}
		if cr.empty {
			return cr
		}
		cr.lines = source.ScanLines(c)
		cr.openLine = c.Data[len(c.Data)-1] != '\n'
		title := spice.TitleNone
		if c.Start == 0 && k.entry {
			title = titleMode(r.dialect, o.TitleLine)
		}
		cr.items = spice.ParseChunk(c.Data, spice.Options{Dialect: r.dialect, Title: title})
		return cr
	}

	if sf.Gzip {
		ch := make(chan source.Chunk, o.Pool.Workers())
		errc := make(chan error, 1)
		go func() { errc <- sf.GzipChunks(o.ChunkSize, ch) }()
		var mu sync.Mutex
		results := map[int]chunkResult{}
		tasks := make(chan func())
		go func() {
			for c := range ch {
				c := c
				tasks <- func() {
					cr := parseChunk(c)
					mu.Lock()
					results[c.Index] = cr
					mu.Unlock()
				}
			}
			close(tasks)
		}()
		o.Pool.Each(tasks)
		if err := <-errc; err != nil {
			r.err = fmt.Errorf("decompression failed: %w", err)
			return r
		}
		r.chunks = make([]chunkResult, len(results))
		for i := range r.chunks {
			r.chunks[i] = results[i]
		}
		return r
	}

	n := source.NominalChunks(sf.Size, o.ChunkSize)
	r.chunks = make([]chunkResult, n)
	errs := make([]error, n)
	ra := sf.ReaderAt()
	o.Pool.For(n, func(i int) {
		c, err := source.ReadChunk(ra, sf.Size, i, o.ChunkSize)
		if err != nil {
			errs[i] = err
			return
		}
		r.chunks[i] = parseChunk(c)
	})
	if err := errors.Join(errs...); err != nil {
		r.err = err
	}
	return r
}

// fixup turns chunk-relative locations into file locations: line numbers
// from the per-chunk line counts, and the file ID. It runs once per file,
// in parallel over chunks, and also builds the line checkpoints.
func (r *fileResult) fixup(pool interface{ For(int, func(int)) }, id ir.FileID) {
	r.fixOnce.Do(func() {
		line := int64(1)
		prevLast := int64(-1)
		for i := range r.chunks {
			c := &r.chunks[i]
			if c.empty {
				continue
			}
			c.base = line
			r.checkpoints = append(r.checkpoints, toIR(source.FirstLineCheckpoints(prevLast, c.start, line))...)
			for _, cp := range c.lines.Checkpoints {
				r.checkpoints = append(r.checkpoints, ir.Checkpoint{Offset: cp.Offset, Line: cp.Line + line})
			}
			line += c.lines.Newlines
			prevLast = c.lines.LastLineStart
		}
		r.lines = line - 1
		for i := len(r.chunks) - 1; i >= 0; i-- {
			if !r.chunks[i].empty {
				if r.chunks[i].openLine {
					r.lines++ // a last line without '\n' still counts
				}
				break
			}
		}
		pool.For(len(r.chunks), func(i int) {
			c := &r.chunks[i]
			for j := range c.items {
				fixItem(c.items[j], id, int32(c.base))
			}
		})
	})
}

func toIR(cps []source.Checkpoint) []ir.Checkpoint {
	out := make([]ir.Checkpoint, len(cps))
	for i, c := range cps {
		out[i] = ir.Checkpoint{Offset: c.Offset, Line: c.Line}
	}
	return out
}

func fixLoc(l *ir.Loc, id ir.FileID, base int32) {
	l.File = id
	l.Line += base
	l.EndLine += base
}

func fixItem(it *item.Item, id ir.FileID, base int32) {
	fixLoc(&it.Loc, id, base)
	for i := range it.Elements {
		e := &it.Elements[i]
		fixLoc(&e.Loc, id, base)
		for j := range e.Params {
			fixLoc(&e.Params[j].Loc, id, base)
		}
	}
	for i := range it.Params {
		fixLoc(&it.Params[i].Loc, id, base)
	}
	if it.Model != nil {
		fixLoc(&it.Model.Loc, id, base)
		for j := range it.Model.Params {
			fixLoc(&it.Model.Params[j].Loc, id, base)
		}
	}
	if it.Func != nil {
		fixLoc(&it.Func.Loc, id, base)
	}
	for i := range it.Diags.List {
		if l := it.Diags.List[i].Loc; l != nil {
			fixLoc(l, id, base)
		}
	}
}

// titleMode is the title-line rule of an entry file (REQ-PAR-010).
func titleMode(d ir.Dialect, opt string) spice.TitleMode {
	if d != ir.Spice && d != ir.HSpice && d != ir.Eldo {
		return spice.TitleNone
	}
	switch opt {
	case "always":
		return spice.TitleAlways
	case "never":
		return spice.TitleNone
	}
	return spice.TitleAuto
}
