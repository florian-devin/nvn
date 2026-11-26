package spice

import (
	"strings"

	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/lex"
	"github.com/florian-devin/nvn/internal/units"
)

// MakeValue builds a value from its raw text: a number with suffix, an
// expression ('…', {…} or bare), or a string. ok is false when the text is
// delimited as an expression (or starts like a number) but does not parse.
func MakeValue(raw string, fam units.Family) (v ir.Value, ok bool) {
	v.Raw = raw
	inner := raw
	delimited := false
	if raw != "" && (raw[0] >= '0' && raw[0] <= '9' || raw[0] == '.' || raw[0] == '-' || raw[0] == '+') {
		if n, isNum := units.Parse(raw, fam); isNum {
			v.Num, v.IsNum = n, true
			return v, true
		}
	}
	if raw != "" && (raw[0] == '\'' || raw[0] == '"' || raw[0] == '{') {
		toks, tok := lex.Tokenize(raw)
		if !tok || len(toks) != 1 {
			goto parse
		}
		switch toks[0].Kind {
		case lex.Quoted, lex.Braced:
			inner, delimited = strings.TrimSpace(toks[0].Text), true
		case lex.DQuoted:
			v.Str = toks[0].Text
			return v, true
		}
	}
parse:
	if n, isNum := units.Parse(inner, fam); isNum {
		v.Num, v.IsNum = n, true
		return v, true
	}
	e, err := expr.Parse(inner, fam)
	if err != nil {
		v.Str = raw
		looksNumeric := inner != "" && (inner[0] >= '0' && inner[0] <= '9' || inner[0] == '.' ||
			inner[0] == '-' || inner[0] == '+' || inner[0] == '(')
		return v, !delimited && !looksNumeric
	}
	switch e.Op {
	case expr.OpNum:
		v.Num, v.IsNum = e.Num, true
	case expr.OpIdent:
		v.Expr, v.Str = e, e.Name
	default:
		v.Expr = e
	}
	return v, true
}

// isNumberLike reports whether a raw positional token can only be a value:
// a number, or a quoted or braced expression.
func isNumberLike(t lex.Token, fam units.Family) bool {
	switch t.Kind {
	case lex.Quoted, lex.Braced:
		return true
	case lex.Word:
		_, ok := units.Parse(t.Text, fam)
		return ok
	}
	return false
}

// params splits tokens into positional tokens and name=value parameters.
// A value extends until the next top-level "name =" (so unquoted
// expressions with spaces are kept whole) or an unbalanced ')'.
func params(text string, toks []lex.Token, fam units.Family, loc ir.Loc, diags *ir.Diags) (pos []lex.Token, ps []ir.Param) {
	isParamStart := func(i int) bool {
		return i+1 < len(toks) && toks[i].Kind == lex.Word && toks[i+1].Kind == lex.Equals
	}
	i := 0
	for i < len(toks) && !isParamStart(i) {
		i++
	}
	pos = toks[:i:i]
	eq := 0
	for _, t := range toks[i:] {
		if t.Kind == lex.Equals {
			eq++
		}
	}
	if eq > 0 {
		ps = make([]ir.Param, 0, eq)
	}
	for i < len(toks) {
		if !isParamStart(i) {
			// A stray token after the parameters (only ')' or ',' can
			// get here): ignore separators, report the rest.
			if toks[i].Kind != lex.RParen && toks[i].Kind != lex.Comma {
				diags.Addf("PAR-E-SYNTAX", &loc, "unexpected %q after parameters", toks[i].Text)
			}
			i++
			continue
		}
		name := toks[i].Text
		j := i + 2
		depth := 0
		for j < len(toks) {
			if depth == 0 && isParamStart(j) {
				break
			}
			if toks[j].Kind == lex.LParen {
				depth++
			} else if toks[j].Kind == lex.RParen {
				if depth == 0 {
					break
				}
				depth--
			}
			j++
		}
		raw := ""
		if j > i+2 {
			raw = text[toks[i+2].Off:toks[j-1].End]
		}
		if raw == "" {
			diags.Addf("PAR-E-SYNTAX", &loc, "parameter %s has no value", name)
		}
		v, ok := MakeValue(raw, fam)
		if !ok {
			diags.Addf("PAR-E-SYNTAX", &loc, "invalid expression %q for parameter %s", raw, name)
		}
		ps = append(ps, ir.Param{Name: name, Value: v, Loc: loc})
		i = j
	}
	return pos, ps
}
