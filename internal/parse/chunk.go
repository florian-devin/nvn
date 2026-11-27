package parse

import (
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/spectre"
	"github.com/florian-devin/nvn/internal/parse/spice"
	"github.com/florian-devin/nvn/internal/source"
)

// chunkParser parses the chunks of one file.
type chunkParser struct {
	o     *Options
	r     *fileResult
	entry bool
	spice ir.Dialect // dialect of the SPICE parts of the file
}

// prepare reads what every chunk needs from the head of the file.
func (pc *chunkParser) prepare(head []byte) {
	pc.spice = spiceDialectOf(pc.r.dialect)
}

// parse parses a chunk with the context in effect at its start. The chunk
// is split at its language switches; each part is parsed by the parser of
// its language.
func (pc *chunkParser) parse(c source.Chunk, ctx chunkCtx) chunkResult {
	cr := chunkResult{start: c.Start, empty: len(c.Data) == 0, assumed: ctx}
	if cr.empty {
		return cr
	}
	cr.lines = source.ScanLines(c)
	cr.openLine = c.Data[len(c.Data)-1] != '\n'
	sws := langSwitches(c.Data, pc.spice)
	lang, off, line := ctx.lang, 0, int32(0)
	for i := 0; i <= len(sws); i++ {
		end := len(c.Data)
		if i < len(sws) {
			end = sws[i].at
		}
		if end > off {
			items := pc.segment(c, c.Data[off:end], lang, off == 0)
			if line > 0 {
				for _, it := range items {
					fixItem(it, ir.NoFile, line)
				}
			}
			cr.items = append(cr.items, items...)
		}
		if i < len(sws) {
			lang, off, line = sws[i].lang, sws[i].off, sws[i].line
			cr.langFixed, cr.endLang = true, lang
		}
	}
	return cr
}

// segment parses a part of a chunk written in one language.
func (pc *chunkParser) segment(c source.Chunk, data []byte, lang ir.Dialect, first bool) []*item.Item {
	if lang == ir.Spectre {
		return spectre.ParseChunk(data, nil)
	}
	title := spice.TitleNone
	if first && c.Start == 0 && pc.entry {
		title = titleMode(lang, pc.o.TitleLine)
	}
	items := spice.ParseChunk(data, spice.Options{Dialect: lang, Title: title})
	for _, it := range items {
		if it.Kind == item.Include && it.Dialect == "" {
			it.Dialect = lang
		}
	}
	return items
}
