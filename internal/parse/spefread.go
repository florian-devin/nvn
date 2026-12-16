package parse

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/parse/spef"
	"github.com/florian-devin/nvn/internal/source"
)

// spefMaxPrefix overrides spef.DefaultMaxPrefix in tests.
var spefMaxPrefix int

// spefChunk is the SPEF part of a chunk result: the state at its end and
// the lines before its first anchor (REQ-DIA-016).
type spefChunk struct {
	res   spef.Result
	known bool // parsed with its real start state
	// alt is the parse for a start inside a /* */ comment, made when the
	// chunk closes a comment; nil otherwise (the whole chunk is then a
	// comment for such a start).
	alt *spef.Result
}

// readSPEF parses a SPEF file (specs/parsing/dialects/spef.md): the name
// map in a first pass over the chunks that hold it, then every chunk from
// its first anchor, then the lines before the anchors once the state at
// every chunk start is known.
func readSPEF(o *Options, sf *source.File, r *fileResult, head []byte) {
	h := spef.ReadHeader(head)
	r.spef = &h
	f := &para.File{DSPF: true, Delim: h.Delim}
	sp := *f
	sp.Spectre, sp.DSPF = true, false
	r.para, r.spectrePara = f, &sp
	rd := &para.Reducer{Rules: &o.rules, File: f}
	var m *spef.Map
	if h.NameMap {
		var err error
		if m, err = spefNameMap(o, sf, head); err != nil {
			r.err = err
			return
		}
	}
	parse := func(c source.Chunk, start spef.State, known bool) (chunkResult, spefChunk) {
		cr := chunkResult{start: c.Start, empty: len(c.Data) == 0}
		if cr.empty {
			return cr, spefChunk{known: true}
		}
		cr.lines = source.ScanLines(c)
		cr.openLine = c.Data[len(c.Data)-1] != '\n'
		known = known || c.Index == 0
		res := spef.ParseChunk(c.Data, &spef.Options{Header: &h, Map: m, Reducer: rd, Start: start, Known: known, MaxPrefix: spefMaxPrefix})
		cr.items = res.Items
		s := spefChunk{res: res, known: known}
		if !known && bytes.Contains(c.Data, []byte("*/")) {
			alt := spef.ParseChunk(c.Data, &spef.Options{Header: &h, Map: m, Reducer: rd, StartComment: true, MaxPrefix: spefMaxPrefix})
			s.alt = &alt
		}
		return cr, s
	}
	var sc []spefChunk
	if sf.Gzip {
		var err error
		r.chunks, sc, err = spefGzipPass(o, sf, nil, parse)
		if err != nil {
			r.err = fmt.Errorf("decompression failed: %w", err)
			return
		}
	} else {
		n := source.NominalChunks(sf.Size, o.ChunkSize)
		r.chunks = make([]chunkResult, n)
		sc = make([]spefChunk, n)
		errs := make([]error, n)
		ra := sf.ReaderAt()
		o.Pool.For(n, func(i int) {
			if o.Cancelled() {
				errs[i] = o.Ctx.Err()
				return
			}
			c, err := source.ReadChunkAligned(nil, ra, sf.Size, i, o.ChunkSize, source.AlignLine)
			if err != nil {
				errs[i] = err
				return
			}
			r.chunks[i], sc[i] = parse(c, spef.State{}, false)
			o.Progress.BytesDone.Add(min(o.ChunkSize, sf.Size-int64(i)*o.ChunkSize))
		})
		if err := errors.Join(errs...); err != nil {
			r.err = err
			return
		}
	}

	// The state at every chunk start, in chunk order.
	reparse := func(only map[int]spef.State) error {
		if len(only) == 0 {
			return nil
		}
		if sf.Gzip {
			crs, scs, err := spefGzipPass(o, sf, only, func(c source.Chunk, _ spef.State, _ bool) (chunkResult, spefChunk) {
				return parse(c, only[c.Index], true)
			})
			if err != nil {
				return fmt.Errorf("decompression failed: %w", err)
			}
			for i := range only {
				r.chunks[i], sc[i] = crs[i], scs[i]
			}
			return nil
		}
		idx := make([]int, 0, len(only))
		for i := range only {
			idx = append(idx, i)
		}
		errs := make([]error, len(idx))
		ra := sf.ReaderAt()
		o.Pool.For(len(idx), func(j int) {
			i := idx[j]
			c, err := source.ReadChunkAligned(nil, ra, sf.Size, i, o.ChunkSize, source.AlignLine)
			if err != nil {
				errs[j] = err
				return
			}
			r.chunks[i], sc[i] = parse(c, only[i], true)
		})
		return errors.Join(errs...)
	}
	type job struct {
		i     int
		start spef.State
	}
	var prefixes []job
	redo := map[int]spef.State{}
	ctx := spef.State{}
	for i := range sc {
		if r.chunks[i].empty {
			continue
		}
		s := &sc[i]
		if s.known {
			ctx = s.res.End
			continue
		}
		start := ctx
		if start.Comment {
			// The chunk starts inside a /* */ comment: the parse that
			// assumed it.
			if s.alt == nil {
				s.alt = &spef.Result{End: spef.State{Comment: true}} // all comment
			}
			s.res, s.alt = *s.alt, nil
			r.chunks[i].items = s.res.Items
		}
		// Lines of a name map or of a skipped section give no item: a long
		// prefix there needs no second read.
		quiet := start.Sect == spef.NameMap || start.Sect == spef.Skip
		switch {
		case s.res.Anchored:
			if s.res.Overflow && !quiet {
				redo[i] = start
			} else if len(s.res.Prefix) > 0 {
				prefixes = append(prefixes, job{i, start})
			}
			ctx = s.res.End
		default:
			if s.res.Overflow {
				if !quiet {
					redo[i] = start
				}
			} else {
				prefixes = append(prefixes, job{i, start})
			}
			end := spef.State{Sect: start.Sect, Net: start.Net, Comment: s.res.End.Comment}
			if s.res.Sub {
				end.Sect = s.res.End.Sect
			}
			ctx = end
		}
	}
	o.Pool.For(len(prefixes), func(j int) {
		p := prefixes[j]
		s := &sc[p.i]
		res := spef.ParseChunk(s.res.Prefix, &spef.Options{Header: &h, Map: m, Reducer: rd, Start: p.start, Known: true})
		r.chunks[p.i].items = append(res.Items, r.chunks[p.i].items...)
		s.res.Prefix = nil
	})
	if err := reparse(redo); err != nil {
		r.err = err
	}
}

// spefGzipPass decompresses a gzip SPEF file in one stream, cut at line
// starts, and parses its chunks in parallel; with only set, only those
// chunks are parsed.
func spefGzipPass(o *Options, sf *source.File, only map[int]spef.State,
	parse func(source.Chunk, spef.State, bool) (chunkResult, spefChunk)) ([]chunkResult, []spefChunk, error) {
	scs := map[int]spefChunk{}
	var mu sync.Mutex
	crs, err := gzipPassAligned(o, sf, onlyKeys(only), source.AlignLine, func(c source.Chunk) chunkResult {
		cr, s := parse(c, spef.State{}, false)
		mu.Lock()
		scs[c.Index] = s
		mu.Unlock()
		return cr
	})
	if err != nil {
		return nil, nil, err
	}
	out := make([]spefChunk, len(crs))
	for i := range out {
		if s, ok := scs[i]; ok {
			out[i] = s
		} else {
			out[i] = spefChunk{known: true}
		}
	}
	return crs, out, nil
}

func onlyKeys(m map[int]spef.State) map[int]chunkCtx {
	if m == nil {
		return nil
	}
	out := make(map[int]chunkCtx, len(m))
	for i := range m {
		out[i] = chunkCtx{}
	}
	return out
}

// spefNameMap reads the name map (REQ-DIA-011, REQ-DIA-016): the chunks
// from the one that holds *NAME_MAP, a batch per round on all workers,
// until the chunk where the map ends.
func spefNameMap(o *Options, sf *source.File, head []byte) (*spef.Map, error) {
	mapOff := spef.FindNameMap(head)
	if mapOff < 0 {
		return nil, nil
	}
	// Every chunk is scanned for a start outside and, when it closes a
	// comment, inside a /* */ comment; the scans are chosen in chunk
	// order (REQ-DIA-016).
	type scanned struct {
		es    [2][]spef.Entry
		ended [2]bool
		end   [2]bool // comment state at the end
	}
	scan := func(c source.Chunk) scanned {
		var s scanned
		end := c.Start + int64(len(c.Data))
		if end <= mapOff {
			// Before the map, in the head: the comment state is known.
			s.end[0] = spef.CommentAt(head, end)
			s.end[1] = s.end[0]
			return s
		}
		started := c.Start > mapOff
		if !started {
			// The chunk of the *NAME_MAP line starts in the head.
			in := spef.CommentAt(head, c.Start)
			s.es[0], s.ended[0], s.end[0] = spef.ScanNameMap(c.Data, false, in)
			s.es[1], s.ended[1], s.end[1] = s.es[0], s.ended[0], s.end[0]
			return s
		}
		s.es[0], s.ended[0], s.end[0] = spef.ScanNameMap(c.Data, started, false)
		if bytes.Contains(c.Data, []byte("*/")) {
			s.es[1], s.ended[1], s.end[1] = spef.ScanNameMap(c.Data, started, true)
		} else {
			s.end[1] = true // all comment
		}
		return s
	}
	var parts [][]spef.Entry
	comment := false
	// take adds the scan of the next chunk; it reports the end of the map.
	take := func(s scanned) bool {
		h := 0
		if comment {
			h = 1
		}
		parts = append(parts, s.es[h])
		comment = s.end[h]
		return s.ended[h]
	}
	batch := max(o.Pool.Workers(), 1)
	if sf.Gzip {
		ch := make(chan source.Chunk, batch)
		stop := make(chan struct{})
		errc := make(chan error, 1)
		go func() { errc <- sf.GzipChunksAligned(o.ChunkSize, ch, source.AlignLine, stop) }()
		ended := false
		for !ended {
			var cs []source.Chunk
			for c := range ch {
				cs = append(cs, c)
				if len(cs) == batch {
					break
				}
			}
			if len(cs) == 0 {
				break
			}
			ss := make([]scanned, len(cs))
			o.Pool.For(len(cs), func(j int) { ss[j] = scan(cs[j]) })
			for j := range ss {
				if take(ss[j]) {
					ended = true
					break
				}
			}
		}
		close(stop)
		for range ch {
		}
		if err := <-errc; err != nil {
			return nil, fmt.Errorf("decompression failed: %w", err)
		}
		return spef.NewMap(parts), nil
	}
	n := source.NominalChunks(sf.Size, o.ChunkSize)
	ra := sf.ReaderAt()
	first := int(mapOff / o.ChunkSize)
	for k := first; k < n; k += batch {
		cnt := min(batch, n-k)
		ss := make([]scanned, cnt)
		errs := make([]error, cnt)
		o.Pool.For(cnt, func(j int) {
			c, err := source.ReadChunkAligned(nil, ra, sf.Size, k+j, o.ChunkSize, source.AlignLine)
			if err != nil {
				errs[j] = err
				return
			}
			ss[j] = scan(c)
		})
		if err := errors.Join(errs...); err != nil {
			return nil, err
		}
		for j := range ss {
			if take(ss[j]) {
				return spef.NewMap(parts), nil
			}
		}
	}
	return spef.NewMap(parts), nil
}
