// Package spectre parses statements in Spectre native syntax into items
// (specs/parsing/dialects/spectre.md).
package spectre

import (
	"strings"

	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/lex"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/spice"
	"github.com/florian-devin/nvn/internal/units"
)

// Primitives are the built-in Spectre components that an instance may use
// as its master, with their device kind (specs/parsing/device-classification.md#spectre-masters).
var Primitives = map[string]ir.DeviceKind{
	"resistor": ir.KindRes, "capacitor": ir.KindCap, "inductor": ir.KindInd,
	"mutual_inductor": ir.KindMutual, "vsource": ir.KindVSrc, "isource": ir.KindISrc,
	"vcvs": ir.KindCtrl, "vccs": ir.KindCtrl, "ccvs": ir.KindCtrl, "cccs": ir.KindCtrl,
	"pvcvs": ir.KindCtrl, "pvccs": ir.KindCtrl, "pccvs": ir.KindCtrl, "pcccs": ir.KindCtrl,
	"diode": ir.KindDiode, "bsource": ir.KindOther, "switch": ir.KindOther,
	"port": ir.KindOther, "iprobe": ir.KindOther, "transformer": ir.KindOther,
	"dcfeed": ir.KindOther, "dcblock": ir.KindOther, "nport": ir.KindOther,
	"tline": ir.KindOther, "delay": ir.KindOther, "relay": ir.KindOther,
	"winding": ir.KindOther, "core": ir.KindOther, "zcvs": ir.KindOther, "zccs": ir.KindOther,
}

// Sources are primitives whose parameters describe a stimulus or a
// behaviour; they are kept as written, like SPICE sources.
var Sources = map[string]bool{
	"vsource": true, "isource": true, "bsource": true, "port": true, "iprobe": true,
	"pvcvs": true, "pvccs": true, "pccvs": true, "pcccs": true, "zcvs": true, "zccs": true,
}

// analyses are the Spectre analyses and control statements written as
// "name keyword …": they do not describe the circuit.
var analyses = map[string]bool{
	"tran": true, "ac": true, "dc": true, "noise": true, "xf": true, "sp": true, "pz": true,
	"stb": true, "pss": true, "pac": true, "pnoise": true, "pxf": true, "psp": true,
	"pstb": true, "qpss": true, "qpac": true, "qpnoise": true, "qpxf": true, "qpsp": true,
	"hb": true, "hbac": true, "hbnoise": true, "hbsp": true, "hbxf": true, "envlp": true,
	"sweep": true, "montecarlo": true, "info": true, "check": true, "checklimit": true,
	"set": true, "shell": true, "alter": true, "altergroup": true, "reliability": true,
	"dcmatch": true, "acmatch": true, "sens": true, "fourier": true, "loadpull": true,
	"tdr": true, "lss": true, "uti": true, "ppv": true, "cosim": true, "thermal": true,
}

// keywordsIgnored are statements starting with a keyword that do not
// describe the circuit.
var keywordsIgnored = map[string]bool{
	"save": true, "ic": true, "nodeset": true, "statistics": true, "if": true, "else": true,
	"export": true, "paramtest": true, "assert": true, "output": true,
}

// Parser parses the statements of a chunk (or of the Spectre part of a
// chunk). Locations are chunk-relative until the assembler fixes them.
type Parser struct {
	// Hook, when set, receives every element before it is added; it
	// returns false to drop it (the element was reduced as a parasitic).
	Hook func(e *ir.Element, run *item.Item) bool

	items    []*item.Item
	elems    []ir.Element
	runStart int
}

// ParseChunk parses Spectre statements.
func ParseChunk(data []byte, hook func(*ir.Element, *item.Item) bool) []*item.Item {
	p := &Parser{Hook: hook}
	sts := lex.SplitSpectre(data)
	p.elems = make([]ir.Element, 0, min(len(sts), 256))
	for _, st := range sts {
		p.statement(st)
	}
	p.closeRun()
	item.Rebase(p.items, p.elems)
	item.Compact(p.items, p.elems)
	return p.items
}

func (p *Parser) closeRun() {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == item.Run {
		p.items[n-1].Elements = p.elems[p.runStart:len(p.elems):len(p.elems)]
	}
	p.runStart = len(p.elems)
}

func (p *Parser) run() *item.Item {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == item.Run {
		return p.items[n-1]
	}
	p.closeRun()
	it := &item.Item{Kind: item.Run}
	p.items = append(p.items, it)
	return it
}

func (p *Parser) add(it item.Item) *item.Item {
	p.closeRun()
	ip := &it
	p.items = append(p.items, ip)
	return ip
}

func (p *Parser) diag(code string, loc ir.Loc, format string, a ...any) {
	p.run().Diags.Addf(code, &loc, format, a...)
}

func relLoc(st lex.Statement) ir.Loc {
	return ir.Loc{File: ir.NoFile, Line: st.Line, Col: st.Col, EndLine: st.EndLine}
}

// Unescape removes the '\' escapes of a Spectre name (net\<0\> is
// net<0>).
func Unescape(s string) string {
	if strings.IndexByte(s, '\\') < 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// braces returns the offsets of the top-level '{' and '}' of a statement,
// outside quotes and escapes.
func braces(s string) []int {
	var out []int
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"':
			quote = c
		case c == '{' || c == '}':
			out = append(out, i)
		}
	}
	return out
}

func (p *Parser) statement(st lex.Statement) {
	loc := relLoc(st)
	switch st.Err {
	case lex.TooLong:
		p.diag("LEX-E-LINE-TOO-LONG", loc, "statement longer than %d bytes; skipped", lex.MaxStatement)
		return
	case lex.Unbalanced:
		p.diag("LEX-E-UNBALANCED", loc, "unbalanced quote; statement skipped")
		return
	case lex.OrphanContinuation:
		p.diag("LEX-W-CONTINUATION", loc, "continuation line without a statement; ignored")
		return
	}
	text := st.Text
	bs := braces(text)
	if len(bs) > 0 {
		text = strings.TrimSpace(text[:bs[0]])
	}
	if text != "" {
		p.parse(text, loc, len(bs) > 0)
	}
	for _, b := range bs {
		k := item.BlockOpen
		if st.Text[b] == '}' {
			k = item.BlockClose
		}
		p.add(item.Item{Kind: k, Loc: loc})
	}
}

func (p *Parser) syntax(loc ir.Loc, msg, text string) {
	p.diag("PAR-E-SYNTAX", loc, "%s: %q", msg, spice.Clip(text))
}

// parse parses one statement (the part before a block, if any).
func (p *Parser) parse(text string, loc ir.Loc, block bool) {
	toks, ok := lex.Tokenize(text)
	if !ok {
		p.diag("LEX-E-UNBALANCED", loc, "unbalanced quote; statement skipped")
		return
	}
	if len(toks) == 0 {
		return
	}
	if toks[0].Kind != lex.Word {
		p.syntax(loc, "statement could not be parsed", text)
		return
	}
	kw := toks[0].Text
	rest := toks[1:]
	paramDefs := func(ps []ir.Param) []ir.ParamDef {
		out := make([]ir.ParamDef, len(ps))
		for i, pr := range ps {
			out[i] = ir.ParamDef{Name: pr.Name, Default: pr.Value, Loc: pr.Loc}
		}
		return out
	}
	switch kw {
	case "simulator":
		return // language switches are handled when the chunk is split
	case "inline", "subckt":
		inline := kw == "inline"
		if inline {
			if len(rest) == 0 || rest[0].Text != "subckt" {
				p.syntax(loc, "expected subckt after inline", text)
				return
			}
			rest = rest[1:]
		}
		it := item.Item{Kind: item.Subckt, Loc: loc, Spectre: true, Inline: inline}
		pos, ps := spice.Params(text, rest, units.Spectre, loc, &it.Diags)
		ws := names(pos)
		if len(ws) == 0 {
			p.syntax(loc, "missing subcircuit name", text)
			return
		}
		it.Name, it.Names, it.Params = ws[0], ws[1:], paramDefs(ps)
		if it.Names == nil {
			it.Names = []string{}
		}
		p.add(it)
	case "ends":
		it := item.Item{Kind: item.Ends, Loc: loc}
		if ws := names(rest); len(ws) > 0 {
			it.Name = ws[0]
		}
		p.add(it)
	case "parameters":
		it := item.Item{Kind: item.Param, Loc: loc}
		pos, ps := spice.Params(text, rest, units.Spectre, loc, &it.Diags)
		if len(names(pos)) > 0 {
			it.Diags.Addf("PAR-E-SYNTAX", &loc, "expected name=value in %q", spice.Clip(text))
		}
		it.Params = paramDefs(ps)
		p.add(it)
	case "model":
		it := item.Item{Kind: item.Model, Loc: loc}
		pos, ps := spice.Params(text, rest, units.Spectre, loc, &it.Diags)
		ws := names(pos)
		if len(ws) < 2 {
			p.syntax(loc, "a model needs a name and a type", text)
			return
		}
		m := &ir.Model{Name: ws[0], Type: ws[1], Params: ps, Loc: loc, Spectre: true}
		if i := strings.LastIndexByte(m.Name, '.'); i > 0 && i < len(m.Name)-1 && digits(m.Name[i+1:]) {
			m.BinOf = m.Name[:i]
		}
		it.Model = m
		p.add(it)
	case "include", "ahdl_include":
		it := item.Item{Kind: item.Include, Loc: loc, AHDL: kw == "ahdl_include", Dialect: ir.Spectre}
		pos, ps := spice.Params(text, rest, units.Spectre, loc, &it.Diags)
		ws := spice.Words(pos)
		if len(ws) == 0 {
			p.syntax(loc, "missing file name", text)
			return
		}
		it.Path = include.Unquote(ws[0])
		for _, pr := range ps {
			if pr.Name == "section" {
				it.Section = include.Unquote(pr.Value.Raw)
			}
		}
		p.add(it)
	case "pragma":
		// pragma protect begin_protected … end_protected: an encrypted
		// block, skipped like .prot … .unprot (hashed in library mode).
		if len(rest) >= 2 && rest[0].Text == "protect" {
			switch rest[1].Text {
			case "begin_protected":
				p.add(item.Item{Kind: item.SkipStart, Loc: loc, Name: "protect"})
			case "end_protected":
				p.add(item.Item{Kind: item.SkipEnd, Loc: loc, Name: "protect"})
			}
		}
	case "library", "endlibrary":
		// A library only groups its sections.
	case "section":
		ws := names(rest)
		if len(ws) == 0 {
			p.syntax(loc, "missing section name", text)
			return
		}
		p.add(item.Item{Kind: item.LibDef, Loc: loc, Name: ws[0]})
	case "endsection":
		it := item.Item{Kind: item.Endl, Loc: loc}
		if ws := names(rest); len(ws) > 0 {
			it.Name = ws[0]
		}
		p.add(it)
	case "global":
		p.add(item.Item{Kind: item.Global, Loc: loc, Names: names(rest)})
	case "real":
		p.function(loc, block)
	default:
		if keywordsIgnored[kw] {
			p.add(item.Item{Kind: item.Ignored, Loc: loc, Name: kw, Spectre: true})
			return
		}
		p.instance(text, toks, loc)
	}
}

// function reports a Spectre function definition ("real name(real a) {
// return … }"): its body is skipped as a block, and expressions that use
// it are kept as written (REQ-PAR-023).
func (p *Parser) function(loc ir.Loc, block bool) {
	it := p.add(item.Item{Kind: item.Unsupported, Loc: loc, Name: "real"})
	if !block {
		it.Diags.Addf("PAR-W-UNSUPPORTED", &loc, "Spectre function definition without a body; ignored")
		return
	}
	it.Diags.Addf("PAR-W-UNSUPPORTED", &loc, "Spectre function definitions are not supported; expressions that use them are kept as written")
}

// instance reads "name [(]nodes[)] master params" and the statements of
// the same shape: analyses and options.
func (p *Parser) instance(text string, toks []lex.Token, loc ir.Loc) {
	if len(toks) > 1 && toks[1].Kind == lex.Equals {
		p.syntax(loc, "parameter without a statement (a continuation is missing?)", text)
		return
	}
	var d ir.Diags
	name := Unescape(toks[0].Text)
	body := toks[1:]
	var nodes []string
	var master string
	pos, ps := spice.Params(text, body, units.Spectre, loc, &d)
	if len(pos) > 0 && pos[0].Kind == lex.LParen {
		i := 1
		for i < len(pos) && pos[i].Kind != lex.RParen {
			if pos[i].Kind != lex.Comma {
				nodes = append(nodes, Unescape(pos[i].Text))
			}
			i++
		}
		if i >= len(pos) {
			p.run().Diags.Append(&d)
			p.syntax(loc, "unclosed node list", text)
			return
		}
		rest := pos[i+1:]
		if len(rest) == 0 || rest[0].Kind != lex.Word {
			p.run().Diags.Append(&d)
			p.syntax(loc, "missing master name", text)
			return
		}
		master = rest[0].Text
		if len(rest) > 1 {
			d.Addf("PAR-E-SYNTAX", &loc, "unexpected %q after the master", rest[1].Text)
		}
	} else {
		ws := names(pos)
		if len(ws) == 0 {
			p.run().Diags.Append(&d)
			p.syntax(loc, "missing master name", text)
			return
		}
		nodes, master = ws[:len(ws)-1], ws[len(ws)-1]
	}
	switch {
	case master == "options":
		it := p.add(item.Item{Kind: item.Option, Loc: loc, Name: name})
		it.Diags.Append(&d)
		for _, pr := range ps {
			if pr.Name == "scale" {
				it.Params = append(it.Params, ir.ParamDef{Name: pr.Name, Default: pr.Value, Loc: pr.Loc})
			}
		}
		return
	case analyses[master]:
		p.add(item.Item{Kind: item.Ignored, Loc: loc, Name: master, Spectre: true})
		return
	}
	if nodes == nil {
		nodes = []string{}
	}
	e := ir.Element{Name: name, Nodes: nodes, Master: master, Params: ps, Loc: loc, Spectre: true}
	r := p.run()
	r.Diags.Append(&d)
	if p.Hook != nil && !p.Hook(&e, r) {
		return
	}
	p.elems = append(p.elems, e)
}

// names returns the unescaped text of Word, Quoted and DQuoted tokens.
func names(toks []lex.Token) []string {
	var out []string
	for _, t := range toks {
		switch t.Kind {
		case lex.Word:
			out = append(out, Unescape(t.Text))
		case lex.Quoted, lex.DQuoted:
			out = append(out, t.Text)
		}
	}
	return out
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// MakeValue builds a value in the Spectre number family.
func MakeValue(raw string) (ir.Value, bool) { return spice.MakeValue(raw, units.Spectre) }
