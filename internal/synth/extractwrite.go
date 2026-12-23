package synth

import (
	"fmt"
	"strings"
)

var pinNames = map[Kind][]string{NMOS: {"D", "G", "S", "B"}, PMOS: {"D", "G", "S", "B"}, BJT: {"C", "B", "E"}, JFET: {"D", "G", "S"}}

func pinName(d *Dev, i int) string {
	if p := pinNames[d.Kind]; p != nil {
		return p[i]
	}
	return []string{"PLUS", "MINUS"}[i]
}

// WriteExtraction writes an extraction as one file. Numbers follow the
// style; the layout of the file is that of the format.
func WriteExtraction(x *Extraction, f Format, base string, s Style) Files {
	switch f {
	case SPEF:
		return one(base+".spef", x.spef())
	case DSPF:
		return one(base+".dspf", x.flat(f, Spice, s))
	}
	d := map[Format]Dialect{PexHSpice: HSpice, PexEldo: Eldo, PexSpectre: Spectre, PexMagic: Spice}[f]
	return one(base+d.Ext(), x.flat(f, d, s))
}

func one(name, data string) Files {
	return Files{Entry: name, Data: map[string]string{name: data}}
}

// flat writes the formats that hold the devices.
func (x *Extraction) flat(f Format, d Dialect, s Style) string {
	w := &writer{d: d, s: s, r: s.R, b: &strings.Builder{}}
	delim := ":"
	if f == PexMagic {
		delim = ".n"
	}
	// escaped writes a name in Spectre, where "/" and ":" need "\".
	escaped := func(n string) string {
		if d == Spectre {
			return strings.NewReplacer("/", `\/`, ":", `\:`, "[", `\[`, "]", `\]`).Replace(n)
		}
		return n
	}
	node := func(n *PexNet, i int) string {
		if i == 0 {
			return n.Name
		}
		if f == DSPF && i <= len(n.Pins) {
			p := n.Pins[i-1]
			return p.Dev.Name + ":" + pinName(p.Dev, p.Pin)
		}
		return fmt.Sprintf("%s%s%d", n.Name, delim, i)
	}
	at := map[PexPin]string{}
	for _, n := range x.Nets {
		for i, p := range n.Pins {
			at[p] = node(n, i+1)
		}
	}
	line := func(format string, a ...any) { fmt.Fprintf(w.b, format+"\n", a...) }
	switch f {
	case DSPF:
		line("*|DSPF 1.3")
		line("*|DESIGN \"top\"")
		line("*|DIVIDER /")
		line("*|DELIMITER :")
	case PexSpectre:
		line("// Calibre extraction\nsimulator lang=spectre")
	case PexMagic:
		line("* NGSPICE file created from top.ext - technology: synthetic")
	default:
		line("* Calibre xRC extraction")
	}
	w.models()
	if d == Spectre {
		line("subckt top (%s)", escaped(strings.Join(x.Ports, " ")))
	} else {
		line(".subckt top %s", strings.Join(x.Ports, " "))
	}
	if f == DSPF {
		line("*|GROUND_NET %s", Ground)
	}
	nr, nc := 0, 0
	two := func(kind string, a, b string, v Value) {
		id := &nr
		if kind == "c" {
			id = &nc
		}
		*id++
		if d == Spectre {
			line("%s%d (%s %s) %s %s=%s", kind, *id, escaped(a), escaped(b), map[string]string{"r": "resistor", "c": "capacitor"}[kind], kind, w.number(v))
			return
		}
		line("%s%d %s %s %s", kind, *id, a, b, w.number(v))
	}
	for _, n := range x.Nets {
		if f == DSPF {
			var sum int64
			for _, c := range n.Cs {
				sum += units(c.C, atto)
			}
			for _, c := range x.Coup {
				if c.A == n || c.B == n {
					sum += units(c.Value, atto)
				}
			}
			line("*|NET %s %gPF", n.Name, float64(sum)*1e-6)
			if contains(x.Ports, n.Name) {
				line("*|P (%s B 0 0 0)", n.Name)
			}
			for i, p := range n.Pins {
				line("*|I (%s %s %s B 0 0 0)", node(n, i+1), p.Dev.Name, pinName(p.Dev, p.Pin))
			}
			for i := 0; i < n.Subs; i++ {
				line("*|S (%s 0 0)", node(n, 1+len(n.Pins)+i))
			}
		}
		for _, r := range n.Rs {
			two("r", node(n, r.A), node(n, r.B), r.R)
		}
		for _, c := range n.Cs {
			two("c", node(n, c.Node), Ground, c.C)
		}
		for _, c := range x.Coup {
			if c.A == n {
				two("c", node(n, c.NA), node(c.B, c.NB), c.Value)
			}
		}
	}
	if f == DSPF {
		line("* Instance Section")
	}
	for _, dev := range x.Devs {
		e := *dev
		e.Name = escaped(dev.Name)
		e.Nets = nil
		for i, net := range dev.Nets {
			if own, ok := at[PexPin{dev, i}]; ok {
				net = own
			}
			e.Nets = append(e.Nets, escaped(net))
		}
		w.dev(&e)
	}
	if d == Spectre {
		line("ends top")
	} else {
		line(".ends")
	}
	return w.b.String()
}

// spef writes the network in SPEF, with a name map: every net has a
// section, and couplings are listed in both.
func (x *Extraction) spef() string {
	b := &strings.Builder{}
	line := func(format string, a ...any) { fmt.Fprintf(b, format+"\n", a...) }
	line("*SPEF \"IEEE 1481-1998\"\n*DESIGN \"top\"\n*DIVIDER /\n*DELIMITER :\n*BUS_DELIMITER [ ]")
	line("*T_UNIT 1 NS\n*C_UNIT 1 FF\n*R_UNIT 1 OHM\n*L_UNIT 1 HENRY\n\n*NAME_MAP")
	id := map[string]int{}
	name := func(s string) string { return fmt.Sprintf("*%d", id[s]) }
	add := func(s string) {
		if _, ok := id[s]; !ok {
			id[s] = len(id) + 1
			line("*%d %s", id[s], strings.NewReplacer("[", `\[`, "]", `\]`).Replace(s))
		}
	}
	for _, n := range x.Nets {
		add(n.Name)
	}
	for _, d := range x.Devs {
		add(d.Name)
	}
	line("\n*PORTS")
	for _, p := range x.Ports {
		if _, ok := id[p]; ok {
			p = name(p)
		}
		line("%s B", p)
	}
	node := func(n *PexNet, i int) string {
		if i == 0 {
			return name(n.Name)
		}
		if i <= len(n.Pins) {
			p := n.Pins[i-1]
			return name(p.Dev.Name) + ":" + pinName(p.Dev, p.Pin)
		}
		return fmt.Sprintf("%s:%d", name(n.Name), i)
	}
	fF := func(v Value) string { return decimal(v.Mant, v.Exp+15) }
	for _, n := range x.Nets {
		line("\n*D_NET %s 0\n*CONN", name(n.Name))
		if contains(x.Ports, n.Name) {
			line("*P %s B", name(n.Name))
		}
		for i, p := range n.Pins {
			line("*I %s B *D %s", node(n, i+1), p.Dev.Model)
		}
		line("*CAP")
		k := 0
		for _, c := range n.Cs {
			k++
			line("%d %s %s", k, node(n, c.Node), fF(c.C))
		}
		for _, c := range x.Coup {
			switch n {
			case c.A:
				k++
				line("%d %s %s %s", k, node(n, c.NA), node(c.B, c.NB), fF(c.Value))
			case c.B:
				k++
				line("%d %s %s %s", k, node(n, c.NB), node(c.A, c.NA), fF(c.Value))
			}
		}
		line("*RES")
		for i, r := range n.Rs {
			line("%d %s %s %s", i+1, node(n, r.A), node(n, r.B), decimal(r.R.Mant, r.R.Exp))
		}
		line("*END")
	}
	return b.String()
}
