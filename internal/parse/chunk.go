package parse

import (
	"bytes"
	"strings"

	"github.com/florian-devin/nvn/internal/detect"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/para"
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
	// reducers for the SPICE and the Spectre parts.
	spiceRed, spectreRed *para.Reducer
}

// prepare reads what every chunk needs from the head of the file: the
// dialect of its SPICE parts, the extraction banner and the DSPF
// delimiter.
func (pc *chunkParser) prepare(head []byte) {
	pc.spice = spiceDialectOf(pc.r.dialect)
	f := &para.File{Banner: detect.ExtractionBanner(head), Magic: detect.MagicBanner(head), DSPF: pc.r.dialect == ir.DSPF, Delim: ':'}
	if f.DSPF {
		if d := dspfHeader(head, "DELIMITER"); len(d) == 1 {
			f.Delim = d[0]
		}
	}
	sf := *f
	sf.Spectre, sf.DSPF = true, false
	pc.r.para, pc.r.spectrePara = f, &sf
	pc.spiceRed = &para.Reducer{Rules: &pc.o.rules, File: f}
	pc.spectreRed = &para.Reducer{Rules: &pc.o.rules, File: &sf}
}

// dspfHeader returns the value of a DSPF header record found in the head
// of a file ("*|DELIMITER :" → ":").
func dspfHeader(head []byte, kw string) string {
	for _, line := range bytes.Split(head, []byte("\n")) {
		t := bytes.TrimSpace(line)
		if !bytes.HasPrefix(t, []byte("*|")) {
			continue
		}
		k, v, _ := strings.Cut(string(t[2:]), " ")
		if strings.EqualFold(k, kw) {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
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
	var ds *spice.DSPFState
	if pc.r.dialect == ir.DSPF {
		ds = &spice.DSPFState{Section: ctx.section}
	}
	sws := langSwitches(c.Data, pc.spice)
	lang, off, line := ctx.lang, 0, int32(0)
	pending := ctx.pending
	for i := 0; i <= len(sws); i++ {
		end := len(c.Data)
		if i < len(sws) {
			end = sws[i].at
		}
		if end > off {
			sp := &spectre.Parser{Hook: pc.spectreParasitic, Pending: pending}
			items := pc.segment(c, c.Data[off:end], lang, off == 0, ds, sp)
			if lang == ir.Spectre {
				pending = sp.Pending
				cr.blocks = cr.blocks || sp.Blocks
			}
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
	cr.endPending = pending
	if ds != nil {
		cr.sectionFixed, cr.endSection, cr.sectionDependent = ds.Marker, ds.Section, ds.Dependent
	}
	return cr
}

// segment parses a part of a chunk written in one language.
func (pc *chunkParser) segment(c source.Chunk, data []byte, lang ir.Dialect, first bool, ds *spice.DSPFState, sp *spectre.Parser) []*item.Item {
	if lang == ir.Spectre {
		return sp.ParseChunk(data)
	}
	title := spice.TitleNone
	if first && c.Start == 0 && pc.entry {
		title = titleMode(lang, pc.o.TitleLine)
	}
	items := spice.ParseChunk(data, spice.Options{Dialect: lang, Title: title, Reducer: pc.spiceRed, DSPF: ds})
	for _, it := range items {
		if it.Kind == item.Include && it.Dialect == "" {
			it.Dialect = lang
		}
	}
	return items
}

// spectreParasitic classifies a Spectre resistor, capacitor or inductor
// primitive and reduces it when it is parasitic (REQ-PAR-035).
func (pc *chunkParser) spectreParasitic(e *ir.Element, run *item.Item) bool {
	var kind byte
	switch e.Master {
	case "resistor":
		kind = 'r'
	case "capacitor":
		kind = 'c'
	case "inductor":
		kind = 'l'
	}
	if kind == 0 || len(e.Nodes) != 2 {
		return true
	}
	rd := pc.spectreRed
	if !rd.Parasitic(e.Name, e.Nodes, true) {
		return true
	}
	if !rd.Rules.Fold && kind != 'c' {
		e.Parasitic = true
		return true
	}
	pe := &para.Element{Name: e.Name, Kind: kind, Nodes: [2]string{e.Nodes[0], e.Nodes[1]}, Loc: e.Loc}
	for _, p := range e.Params {
		switch {
		case p.Name == string(kind) || p.Name == "value":
			pe.Value = p.Value
		case p.Name == "m":
			pe.M, pe.HasM = p.Value, true
		}
	}
	if run.Para == nil {
		run.Para = &para.Run{}
	}
	rd.Add(run.Para, pe)
	return false
}
