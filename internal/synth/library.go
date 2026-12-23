package synth

import (
	"fmt"
	"math/rand"
	"strings"
)

// Library is a model library: corner sections that set parameters and
// include the same cards.
type Library struct {
	Sections []*Section
	Models   []*Model
	Cells    []*Cell // macro-models
}

// Section is a corner.
type Section struct {
	Name   string
	Params []Param
}

// Model is a model card; the cards of a binned family share Family.
type Model struct {
	Family string
	Bin    int // 0 when the model is not binned
	Kind   Kind
	// Range is lmin, lmax, wmin, wmax of a bin.
	Range  []Param
	Params []Param
}

// GenerateLibrary returns a random library.
func GenerateLibrary(r *rand.Rand) *Library {
	l := &Library{}
	corners := []string{"dvt", "dtox", "dmob"}[:1+r.Intn(3)]
	for i, k := 0, 1+r.Intn(4); i < k; i++ {
		s := &Section{Name: []string{"tt", "ff", "ss", "fs", "sf"}[i]}
		for _, c := range corners {
			s.Params = append(s.Params, Param{c, Num(int64(1+r.Intn(900)), -4)})
		}
		l.Sections = append(l.Sections, s)
	}
	card := func(m *Model) *Model {
		for _, p := range []string{"vth0", "toxe", "u0", "k1", "rdsw", "voff"} {
			if r.Intn(3) == 0 {
				continue
			}
			v := Num(int64(1+r.Intn(999)), -3)
			if r.Intn(2) == 0 {
				v = Op('+', v, Op('*', Num(int64(1+r.Intn(5)), 0), Ref(corners[r.Intn(len(corners))])))
			}
			m.Params = append(m.Params, Param{p, v})
		}
		if len(m.Params) == 0 {
			m.Params = []Param{{"vth0", Num(int64(1+r.Intn(999)), -3)}}
		}
		return m
	}
	for i, k := 0, 1+r.Intn(4); i < k; i++ {
		kind := []Kind{NMOS, PMOS}[r.Intn(2)]
		family := fmt.Sprintf("%sm%d", string(kind[0]), i)
		if r.Intn(2) == 0 {
			l.Models = append(l.Models, card(&Model{Family: family, Kind: kind}))
			continue
		}
		ls, ws := cuts3(r, 1+r.Intn(3)), cuts3(r, 1+r.Intn(3))
		bin := 0
		for a := 0; a+1 < len(ls); a++ {
			for b := 0; b+1 < len(ws); b++ {
				bin++
				l.Models = append(l.Models, card(&Model{Family: family, Bin: bin, Kind: kind, Range: []Param{
					{"lmin", ls[a]}, {"lmax", ls[a+1]}, {"wmin", ws[b]}, {"wmax", ws[b+1]}}}))
			}
		}
	}
	if r.Intn(2) == 0 {
		m := l.Models[r.Intn(len(l.Models))]
		c := &Cell{Name: m.Family + "_rf", Ports: []string{"d", "g", "s", "b"}, Params: []Param{{"w", Num(1, -6)}, {"l", Num(1, -7)}}}
		c.Devs = []*Dev{
			{Name: "m0", Kind: m.Kind, Nets: []string{"d", "gi", "s", "b"}, Model: m.Family, Params: []Param{{"w", Ref("w")}, {"l", Ref("l")}}},
			{Name: "rg", Kind: Res, Nets: []string{"g", "gi"}, Params: []Param{{"r", Num(int64(1+r.Intn(99)), 0)}}},
		}
		l.Cells = append(l.Cells, c)
	}
	return l
}

// cuts3 returns the k+1 bounds of k adjacent ranges.
func cuts3(r *rand.Rand, k int) []Value {
	at := int64(20 + r.Intn(50))
	out := []Value{Num(at, -9)}
	for i := 0; i < k; i++ {
		at *= int64(2 + r.Intn(4))
		out = append(out, Num(at, -9))
	}
	return out
}

// Clone returns a deep copy.
func (l *Library) Clone() *Library {
	k := &Library{}
	for _, s := range l.Sections {
		k.Sections = append(k.Sections, &Section{s.Name, append([]Param{}, s.Params...)})
	}
	for _, m := range l.Models {
		c := *m
		c.Range, c.Params = append([]Param{}, m.Range...), append([]Param{}, m.Params...)
		k.Models = append(k.Models, &c)
	}
	n := (&Netlist{Cells: l.Cells}).Clone()
	k.Cells = n.Cells
	return k
}

// Reorder writes the library in another order and gives the bins other
// numbers: bins are the same when they cover the same sizes.
func (l *Library) Reorder(r *rand.Rand) {
	r.Shuffle(len(l.Sections), func(i, j int) { l.Sections[i], l.Sections[j] = l.Sections[j], l.Sections[i] })
	r.Shuffle(len(l.Models), func(i, j int) { l.Models[i], l.Models[j] = l.Models[j], l.Models[i] })
	next := map[string]int{}
	for _, m := range l.Models {
		r.Shuffle(len(m.Params), func(i, j int) { m.Params[i], m.Params[j] = m.Params[j], m.Params[i] })
		if m.Bin > 0 {
			next[m.Family]++
			m.Bin = next[m.Family]
		}
	}
	for _, s := range l.Sections {
		r.Shuffle(len(s.Params), func(i, j int) { s.Params[i], s.Params[j] = s.Params[j], s.Params[i] })
	}
}

// LibraryMutations are the changes of a library.
var LibraryMutations = []struct {
	Name  string
	Apply func(r *rand.Rand, l *Library) string
}{
	{"corner", func(r *rand.Rand, l *Library) string {
		s := l.Sections[r.Intn(len(l.Sections))]
		p := &s.Params[r.Intn(len(s.Params))]
		p.Val = scaled(r, p.Val)
		return p.Name + " of section " + s.Name
	}},
	{"card", func(r *rand.Rand, l *Library) string {
		m := l.Models[r.Intn(len(l.Models))]
		p := &m.Params[r.Intn(len(m.Params))]
		p.Val = scaled(r, p.Val)
		return fmt.Sprintf("%s of %s.%d", p.Name, m.Family, m.Bin)
	}},
	{"card-removed", func(r *rand.Rand, l *Library) string {
		m := l.Models[r.Intn(len(l.Models))]
		if len(m.Params) < 2 {
			return ""
		}
		p := m.Params[0]
		m.Params = m.Params[1:]
		return fmt.Sprintf("%s of %s.%d removed", p.Name, m.Family, m.Bin)
	}},
	{"model-removed", func(r *rand.Rand, l *Library) string {
		if len(l.Models) < 2 {
			return ""
		}
		i := r.Intn(len(l.Models))
		m := l.Models[i]
		for _, c := range l.Cells {
			if c.Devs[0].Model == m.Family {
				return "" // the macro-model needs it
			}
		}
		l.Models = append(l.Models[:i:i], l.Models[i+1:]...)
		return fmt.Sprintf("%s.%d removed", m.Family, m.Bin)
	}},
	{"polarity", func(r *rand.Rand, l *Library) string {
		m := l.Models[r.Intn(len(l.Models))]
		if m.Bin > 0 {
			return ""
		}
		m.Kind = map[Kind]Kind{NMOS: PMOS, PMOS: NMOS}[m.Kind]
		return "polarity of " + m.Family
	}},
	{"bin-range", func(r *rand.Rand, l *Library) string {
		for _, i := range r.Perm(len(l.Models)) {
			if m := l.Models[i]; m.Bin > 0 {
				p := &m.Range[r.Intn(len(m.Range))]
				p.Val = Num(p.Val.Mant*13, p.Val.Exp-1)
				return fmt.Sprintf("%s of %s.%d", p.Name, m.Family, m.Bin)
			}
		}
		return ""
	}},
	{"section-removed", func(_ *rand.Rand, l *Library) string {
		if len(l.Sections) < 2 {
			return ""
		}
		s := l.Sections[0]
		l.Sections = l.Sections[1:]
		return "section " + s.Name + " removed"
	}},
	{"macro-model", func(r *rand.Rand, l *Library) string {
		if len(l.Cells) == 0 {
			return ""
		}
		n := &Netlist{Cells: l.Cells, Top: l.Cells[0]}
		for i := 0; i < 20; i++ {
			m := Mutations[r.Intn(len(Mutations))]
			if m.Name == "model" || m.Name == "polarity" {
				continue // models that the library does not have
			}
			before := n.Clone()
			if s := m.Apply(r, n); s != "" && !SameNamed(before, n, PostLayout) && (m.Topology || Moved(before, n, Exact) > 0.03) {
				if h := func(x string) bool { return x != "nopen" }; m.Topology && Hash(before, PostLayout, h) == Hash(n, PostLayout, h) {
					return ""
				}
				return m.Name + ": " + s
			}
		}
		return ""
	}},
}

// WriteLibrary writes a library in HSPICE, Eldo or Spectre: the entry
// holds the sections, the cards are in a file that each one includes.
func WriteLibrary(l *Library, d Dialect, s Style) Files {
	w := &writer{d: d, s: s, r: s.R, b: &strings.Builder{}}
	line := func(format string, a ...any) { fmt.Fprintf(w.b, format+"\n", a...) }
	comment := "*"
	if w.spectre() {
		comment = "//"
		line("// synthetic cards\nsimulator lang=spectre")
	} else {
		line("* synthetic cards")
	}
	for _, m := range l.Models {
		name := m.Family
		if m.Bin > 0 {
			name = fmt.Sprintf("%s.%d", m.Family, m.Bin)
		}
		t := []string{".model", name, string(m.Kind), "level=54"}
		if w.spectre() {
			t = []string{"model", name, "bsim4", "type=" + string(m.Kind[0])}
		}
		w.stmt(append(t, w.params(append(append([]Param{}, m.Range...), m.Params...), true)...))
	}
	for _, c := range l.Cells {
		w.cell(c)
	}
	f := Files{Entry: "models.lib", Data: map[string]string{"cards.inc": w.b.String()}}
	if w.spectre() {
		f.Entry = "models.scs"
	}
	w.b = &strings.Builder{}
	line("%s synthetic library", comment)
	if w.spectre() {
		line("simulator lang=spectre\nlibrary synthetic")
	}
	for _, c := range l.Sections {
		if w.spectre() {
			line("section %s", c.Name)
			w.stmt(append([]string{"parameters"}, w.params(c.Params, true)...))
			line("include \"cards.inc\"\nendsection %s", c.Name)
			continue
		}
		line(".lib %s", c.Name)
		w.stmt(append([]string{".param"}, w.params(c.Params, true)...))
		line(".include 'cards.inc'\n.endl %s", c.Name)
	}
	if w.spectre() {
		line("endlibrary synthetic")
	}
	f.Data[f.Entry] = w.b.String()
	return f
}
