package synth

import (
	"fmt"
	"math/rand"
)

// Models used by the generator, with their kind. Every dialect writer
// declares all of them, so that no kind depends on a naming rule.
var Models = []struct {
	Name string
	Kind Kind
}{
	{"nch", NMOS}, {"nch_lvt", NMOS}, {"pch", PMOS}, {"pch_lvt", PMOS},
	{"rppoly", Res}, {"rnwell", Res}, {"cmom", Cap}, {"cmim", Cap}, {"lspiral", Ind},
	{"dnwell", Diode}, {"desd", Diode}, {"qvnpn", BJT}, {"qlnpn", BJT}, {"jnch", JFET}, {"jnlv", JFET},
}

// Boxes are the cells without a content, with their number of ports.
var Boxes = map[string]int{"pad_cell": 3, "dig_core": 5}

func modelsOf(k Kind) []string {
	var out []string
	for _, m := range Models {
		if m.Kind == k {
			out = append(out, m.Name)
		}
	}
	return out
}

// Config chooses what Generate puts in a netlist.
type Config struct {
	// Devices is the approximate number of devices per random cell.
	Devices int
	// Leaves is the number of leaf cells and Blocks the number of cells
	// that instantiate others; Fan the instances per block.
	Leaves, Blocks, Fan int
	// Params gives cells parameters, and Globals global parameters.
	Params, Globals bool
	// Nested defines some cells inside the cell that uses them.
	Nested bool
	// Mult uses m on devices and instances.
	Mult bool
	// Passive adds R, C, L, diodes and bipolars to the transistors.
	Passive bool
	// GlobalNets declares a global supply net used inside cells.
	GlobalNets bool
	// NoGround leaves out net 0, which an extraction with a ground net of
	// another name does not tell from it.
	NoGround bool
	// Boxes adds instances of empty cells, and Geometry w and l on
	// resistors.
	Boxes, Geometry bool
	// Layout adds ad, as, pd and ps to the transistors.
	Layout bool
}

// RandomConfig draws a configuration: from flat to four levels, with a
// random set of features.
func RandomConfig(r *rand.Rand) Config {
	c := Config{Devices: 2 + r.Intn(8), Leaves: r.Intn(4), Fan: 1 + r.Intn(4),
		Params: r.Intn(2) == 0, Nested: r.Intn(3) == 0, Mult: r.Intn(2) == 0,
		Passive: r.Intn(3) > 0, GlobalNets: r.Intn(4) == 0, Layout: r.Intn(4) == 0,
		Boxes: r.Intn(3) == 0, Geometry: r.Intn(4) == 0}
	c.Globals = c.Params && r.Intn(2) == 0
	if c.Leaves > 0 {
		c.Blocks = r.Intn(4)
	}
	return c
}

// localNet names an internal net of a cell.
func localNet(i int) string {
	if Avoid("flat-net-n-suffix") {
		return fmt.Sprintf("k%d", i)
	}
	return fmt.Sprintf("n%d", i)
}

type builder struct {
	r   *rand.Rand
	c   Config
	n   *Netlist
	pad int
}

func (b *builder) pick(s []string) string { return s[b.r.Intn(len(s))] }

// Lengths in metres: w is a multiple of 10 nm, l one of a few nodes.
func (b *builder) width() Value  { return Num(int64(10+b.r.Intn(400)), -8) }
func (b *builder) length() Value { return Num([]int64{40, 60, 100, 180, 350}[b.r.Intn(5)], -9) }

// size returns a number, or an expression of the parameters of the cell
// and of the netlist.
func (b *builder) size(c *Cell, kind string, v Value) Value {
	var names []string
	for _, p := range c.Params {
		if p.Name[:1] == kind {
			names = append(names, p.Name)
		}
	}
	for q := c.Parent; q != nil; q = q.Parent {
		for _, p := range q.Params {
			if p.Name[:1] == kind {
				names = append(names, p.Name)
			}
		}
	}
	for _, p := range b.n.Params {
		if p.Name[:1] == kind {
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 || b.r.Intn(3) == 0 {
		return v
	}
	x := Ref(b.pick(names))
	switch b.r.Intn(5) {
	case 0:
		return Op('*', Num(int64(2+b.r.Intn(3)), 0), x)
	case 1:
		return Op('+', x, v)
	case 2:
		return Op('/', x, Num(2, 0))
	case 3:
		return Op('*', Op('+', x, v), Num(15, -1))
	}
	return x
}

func (b *builder) mos(c *Cell, name string, k Kind, nets ...string) *Dev {
	model := "nch"
	if k == PMOS {
		model = "pch"
	}
	if b.r.Intn(8) == 0 {
		model += "_lvt"
	}
	d := &Dev{Name: name, Kind: k, Nets: nets, Model: model}
	d.Set("w", b.size(c, "w", b.width()))
	d.Set("l", b.length())
	if b.r.Intn(4) == 0 {
		d.Set("nf", Num(int64(1+b.r.Intn(4)), 0))
	}
	if b.c.Mult && b.r.Intn(4) == 0 {
		d.Set("m", Num(int64(1+b.r.Intn(4)), 0))
	}
	if b.c.Layout && b.r.Intn(2) == 0 {
		d.Set("ad", Num(int64(1+b.r.Intn(90)), -15))
		d.Set("as", Num(int64(1+b.r.Intn(90)), -15))
		d.Set("pd", Num(int64(1+b.r.Intn(90)), -8))
		d.Set("ps", Num(int64(1+b.r.Intn(90)), -8))
	}
	c.Devs = append(c.Devs, d)
	return d
}

func (b *builder) two(c *Cell, name string, k Kind, x, y string) *Dev {
	d := &Dev{Name: name, Kind: k, Nets: []string{x, y}}
	switch k {
	case Res:
		d.Set("r", b.size(c, "r", Num(int64(1+b.r.Intn(990)), b.r.Intn(4))))
	case Cap:
		d.Set("c", b.size(c, "c", Num(int64(1+b.r.Intn(990)), -15)))
	case Ind:
		d.Set("l", Num(int64(1+b.r.Intn(990)), -11))
	case Diode:
		d.Model = b.pick(modelsOf(Diode))
		d.Set("area", Num(int64(1+b.r.Intn(99)), -13))
		if b.r.Intn(3) == 0 {
			d.Set("pj", Num(int64(1+b.r.Intn(99)), -7))
		}
	}
	if k != Diode && b.r.Intn(3) == 0 {
		d.Model = b.pick(modelsOf(k))
	}
	if k == Res && d.Model != "" && b.c.Geometry {
		d.Set("w", b.width())
		d.Set("l", Num(int64(10+b.r.Intn(400)), -7))
	}
	if b.c.Mult && k != Diode && b.r.Intn(5) == 0 {
		d.Set("m", Num(int64(2+b.r.Intn(3)), 0))
	}
	c.Devs = append(c.Devs, d)
	return d
}

// params gives a cell parameters used by its devices.
func (b *builder) params(c *Cell) {
	if !b.c.Params {
		return
	}
	for _, p := range []Param{{"wn", b.width()}, {"wp", b.width()}, {"rr", Num(int64(1+b.r.Intn(99)), 2)}, {"cc", Num(int64(1+b.r.Intn(99)), -15)}} {
		if b.r.Intn(2) == 0 {
			c.Params = append(c.Params, p)
		}
	}
	if len(c.Params) > 0 && c.Params[0].Name == "wn" && b.r.Intn(3) == 0 {
		c.Params = append(c.Params, Param{"wx", Op('*', Ref("wn"), Num(2, 0))})
	}
	if !b.c.Globals {
		return
	}
	// A cell may hide a global parameter, and the default of another cell
	// must then not see the value of the cell that instantiates it.
	if b.r.Intn(3) == 0 {
		c.Params = append(c.Params, Param{"wg", b.width()})
	}
	if b.r.Intn(3) == 0 {
		c.Params = append(c.Params, Param{"rg", Num(int64(1+b.r.Intn(99)), 1)})
	}
	if b.r.Intn(2) == 0 {
		c.Params = append(c.Params, Param{"wy", Op('*', Ref("wg"), Num(2, 0))})
	}
	if b.r.Intn(2) == 0 {
		c.Params = append(c.Params, Param{"ry", Op('+', Ref("rg"), Num(50, 0))})
	}
}

// leaf makes one of the usual small cells, or a random one.
func (b *builder) leaf(name string, parent *Cell) *Cell {
	c := &Cell{Name: name, Parent: parent}
	b.params(c)
	switch b.r.Intn(11) {
	case 0: // inverter
		c.Ports = []string{"a", "y", "vdd", "vss"}
		b.mos(c, "mp", PMOS, "y", "a", "vdd", "vdd")
		b.mos(c, "mn", NMOS, "y", "a", "vss", "vss")
	case 1: // nand2
		c.Ports = []string{"a", "b", "y", "vdd", "vss"}
		b.mos(c, "mp0", PMOS, "y", "a", "vdd", "vdd")
		b.mos(c, "mp1", PMOS, "y", "b", "vdd", "vdd")
		b.mos(c, "mn0", NMOS, "y", "a", "x", "vss")
		b.mos(c, "mn1", NMOS, "x", "b", "vss", "vss")
	case 2: // transmission gate
		c.Ports = []string{"a", "b", "en", "enb", "vdd", "vss"}
		b.mos(c, "mp", PMOS, "a", "enb", "b", "vdd")
		b.mos(c, "mn", NMOS, "a", "en", "b", "vss")
	case 3: // latch sense amplifier
		c.Ports = []string{"bl", "blb", "se", "vdd", "vss"}
		w, l := b.width(), b.length()
		for i, d := range []*Dev{
			b.mos(c, "m1", NMOS, "bl", "blb", "s", "vss"), b.mos(c, "m2", NMOS, "blb", "bl", "s", "vss"),
			b.mos(c, "m3", PMOS, "bl", "blb", "vdd", "vdd"), b.mos(c, "m4", PMOS, "blb", "bl", "vdd", "vdd"),
		} {
			d.Params, d.Model = nil, []string{"nch", "nch", "pch", "pch"}[i]
			d.Set("w", w)
			d.Set("l", l)
		}
		b.mos(c, "m5", NMOS, "s", "se", "vss", "vss")
	case 4: // bit cell
		c.Ports = []string{"bl", "blb", "wl", "vdd", "vss"}
		wn, wp, wa, l := b.width(), b.width(), b.width(), b.length()
		for i, d := range []*Dev{
			b.mos(c, "mn1", NMOS, "q", "qb", "vss", "vss"), b.mos(c, "mn2", NMOS, "qb", "q", "vss", "vss"),
			b.mos(c, "mp1", PMOS, "q", "qb", "vdd", "vdd"), b.mos(c, "mp2", PMOS, "qb", "q", "vdd", "vdd"),
			b.mos(c, "ma1", NMOS, "bl", "wl", "q", "vss"), b.mos(c, "ma2", NMOS, "blb", "wl", "qb", "vss"),
		} {
			d.Params, d.Model = nil, []string{"nch", "nch", "pch", "pch", "nch", "nch"}[i]
			d.Set("w", []Value{wn, wn, wp, wp, wa, wa}[i])
			d.Set("l", l)
		}
	case 5: // current mirror
		c.Ports = []string{"iin", "iout", "vss"}
		b.mos(c, "m0", NMOS, "iin", "iin", "vss", "vss")
		b.mos(c, "m1", NMOS, "iout", "iin", "vss", "vss")
	case 6: // RC ladder of designed devices
		c.Ports = []string{"in", "out", "vss"}
		at := "in"
		k := 2 + b.r.Intn(4)
		for i := 0; i < k; i++ {
			next := localNet(i)
			if i == k-1 {
				next = "out"
			}
			b.two(c, fmt.Sprintf("r%d", i), Res, at, next)
			b.two(c, fmt.Sprintf("c%d", i), Cap, next, "vss")
			at = next
		}
	case 7: // differential pair
		c.Ports = []string{"inp", "inn", "op", "on", "bias", "vss"}
		b.mos(c, "m1", NMOS, "on", "inp", "tail", "vss")
		b.mos(c, "m2", NMOS, "op", "inn", "tail", "vss")
		b.mos(c, "m3", NMOS, "tail", "bias", "vss", "vss")
	default:
		b.random(c, 2+b.r.Intn(b.c.Devices+1))
	}
	return c
}

// random fills a cell with devices on random nets.
func (b *builder) random(c *Cell, devices int) {
	if c.Ports == nil {
		for i, k := 0, 2+b.r.Intn(4); i < k; i++ {
			c.Ports = append(c.Ports, fmt.Sprintf("p%d", i))
		}
	}
	nets := append([]string{}, c.Ports...)
	for i, k := 0, 1+b.r.Intn(devices+1); i < k; i++ {
		nets = append(nets, localNet(i))
	}
	if !b.c.NoGround {
		nets = append(nets, "0")
	}
	nets = append(nets, b.n.Globals...)
	b.devices(c, nets, devices)
}

func (b *builder) devices(c *Cell, nets []string, devices int) {
	for i := 0; i < devices; i++ {
		b.pad++
		x, y := b.pick(nets), b.pick(nets)
		for x == y {
			y = b.pick(nets)
		}
		k := b.r.Intn(10)
		if !b.c.Passive {
			k = b.r.Intn(6)
		}
		switch {
		case b.c.Boxes && b.r.Intn(6) == 0:
			name := []string{"pad_cell", "dig_core"}[b.r.Intn(2)]
			d := &Dev{Name: fmt.Sprintf("xbox%d", b.pad), Kind: Box, Model: name}
			for j := 0; j < Boxes[name]; j++ {
				d.Nets = append(d.Nets, b.pick(nets))
			}
			c.Devs = append(c.Devs, d)
		case k < 6:
			kind, name := NMOS, "mn"
			if b.r.Intn(2) == 0 {
				kind, name = PMOS, "mp"
			}
			b.mos(c, fmt.Sprintf("%s_%d", name, b.pad), kind, x, b.pick(nets), y, b.pick(nets))
		case k == 6:
			b.two(c, fmt.Sprintf("r_%d_", b.pad), Res, x, y)
		case k == 7:
			b.two(c, fmt.Sprintf("c_%d_", b.pad), Cap, x, y)
		case k == 8 && b.r.Intn(2) == 0:
			b.two(c, fmt.Sprintf("l_%d_", b.pad), Ind, x, y)
		case k == 8:
			b.two(c, fmt.Sprintf("d_%d", b.pad), Diode, x, y)
		case b.r.Intn(3) == 0:
			d := &Dev{Name: fmt.Sprintf("j_%d", b.pad), Kind: JFET, Nets: []string{x, b.pick(nets), y}, Model: b.pick(modelsOf(JFET))}
			d.Set("area", Num(int64(1+b.r.Intn(8)), 0))
			c.Devs = append(c.Devs, d)
		default:
			d := &Dev{Name: fmt.Sprintf("q_%d", b.pad), Kind: BJT, Nets: []string{x, b.pick(nets), y}, Model: b.pick(modelsOf(BJT))}
			d.Set("area", Num(int64(1+b.r.Intn(8)), 0))
			c.Devs = append(c.Devs, d)
		}
	}
}

// instance adds an instance of sub to c on nets of the pool. Supply
// ports go to the nets of the same name when the pool has them.
func (b *builder) instance(c, sub *Cell, nets []string) *Dev {
	b.pad++
	d := &Dev{Name: fmt.Sprintf("x%d", b.pad), Kind: Inst, Sub: sub}
	has := map[string]bool{}
	for _, n := range nets {
		has[n] = true
	}
	for _, p := range sub.Ports {
		n := b.pick(nets)
		if (p == "vdd" || p == "vss") && has[p] {
			n = p
		}
		d.Nets = append(d.Nets, n)
	}
	for _, p := range sub.Params {
		if p.Val.Expr != nil || b.r.Intn(3) > 0 {
			continue
		}
		switch p.Name[:1] {
		case "w":
			d.Set(p.Name, b.size(c, "w", b.width()))
		case "r":
			d.Set(p.Name, b.size(c, "r", Num(int64(1+b.r.Intn(99)), 2)))
		case "c":
			d.Set(p.Name, b.size(c, "c", Num(int64(1+b.r.Intn(99)), -15)))
		}
	}
	if b.c.Mult && b.r.Intn(5) == 0 {
		d.Set("m", Num(int64(2+b.r.Intn(2)), 0))
	}
	c.Devs = append(c.Devs, d)
	return d
}

func (b *builder) block(name string, ports int, subs []*Cell, top bool) *Cell {
	c := &Cell{Name: name}
	for i := 0; i < ports; i++ {
		c.Ports = append(c.Ports, fmt.Sprintf("io%d", i))
	}
	c.Ports = append(c.Ports, "vdd", "vss")
	if !top || b.r.Intn(3) == 0 {
		b.params(c)
	}
	nets := append([]string{}, c.Ports...)
	for i, k := 0, 2+b.r.Intn(3+b.c.Fan*2); i < k; i++ {
		nets = append(nets, fmt.Sprintf("net%d", i))
	}
	if b.c.Nested && b.r.Intn(2) == 0 {
		// Two blocks may nest different cells of the same name.
		in := b.leaf("inner", c)
		c.Cells = append(c.Cells, in)
		b.instance(c, in, nets)
	}
	if len(subs) > 0 {
		for i, k := 0, 1+b.r.Intn(b.c.Fan+1); i < k; i++ {
			b.instance(c, subs[b.r.Intn(len(subs))], nets)
		}
	}
	b.devices(c, nets, 1+b.r.Intn(b.c.Devices+1))
	return c
}

// Generate returns a random netlist whose top cell is "top".
func Generate(r *rand.Rand, c Config) *Netlist {
	b := &builder{r: r, c: c, n: &Netlist{}}
	if c.Globals {
		b.n.Params = []Param{{"wg", b.width()}, {"rg", Num(int64(1+r.Intn(99)), 1)}}
		if r.Intn(2) == 0 {
			b.n.Params = append(b.n.Params, Param{"wh", Op('*', Ref("wg"), Num(3, 0))})
		}
	}
	if c.GlobalNets {
		b.n.Globals = []string{"vpwr"}
	}
	var subs []*Cell
	for i := 0; i < c.Leaves; i++ {
		subs = append(subs, b.leaf(fmt.Sprintf("leaf%d", i), nil))
	}
	for i := 0; i < c.Blocks; i++ {
		subs = append(subs, b.block(fmt.Sprintf("block%d", i), 1+r.Intn(4), subs, false))
	}
	top := b.block("top", 2+r.Intn(4), subs, true)
	b.n.Cells = append(subs, top)
	b.n.Top = top
	b.n.Prune()
	return b.n
}

// Array returns a regular circuit full of symmetry: rows × cols bit
// cells on shared word and bit lines, with a sense amplifier per column
// and a driver chain per row.
func Array(r *rand.Rand, rows, cols int) *Netlist {
	b := &builder{r: r, n: &Netlist{}}
	mk := func(name string, ports ...string) *Cell {
		c := &Cell{Name: name, Ports: ports}
		b.n.Cells = append(b.n.Cells, c)
		return c
	}
	size := func(d *Dev, w int64) {
		d.Params = []Param{{"w", Num(w, -8)}, {"l", Num(40, -9)}}
		d.Model = map[Kind]string{NMOS: "nch", PMOS: "pch"}[d.Kind]
	}
	bit := mk("bitcell", "bl", "blb", "wl", "vdd", "vss")
	size(b.mos(bit, "mn1", NMOS, "q", "qb", "vss", "vss"), 20)
	size(b.mos(bit, "mn2", NMOS, "qb", "q", "vss", "vss"), 20)
	size(b.mos(bit, "mp1", PMOS, "q", "qb", "vdd", "vdd"), 10)
	size(b.mos(bit, "mp2", PMOS, "qb", "q", "vdd", "vdd"), 10)
	size(b.mos(bit, "ma1", NMOS, "bl", "wl", "q", "vss"), 14)
	size(b.mos(bit, "ma2", NMOS, "blb", "wl", "qb", "vss"), 14)
	inv := mk("inv", "a", "y", "vdd", "vss")
	size(b.mos(inv, "mp", PMOS, "y", "a", "vdd", "vdd"), 80)
	size(b.mos(inv, "mn", NMOS, "y", "a", "vss", "vss"), 40)
	sa := mk("sa", "bl", "blb", "se", "vdd", "vss")
	size(b.mos(sa, "m1", NMOS, "bl", "blb", "s", "vss"), 60)
	size(b.mos(sa, "m2", NMOS, "blb", "bl", "s", "vss"), 60)
	size(b.mos(sa, "m3", PMOS, "bl", "blb", "vdd", "vdd"), 30)
	size(b.mos(sa, "m4", PMOS, "blb", "bl", "vdd", "vdd"), 30)
	size(b.mos(sa, "m5", NMOS, "s", "se", "vss", "vss"), 200)
	top := mk("top", "se", "vdd", "vss")
	in := func(name string, c *Cell, nets ...string) {
		top.Devs = append(top.Devs, &Dev{Name: name, Kind: Inst, Sub: c, Nets: nets})
	}
	for y := 0; y < rows; y++ {
		wl := fmt.Sprintf("wl[%d]", y)
		top.Ports = append(top.Ports, fmt.Sprintf("sel[%d]", y))
		in(fmt.Sprintf("xdrv%da", y), inv, fmt.Sprintf("sel[%d]", y), fmt.Sprintf("wlb[%d]", y), "vdd", "vss")
		in(fmt.Sprintf("xdrv%db", y), inv, fmt.Sprintf("wlb[%d]", y), wl, "vdd", "vss")
		for x := 0; x < cols; x++ {
			in(fmt.Sprintf("xbit%d_%d", y, x), bit, fmt.Sprintf("bl[%d]", x), fmt.Sprintf("blb[%d]", x), wl, "vdd", "vss")
		}
	}
	for x := 0; x < cols; x++ {
		in(fmt.Sprintf("xsa%d", x), sa, fmt.Sprintf("bl[%d]", x), fmt.Sprintf("blb[%d]", x), "se", "vdd", "vss")
	}
	b.n.Top = top
	return b.n
}
