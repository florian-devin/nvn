package spice

import (
	"strings"

	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/lex"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/units"
)

// ignoredKeywords are analysis, output and tool-specific statements that do
// not describe the circuit; they are counted, not reported.
var ignoredKeywords = map[string]bool{
	"tran": true, "ac": true, "dc": true, "op": true, "print": true, "plot": true,
	"probe": true, "meas": true, "measure": true, "ic": true, "nodeset": true,
	"save": true, "noise": true, "four": true, "sens": true, "tf": true,
	"pz": true, "disto": true, "width": true, "step": true, "title": true, "lprint": true,
	"extract": true, "defmac": true, "setbus": true, "sigbus": true, "chrent": true,
	"plotbus": true, "chrsim": true, "graph": true, "net": true, "stim": true,
	"csparam": true, "save_state": true, "load": true, "optfour": true, "mc": true,
	"ends_tb": true, "backanno": true,
}

// skipRegions maps the keywords of skipped regions to their region name.
var skipRegions = map[string]struct {
	region string
	start  bool
}{
	"control": {"control", true}, "endc": {"control", false},
	"prot": {"protect", true}, "protect": {"protect", true},
	"unprot": {"protect", false}, "unprotect": {"protect", false},
	"data": {"data", true}, "enddata": {"data", false},
}

// Words returns the text of Word, Quoted and DQuoted tokens.
func Words(toks []lex.Token) []string {
	var out []string
	for _, t := range toks {
		switch t.Kind {
		case lex.Word, lex.Quoted, lex.DQuoted:
			out = append(out, t.Text)
		}
	}
	return out
}

func (p *chunkParser) dot(st lex.Statement, loc ir.Loc) {
	toks, ok := lex.Tokenize(st.Text)
	if !ok {
		p.diag("LEX-E-UNBALANCED", loc, "unbalanced quote or brace; statement skipped")
		return
	}
	kw := strings.ToLower(toks[0].Text[1:])
	rest := toks[1:]
	restText := strings.TrimSpace(st.Text[toks[0].End:])
	syntax := func(msg string) {
		p.diag("PAR-E-SYNTAX", loc, "%s: %q", msg, Clip(st.Text))
	}
	paramDefs := func(ps []ir.Param) []ir.ParamDef {
		out := make([]ir.ParamDef, len(ps))
		for i, pr := range ps {
			out[i] = ir.ParamDef{Name: pr.Name, Default: pr.Value, Loc: pr.Loc}
		}
		return out
	}

	if r, ok := skipRegions[kw]; ok {
		k := item.SkipEnd
		if r.start {
			k = item.SkipStart
		}
		p.add(item.Item{Kind: k, Loc: loc, Name: r.region})
		return
	}
	switch kw {
	case "subckt", "macro":
		it := item.Item{Kind: item.Subckt, Loc: loc}
		pos, ps := Params(st.Text, rest, p.fam, loc, &it.Diags)
		ws := Words(pos)
		var ports []string
		for _, w := range ws {
			lw := strings.ToLower(w)
			if lw == "params:" || lw == "param:" {
				continue
			}
			ports = append(ports, w)
		}
		if len(ports) == 0 {
			syntax("missing subcircuit name")
			return
		}
		it.Name, it.Names, it.Params = ports[0], ports[1:], paramDefs(ps)
		p.add(it)
	case "ends", "eom":
		it := item.Item{Kind: item.Ends, Loc: loc}
		if ws := Words(rest); len(ws) > 0 {
			it.Name = ws[0]
		}
		p.add(it)
	case "model":
		it := item.Item{Kind: item.Model, Loc: loc}
		pos, ps := Params(st.Text, rest, p.fam, loc, &it.Diags)
		ws := Words(pos)
		if len(ws) < 2 {
			syntax("a model needs a name and a type")
			return
		}
		m := &ir.Model{Name: ws[0], Type: ws[1], Params: ps, Loc: loc}
		if i := strings.LastIndexByte(m.Name, '.'); i > 0 && i < len(m.Name)-1 && allDigits(m.Name[i+1:]) {
			m.BinOf = m.Name[:i]
		}
		it.Model = m
		p.add(it)
	case "param", "params", "parameter", "parameters":
		// HSPICE defines functions here too: .param f(x)='x*2' (REQ-PAR-026).
		rest, funcs := splitFuncs(rest)
		for _, r := range funcs {
			f, ok := parseFunc(st.Text[r[0]:r[1]], p)
			if !ok {
				p.diag("PAR-E-SYNTAX", loc, "invalid function definition: %q", Clip(st.Text[r[0]:r[1]]))
				continue
			}
			f.Loc = loc
			p.add(item.Item{Kind: item.Func, Loc: loc, Func: f})
		}
		if len(rest) == 0 && len(funcs) > 0 {
			return
		}
		it := item.Item{Kind: item.Param, Loc: loc}
		pos, ps := Params(st.Text, rest, p.fam, loc, &it.Diags)
		if len(Words(pos)) > 0 {
			it.Diags.Addf("PAR-E-SYNTAX", &loc, "expected name=value in %q", Clip(st.Text))
		}
		it.Params = paramDefs(ps)
		p.add(it)
	case "func":
		f, ok := parseFunc(restText, p)
		if !ok {
			syntax("invalid function definition")
			return
		}
		f.Loc = loc
		p.add(item.Item{Kind: item.Func, Loc: loc, Func: f})
	case "global":
		p.add(item.Item{Kind: item.Global, Loc: loc, Names: Words(rest)})
	case "connect":
		ws := Words(rest)
		if len(ws) != 2 {
			syntax(".connect needs two nets")
			return
		}
		p.add(item.Item{Kind: item.Connect, Loc: loc, Names: ws})
	case "include", "inc", "hdl":
		ws := Words(rest)
		if len(ws) == 0 {
			syntax("missing file name")
			return
		}
		p.add(item.Item{Kind: item.Include, Loc: loc, Path: include.Unquote(ws[0]), AHDL: kw == "hdl"})
	case "lib":
		// .lib path section | .lib "path" (Eldo, or any quoted path) |
		// .lib section (definition). Eldo KEY= parameters are ignored.
		var pos []lex.Token
		for i := 0; i < len(rest); i++ {
			if i+1 < len(rest) && rest[i+1].Kind == lex.Equals {
				i += 2 // KEY=value
				continue
			}
			pos = append(pos, rest[i])
		}
		ws := Words(pos)
		quoted := len(pos) > 0 && (pos[0].Kind == lex.Quoted || pos[0].Kind == lex.DQuoted)
		switch {
		case len(ws) >= 2:
			p.add(item.Item{Kind: item.Include, Loc: loc, Path: ws[0], Section: ws[1]})
		case len(ws) == 1 && quoted:
			p.add(item.Item{Kind: item.Include, Loc: loc, Path: ws[0]})
		case len(ws) == 1 && p.o.Dialect == ir.Eldo:
			// A path, or a section when its .endl follows: known once the
			// whole file is parsed.
			p.add(item.Item{Kind: item.Include, Loc: loc, Path: ws[0], BareLib: true})
		case len(ws) == 1:
			p.add(item.Item{Kind: item.LibDef, Loc: loc, Name: ws[0]})
		default:
			syntax("missing library name")
		}
	case "endl":
		it := item.Item{Kind: item.Endl, Loc: loc}
		if ws := Words(rest); len(ws) > 0 {
			it.Name = ws[0]
		}
		p.add(it)
	case "option", "options", "opt", "opts":
		// Options are flags or name=value pairs with one-token values
		// (REQ-PAR-060).
		it := item.Item{Kind: item.Option, Loc: loc}
		for i := 0; i < len(rest); i++ {
			if rest[i].Kind != lex.Word {
				continue
			}
			if i+2 < len(rest) && rest[i+1].Kind == lex.Equals {
				raw := st.Text[rest[i+2].Off:rest[i+2].End]
				v, _ := MakeValue(raw, p.fam)
				it.Options = append(it.Options, ir.OptionDef{Name: rest[i].Text, Value: v, Loc: loc})
				i += 2
				continue
			}
			if i+1 < len(rest) && rest[i+1].Kind == lex.Equals {
				i++ // "name=" without a value: nothing to keep
				continue
			}
			it.Options = append(it.Options, ir.OptionDef{Name: rest[i].Text, Flag: true, Loc: loc})
		}
		p.add(it)
	case "temp":
		// The temperature is the option temp; several values stay one
		// definition whose raw value is the list as written.
		it := item.Item{Kind: item.Option, Loc: loc}
		if restText != "" {
			v := ir.Value{Raw: restText}
			if len(rest) == 1 {
				v, _ = MakeValue(restText, p.fam)
			}
			it.Options = append(it.Options, ir.OptionDef{Name: "temp", Value: v, Loc: loc})
		}
		p.add(it)
	case "if", "elseif":
		k := item.If
		if kw == "elseif" {
			k = item.ElseIf
		}
		p.add(item.Item{Kind: k, Loc: loc, Text: restText})
	case "else":
		p.add(item.Item{Kind: item.Else, Loc: loc})
	case "endif":
		p.add(item.Item{Kind: item.EndIf, Loc: loc})
	case "end":
		p.add(item.Item{Kind: item.End, Loc: loc})
	case "alter":
		p.add(item.Item{Kind: item.Alter, Loc: loc})
	case "addlib":
		it := p.add(item.Item{Kind: item.Unsupported, Loc: loc, Name: kw})
		it.Diags.Addf("PAR-W-UNSUPPORTED", &loc, ".addlib (automatic subcircuit lookup by directory) is not supported; add the files or a search path instead")
	default:
		if ignoredKeywords[kw] {
			p.add(item.Item{Kind: item.Ignored, Loc: loc, Name: kw})
			return
		}
		it := p.add(item.Item{Kind: item.Unsupported, Loc: loc, Name: kw})
		it.Diags.Addf("PAR-W-UNSUPPORTED", &loc, "statement .%s is not supported; ignored", kw)
	}
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// splitFuncs takes the function definitions "name(args)=body" out of the
// tokens of a .param statement; they are returned as text ranges.
func splitFuncs(toks []lex.Token) (rest []lex.Token, funcs [][2]int) {
	// header returns the index of the '=' of a definition starting at i.
	header := func(i int) int {
		if i+1 >= len(toks) || toks[i].Kind != lex.Word || toks[i+1].Kind != lex.LParen {
			return -1
		}
		for j := i + 2; j < len(toks); j++ {
			switch toks[j].Kind {
			case lex.Word, lex.Comma:
			case lex.RParen:
				if j+1 < len(toks) && toks[j+1].Kind == lex.Equals {
					return j + 1
				}
				return -1
			default:
				return -1
			}
		}
		return -1
	}
	for i := 0; i < len(toks); i++ {
		eq := header(i)
		if eq < 0 {
			if funcs != nil {
				rest = append(rest, toks[i])
			}
			continue
		}
		if funcs == nil {
			rest = append(make([]lex.Token, 0, len(toks)), toks[:i]...)
		}
		j, depth := eq+1, 0
		for ; j < len(toks); j++ {
			if depth == 0 && j > eq+1 && (header(j) >= 0 || j+1 < len(toks) && toks[j].Kind == lex.Word && toks[j+1].Kind == lex.Equals) {
				break
			}
			switch toks[j].Kind {
			case lex.LParen:
				depth++
			case lex.RParen:
				depth--
			}
		}
		funcs = append(funcs, [2]int{toks[i].Off, toks[j-1].End})
		i = j - 1
	}
	if funcs == nil {
		return toks, nil
	}
	return rest, funcs
}

// parseFunc parses "name(args) = body" or "name(args) {body}".
func parseFunc(s string, p *chunkParser) (*ir.FuncDef, bool) {
	open := strings.IndexByte(s, '(')
	closeIdx := strings.IndexByte(s, ')')
	if open <= 0 || closeIdx < open {
		return nil, false
	}
	name := strings.TrimSpace(s[:open])
	args := []string{}
	for _, a := range strings.Split(s[open+1:closeIdx], ",") {
		if a = strings.TrimSpace(a); a != "" {
			args = append(args, a)
		}
	}
	body := strings.TrimSpace(s[closeIdx+1:])
	body = strings.TrimSpace(strings.TrimPrefix(body, "="))
	if len(body) >= 2 && (body[0] == '{' && body[len(body)-1] == '}' || body[0] == '\'' && body[len(body)-1] == '\'') {
		body = body[1 : len(body)-1]
	}
	f, err := MakeFunc(name, args, body, p.fam)
	return f, err == nil && name != ""
}

// MakeFunc builds a user function from the text of its body.
func MakeFunc(name string, args []string, body string, fam units.Family) (*ir.FuncDef, error) {
	n, err := expr.Parse(body, fam)
	if err != nil {
		return nil, err
	}
	return &ir.FuncDef{Name: name, Args: args, Body: n.Text(), Func: &expr.Func{Name: name, Args: args, Body: n}}, nil
}

// cdlDirective handles a CDL "*." record (specs/parsing/dialects/cdl.md).
func (p *chunkParser) cdlDirective(st lex.Statement, loc ir.Loc) {
	toks, ok := lex.Tokenize(st.Text)
	if !ok || len(toks) == 0 {
		return
	}
	kw := strings.ToLower(strings.TrimPrefix(toks[0].Text, "."))
	ws := Words(toks[1:])
	switch kw {
	case "pininfo":
		p.add(item.Item{Kind: item.PinInfo, Loc: loc, Names: ws})
	case "global":
		p.add(item.Item{Kind: item.Global, Loc: loc, Names: ws})
	case "connect":
		if len(ws) != 2 {
			p.diag("PAR-E-SYNTAX", loc, "*.CONNECT needs two nets: %q", Clip(st.Text))
			return
		}
		p.add(item.Item{Kind: item.Connect, Loc: loc, Names: ws})
	case "scale":
		p.add(item.Item{Kind: item.Record, Loc: loc, Name: "scale", Text: strings.ToLower(strings.Join(ws, " "))})
	case "equation", "bipolar", "resi", "capa", "dioarea", "dioperi", "caparea", "ldd":
		it := p.add(item.Item{Kind: item.Record, Loc: loc, Name: kw, Text: strings.Join(ws, " ")})
		if kw == "equation" {
			it.Diags.Addf("PAR-W-UNSUPPORTED", &loc, "*.EQUATION is recorded but not applied; values that depend on it are compared as written")
		}
	}
	// Other "*." lines are comments.
}
