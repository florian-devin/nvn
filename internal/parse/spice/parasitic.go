package spice

import (
	"strings"

	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/lex"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/units"
)

func dotKeyword(text string) string {
	end := strings.IndexAny(text, " \t")
	if end < 0 {
		end = len(text)
	}
	return strings.ToLower(text[1:end])
}

// parasitic classifies an R, C or L element (REQ-PAR-035) and, when it is
// parasitic, reduces it into the run instead of keeping it (REQ-CMP-033).
// In DSPF files a device element ends the net section.
func (p *chunkParser) parasitic(e *ir.Element, run *item.Item) bool {
	prefix := e.Prefix[0]
	ds := p.o.DSPF
	if ds != nil {
		switch prefix {
		case 'm', 'x', 'd', 'q', 'j':
			ds.set(false) // a device: the instance section has started
		}
	}
	rd := p.o.Reducer
	if rd == nil || prefix != 'r' && prefix != 'c' && prefix != 'l' || len(e.Nodes) != 2 {
		return false
	}
	// The value: a single positional number or expression, or a named
	// value parameter; any other token may be a model.
	noModel := e.Master == "" && len(e.Pending) <= 1
	var val ir.Value
	have := false
	if len(e.Pending) == 1 {
		t := e.Pending[0]
		if _, ok := units.Parse(t, p.fam); ok || strings.HasPrefix(t, "'") || strings.HasPrefix(t, "{") {
			val, _ = MakeValue(t, p.fam)
			have = true
		} else {
			noModel = false
		}
	}
	var m ir.Value
	hasM := false
	long := "resistance"
	switch prefix {
	case 'c':
		long = "capacitance"
	case 'l':
		long = "inductance"
	}
	for _, pr := range e.Params {
		switch n := pr.Name; {
		case len(n) == 1 && n[0]|0x20 == prefix, strings.EqualFold(n, "value"), strings.EqualFold(n, long):
			val, have = pr.Value, true
		case len(n) == 1 && n[0]|0x20 == 'm':
			m, hasM = pr.Value, true
		}
	}
	if !have {
		// A model, then a value or the reverse.
		for _, t := range e.Pending {
			if _, ok := units.Parse(t, p.fam); ok || strings.HasPrefix(t, "'") || strings.HasPrefix(t, "{") {
				val, _ = MakeValue(t, p.fam)
				have = true
				break
			}
		}
	}
	if ds != nil {
		// The section says it, not the name nor the nodes: the devices of
		// the instance section are on *|I nodes.
		if ownPin(e, rd.File.Delim) {
			ds.set(false) // as for the other devices
		}
		if !ds.Marker {
			ds.Dependent = true // the result depends on the section state
		}
		if !ds.Section {
			return false
		}
	} else if !have && !noModel || !rd.Parasitic(e.Name, e.Nodes, noModel) {
		return false // with a model and its geometry, a designed device
	}
	if !rd.Rules.Fold && prefix != 'c' {
		e.Parasitic = true // parasitic_resistors = keep
		return false
	}
	if !have && len(e.Pending) == 1 && e.Master == "" {
		val, _ = MakeValue(e.Pending[0], p.fam) // a parameter name
	}
	if run.Para == nil {
		run.Para = &para.Run{}
	}
	rd.Add(run.Para, &para.Element{Name: e.Name, Kind: prefix, Nodes: [2]string{e.Nodes[0], e.Nodes[1]},
		Value: val, M: m, HasM: hasM, Loc: e.Loc})
	return true
}

// ownPin reports whether a node of an element is one of its own instance
// pins (C1:PLUS of C1): it is a device of the DSPF instance section, even
// when nothing announced that section. A node C1:2 may also be a sub-node
// of a net C1, so that numbers count only when all nodes are such pins.
func ownPin(e *ir.Element, delim byte) bool {
	numbers := 0
	for _, n := range e.Nodes {
		if len(n) <= len(e.Name)+1 || n[len(e.Name)] != delim || !strings.EqualFold(n[:len(e.Name)], e.Name) {
			continue
		}
		if !para.NamedLike(n, delim) {
			return true
		}
		numbers++
	}
	return numbers == len(e.Nodes)
}

// block returns the record block item of a kind that the previous item
// is, or a new one: consecutive records share one item.
func (p *chunkParser) block(k item.Kind, loc ir.Loc) *item.Item {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == k {
		return p.items[n-1]
	}
	return p.add(item.Item{Kind: k, Loc: loc})
}

func (p *chunkParser) delim() byte {
	if p.o.Reducer != nil && p.o.Reducer.File.DSPF {
		return p.o.Reducer.File.Delim
	}
	return ':'
}

// dspfRecord handles a DSPF "*|" record (specs/parsing/dialects/dspf.md).
func (p *chunkParser) dspfRecord(st lex.Statement, loc ir.Loc) {
	if st.Text == lex.InstanceSection {
		if p.o.DSPF != nil {
			p.o.DSPF.set(false)
		}
		p.add(item.Item{Kind: item.InstanceSection, Loc: loc})
		return
	}
	text := st.Text[1:]
	kw, rest, _ := strings.Cut(text, " ")
	rest = strings.TrimSpace(rest)
	kw = strings.TrimSpace(kw)
	if hasLower(kw) {
		kw = strings.ToUpper(kw)
	}
	// Records with a parenthesised field list: P, I, S.
	fields := func() []string {
		s := strings.TrimSpace(rest)
		s = strings.TrimPrefix(s, "(")
		s = strings.TrimSuffix(s, ")")
		return strings.Fields(s)
	}
	switch kw {
	case "NET":
		fs := strings.Fields(rest)
		if len(fs) == 0 {
			p.diag("PAR-E-SYNTAX", loc, "*|NET without a net name")
			return
		}
		it := item.Item{Kind: item.DSPFNet, Loc: loc, Name: fs[0]}
		if len(fs) > 1 {
			it.Text = fs[1]
		}
		if p.o.DSPF != nil {
			p.o.DSPF.set(true)
		}
		p.add(it)
	case "P", "I":
		fs := fields()
		want := 2
		if kw == "I" {
			want = 4
		}
		if len(fs) < want {
			p.diag("PAR-E-SYNTAX", loc, "*|%s record with too few fields: %q", kw, Clip(st.Text))
			return
		}
		inst, pin := "", ""
		if kw == "I" {
			inst, pin = fs[1], fs[2]
		}
		it := p.block(item.DSPFNode, loc)
		it.Names = append(it.Names, fs[0], kw, inst, pin, "")
		it.Locs = append(it.Locs, loc)
	case "S":
		// Only the first field is used: no field list is built for the
		// most frequent record.
		s := strings.TrimPrefix(strings.TrimSpace(rest), "(")
		s = strings.TrimSuffix(s, ")")
		node, _, _ := strings.Cut(strings.TrimLeft(s, " \t\r\n\v\f"), " ")
		if i := strings.IndexAny(node, "\t\r\n\v\f"); i >= 0 {
			node = node[:i]
		}
		if node == "" {
			p.diag("PAR-E-SYNTAX", loc, "*|S record without a node: %q", Clip(st.Text))
			return
		}
		fs := [1]string{node}
		// Sub-nodes are counted; only the names that do not look like
		// net<delim>index are kept, so that memory does not grow with
		// their number.
		it := p.block(item.DSPFSubNode, loc)
		it.Count++
		if !para.NamedLike(fs[0], p.delim()) {
			it.Names = append(it.Names, fs[0])
			it.Locs = append(it.Locs, loc)
		}
	case "DSPF", "DESIGN", "DATE", "VENDOR", "PROGRAM", "VERSION", "DIVIDER", "DELIMITER", "BUSBIT", "GROUND_NET":
		p.add(item.Item{Kind: item.DSPFHeader, Loc: loc, Name: kw, Text: include.Unquote(rest)})
	case "RSPF":
		it := p.add(item.Item{Kind: item.Unsupported, Loc: loc, Name: "rspf"})
		it.Diags.Addf("PAR-W-UNSUPPORTED", &loc, "reduced SPF (RSPF) is not supported")
	}
	// Other records are comments.
}

func hasLower(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'a' && s[i] <= 'z' {
			return true
		}
	}
	return false
}
