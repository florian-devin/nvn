package lex

// Kind is the kind of a token.
type Kind uint8

// Token kinds.
const (
	Word    Kind = iota // a name, number or unquoted expression piece
	Quoted              // '…' (Text excludes the quotes)
	DQuoted             // "…"
	Braced              // {…}
	Equals              // =
	LParen              // (
	RParen              // )
	Comma               // ,
)

// Token is a token of a statement. Off and End are byte offsets in the
// statement text, delimiters included.
type Token struct {
	Kind Kind
	Text string
	Off  int
	End  int
}

// wordStop marks the bytes that end a word: blanks, delimiters, quotes,
// braces and '='.
var wordStop = func() (t [256]bool) {
	for _, c := range " \t\r\f\v(),'\"{=" {
		t[c] = true
	}
	return t
}()

// Tokenize splits a statement into tokens. Separators are white space;
// '(', ')', ',' and '=' are tokens of their own (but "==", "!=", "<=" and
// ">=" are not split); quotes and braces form single tokens. ok is false
// when a quote or brace is not closed.
func Tokenize(s string) (toks []Token, ok bool) {
	return TokenizeInto(nil, s)
}

// TokenizeInto is Tokenize appending to dst[:0], so that a caller can reuse
// one buffer for every statement.
func TokenizeInto(dst []Token, s string) (toks []Token, ok bool) {
	toks = dst[:0]
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case isBlank(c):
			i++
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(s) && s[j] != c {
				j++
			}
			if j >= len(s) {
				return toks, false
			}
			k := Quoted
			if c == '"' {
				k = DQuoted
			}
			toks = append(toks, Token{Kind: k, Text: s[i+1 : j], Off: i, End: j + 1})
			i = j + 1
		case c == '{':
			depth, j := 0, i
			for ; j < len(s); j++ {
				if s[j] == '{' {
					depth++
				} else if s[j] == '}' {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			if j >= len(s) {
				return toks, false
			}
			toks = append(toks, Token{Kind: Braced, Text: s[i+1 : j], Off: i, End: j + 1})
			i = j + 1
		case c == '(':
			toks = append(toks, Token{Kind: LParen, Text: "(", Off: i, End: i + 1})
			i++
		case c == ')':
			toks = append(toks, Token{Kind: RParen, Text: ")", Off: i, End: i + 1})
			i++
		case c == ',':
			toks = append(toks, Token{Kind: Comma, Text: ",", Off: i, End: i + 1})
			i++
		case c == '=' && (i+1 >= len(s) || s[i+1] != '='):
			toks = append(toks, Token{Kind: Equals, Text: "=", Off: i, End: i + 1})
			i++
		default:
			j := i
			for j < len(s) {
				d := s[j]
				if !wordStop[d] {
					j++
					continue
				}
				if d == '=' { // the only stop byte that may continue a word
					// Keep "==", "!=", "<=", ">=" inside the word.
					if j+1 < len(s) && s[j+1] == '=' {
						j += 2
						continue
					}
					if j > i && (s[j-1] == '!' || s[j-1] == '<' || s[j-1] == '>' || s[j-1] == '=') {
						j++
						continue
					}
				}
				break
			}
			toks = append(toks, Token{Kind: Word, Text: s[i:j], Off: i, End: j})
			i = j
		}
	}
	return toks, true
}
