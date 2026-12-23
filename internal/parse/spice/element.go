package spice

import (
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/lex"
	"github.com/florian-devin/nvn/internal/units"
)

// element parses an element statement (specs/parsing/device-classification.md).
func (p *chunkParser) element(st lex.Statement, diags *ir.Diags) (ir.Element, bool) {
	loc := relLoc(st)
	toks, ok := lex.TokenizeInto(p.toks, st.Text)
	p.toks = toks
	if !ok {
		diags.Addf("LEX-E-UNBALANCED", &loc, "unbalanced quote or brace; statement skipped")
		return ir.Element{}, false
	}
	if len(toks) == 0 || toks[0].Kind != lex.Word {
		diags.Addf("PAR-E-SYNTAX", &loc, "statement could not be parsed: %q", Clip(st.Text))
		return ir.Element{}, false
	}
	e := ir.Element{Name: toks[0].Text, Prefix: prefixString(toks[0].Text[0]), Loc: loc}
	prefix := e.Prefix[0]
	body := toks[1:]
	var pinNodes []string
	if prefix == 'y' {
		// Eldo special models: "Yname type [GENERIC: params] PIN: nodes…".
		for i, t := range body {
			if t.Kind == lex.Word && strings.EqualFold(t.Text, "pin:") {
				pinNodes = Words(body[i+1:])
				if pinNodes == nil {
					pinNodes = []string{}
				}
				body = body[:i]
				break
			}
		}
	}
	if p.o.Dialect == ir.CDL {
		// $[model] may follow name=value parameters: it is not a part of
		// the value before it.
		body, e.Master = dollarModel(body)
	}
	pos, ps := Params(st.Text, body, p.fam, loc, diags)

	// CDL '$' extension parameters.
	kept := ps[:0]
	for _, pr := range ps {
		if pr.Name == "" || pr.Name[0] != '$' {
			kept = append(kept, pr)
			continue
		}
		switch strings.ToLower(pr.Name) {
		case "$w":
			kept = append(kept, ir.Param{Name: "w", Value: pr.Value, Loc: pr.Loc})
		case "$l":
			kept = append(kept, ir.Param{Name: "l", Value: pr.Value, Loc: pr.Loc})
		case "$sub":
			e.Sub = pr.Value.Raw
		case "$.model":
			e.Master = pr.Value.Raw
		case "$x", "$y", "$d", "$t":
			// Layout annotations (coordinates, orientation): not part of
			// the netlist.
		default:
			kept = append(kept, pr)
		}
	}
	e.Params = kept

	// Positional tokens: drop node-list separators and PARAMS: keywords,
	// take CDL $[model] as the master.
	words := p.words[:0]
	defer func() { p.words = words[:0] }()
	slash := -1
	for _, t := range pos {
		switch t.Kind {
		case lex.LParen, lex.RParen, lex.Comma:
			if prefix == 'v' || prefix == 'i' || p.isOtherWithRaw(prefix) {
				words = append(words, t)
			}
			continue
		}
		if t.Kind == lex.Word {
			switch {
			case isParamsKeyword(t.Text):
				continue
			case strings.HasPrefix(t.Text, "$[") && strings.HasSuffix(t.Text, "]"):
				e.Master = t.Text[2 : len(t.Text)-1]
				continue
			case t.Text == "/" && prefix == 'x':
				slash = len(words)
				continue
			}
		}
		words = append(words, t)
	}

	fail := func(msg string) (ir.Element, bool) {
		diags.Addf("PAR-E-SYNTAX", &loc, "%s: %q", msg, Clip(st.Text))
		return ir.Element{}, false
	}
	// Nodes go to a scratch buffer: most elements of an extraction output
	// are parasitic and dropped; the caller copies the nodes of an element
	// it keeps.
	nodes := func(ts []lex.Token) []string {
		out := p.nodes[:0]
		if out == nil {
			out = make([]string, 0, 8)
		}
		for _, t := range ts {
			out = append(out, t.Text)
		}
		p.nodes = out
		return out
	}

	switch prefix {
	case 'm', 'x', 'd', 'q', 'j':
		// REQ-PAR-030: nodes, then the master.
		if prefix == 'd' || prefix == 'q' || prefix == 'j' {
			n := p.junctionNumbers(prefix, words, e.Master != "")
			for i, w := range words[len(words)-n:] {
				v, _ := MakeValue(w.Text, p.fam)
				e.Params = append(e.Params, ir.Param{Name: [...]string{"area", "pj"}[i], Value: v, Loc: loc})
			}
			words = words[:len(words)-n]
		}
		switch {
		case slash >= 0:
			if slash >= len(words) {
				return fail("missing cell name after '/'")
			}
			e.Nodes = nodes(words[:slash])
			e.Master = words[slash].Text
			if len(words) > slash+1 {
				return fail("unexpected tokens after the cell name")
			}
		case e.Master != "": // CDL $[model]
			e.Nodes = nodes(words)
		default:
			if len(words) == 0 {
				return fail("missing master name")
			}
			e.Nodes = nodes(words[:len(words)-1])
			e.Master = words[len(words)-1].Text
		}
		minNodes := 3
		switch prefix {
		case 'd':
			minNodes = 2
		case 'x':
			minNodes = 0
		}
		if len(e.Nodes) < minNodes {
			return fail("too few nodes")
		}
		if prefix == 'm' && len(e.Nodes) > 6 {
			return fail("too many nodes for a MOSFET")
		}
		for _, w := range words {
			if w.Kind != lex.Word {
				return fail("invalid node or master name")
			}
		}
	case 'r', 'c', 'l':
		if len(words) < 2 {
			return fail("too few nodes")
		}
		e.Nodes = nodes(words[:2])
		// Scratch buffer too: the caller copies it for a kept element.
		pending := p.pending[:0]
		for _, w := range words[2:] {
			if w.Kind == lex.Word {
				pending = append(pending, w.Text)
			} else {
				pending = append(pending, st.Text[w.Off:w.End])
			}
		}
		p.pending = pending
		if len(pending) > 0 {
			e.Pending = pending
		}
	case 'k':
		// The inductors, two or more, then the coupling, which may be
		// written k=.
		named := false
		for _, pr := range e.Params {
			named = named || strings.EqualFold(pr.Name, "k") || strings.EqualFold(pr.Name, "coupling")
		}
		n := 2
		for n < len(words) && !isNumberLike(words[n], p.fam) {
			n++
		}
		if n == len(words) && !named {
			n = 2 // the coupling is a parameter name
		}
		if len(words) < 2 || n == len(words) && !named {
			return fail("mutual inductance needs two inductors and a coupling")
		}
		e.Nodes = nodes(words[:n])
		if n < len(words) {
			v, _ := MakeValue(st.Text[words[n].Off:words[len(words)-1].End], p.fam)
			e.Value = &v
		}
	case 'v', 'i':
		if len(words) < 2 {
			return fail("too few nodes")
		}
		e.Nodes = nodes(words[:2])
		if len(words) > 2 {
			raw := st.Text[words[2].Off:words[len(words)-1].End]
			v := ir.Value{Raw: raw, Str: raw}
			if n, ok := units.Parse(raw, p.fam); ok {
				v = ir.Value{Raw: raw, Num: n, IsNum: true}
			}
			e.Value = &v
		}
	case 'e', 'g':
		if len(words) < 2 {
			return fail("too few nodes")
		}
		if len(words) == 5 && isNumberLike(words[4], p.fam) {
			e.Nodes = nodes(words[:4])
			v, _ := MakeValue(words[4].Text, p.fam)
			e.Value = &v
		} else {
			e.Nodes = nodes(words[:2])
			if len(words) > 2 {
				raw := st.Text[words[2].Off:words[len(words)-1].End]
				e.Value = &ir.Value{Raw: raw, Str: raw}
			}
		}
	case 'f', 'h':
		if len(words) < 2 {
			return fail("too few nodes")
		}
		e.Nodes = nodes(words[:2])
		if len(words) == 4 && isNumberLike(words[3], p.fam) {
			e.Master = words[2].Text
			v, _ := MakeValue(words[3].Text, p.fam)
			e.Value = &v
		} else if len(words) > 2 {
			raw := st.Text[words[2].Off:words[len(words)-1].End]
			e.Value = &ir.Value{Raw: raw, Str: raw}
		}
	case 'y':
		if pinNodes != nil {
			if len(words) > 0 {
				e.Master = words[0].Text
			}
			e.Nodes = pinNodes
		} else {
			e.Nodes = nodes(words)
		}
	default:
		// Behavioural, switches, lines and other elements: nodes only.
		var ns []lex.Token
		for _, w := range words {
			if w.Kind == lex.Word {
				ns = append(ns, w)
			}
		}
		e.Nodes = nodes(ns)
	}
	return e, true
}

// junctionNumbers is how many of the last words of a D, Q or J element are
// numbers after its model (REQ-PAR-041): the area and, for a diode, the
// perimeter. The nodes and the model may look like numbers too (nets 1 and
// 2, model 1n4148): the element keeps enough words for them.
func (p *chunkParser) junctionNumbers(prefix byte, words []lex.Token, hasModel bool) int {
	keep := 3
	if prefix == 'd' {
		keep = 2
	}
	if !hasModel {
		keep++
	}
	number := func(back int) bool {
		return len(words)-back >= keep && isNumberLike(words[len(words)-back], p.fam)
	}
	switch {
	case !number(1):
		return 0
	case prefix != 'd' || !number(2):
		return 1
	}
	return 2
}

// dollarModel takes the CDL $[model] out of the tokens of an element.
func dollarModel(toks []lex.Token) (rest []lex.Token, model string) {
	rest = toks[:0]
	for _, t := range toks {
		if t.Kind == lex.Word && strings.HasPrefix(t.Text, "$[") && strings.HasSuffix(t.Text, "]") {
			model = t.Text[2 : len(t.Text)-1]
			continue
		}
		rest = append(rest, t)
	}
	return rest, model
}

// prefixes holds the lower-case one-letter prefix strings, so that
// elements share them.
var prefixes = func() (t [256]string) {
	for c := 0; c < 256; c++ {
		t[c] = strings.ToLower(string(rune(c)))
	}
	return t
}()

func prefixString(c byte) string { return prefixes[c] }

func (p *chunkParser) isOtherWithRaw(prefix byte) bool {
	return prefix == 'e' || prefix == 'g' || prefix == 'f' || prefix == 'h' || prefix == 'b'
}

// validForTitleRule decides, for the title-line rule, whether a first line
// that parsed as an element really looks like one. Elements of kind other
// (B, S, T, U, W, …) and resistors, capacitors or inductors whose value is
// a bare word never count: "Simple RC filter" and "Ring oscillator test
// bench" are titles.
func validForTitleRule(e ir.Element, fam units.Family) bool {
	switch e.Prefix[0] {
	case 'm', 'x', 'd', 'q', 'j', 'k', 'e', 'f', 'g', 'h':
		return true
	case 'v', 'i':
		return e.Value != nil
	case 'r', 'c', 'l':
		if len(e.Params) > 0 || e.Master != "" {
			return true
		}
		if len(e.Pending) == 0 {
			return false
		}
		_, ok := units.Parse(e.Pending[0], fam)
		return ok || strings.HasPrefix(e.Pending[0], "'") || strings.HasPrefix(e.Pending[0], "{")
	}
	return false
}

// isParamsKeyword reports whether a word is PARAMS:, PARAM: or GENERIC:
// in any case.
func isParamsKeyword(w string) bool {
	if w == "" || w[len(w)-1] != ':' {
		return false
	}
	return strings.EqualFold(w, "params:") || strings.EqualFold(w, "param:") || strings.EqualFold(w, "generic:")
}
