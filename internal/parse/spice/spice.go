// Package spice parses SPICE family statements (spice, hspice, eldo, cdl)
// into items (specs/parsing/dialects/).
package spice

import (
	"slices"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/lex"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/units"
)

// TitleMode is the title-line rule for a chunk (REQ-PAR-010).
type TitleMode uint8

// Title modes. TitleNone applies to every chunk but the first chunk of an
// entry file of dialect spice, hspice or eldo.
const (
	TitleNone TitleMode = iota
	TitleAuto
	TitleAlways
)

// LexFlags returns the lexical flags of a dialect.
func LexFlags(d ir.Dialect) lex.Flags {
	switch d {
	case ir.HSpice:
		return lex.Flags{Dollar: true}
	case ir.Eldo:
		return lex.Flags{Bang: true}
	case ir.CDL:
		return lex.Flags{Dollar: true, CDL: true}
	case ir.DSPF:
		return lex.Flags{Dollar: true, DSPF: true}
	}
	return lex.Flags{Dollar: true, Semicolon: true}
}

// Family returns the number family of a dialect.
func Family(d ir.Dialect) units.Family {
	switch d {
	case ir.HSpice:
		return units.HSPICE
	case ir.Spectre:
		return units.Spectre
	}
	return units.SPICE
}

// Options of a chunk parse.
type Options struct {
	Dialect ir.Dialect
	Title   TitleMode
	// Reducer reduces parasitic elements; nil keeps every element.
	Reducer *para.Reducer
	// DSPF is the DSPF section state of a DSPF file, updated by the parse.
	DSPF *DSPFState
}

// DSPFState is the DSPF net section state of a chunk: Section is set
// inside a *|NET section (at the start of the chunk, then as the chunk
// goes); Marker is set once the chunk changed it; Dependent is set when an
// element before the first marker would be classified otherwise in the
// other state, so that the chunk must be parsed again if its start state
// was wrong.
type DSPFState struct {
	Section   bool
	Marker    bool
	Dependent bool
}

func (s *DSPFState) set(section bool) {
	s.Section, s.Marker = section, true
}

type chunkParser struct {
	o     Options
	fam   units.Family
	items []*item.Item
	toks  []lex.Token // scratch buffer for element tokens
	words []lex.Token // scratch buffer for positional tokens
	nodes []string    // scratch buffer for the nodes of the current element
	// pending is the scratch buffer of the R, C, L tokens after the nodes.
	pending []string
	// elems backs the runs of the chunk: one allocation for all elements;
	// each run is a sub-slice whose capacity ends at its last element.
	elems    []ir.Element
	runStart int
}

// ParseChunk parses the statements of a chunk. Locations are relative to
// the chunk: lines start at 0 and the file is ir.NoFile, until the
// assembler fixes them up.
func ParseChunk(data []byte, o Options) []*item.Item {
	p := &chunkParser{o: o, fam: Family(o.Dialect)}
	bp := statements.Get().(*[]lex.Statement)
	sts := lex.SplitInto(*bp, data, LexFlags(o.Dialect))
	defer func() {
		clear(sts) // drop the texts before the buffer is reused
		*bp = sts[:0]
		statements.Put(bp)
	}()
	// Most statements of an extraction output are parasitic elements,
	// which are reduced, not stored: the element buffer grows as needed
	// instead of holding one element per statement.
	p.elems = make([]ir.Element, 0, min(len(sts), 256))
	for i, st := range sts {
		if i == 0 && st.Line == 0 && o.Title != TitleNone && p.title(st) {
			continue
		}
		p.statement(st)
	}
	p.closeRun()
	item.Rebase(p.items, p.elems)
	item.Compact(p.items, p.elems)
	return p.items
}

// statements recycles the statement buffers of chunks.
var statements = sync.Pool{New: func() any { return new([]lex.Statement) }}

// closeRun gives the current run its elements.
func (p *chunkParser) closeRun() {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == item.Run {
		p.items[n-1].Elements = p.elems[p.runStart:len(p.elems):len(p.elems)]
	}
	p.runStart = len(p.elems)
}

func relLoc(st lex.Statement) ir.Loc {
	return ir.Loc{File: ir.NoFile, Line: st.Line, Col: st.Col, EndLine: st.EndLine}
}

// run returns the current run item, starting one when needed.
func (p *chunkParser) run() *item.Item {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == item.Run {
		return p.items[n-1]
	}
	p.closeRun()
	it := &item.Item{Kind: item.Run}
	p.items = append(p.items, it)
	return it
}

func (p *chunkParser) diag(code string, loc ir.Loc, format string, a ...any) {
	p.run().Diags.Addf(code, &loc, format, a...)
}

func (p *chunkParser) add(it item.Item) *item.Item {
	p.closeRun()
	ip := &it
	p.items = append(p.items, ip)
	return ip
}

// title decides whether the first statement is a title line.
func (p *chunkParser) title(st lex.Statement) bool {
	if st.Directive || st.Err != lex.NoError || st.Text == "" {
		return false
	}
	if p.o.Title == TitleAuto {
		if strings.HasPrefix(st.Text, ".") || st.EndLine != st.Line {
			return false
		}
		var scratch ir.Diags
		if e, ok := p.element(st, &scratch); ok && validForTitleRule(e, p.fam) && scratch.Len() == 0 {
			return false
		}
	}
	loc := relLoc(st)
	it := p.add(item.Item{Kind: item.Title, Loc: loc, Text: st.Text})
	it.Diags.Addf("LEX-I-TITLE", &loc, "first line treated as title: %q", st.Text)
	return true
}

func (p *chunkParser) statement(st lex.Statement) {
	loc := relLoc(st)
	switch st.Err {
	case lex.TooLong:
		p.diag("LEX-E-LINE-TOO-LONG", loc, "statement longer than %d bytes; skipped", lex.MaxStatement)
		return
	case lex.Unbalanced:
		p.diag("LEX-E-UNBALANCED", loc, "unbalanced quote or brace; statement skipped")
		return
	case lex.OrphanContinuation:
		p.diag("LEX-W-CONTINUATION", loc, "continuation line without a statement; ignored")
		return
	}
	if st.Directive {
		if strings.HasPrefix(st.Text, "|") {
			p.dspfRecord(st, loc)
			return
		}
		p.cdlDirective(st, loc)
		return
	}
	if st.Text == "" {
		return
	}
	c := st.Text[0]
	switch {
	case c == '.':
		if p.o.DSPF != nil {
			if kw := dotKeyword(st.Text); kw == "subckt" || kw == "ends" || kw == "eom" || kw == "macro" {
				p.o.DSPF.set(false)
			}
		}
		p.dot(st, loc)
	case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		var d ir.Diags
		e, ok := p.element(st, &d)
		r := p.run()
		r.Diags.Append(&d)
		if ok && !p.parasitic(&e, r) {
			// The nodes are in the scratch buffer until the element is kept.
			e.Nodes = slices.Clone(e.Nodes)
			e.Pending = slices.Clone(e.Pending)
			p.elems = append(p.elems, e)
		}
	default:
		p.diag("PAR-E-SYNTAX", loc, "statement could not be parsed: %q", Clip(st.Text))
	}
}

// Clip shortens a statement for a diagnostic message.
func Clip(s string) string {
	if len(s) > 60 {
		return s[:57] + "..."
	}
	return s
}
