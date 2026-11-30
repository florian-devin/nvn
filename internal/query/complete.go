package query

import (
	"sort"
	"strings"
)

// Candidate is one completion candidate.
type Candidate struct {
	Text string `json:"text"`
	Kind string `json:"kind"` // field, value
	Doc  string `json:"doc,omitempty"`
}

// Completion lists the candidates for the token around the cursor; they
// replace the bytes Start..End of the query.
type Completion struct {
	Start      int         `json:"start"`
	End        int         `json:"end"`
	Candidates []Candidate `json:"candidates"`
}

// MaxCandidates is the number of completion candidates returned.
const MaxCandidates = 20

// Complete completes field names, enum values and the values given by
// values (model, net and parameter names) at the cursor (a byte offset).
func Complete(s *Schema, q string, cursor int, values func(Ref) []string) Completion {
	if cursor < 0 || cursor > len(q) {
		cursor = len(q)
	}
	start := cursor
	for start > 0 && !isSpace(q[start-1]) && q[start-1] != '(' {
		start--
	}
	end := cursor
	for end < len(q) && !isSpace(q[end]) && q[end] != ')' {
		end++
	}
	tok := q[start:cursor]
	for len(tok) > 0 && (tok[0] == '-' || tok[0] == '!') {
		tok = tok[1:]
		start++
	}
	c := Completion{Start: start, End: end, Candidates: []Candidate{}}
	i := 0
	for i < len(tok) && isIdent(tok[i]) {
		i++
	}
	op := opAt(tok, i)
	if op == "" || i == 0 {
		prefix := strings.ToLower(tok)
		seen := map[string]bool{}
		add := func(name, doc string) {
			if strings.HasPrefix(name, prefix) && !seen[name] && len(c.Candidates) < MaxCandidates {
				seen[name] = true
				c.Candidates = append(c.Candidates, Candidate{Text: name, Kind: "field", Doc: doc})
			}
		}
		for _, f := range s.Fields {
			n := f.Name
			if f.Arg {
				n += "."
			}
			add(n, f.Doc)
		}
		params := make([]string, 0, len(s.Params))
		for p := range s.Params {
			params = append(params, p)
		}
		sort.Strings(params)
		for _, p := range params {
			add(p, "parameter")
		}
		return c
	}
	field := tok[:i]
	ref, err := s.Resolve(field)
	if err != nil {
		return c
	}
	valStart := start + i + len(op)
	rest := tok[i+len(op):]
	if k := strings.LastIndexByte(rest, ','); k >= 0 {
		valStart += k + 1
		rest = rest[k+1:]
	}
	c.Start = valStart
	var vals []string
	switch ref.Field.Type {
	case Enum:
		vals = ref.Field.Values
	case Bool:
		vals = []string{"true", "false"}
	default:
		if values != nil {
			vals = values(ref)
		}
	}
	prefix := strings.ToLower(rest)
	for _, v := range vals {
		if len(c.Candidates) == MaxCandidates {
			break
		}
		if strings.HasPrefix(strings.ToLower(v), prefix) {
			text := v
			if strings.ContainsAny(v, " ,()\"") {
				text = `"` + strings.ReplaceAll(v, `"`, `\"`) + `"`
			}
			c.Candidates = append(c.Candidates, Candidate{Text: text, Kind: "value"})
		}
	}
	return c
}
