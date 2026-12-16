// Package spef parses SPEF (IEEE 1481) files into the items of a DSPF
// file (specs/parsing/dialects/spef.md): header records, net sections
// with their port and instance-pin nodes, and parasitic elements reduced
// while the chunk is parsed.
//
// A chunk does not know the section in effect at its start: it is parsed
// from its first anchor (a keyword that sets the whole state) and keeps
// the lines before it, which the caller parses once the state is known
// (REQ-DIA-016).
package spef

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/para"
)

// Sect is the section of a SPEF file a line is in.
type Sect uint8

// Sections.
const (
	Top     Sect = iota // header and top-level statements
	NameMap             // *NAME_MAP entries
	Ports               // *PORTS, *PHYSICAL_PORTS entries
	Conn                // *D_NET, *CONN
	Cap                 // *CAP
	Res                 // *RES
	Induc               // *INDUC
	Skip                // *R_NET, *R_PNET up to *END
)

// State is the parse state at a line start. It is comparable.
type State struct {
	Sect    Sect
	Net     string // name of the net section in effect
	Comment bool   // inside a /* */ comment
}

// DefaultMaxPrefix is the most bytes before a chunk's first anchor that
// are kept for a later parse; a chunk with more is read and parsed again.
const DefaultMaxPrefix = 1 << 20

// Header is what every chunk needs from the head of the file.
type Header struct {
	Design  string
	Delim   byte
	Divider byte
	// C, R and L are the units of values in F, Ω and H.
	C, R, L Unit
	// NameMap is set when the head has a *NAME_MAP keyword.
	NameMap bool
}

// ReadHeader reads the header records of the head of a file.
func ReadHeader(head []byte) Header {
	h := Header{Delim: ':', Divider: '/', C: Unit{1, -12}, R: Unit{1, 0}, L: Unit{1, 0}}
	comment := false
	for len(head) > 0 {
		var line []byte
		line, head = cutLine(head)
		line, comment = clean(line, comment)
		f := fields(line)
		if len(f) == 0 || f[0][0] != '*' {
			continue
		}
		kw := strings.ToUpper(string(f[0][1:]))
		arg := func(i int) string {
			if i < len(f) {
				return unquote(string(f[i]))
			}
			return ""
		}
		switch kw {
		case "DESIGN":
			h.Design = unescape(arg(1))
		case "DELIMITER":
			if a := arg(1); len(a) == 1 {
				h.Delim = a[0]
			}
		case "DIVIDER":
			if a := arg(1); len(a) == 1 {
				h.Divider = a[0]
			}
		case "C_UNIT", "R_UNIT", "L_UNIT":
			if u, ok := unit(kw[0], arg(1), arg(2)); ok {
				switch kw[0] {
				case 'C':
					h.C = u
				case 'R':
					h.R = u
				default:
					h.L = u
				}
			}
		case "NAME_MAP":
			h.NameMap = true
			return h
		case "PORTS", "PHYSICAL_PORTS", "D_NET", "D_PNET", "R_NET", "R_PNET", "POWER_NETS", "GROUND_NETS", "DEFINE", "PDEFINE":
			return h
		}
	}
	return h
}

// Unit is the unit of a kind of value: Mult × 10^Exp.
type Unit struct {
	Mult float64
	Exp  int
}

// Apply converts a value token to SI units. A power of ten is applied to
// the decimal exponent, so that "0.2" in FF is exactly 0.2e-15.
func (u Unit) Apply(t []byte) (float64, bool) {
	s := typical(t)
	mant, exp := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return 0, false
		}
		mant, exp = s[:i], e
	}
	v, err := strconv.ParseFloat(mant+"e"+strconv.Itoa(exp+u.Exp), 64)
	if err != nil {
		return 0, false
	}
	if u.Mult != 1 {
		v *= u.Mult
	}
	return v, true
}

// unit returns the unit of a *C_UNIT, *R_UNIT or *L_UNIT record.
func unit(kind byte, num, name string) (Unit, bool) {
	n, err := strconv.ParseFloat(num, 64)
	if err != nil || n <= 0 {
		return Unit{}, false
	}
	exp := map[string]int{"PF": -12, "FF": -15, "OHM": 0, "KOHM": 3, "HENRY": 0, "MH": -3, "UH": -6}
	e, ok := exp[strings.ToUpper(name)]
	if !ok {
		return Unit{}, false
	}
	if kind == 'C' && e > -9 || kind != 'C' && e < -9 {
		return Unit{}, false
	}
	return Unit{n, e}, true
}

// Map is a name map: index → name.
type Map struct {
	dense  []string
	sparse map[int64]string
	set    []bool
}

// Entry is one name map entry.
type Entry struct {
	Index int64
	Name  string
}

// NewMap builds a map from entries in file order: a later entry for an
// index wins.
func NewMap(parts [][]Entry) *Map {
	n, hi := 0, int64(0)
	for _, es := range parts {
		n += len(es)
		for _, e := range es {
			hi = max(hi, e.Index)
		}
	}
	m := &Map{}
	if hi <= int64(4*n+1024) {
		m.dense = make([]string, hi+1)
		m.set = make([]bool, hi+1)
	} else {
		m.sparse = make(map[int64]string, n)
	}
	for _, es := range parts {
		for _, e := range es {
			if m.dense != nil {
				m.dense[e.Index], m.set[e.Index] = e.Name, true
			} else {
				m.sparse[e.Index] = e.Name
			}
		}
	}
	return m
}

// Lookup returns the name of an index.
func (m *Map) Lookup(i int64) (string, bool) {
	if m == nil {
		return "", false
	}
	if m.dense != nil {
		if i < 0 || i >= int64(len(m.dense)) || !m.set[i] {
			return "", false
		}
		return m.dense[i], true
	}
	s, ok := m.sparse[i]
	return s, ok
}

// Len is the number of indexes the map defines.
func (m *Map) Len() int {
	if m == nil {
		return 0
	}
	if m.sparse != nil {
		return len(m.sparse)
	}
	n := 0
	for _, s := range m.set {
		if s {
			n++
		}
	}
	return n
}

// ScanNameMap reads the name map entries of a chunk. started tells
// whether the map started in an earlier chunk; the scan starts after the
// *NAME_MAP keyword otherwise. comment is the /* */ comment state at the
// chunk start. ended is set when a keyword after the map was found: later
// chunks hold no entry. endComment is the comment state at the end.
func ScanNameMap(data []byte, started, comment bool) (entries []Entry, ended, endComment bool) {
	for len(data) > 0 {
		var line []byte
		line, data = cutLine(data)
		line, comment = clean(line, comment)
		f := fields(line)
		if len(f) == 0 || f[0][0] != '*' || len(f[0]) < 2 {
			continue
		}
		if isDigit(f[0][1]) {
			if !started || len(f) < 2 {
				continue
			}
			i, err := strconv.ParseInt(string(f[0][1:]), 10, 64)
			if err != nil {
				continue
			}
			entries = append(entries, Entry{Index: i, Name: unescape(unquote(string(f[1])))})
			continue
		}
		if !isLetter(f[0][1]) {
			continue // not a keyword (a stray "*/")
		}
		kw := strings.ToUpper(string(f[0][1:]))
		if kw == "NAME_MAP" {
			started = true
			continue
		}
		if started {
			return entries, true, comment
		}
	}
	return entries, false, comment
}

// FindNameMap returns the offset of the *NAME_MAP line of a head, outside
// comments, or -1.
func FindNameMap(head []byte) int64 {
	comment := false
	for off := 0; off < len(head); {
		line, _ := cutLine(head[off:])
		n := bytes.IndexByte(head[off:], '\n') + 1
		if n == 0 {
			n = len(head) - off
		}
		var c []byte
		c, comment = clean(line, comment)
		if f := fields(c); len(f) > 0 && strings.EqualFold(string(f[0]), "*NAME_MAP") {
			return int64(off)
		}
		off += n
	}
	return -1
}

// CommentAt returns the /* */ comment state at a line start of a head.
func CommentAt(head []byte, at int64) bool {
	comment := false
	for off := 0; off < len(head) && int64(off) < at; {
		line, _ := cutLine(head[off:])
		n := bytes.IndexByte(head[off:], '\n') + 1
		if n == 0 {
			n = len(head) - off
		}
		_, comment = clean(line, comment)
		off += n
	}
	return comment
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' }

// Options of a chunk parse.
type Options struct {
	Header  *Header
	Map     *Map
	Reducer *para.Reducer
	// Start is the state at the chunk start when Known is set; otherwise
	// the chunk is parsed from its first anchor.
	Start State
	Known bool
	// StartComment is the comment state assumed at the start of a chunk
	// parsed from its first anchor.
	StartComment bool
	// MaxPrefix overrides DefaultMaxPrefix (tests).
	MaxPrefix int
}

// Result of a chunk parse.
type Result struct {
	Items []*item.Item
	// Anchored is set when the chunk has an anchor; End is then the state
	// at its end. Without an anchor, End is the state at the end for a
	// start in the section End.Sect when Sub is set, or in any section
	// otherwise, assuming a start outside a comment.
	Anchored bool
	Sub      bool
	End      State
	// Prefix holds the lines before the first anchor (unknown start),
	// unless there are more than MaxPrefix bytes (Overflow).
	Prefix   []byte
	Overflow bool
}

type parser struct {
	o     *Options
	h     *Header
	st    State
	items []*item.Item
	line  int32
	elems []ir.Element
}

// ParseChunk parses a chunk. Locations are relative to the chunk (lines
// from 0, file ir.NoFile).
func ParseChunk(data []byte, o *Options) Result {
	p := &parser{o: o, h: o.Header, st: o.Start}
	var res Result
	rest := data
	if !o.Known {
		// Skip to the first anchor, outside comments.
		comment := o.StartComment
		atAnchor := false // comment state at the start of the anchor line
		sub := Sect(0)
		for len(rest) > 0 {
			line, next := cutLine(rest)
			var c []byte
			atAnchor = comment
			c, comment = clean(line, comment)
			if f := fields(c); len(f) > 0 && f[0][0] == '*' && len(f[0]) > 1 && !isDigit(f[0][1]) {
				kw := strings.ToUpper(string(f[0][1:]))
				if isAnchor(kw) {
					break
				}
				if s, ok := subSection(kw); ok {
					sub = s
				}
			}
			rest = next
			p.line++
		}
		n := len(data) - len(rest)
		limit := o.MaxPrefix
		if limit <= 0 {
			limit = DefaultMaxPrefix
		}
		if n > limit {
			res.Overflow = true
		} else if n > 0 {
			res.Prefix = append([]byte(nil), data[:n]...)
		}
		if len(rest) == 0 {
			res.End = State{Sect: sub, Comment: comment}
			res.Sub = sub != 0
			return res
		}
		// The anchor line may close a comment (`*/ *D_NET n 1`): it
		// is parsed with the comment state at its start.
		p.st = State{Comment: atAnchor}
	}
	for len(rest) > 0 {
		var line []byte
		line, rest = cutLine(rest)
		if p.statement(line) {
			res.Anchored = true
		}
		p.line++
	}
	p.closeRun()
	res.Items = p.items
	res.End = p.st
	if o.Known {
		res.Anchored = true // the end state is known
	}
	return res
}

func isAnchor(kw string) bool {
	switch kw {
	case "SPEF", "DESIGN", "DATE", "VENDOR", "PROGRAM", "VERSION", "DESIGN_FLOW", "DIVIDER", "DELIMITER",
		"BUS_DELIMITER", "T_UNIT", "C_UNIT", "R_UNIT", "L_UNIT", "NAME_MAP", "POWER_NETS", "GROUND_NETS",
		"PORTS", "PHYSICAL_PORTS", "DEFINE", "PDEFINE", "D_NET", "D_PNET", "R_NET", "R_PNET", "END",
		"VARIATION_PARAMETERS":
		return true
	}
	return false
}

func subSection(kw string) (Sect, bool) {
	switch kw {
	case "CONN":
		return Conn, true
	case "CAP":
		return Cap, true
	case "RES":
		return Res, true
	case "INDUC":
		return Induc, true
	}
	return 0, false
}

func (p *parser) loc() ir.Loc {
	return ir.Loc{File: ir.NoFile, Line: p.line, Col: 1, EndLine: p.line}
}

// run returns the current run item.
func (p *parser) run() *item.Item {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == item.Run {
		return p.items[n-1]
	}
	it := &item.Item{Kind: item.Run}
	p.items = append(p.items, it)
	return it
}

func (p *parser) closeRun() {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == item.Run && len(p.elems) > 0 {
		p.items[n-1].Elements = p.elems
	}
	p.elems = nil
}

func (p *parser) add(it item.Item) *item.Item {
	p.closeRun()
	ip := &it
	p.items = append(p.items, ip)
	return ip
}

// block returns the record block item of a kind that the previous item
// is, or a new one.
func (p *parser) block(k item.Kind) *item.Item {
	if n := len(p.items); n > 0 && p.items[n-1].Kind == k {
		return p.items[n-1]
	}
	return p.add(item.Item{Kind: k, Loc: p.loc()})
}

func (p *parser) diag(code, format string, a ...any) {
	l := p.loc()
	p.run().Diags.Addf(code, &l, format, a...)
}

// statement parses a line; it reports whether the line was an anchor.
func (p *parser) statement(raw []byte) bool {
	line, comment := clean(raw, p.st.Comment)
	p.st.Comment = comment
	f := fields(line)
	if len(f) == 0 {
		return false
	}
	t := f[0]
	if t[0] == '*' && len(t) > 1 && !isDigit(t[1]) {
		kw := strings.ToUpper(string(t[1:]))
		p.keyword(kw, f)
		return isAnchor(kw)
	}
	switch p.st.Sect {
	case NameMap, Skip:
	case Ports:
		p.port(f)
	case Conn:
		p.diag("PAR-E-SYNTAX", "unexpected SPEF statement in *CONN: %q", clip(line))
	case Cap, Res, Induc:
		p.element(f)
	default:
		p.diag("PAR-E-SYNTAX", "unexpected SPEF statement: %q", clip(line))
	}
	return false
}

func (p *parser) keyword(kw string, f [][]byte) {
	switch kw {
	case "SPEF", "DESIGN", "DATE", "VENDOR", "PROGRAM", "VERSION", "DESIGN_FLOW", "DIVIDER", "DELIMITER",
		"T_UNIT", "C_UNIT", "R_UNIT", "L_UNIT":
		p.st = State{Sect: Top, Comment: p.st.Comment}
		var vs []string
		for _, x := range f[1:] {
			vs = append(vs, string(x))
		}
		v := unquote(strings.Join(vs, " "))
		if kw == "DESIGN" {
			v = unescape(v)
		}
		p.add(item.Item{Kind: item.DSPFHeader, Loc: p.loc(), Name: kw, Text: v})
	case "BUS_DELIMITER":
		p.st = State{Sect: Top, Comment: p.st.Comment}
		var b strings.Builder
		for _, x := range f[1:] {
			b.Write(x)
		}
		p.add(item.Item{Kind: item.DSPFHeader, Loc: p.loc(), Name: kw, Text: b.String()})
	case "VARIATION_PARAMETERS":
		p.st = State{Sect: Skip, Comment: p.st.Comment}
	case "NAME_MAP":
		p.st = State{Sect: NameMap, Comment: p.st.Comment}
	case "POWER_NETS", "GROUND_NETS":
		p.st = State{Sect: Top, Comment: p.st.Comment}
		var ns []string
		for _, x := range f[1:] {
			ns = append(ns, p.name(x))
		}
		p.add(item.Item{Kind: item.DSPFHeader, Loc: p.loc(), Name: kw, Text: strings.Join(ns, " ")})
	case "PORTS", "PHYSICAL_PORTS":
		p.st = State{Sect: Ports, Comment: p.st.Comment}
	case "DEFINE", "PDEFINE":
		p.st = State{Sect: Top, Comment: p.st.Comment}
		p.add(item.Item{Kind: item.Unsupported, Loc: p.loc(), Name: "spef-define"})
	case "D_NET", "D_PNET":
		if len(f) < 2 {
			p.st = State{Sect: Skip, Comment: p.st.Comment}
			p.diag("PAR-E-SYNTAX", "*%s without a net name", kw)
			return
		}
		net := p.name(f[1])
		p.st = State{Sect: Conn, Net: net, Comment: p.st.Comment}
		it := item.Item{Kind: item.DSPFNet, Loc: p.loc(), Name: net}
		if len(f) > 2 {
			if v, ok := p.h.C.Apply(f[2]); ok {
				it.Text = strconv.FormatFloat(v, 'g', -1, 64)
			}
		}
		p.add(it)
	case "R_NET", "R_PNET":
		p.st = State{Sect: Skip, Comment: p.st.Comment}
		p.add(item.Item{Kind: item.Unsupported, Loc: p.loc(), Name: "spef-rnet"})
	case "END":
		p.st = State{Sect: Top, Comment: p.st.Comment}
	case "CONN", "CAP", "RES", "INDUC":
		if p.st.Sect == Skip {
			return
		}
		if p.st.Net == "" {
			p.diag("PAR-E-SYNTAX", "*%s outside a *D_NET section; ignored", kw)
			p.st.Sect = Skip
			return
		}
		p.st.Sect, _ = subSection(kw)
	case "P", "I":
		if p.st.Sect != Conn {
			if p.st.Sect != Skip {
				p.diag("PAR-E-SYNTAX", "*%s record outside a *CONN section; ignored", kw)
			}
			return
		}
		p.conn(kw, f)
	}
	// Other keywords (*N coordinates, *V, attributes on their own line,
	// vendor extensions) are ignored.
}

// port reads an entry of *PORTS: name direction [attributes].
func (p *parser) port(f [][]byte) {
	name := p.name(f[0])
	dir := ""
	if len(f) > 1 {
		dir = strings.ToUpper(string(f[1]))
	}
	it := p.block(item.SPEFPort)
	it.Names = append(it.Names, name, dir)
	it.Locs = append(it.Locs, p.loc())
}

// conn reads a *P or *I record.
func (p *parser) conn(kw string, f [][]byte) {
	if len(f) < 2 {
		p.diag("PAR-E-SYNTAX", "*%s record without a node", kw)
		return
	}
	node := p.name(f[1])
	inst, pin, cell := "", "", ""
	if kw == "I" {
		i := strings.LastIndexByte(node, p.h.Delim)
		if i <= 0 || i == len(node)-1 {
			p.diag("PAR-E-SYNTAX", "*I record %s is not instance%cpin", node, p.h.Delim)
			return
		}
		inst, pin = node[:i], node[i+1:]
		for j := 2; j+1 < len(f); j++ {
			if string(f[j]) == "*D" {
				cell = unescape(string(f[j+1]))
				break
			}
		}
	}
	it := p.block(item.DSPFNode)
	it.Names = append(it.Names, node, kw, inst, pin, cell)
	it.Locs = append(it.Locs, p.loc())
}

// element reads a *CAP, *RES or *INDUC entry.
func (p *parser) element(f [][]byte) {
	kind := byte('c')
	switch p.st.Sect {
	case Res:
		kind = 'r'
	case Induc:
		kind = 'l'
	}
	var n1, n2 string
	var vt []byte
	switch {
	case len(f) == 3 && kind == 'c':
		n1, n2, vt = p.name(f[1]), "0", f[2]
	case len(f) >= 4:
		n1, n2, vt = p.name(f[1]), p.name(f[2]), f[3]
	default:
		p.diag("PAR-E-SYNTAX", "SPEF %s entry with %d fields", map[byte]string{'c': "*CAP", 'r': "*RES", 'l': "*INDUC"}[kind], len(f))
		return
	}
	u := p.h.C
	switch kind {
	case 'r':
		u = p.h.R
	case 'l':
		u = p.h.L
	}
	v, ok := u.Apply(vt)
	if !ok {
		p.diag("PAR-E-SYNTAX", "invalid SPEF value %q", string(vt))
		return
	}
	name := string(kind-'a'+'A') + string(f[0]) + "@" + p.st.Net
	l := p.loc()
	rd := p.o.Reducer
	if kind != 'c' && !rd.Rules.Fold {
		// parasitic_resistors = keep
		p.run()
		p.elems = append(p.elems, ir.Element{Name: name, Prefix: string(kind), Nodes: []string{n1, n2},
			Pending: []string{strconv.FormatFloat(v, 'g', -1, 64)}, Parasitic: true, Loc: l})
		return
	}
	r := p.run()
	if r.Para == nil {
		r.Para = &para.Run{}
	}
	e := &para.Element{Name: name, Kind: kind, Nodes: [2]string{n1, n2}, Value: ir.Value{Num: v, IsNum: true,
		Raw: strconv.FormatFloat(v, 'g', -1, 64)}, Loc: l}
	if kind == 'c' && n2 != "0" {
		e.Section = p.st.Net
	}
	rd.Add(r.Para, e)
}

// name resolves a name token: escapes removed, *index references
// replaced by their mapped name (REQ-DIA-011).
func (p *parser) name(t []byte) string {
	s := unescape(unquote(string(t)))
	if len(s) < 2 || s[0] != '*' || !isDigit(s[1]) {
		return s
	}
	j := 1
	for j < len(s) && isDigit(s[j]) {
		j++
	}
	i, err := strconv.ParseInt(s[1:j], 10, 64)
	if err == nil {
		if m, ok := p.o.Map.Lookup(i); ok {
			return m + s[j:]
		}
	}
	p.diag("SPEF-W-UNDEFINED-NAME", "name map index %s is not defined; kept as written", s[:j])
	return s
}

// typical returns a number, or the typical value of a min:typ:max
// triplet (the first value of another list).
func typical(t []byte) string {
	s := string(t)
	if strings.IndexByte(s, ':') >= 0 {
		parts := strings.Split(s, ":")
		s = parts[0]
		if len(parts) == 3 {
			s = parts[1]
		}
	}
	return s
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// cutLine splits off the first line (without its '\n' and '\r').
func cutLine(data []byte) (line, rest []byte) {
	i := bytes.IndexByte(data, '\n')
	if i < 0 {
		line, rest = data, nil
	} else {
		line, rest = data[:i], data[i+1:]
	}
	if n := len(line); n > 0 && line[n-1] == '\r' {
		line = line[:n-1]
	}
	return line, rest
}

// clean removes the comments of a line: // to the end of the line and
// /* */, which may span lines (comment is the state at the line start
// and end).
func clean(line []byte, comment bool) ([]byte, bool) {
	if !comment && bytes.IndexByte(line, '/') < 0 {
		return line, false
	}
	var out []byte
	for len(line) > 0 {
		if comment {
			i := bytes.Index(line, []byte("*/"))
			if i < 0 {
				return out, true
			}
			line = line[i+2:]
			comment = false
			out = append(out, ' ')
			continue
		}
		i := bytes.IndexByte(line, '/')
		if i < 0 || i == len(line)-1 {
			out = append(out, line...)
			break
		}
		switch line[i+1] {
		case '/':
			out = append(out, line[:i]...)
			return out, false
		case '*':
			out = append(out, line[:i]...)
			line = line[i+2:]
			comment = true
		default:
			out = append(out, line[:i+1]...)
			line = line[i+1:]
		}
	}
	return out, comment
}

// fields splits a line at blanks.
func fields(line []byte) [][]byte {
	return bytes.Fields(line)
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' && strings.IndexByte(s[1:len(s)-1], '"') < 0 {
		return s[1 : len(s)-1]
	}
	return s
}

// unescape removes the backslash of escaped characters.
func unescape(s string) string {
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

func clip(b []byte) string {
	if len(b) > 60 {
		return string(b[:57]) + "..."
	}
	return string(b)
}
