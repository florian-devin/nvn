package synth

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
)

// Dialect is a netlist format the package writes.
type Dialect string

// Dialects.
const (
	Spice   Dialect = "spice"
	HSpice  Dialect = "hspice"
	Eldo    Dialect = "eldo"
	CDL     Dialect = "cdl"
	Spectre Dialect = "spectre"
)

// Dialects lists the schematic dialects.
var Dialects = []Dialect{Spice, HSpice, Eldo, CDL, Spectre}

// Ext is the usual file extension of a dialect.
func (d Dialect) Ext() string {
	return map[Dialect]string{Spice: ".cir", HSpice: ".sp", Eldo: ".cir", CDL: ".cdl", Spectre: ".scs"}[d]
}

// Style says how a netlist is written. The zero value is the plain form;
// every option changes the text and not the circuit.
type Style struct {
	// R draws the random choices; nil turns all of them off.
	R *rand.Rand
	// Case writes names and keywords in random case (SPICE family only).
	Case bool
	// Wrap folds statements over continuation lines.
	Wrap bool
	// Comments adds comments, blank lines and trailing remarks.
	Comments bool
	// Numbers writes numbers with random suffixes and exponents.
	Numbers bool
	// Shuffle orders the parameters of a statement at random, and the
	// definitions of the netlist.
	Shuffle bool
	// Spaces varies white space, around "=" too.
	Spaces bool
	// Implicit writes the top cell as top-level elements.
	Implicit bool
	// Split writes each definition in an included file.
	Split bool
	// Named writes R, C and L values as r=, c= and l=.
	Named bool
	// Models are extra lines appended after the model cards.
	Models []string
	// Head are lines written before everything else (options).
	Head []string
}

// RandomStyle turns each variation on with probability one half.
func RandomStyle(r *rand.Rand) Style {
	b := func() bool { return r.Intn(2) == 0 }
	// A style draws from its own source, so that writing one side does not
	// change the other.
	r = rand.New(rand.NewSource(r.Int63()))
	return Style{R: r, Case: b(), Wrap: b(), Comments: b(), Numbers: b(), Shuffle: b(), Spaces: b(), Split: r.Intn(4) == 0, Named: b()}
}

// Files are the files of one side by name; Entry is the one to open.
type Files struct {
	Entry string
	Data  map[string]string
}

// Size is the total size in bytes.
func (f Files) Size() int {
	n := 0
	for _, d := range f.Data {
		n += len(d)
	}
	return n
}

// Names lists the files, the entry first.
func (f Files) Names() []string {
	out := []string{f.Entry}
	for n := range f.Data {
		if n != f.Entry {
			out = append(out, n)
		}
	}
	sort.Strings(out[1:])
	return out
}

type writer struct {
	d  Dialect
	s  Style
	r  *rand.Rand
	b  *strings.Builder
	fs map[string]string
}

func (w *writer) on(opt bool) bool { return opt && w.r != nil && w.r.Intn(2) == 0 }

func (w *writer) spectre() bool { return w.d == Spectre }

// Write writes a netlist in a dialect. The entry file is named base with
// the extension of the dialect.
func Write(n *Netlist, d Dialect, base string, s Style) Files {
	w := &writer{d: d, s: s, r: s.R, b: &strings.Builder{}, fs: map[string]string{}}
	if d == Spectre {
		w.b.WriteString("// synthetic netlist\nsimulator lang=spectre\n")
	} else {
		w.b.WriteString("* synthetic netlist\n")
	}
	for _, h := range s.Head {
		w.b.WriteString(h + "\n")
	}
	w.models()
	for _, m := range s.Models {
		w.b.WriteString(m + "\n")
	}
	if len(n.Globals) > 0 {
		if d == Spectre {
			w.stmt(append([]string{"global", "0"}, n.Globals...))
		} else {
			w.stmt(append([]string{".global"}, n.Globals...))
		}
	}
	if len(n.Top.Cells) > 0 || shadows(n.Top, n) {
		// Nested definitions need their cell, and so does a parameter of
		// the top cell with the name of a global one.
		s.Implicit = false
	}
	if d == CDL && Avoid("cdl-detection") {
		s.Split = false // the dialect of an included file is detected again
	}
	if d == Eldo && s.Comments && Avoid("comment-detection") {
		s.Split = false
	}
	params := n.Params
	if s.Implicit {
		params = append(append([]Param{}, params...), n.Top.Params...)
	}
	if len(params) > 0 {
		kw := ".param"
		if d == Spectre {
			kw = "parameters"
		}
		w.stmt(append([]string{kw}, w.params(params, false)...))
	}
	cells := append(boxes(n), n.Cells...)
	if s.Shuffle && w.r != nil {
		w.r.Shuffle(len(cells), func(i, j int) { cells[i], cells[j] = cells[j], cells[i] })
	}
	for _, c := range cells {
		if c == n.Top && s.Implicit {
			continue
		}
		if s.Split && c != n.Top {
			main := w.b
			w.b = &strings.Builder{}
			if d == Spectre {
				w.b.WriteString("simulator lang=spectre\n")
			} else {
				w.b.WriteString("* cell " + c.Name + "\n")
			}
			w.cell(c)
			name := c.Name + ".inc"
			w.fs[name] = w.b.String()
			w.b = main
			if d == Spectre {
				fmt.Fprintf(w.b, "include \"%s\"\n", name)
			} else {
				fmt.Fprintf(w.b, ".include '%s'\n", name)
			}
			continue
		}
		w.cell(c)
	}
	if s.Implicit {
		for _, e := range n.Top.Devs {
			w.dev(e)
		}
	}
	if d != Spectre && d != CDL {
		w.b.WriteString(".end\n")
	}
	f := Files{Entry: base + d.Ext(), Data: w.fs}
	f.Data[f.Entry] = w.b.String()
	return f
}

var spiceModel = map[Kind]string{NMOS: "nmos", PMOS: "pmos", Res: "r", Cap: "c", Ind: "l", Diode: "d", BJT: "npn", JFET: "njf"}

// models declares every model of the generator.
func (w *writer) models() {
	for _, m := range Models {
		if !w.spectre() {
			w.stmt([]string{".model", m.Name, spiceModel[m.Kind]})
			continue
		}
		t := map[Kind][]string{NMOS: {"bsim4", "type=n"}, PMOS: {"bsim4", "type=p"}, Res: {"resistor"}, Cap: {"capacitor"},
			Ind: {"inductor"}, Diode: {"diode"}, BJT: {"bjt", "type=npn"}, JFET: {"jfet", "type=n"}}[m.Kind]
		w.stmt(append([]string{"model", m.Name}, t...))
	}
}

// boxes are the empty definitions that the netlist uses.
func boxes(n *Netlist) []*Cell {
	var out []*Cell
	seen := map[string]bool{}
	n.Walk(func(c *Cell) {
		for _, d := range c.Devs {
			if d.Kind == Box && !seen[d.Model] {
				seen[d.Model] = true
				b := &Cell{Name: d.Model}
				for i := range d.Nets {
					b.Ports = append(b.Ports, fmt.Sprintf("p%d", i))
				}
				out = append(out, b)
			}
		}
	})
	return out
}

func (w *writer) cell(c *Cell) {
	if len(c.Devs) == 0 && Avoid("blackbox-port-case") {
		// The ports of a black box are the pins of a device.
		defer func(s Style) { w.s = s }(w.s)
		w.s.Case = false
	}
	kw := ".subckt"
	if w.spectre() {
		kw = "subckt"
	}
	t := []string{kw, c.Name}
	switch {
	case w.spectre() && !w.on(w.s.Spaces):
		t = append(t, "("+strings.Join(c.Ports, " ")+")")
	default:
		t = append(t, c.Ports...)
	}
	ps := w.params(c.Params, false)
	if len(ps) > 0 && !w.spectre() {
		if w.d == Eldo {
			t = append(t, "PARAM:")
		} else if w.on(w.s.Spaces) && w.d != CDL {
			t = append(t, "PARAMS:")
		}
		t = append(t, ps...)
	}
	w.stmt(t)
	if len(ps) > 0 && w.spectre() {
		w.stmt(append([]string{"parameters"}, ps...))
	}
	for _, s := range c.Cells {
		w.cell(s)
	}
	for _, d := range c.Devs {
		w.dev(d)
	}
	end := ".ends"
	if w.spectre() {
		end = "ends"
	}
	if w.s.R == nil || w.r.Intn(2) == 0 {
		w.stmt([]string{end, c.Name})
	} else {
		w.stmt([]string{end})
	}
}

// params writes name=value tokens. Definitions keep their order, since a
// default may use an earlier one; the parameters of an element do not.
func (w *writer) params(ps []Param, element bool) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		eq := "="
		if w.on(w.s.Spaces) && (p.Name[0] != '$' || !Avoid("cdl-dollar-spaces")) {
			eq = " = "
		}
		out[i] = p.Name + eq + w.value(p.Val)
	}
	if element && w.s.Shuffle && w.r != nil {
		w.r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	}
	return out
}

// value writes a number, or an expression quoted as the dialect wants.
func (w *writer) value(v Value) string {
	if v.Expr == nil {
		return w.number(v)
	}
	x := w.expr(v.Expr)
	switch {
	case w.spectre():
		return x
	case w.d == Spice && (w.r == nil || w.r.Intn(2) == 0):
		return "{" + x + "}"
	}
	return "'" + x + "'"
}

func (w *writer) expr(e *Expr) string {
	switch e.Op {
	case 'n':
		return w.number(e.Num)
	case 'p':
		return e.Name
	}
	return "(" + w.expr(e.A) + string(e.Op) + w.expr(e.B) + ")"
}

type suffix struct {
	text string
	exp  int
}

var (
	spiceSuffixes   = []suffix{{"t", 12}, {"g", 9}, {"meg", 6}, {"k", 3}, {"", 0}, {"m", -3}, {"u", -6}, {"n", -9}, {"p", -12}, {"f", -15}, {"a", -18}}
	spectreSuffixes = []suffix{{"T", 12}, {"G", 9}, {"M", 6}, {"K", 3}, {"k", 3}, {"", 0}, {"m", -3}, {"u", -6}, {"n", -9}, {"p", -12}, {"f", -15}, {"a", -18}}
)

// number writes an exact decimal: with the suffix that keeps it short, or
// any suffix or exponent that keeps it below 12 digits.
func (w *writer) number(v Value) string {
	sf := spiceSuffixes
	if w.spectre() {
		sf = spectreSuffixes
	}
	if w.r == nil || !w.s.Numbers {
		best := ""
		for _, s := range sf {
			if t := decimal(v.Mant, v.Exp-s.exp) + s.text; best == "" || len(t) < len(best) {
				best = t
			}
		}
		return best
	}
	for {
		if w.r.Intn(3) == 0 {
			k := w.r.Intn(5) - 2
			e := v.Exp + k
			t := decimal(v.Mant, v.Exp-e)
			return t + []string{fmt.Sprintf("e%d", e), fmt.Sprintf("e%+03d", e), fmt.Sprintf("E%d", e)}[w.r.Intn(3)]
		}
		s := sf[w.r.Intn(len(sf))]
		t := decimal(v.Mant, v.Exp-s.exp)
		if len(t) > 9 {
			continue
		}
		if w.r.Intn(4) == 0 {
			t = strings.TrimPrefix(t, "0")
			if t == "" {
				t = "0"
			}
		}
		return t + s.text
	}
}

// decimal writes m × 10^e without an exponent.
func decimal(m int64, e int) string {
	neg := ""
	if m < 0 {
		neg, m = "-", -m
	}
	s := fmt.Sprint(m)
	if e >= 0 {
		return neg + s + strings.Repeat("0", e)
	}
	for len(s) <= -e {
		s = "0" + s
	}
	i := len(s) + e
	frac := strings.TrimRight(s[i:], "0")
	if frac == "" {
		return neg + s[:i]
	}
	return neg + s[:i] + "." + frac
}

var spectreMaster = map[Kind]string{Res: "resistor", Cap: "capacitor", Par: "capacitor", Ind: "inductor"}

func (w *writer) dev(d *Dev) {
	t := []string{d.Name}
	if w.spectre() && !w.on(w.s.Spaces) {
		t = append(t, "("+strings.Join(d.Nets, " ")+")")
	} else {
		t = append(t, d.Nets...)
	}
	ps := append([]Param{}, d.Params...)
	take := func(name string) (Value, bool) {
		for i, p := range ps {
			if p.Name == name {
				ps = append(ps[:i:i], ps[i+1:]...)
				return p.Val, true
			}
		}
		return Value{}, false
	}
	master := d.Model
	if d.Kind == Inst {
		master = d.Sub.Name
	}
	if d.Kind == Res && w.d == CDL {
		for i := range ps {
			if ps[i].Name == "w" || ps[i].Name == "l" {
				ps[i].Name = "$" + ps[i].Name // the geometry records of CDL
			}
		}
	}
	switch {
	case w.spectre():
		if master == "" {
			master = spectreMaster[d.Kind]
		}
		t = append(t, master)
	case d.Kind == Inst || d.Kind == Box:
		if w.d == CDL && w.on(true) {
			t = append(t, "/")
		}
		t = append(t, master)
		if len(ps) > 0 && w.d == Eldo && w.on(true) {
			t = append(t, "PARAM:")
		}
	case d.Kind.ValueParam() != "":
		name := d.Kind.ValueParam()
		v, _ := take(name)
		val := w.value(v)
		if w.on(w.s.Named) && (w.d != CDL || master == "" || !Avoid("cdl-model-after-param")) {
			val = name + "=" + val
		}
		switch {
		case master == "":
			t = append(t, val)
		case w.d == CDL:
			t = append(t, val, "$["+master+"]")
		default:
			t = append(t, master, val)
		}
	default:
		t = append(t, master)
		if d.Kind == Diode || d.Kind == BJT || d.Kind == JFET {
			if v, ok := take("area"); ok {
				if w.on(w.s.Named) {
					t = append(t, "area="+w.value(v))
				} else {
					t = append(t, w.value(v))
					if pj, ok := d.Get("pj"); ok && !Avoid("diode-perimeter") {
						take("pj")
						t = append(t, w.value(pj))
					}
				}
			}
		}
	}
	w.stmt(append(t, w.params(ps, true)...))
}

// stmt writes one statement from its tokens.
func (w *writer) stmt(t []string) {
	if w.r == nil {
		w.b.WriteString(strings.Join(t, " ") + "\n")
		return
	}
	if w.on(w.s.Comments) && w.r.Intn(3) == 0 {
		w.comment()
	}
	var b strings.Builder
	for i, x := range t {
		if w.s.Case && !w.spectre() {
			x = randomCase(w.r, x)
		}
		if i > 0 {
			switch {
			case i > 1 && w.s.Wrap && w.r.Intn(6) == 0 && w.spectre():
				b.WriteString(" \\\n    ")
			case i > 1 && w.s.Wrap && w.r.Intn(6) == 0:
				b.WriteString("\n")
				if w.on(w.s.Comments) {
					b.WriteString("* between two lines of a statement\n")
				}
				b.WriteString("+ ")
			case w.on(w.s.Spaces):
				b.WriteString([]string{"  ", "\t", "   "}[w.r.Intn(3)])
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString(x)
	}
	if w.on(w.s.Comments) && w.r.Intn(3) == 0 {
		b.WriteString(map[Dialect]string{Spice: " ; remark w=9u", HSpice: " $ remark w=9u", Eldo: " ! remark w=9u", CDL: " $ remark w=9u", Spectre: " // remark w=9u"}[w.d])
	}
	w.b.WriteString(b.String() + "\n")
}

func (w *writer) comment() {
	c := "*"
	if w.spectre() {
		c = "//"
	}
	w.b.WriteString([]string{
		"\n",
		c + " a comment\n",
		c + " m1 a b c d nch w=1u l=1u\n",
		c + "\n",
	}[w.r.Intn(4)])
}

func randomCase(r *rand.Rand, s string) string {
	switch r.Intn(3) {
	case 0:
		return strings.ToUpper(s)
	case 1:
		return s
	}
	b := []byte(s)
	for i := range b {
		if r.Intn(2) == 0 {
			b[i] = strings.ToUpper(string(b[i]))[0]
		}
	}
	return string(b)
}
