package parse

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/detect"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/parse/spef"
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
	// para describes the file for parasitic reduction.
	para        *para.File
	spectrePara *para.File
	// spef is the header of a SPEF file.
	spef *spef.Header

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

	// assumed is the context the chunk was parsed with. The chunk sets
	// endLang (endNet) when it changes the language (the DSPF section);
	// sectionDependent is set when its result depends on the DSPF section in
	// effect at its start.
	assumed          chunkCtx
	langFixed        bool
	endLang          ir.Dialect
	sectionFixed     bool
	endSection       bool
	sectionDependent bool
	// endPending is set when an if or else of Spectre waits for its body
	// at the end of the chunk; blocks when the chunk holds an if, an else
	// or a function.
	endPending bool
	blocks     bool
}

// chunkCtx is the part of the parse state a chunk depends on: the language
// in effect, in DSPF files whether a net section is in effect, and whether
// an if or else of Spectre waits for its body.
type chunkCtx struct {
	lang    ir.Dialect
	section bool
	pending bool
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
	st, statErr := os.Stat(k.path)
	if statErr != nil {
		st = nil
	} else {
		r.modTime = st.ModTime()
	}
	if o.Seen != nil {
		o.Seen(k.path, st)
	}
	sf, err := source.Open(k.path)
	if err != nil {
		r.err = err
		return r
	}
	defer func() { _ = sf.Close() }()
	r.size, r.gzip = sf.Size, sf.Gzip
	o.Progress.Files.Add(1)
	o.Progress.Bytes.Add(sf.Size)
	defer func() {
		o.Progress.FilesDone.Add(1)
		if sf.Gzip {
			o.Progress.BytesDone.Add(sf.Size)
		}
	}()
	head, err := sf.Head(detect.HeadSize)
	if err != nil {
		r.err = err
		return r
	}
	defer func() { bareLibs(r.chunks); spectreBlocks(r.chunks) }()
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
	if r.dialect == ir.SPEF {
		readSPEF(o, sf, r, head)
		return r
	}
	init := chunkCtx{lang: r.dialect}
	pc := &chunkParser{o: o, r: r, entry: k.entry}
	pc.prepare(head)
	if o.Cancelled() {
		r.err = o.Ctx.Err()
		return r
	}

	if sf.Gzip {
		res, err := gzipPass(o, sf, nil, func(c source.Chunk) chunkResult { return pc.parse(c, assumedCtx(c.Index, init)) })
		if err != nil {
			r.err = fmt.Errorf("decompression failed: %w", err)
			return r
		}
		r.chunks = res
		if redo := contexts(r.chunks, init); len(redo) > 0 {
			o.Progress.Reparsed.Add(int64(len(redo)))
			res, err := gzipPass(o, sf, redo, func(c source.Chunk) chunkResult { return pc.parse(c, redo[c.Index]) })
			if err != nil {
				r.err = fmt.Errorf("decompression failed: %w", err)
				return r
			}
			for i := range redo {
				r.chunks[i] = res[i]
			}
		}
		return r
	}

	n := source.NominalChunks(sf.Size, o.ChunkSize)
	r.chunks = make([]chunkResult, n)
	errs := make([]error, n)
	ra := sf.ReaderAt()
	read := func(i int, ctx chunkCtx) {
		if o.Cancelled() {
			errs[i] = o.Ctx.Err()
			return
		}
		// Statements copy their text: the chunk buffer is free once the
		// chunk is parsed.
		bp := chunkBuffers.Get().(*[]byte)
		defer chunkBuffers.Put(bp)
		c, err := source.ReadChunkInto(*bp, ra, sf.Size, i, o.ChunkSize)
		if err != nil {
			errs[i] = err
			return
		}
		if cap(c.Data) > cap(*bp) && cap(c.Data) <= 2*int(o.ChunkSize)+1<<20 {
			*bp = c.Data[:0]
		}
		r.chunks[i] = pc.parse(c, ctx)
	}
	o.Pool.For(n, func(i int) {
		read(i, assumedCtx(i, init))
		o.Progress.BytesDone.Add(min(o.ChunkSize, sf.Size-int64(i)*o.ChunkSize))
	})
	if redo := contexts(r.chunks, init); len(redo) > 0 {
		o.Progress.Reparsed.Add(int64(len(redo)))
		idx := make([]int, 0, len(redo))
		for i := range redo {
			idx = append(idx, i)
		}
		sort.Ints(idx)
		o.Pool.For(len(idx), func(j int) { read(idx[j], redo[idx[j]]) })
	}
	if err := errors.Join(errs...); err != nil {
		r.err = err
	}
	return r
}

// bareLibs turns the Eldo ".lib name" statements that an .endl closes
// into section definitions; the others include a file. The .endl closes
// the last such statement with its name, or, without a name, the last one
// that does not look like a path.
func bareLibs(chunks []chunkResult) {
	var open []*item.Item // bare .lib statements since the last section
	for i := range chunks {
		for _, it := range chunks[i].items {
			switch {
			case it.Kind == item.Include && it.BareLib:
				open = append(open, it)
			case it.Kind == item.LibDef:
				open = open[:0]
			case it.Kind == item.Endl:
				if def := closedBy(open, it.Name); def != nil {
					def.Kind, def.Name, def.Path, def.Dialect = item.LibDef, def.Path, "", ""
				}
				open = open[:0]
			}
		}
	}
}

func closedBy(open []*item.Item, name string) *item.Item {
	for i := len(open) - 1; i >= 0 && name != ""; i-- {
		if strings.EqualFold(open[i].Path, name) {
			return open[i]
		}
	}
	for i := len(open) - 1; i >= 0; i-- {
		if !strings.ContainsAny(open[i].Path, "./") {
			return open[i]
		}
	}
	if len(open) == 0 {
		return nil
	}
	return open[len(open)-1]
}

// chunkBuffers recycles chunk buffers between chunks and files.
var chunkBuffers = sync.Pool{New: func() any { return new([]byte) }}

// assumedCtx is the context chunk i is first parsed with, before the
// real one is known: that of the start of the file, but inside a net
// section for the later chunks of a DSPF file (the field has no effect in
// the others). Nearly all of a large DSPF file is net sections, whose
// parasitic elements must be reduced by the first parse: taken for
// designed elements, they would all be in memory until the second one.
func assumedCtx(i int, init chunkCtx) chunkCtx {
	if i > 0 {
		init.section = true
	}
	return init
}

// contexts computes, in chunk order, the context in effect at the start of
// every chunk, and returns the chunks that were parsed with another
// context than their real one and must be parsed again. The end context of
// a chunk does not depend on its start context when the chunk changes it
// (a language switch, a DSPF section marker), so this pass needs no
// re-parse to go on.
func contexts(chunks []chunkResult, init chunkCtx) map[int]chunkCtx {
	redo := map[int]chunkCtx{}
	ctx := init
	for i := range chunks {
		c := &chunks[i]
		if c.empty {
			continue
		}
		if c.assumed.lang != ctx.lang || (c.sectionDependent && c.assumed.section != ctx.section) || c.assumed.pending != ctx.pending {
			redo[i] = ctx
		}
		if c.langFixed {
			ctx.lang = c.endLang
		}
		if c.sectionFixed {
			ctx.section = c.endSection
		}
		if len(c.items) > 0 {
			ctx.pending = c.endPending
		}
	}
	return redo
}

// gzipPass decompresses a gzip file in one stream and parses its chunks in
// parallel; with only set, only those chunks are parsed.
func gzipPass(o *Options, sf *source.File, only map[int]chunkCtx, parse func(source.Chunk) chunkResult) ([]chunkResult, error) {
	return gzipPassAligned(o, sf, only, source.AlignStart, parse)
}

// gzipPassAligned is gzipPass with another chunk alignment rule.
func gzipPassAligned(o *Options, sf *source.File, only map[int]chunkCtx, align source.Aligner, parse func(source.Chunk) chunkResult) ([]chunkResult, error) {
	ch := make(chan source.Chunk, o.Pool.Workers())
	errc := make(chan error, 1)
	go func() { errc <- sf.GzipChunksAligned(o.ChunkSize, ch, align, nil) }()
	var mu sync.Mutex
	results := map[int]chunkResult{}
	count := 0
	tasks := make(chan func())
	go func() {
		for c := range ch {
			c := c
			count++
			if only != nil {
				if _, ok := only[c.Index]; !ok {
					continue
				}
			}
			tasks <- func() {
				cr := parse(c)
				mu.Lock()
				results[c.Index] = cr
				mu.Unlock()
			}
		}
		close(tasks)
	}()
	o.Pool.Each(tasks)
	if err := <-errc; err != nil {
		return nil, err
	}
	out := make([]chunkResult, count)
	for i := range out {
		out[i] = results[i]
	}
	return out, nil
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
	if it.Para != nil {
		it.Para.Shift(func(l *ir.Loc) { fixLoc(l, id, base) })
	}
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
	for i := range it.Options {
		fixLoc(&it.Options[i].Loc, id, base)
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
	for i := range it.Locs {
		fixLoc(&it.Locs[i], id, base)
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
