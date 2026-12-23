package compare

import (
	"maps"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// Per-subcircuit mode (specs/comparison/hierarchy.md#mode-2-per-subcircuit):
// cell definitions are compared pairwise, each one with its subcircuit
// instances kept as black-box devices. The comparisons are then joined
// into one Compare whose designs are the disjoint union of the cells'
// designs, with device paths and net names prefixed by the cell name
// ("inv.MN1", "inv.a"), so that classification, the result and every view
// work as in flatten mode.

// Cell statuses before classification.
const (
	CellCompared = "compared"
	CellAOnly    = "a-only"
	CellBOnly    = "b-only"
	CellUnused   = "unused"
)

// CellPair is a pair of cell definitions.
type CellPair struct {
	// A and B are the cell names ("outer.inner" for a nested definition);
	// "" when the side has none.
	A, B string
	// State is compared, a-only, b-only or unused.
	State                  string
	InstancesA, InstancesB int64
	// Mapped is set when the pair comes from cell_map, pairs the top cells
	// under different names, or is nested in such a pair.
	Mapped bool
	// parasitic is set for a cell of one side only that holds parasitics
	// and no device: it makes no device row, and counts as a difference.
	parasitic bool
	// First and last+1 merged devices and nets of each side.
	devA, devB [2]int
	netA, netB [2]int
}

// cellPrefix is the prefix of the paths and nets of a cell.
func cellPrefix(name string) string {
	if name == "" {
		return ""
	}
	return name + "."
}

// sideFold reports whether a netlist has SPICE family files.
func spiceFamily(nl *ir.Netlist) bool {
	for _, f := range nl.Files {
		if f.Dialect.SpiceFamily() {
			return true
		}
	}
	return false
}

// emptyDesign is the design of a cell missing on one side.
func emptyDesign(nl *ir.Netlist) *elab.Design {
	return &elab.Design{Side: nl.Side, Netlist: nl, SpiceFamily: spiceFamily(nl)}
}

func (c *Compare) runPerSubckt(a, b *ir.Netlist, env Env, progress func(string)) {
	o := c.Options
	progress("elaborate")
	cellOptions := func(top string, po *parse.Options) elab.Options {
		x := elabOptions(o, env, top, po)
		x.AllCells = o.AllCells
		return x
	}
	ha := elab.Cells(a, cellOptions(env.TopA, env.ParseA))
	hb := elab.Cells(b, cellOptions(env.TopB, env.ParseB))
	c.Diags.Append(&ha.Diags)
	c.Diags.Append(&hb.Diags)
	if ha.Fatal || hb.Fatal {
		c.Fatal = true
		return
	}
	for i, h := range []*elab.Hierarchy{ha, hb} {
		if h.Flat() && !o.AllCells {
			c.Diags.Addf("CMP-E-FLAT", nil, "%s is flat: only Flatten both is available (hierarchy = per_subckt needs subcircuits on both sides)", "AB"[i:i+1])
			c.Fatal = true
		}
	}
	if c.Fatal {
		return
	}
	fold := o.NameCase == "insensitive" || o.NameCase == "auto" && (spiceFamily(a) || spiceFamily(b))
	key := func(n string) string {
		if fold {
			return strings.ToLower(n)
		}
		return n
	}
	c.loadCards(a, b, fold, env)
	cellMap := map[string]string{}
	for k, v := range o.CellMap {
		cellMap[key(k)] = key(v)
	}
	// B definitions by the cell they are nested in (nil at top level) and
	// name, and by path; used ones remember their instance count.
	type bdef struct {
		s     *ir.Subckt
		uses  int64
		used  bool
		taken bool
	}
	type scopedName struct {
		in   *ir.Subckt
		name string
	}
	bs := map[scopedName]*bdef{}
	bPaths := map[string]*bdef{}
	byDef := map[*ir.Subckt]*bdef{}
	var bOrder []*bdef
	addB := func(d *bdef) {
		bs[scopedName{d.s.Parent, key(d.s.Name)}] = d
		// A top-level cell named "x.y" hides the cell y nested in x.
		if k := key(d.s.Path()); d.s.Parent == nil || bPaths[k] == nil {
			bPaths[k] = d
		}
		byDef[d.s] = d
		bOrder = append(bOrder, d)
	}
	for _, u := range hb.Used {
		addB(&bdef{s: u.Cell, uses: u.Instances, used: true})
	}
	for _, s := range hb.Unused {
		addB(&bdef{s: s})
	}
	type pair struct {
		CellPair
		a, b *ir.Subckt
	}
	var pairs []pair
	// partner is the B definition each A definition is paired with. A
	// nested definition is looked for in the partner of the cell it is
	// defined in, which comes before it in both lists.
	partner := map[*ir.Subckt]*ir.Subckt{}
	find := func(s *ir.Subckt) (*bdef, bool) {
		if m, ok := cellMap[key(s.Path())]; ok {
			return bPaths[m], true
		}
		if s.Parent == nil {
			return bs[scopedName{nil, key(s.Name)}], false
		}
		in := partner[s.Parent]
		if in == nil {
			return nil, false
		}
		d := bs[scopedName{in, key(s.Name)}]
		return d, d != nil && key(s.Path()) != key(d.s.Path())
	}
	for i, u := range ha.Used {
		var d *bdef
		mapped := false
		if i == 0 && !o.AllCells {
			// The top cells are paired whatever their names (not without a
			// top cell, REQ-CMP-022).
			d = bOrder[0]
			mapped = key(u.Cell.Name) != key(d.s.Name)
		} else {
			d, mapped = find(u.Cell)
		}
		p := pair{CellPair: CellPair{A: u.Cell.Path(), InstancesA: u.Instances, State: CellAOnly}, a: u.Cell}
		if d != nil && !d.taken {
			d.taken = true
			partner[u.Cell] = d.s
			p.B, p.InstancesB, p.State, p.Mapped, p.b = d.s.Path(), d.uses, CellCompared, mapped, d.s
		}
		pairs = append(pairs, p)
	}
	for _, d := range bOrder {
		if d.used && !d.taken {
			d.taken = true
			pairs = append(pairs, pair{CellPair: CellPair{B: d.s.Path(), InstancesB: d.uses, State: CellBOnly}, b: d.s})
		}
	}
	for _, s := range ha.Unused {
		p := pair{CellPair: CellPair{A: s.Path(), State: CellUnused}, a: s}
		if d, mapped := find(s); d != nil && !d.taken {
			d.taken = true
			partner[s] = d.s
			p.B, p.Mapped, p.b = d.s.Path(), mapped, d.s
		}
		pairs = append(pairs, p)
	}
	for _, d := range bOrder {
		if !d.taken {
			pairs = append(pairs, pair{CellPair: CellPair{B: d.s.Path(), State: CellUnused}, b: d.s})
		}
	}
	listedA := map[*ir.Subckt]bool{}
	for _, p := range pairs {
		if p.a != nil {
			listedA[p.a] = true
		}
	}
	// Model map: a child instance is a black box whose model is the path of
	// its cell; paired cells with other paths map like models. Instances of
	// cells that are not paired keep different models, so they differ.
	// Black-box pins are named after the ports of their cell; when a pair
	// anchors its ports by position, B pins take the A port names.
	renamed := map[string]string{}
	portRoles := map[string]map[string]string{}
	rename := func(a, b *ir.Subckt) {
		if key(a.Path()) != key(b.Path()) {
			renamed[strings.ToLower(a.Path())] = b.Path()
		}
	}
	for _, p := range pairs {
		if p.a == nil || p.b == nil {
			continue
		}
		rename(p.a, p.b)
		// Black boxes nested in paired cells are not compared, but they
		// are the same cell when they have the same name.
		if len(p.a.Subckts) > 0 && len(p.b.Subckts) > 0 && key(p.a.Path()) != key(p.b.Path()) {
			inB := map[string]*ir.Subckt{}
			for _, s := range p.b.Subckts {
				inB[key(s.Name)] = s
			}
			for _, s := range p.a.Subckts {
				if t := inB[key(s.Name)]; t != nil && !listedA[s] && byDef[t] == nil {
					rename(s, t)
				}
			}
		}
		if p.State == CellUnused || len(portMap(nil, p.a, p.b, key)) == 0 {
			continue
		}
		roles := map[string]string{}
		for i, port := range p.b.Ports {
			roles[port] = p.a.Ports[i]
		}
		portRoles[key(p.b.Path())] = roles
	}
	// modelMap is the model map of one cell: only the entries its devices
	// use, so that the cost does not grow with the number of cells.
	modelMap := func(d *elab.Design) map[string]string {
		out := maps.Clone(o.ModelMap)
		if out == nil {
			out = map[string]string{}
		}
		if len(renamed) > 0 {
			for i := range d.Devices {
				m := d.Devices[i].Model
				if b, ok := renamed[strings.ToLower(m)]; ok {
					out[m] = b
				}
			}
		}
		return out
	}
	var subs []*Compare
	compared := make([][2]string, len(pairs))
	for i, p := range pairs {
		if p.State != CellUnused {
			compared[i] = [2]string{p.A, p.B}
		}
	}
	devMapCell := deviceMapCells(o.DeviceMap, compared, key)
	for i := range pairs {
		p := &pairs[i]
		if p.State == CellUnused {
			continue
		}
		sub := &Compare{Options: o, pool: c.pool, cards: c.cards}
		sub.Options.NetMap = portMap(o.NetMap, p.a, p.b, key)
		sub.Options.DeviceMap, sub.deviceMapShown = cellDeviceMap(o.DeviceMap, devMapCell, i, p.A, p.B)
		elabCell := func(nl *ir.Netlist, s *ir.Subckt, po *parse.Options) *elab.Design {
			if s == nil {
				return emptyDesign(nl)
			}
			x := elabOptions(o, env, "", po)
			x.Cell, x.Leaves = s, true
			return elab.Elaborate(nl, x)
		}
		sub.A.Design = elabCell(a, p.a, env.ParseA)
		sub.B.Design = elabCell(b, p.b, env.ParseB)
		sub.Options.ModelMap = modelMap(sub.A.Design)
		renamePins(sub.B.Design, portRoles, key)
		if fold {
			// Black-box pins are named after ports: compare them without case.
			for _, d := range []*elab.Design{sub.A.Design, sub.B.Design} {
				foldPins(d)
			}
		}
		if c.cancelled(env) {
			return
		}
		if !sub.stages(fold, env, progress) {
			c.Diags.Append(&sub.Diags)
			c.Fatal = true
			return
		}
		if sub.Match.Cancelled {
			c.Cancelled = true
			return
		}
		c.Diags.Append(&sub.Diags)
		p.parasitic = p.State != CellCompared && sub.onlyParasitics()
		subs = append(subs, sub)
	}
	var names [][2]string
	for _, p := range pairs {
		if p.State != CellUnused {
			names = append(names, [2]string{p.A, p.B})
		}
	}
	c.join(subs, names, a, b, ha, hb)
	for i, cell := range devMapCell {
		if cell < 0 {
			e := o.DeviceMap[i]
			c.Diags.Addf("CMP-W-DEVICE-MAP", nil, "device_map %s = %s skipped: the paths name no compared cell pair (write them with the cell prefix, as in the rows)", e[0], e[1])
		}
	}
	if h := c.Match.Stats.Heuristic; h > 0 {
		c.Diags.Addf("CMP-W-PARTIAL-MATCH", nil, "%d device pairs depend on tie-breaking or partial matching", h)
	}
	cells := make([]CellPair, len(pairs))
	for i := range pairs {
		cells[i] = pairs[i].CellPair
	}
	k := 0
	for i := range cells {
		if cells[i].State == CellUnused {
			continue
		}
		cells[i].devA = c.cellDevs[k][0]
		cells[i].devB = c.cellDevs[k][1]
		cells[i].netA = c.cellNets[k][0]
		cells[i].netB = c.cellNets[k][1]
		k++
	}
	c.Cells = cells
}

// onlyParasitics reports whether the designs hold parasitics and no
// device, none having been excluded by a scope rule.
func (c *Compare) onlyParasitics() bool {
	for _, r := range c.Scope {
		if r.ExcludedA+r.ExcludedB > 0 {
			return false
		}
	}
	if len(c.A.Design.Devices)+len(c.B.Design.Devices) > 0 {
		return false
	}
	for _, d := range []*elab.Design{c.A.Design, c.B.Design} {
		if len(d.Caps)+len(d.SymCaps) > 0 {
			return true
		}
		for i := range d.Nets {
			if d.Nets[i].ResCount > 0 {
				return true
			}
		}
	}
	return false
}

// portMap adds the port pairs of two cells whose port names differ but
// whose port counts are equal (anchoring by position) to the net map.
func portMap(netMap map[string]string, a, b *ir.Subckt, key func(string) string) map[string]string {
	out := maps.Clone(netMap)
	if out == nil {
		out = map[string]string{}
	}
	if a == nil || b == nil || len(a.Ports) != len(b.Ports) {
		return out
	}
	names := map[string]bool{}
	for _, p := range b.Ports {
		names[key(p)] = true
	}
	same := true
	for _, p := range a.Ports {
		same = same && names[key(p)]
	}
	if same {
		return out
	}
	for i, p := range a.Ports {
		if key(p) != key(b.Ports[i]) {
			out[p] = b.Ports[i]
		}
	}
	return out
}

// join builds the union of the cell comparisons: designs, matching and
// per-side statistics. names are the cell names of each comparison.
func (c *Compare) join(subs []*Compare, names [][2]string, nla, nlb *ir.Netlist, ha, hb *elab.Hierarchy) {
	da := emptyDesign(nla)
	db := emptyDesign(nlb)
	da.Top, da.TopReason = ha.Top, ha.TopReason
	db.Top, db.TopReason = hb.Top, hb.TopReason
	m := &match.Result{}
	shift := func(xs []int32, off int) []int32 {
		out := make([]int32, len(xs))
		for i, x := range xs {
			out[i] = x
			if x >= 0 {
				out[i] = x + int32(off)
			}
		}
		return out
	}
	for k, sub := range subs {
		offDA, offDB := len(da.Devices), len(db.Devices)
		offNA, offNB := len(da.Nets), len(db.Nets)
		appendDesign(da, sub.A.Design, names[k][0])
		appendDesign(db, sub.B.Design, names[k][1])
		c.cellDevs = append(c.cellDevs, [2][2]int{{offDA, len(da.Devices)}, {offDB, len(db.Devices)}})
		c.cellNets = append(c.cellNets, [2][2]int{{offNA, len(da.Nets)}, {offNB, len(db.Nets)}})
		for ia, e := range sub.manualEntry {
			if c.manualEntry == nil {
				c.manualEntry = map[int32][2]string{}
			}
			c.manualEntry[ia+int32(offDA)] = e
		}
		sm := sub.Match
		m.DevA = append(m.DevA, shift(sm.DevA, offDB)...)
		m.DevB = append(m.DevB, shift(sm.DevB, offDA)...)
		m.DevMethod = append(m.DevMethod, sm.DevMethod...)
		m.DevClass = append(m.DevClass, sm.DevClass...)
		m.DevScore = append(m.DevScore, sm.DevScore...)
		m.NetA = append(m.NetA, shift(sm.NetA, offNB)...)
		m.NetB = append(m.NetB, shift(sm.NetB, offNA)...)
		m.NetMethod = append(m.NetMethod, sm.NetMethod...)
		m.NetClass = append(m.NetClass, sm.NetClass...)
		m.ActiveA = append(m.ActiveA, sm.ActiveA...)
		m.ActiveB = append(m.ActiveB, sm.ActiveB...)
		m.ClosestA = append(m.ClosestA, shift(sm.ClosestA, offDB)...)
		m.ClosestB = append(m.ClosestB, shift(sm.ClosestB, offDA)...)
		m.Stats.Rounds += sm.Stats.Rounds
		m.Stats.TieBreaks += sm.Stats.TieBreaks
		m.Stats.Partial += sm.Stats.Partial
		m.Stats.Votes += sm.Stats.Votes
		m.Stats.Heuristic += sm.Stats.Heuristic
		m.Stats.EdgeVisits += sm.Stats.EdgeVisits
		addSide(&c.A, &sub.A)
		addSide(&c.B, &sub.B)
		for i, r := range sub.Scope {
			if i >= len(c.Scope) {
				c.Scope = append(c.Scope, ScopeRule{Query: r.Query})
			}
			x := &c.Scope[i]
			x.ExcludedA += r.ExcludedA
			x.ExcludedB += r.ExcludedB
			for _, e := range r.Examples {
				if len(x.Examples) < maxScopeExamples {
					x.Examples = append(x.Examples, e)
				}
			}
		}
	}
	c.A.Design, c.B.Design, c.Match = da, db, m
}

func addSide(dst, src *Side) {
	ns := &dst.NetStats
	for _, g := range src.NetStats.Ground {
		dup := false
		for _, x := range ns.Ground {
			dup = dup || x == g
		}
		if !dup {
			ns.Ground = append(ns.Ground, g)
		}
	}
	ns.Shorts += src.NetStats.Shorts
	ns.Collisions += src.NetStats.Collisions
	ns.IntraCaps += src.NetStats.IntraCaps
	r := &dst.Reduction
	r.Shorted += src.Reduction.Shorted
	r.MergedCaps += src.Reduction.MergedCaps
	r.MergedSeriesR += src.Reduction.MergedSeriesR
	r.MergedParallel += src.Reduction.MergedParallel
	r.MergedMOS += src.Reduction.MergedMOS
	r.MergedStacks += src.Reduction.MergedStacks
}

// appendDesign appends the nets, devices and capacitance of a cell's
// design to d, prefixed with the cell name.
func appendDesign(d, x *elab.Design, cell string) {
	pre := cellPrefix(cell)
	offN := elab.NetID(len(d.Nets))
	for _, n := range x.Nets {
		n.Name, n.Norm = pre+n.Name, pre+n.Norm
		if len(n.Aliases) > 0 {
			al := make([]string, len(n.Aliases))
			for i, a := range n.Aliases {
				al[i] = pre + a
			}
			n.Aliases = al
		}
		d.Nets = append(d.Nets, n)
	}
	for _, dev := range x.Devices {
		dev.Path, dev.NormPath = pre+dev.Path, pre+dev.NormPath
		pins := make([]elab.Pin, len(dev.Pins))
		for i, p := range dev.Pins {
			pins[i] = p
			if p.Net >= 0 {
				pins[i].Net = p.Net + offN
			}
		}
		dev.Pins = pins
		orig := make([]elab.Origin, len(dev.Origin))
		for i, o := range dev.Origin {
			orig[i] = elab.Origin{Path: pre + o.Path, Loc: o.Loc}
		}
		dev.Origin = orig
		d.Devices = append(d.Devices, dev)
	}
	for _, cp := range x.Caps {
		cp.Nets = [2]elab.NetID{cp.Nets[0] + offN, cp.Nets[1] + offN}
		top := make([]ir.Contributor, len(cp.Top))
		for i, t := range cp.Top {
			t.Name = pre + t.Name
			top[i] = t
		}
		cp.Top = top
		d.Caps = append(d.Caps, cp)
	}
	for _, c := range x.SymCaps {
		c.Nets = [2]elab.NetID{c.Nets[0] + offN, c.Nets[1] + offN}
		c.Name = pre + c.Name
		d.SymCaps = append(d.SymCaps, c)
	}
	if cell != "" {
		d.Instances = append(d.Instances, elab.Instance{Path: cell, Cell: cell})
	}
	d.Stats.Instances += x.Stats.Instances
	d.Stats.Devices += x.Stats.Devices
	d.Stats.ExcludedSources += x.Stats.ExcludedSources
	d.Stats.Mutuals += x.Stats.Mutuals
	d.Diags.Append(&x.Diags)
}

// CellRow is a row of the Subcircuits view in per-subcircuit mode: one
// cell pair (specs/comparison/hierarchy.md#subcircuit-statuses).
type CellRow struct {
	CellA string `json:"cell_a,omitempty"`
	CellB string `json:"cell_b,omitempty"`
	// Status is identical, differs, a-only, b-only or unused.
	Status      string `json:"status"`
	Differences int    `json:"differences"`
	DevicesA    int    `json:"devices_a"`
	DevicesB    int    `json:"devices_b"`
	InstancesA  int64  `json:"instances_a"`
	InstancesB  int64  `json:"instances_b"`
	Mapped      bool   `json:"mapped,omitempty"`
	// Topology is set when the topology inside the pair differs: a
	// one-sided or conn device, or an unpaired net (library subckt rows).
	Topology bool `json:"-"`
}

// ParasiticOnly reports whether the row is a cell of one side only that
// holds parasitics and no device: a difference without a device row.
func (r *CellRow) ParasiticOnly() bool {
	return (r.Status == CellAOnly || r.Status == CellBOnly) && r.DevicesA+r.DevicesB == 0 && r.Differences > 0
}

// parasiticCells counts the differences that no device row shows.
func (r *Result) parasiticCells() int {
	n := 0
	for i := range r.Cells {
		if r.Cells[i].ParasiticOnly() {
			n++
		}
	}
	return n
}

// cellRows counts the devices and differences of every cell pair.
func (c *Compare) cellRows(r *Result) []CellRow {
	out := make([]CellRow, len(c.Cells))
	// The compared pairs in device order, for a binary search.
	type span struct{ lo, hi, cell int }
	var spans [2][]span
	for i, p := range c.Cells {
		out[i] = CellRow{CellA: p.A, CellB: p.B, Status: p.State, InstancesA: p.InstancesA, InstancesB: p.InstancesB,
			Mapped: p.Mapped}
		if p.State == CellUnused {
			continue
		}
		for k, rg := range [2][2]int{p.devA, p.devB} {
			spans[k] = append(spans[k], span{rg[0], rg[1], i})
		}
		out[i].DevicesA, out[i].DevicesB = p.devA[1]-p.devA[0], p.devB[1]-p.devB[0]
	}
	cellOf := func(k, dev int) int {
		ss := spans[k]
		j := sort.Search(len(ss), func(x int) bool { return ss[x].hi > dev })
		if j < len(ss) && ss[j].lo <= dev {
			return ss[j].cell
		}
		return -1
	}
	// Rows are every A device in order, then the unpaired B devices in
	// order: the B device of row nA+k is the k-th unpaired one.
	nA := len(c.A.Design.Devices)
	var bOnly []int32
	for j, p := range c.Match.DevB {
		if p < 0 {
			bOnly = append(bOnly, int32(j))
		}
	}
	diffs := make([]atomic.Int64, len(out))
	shards := parallel.Shards(len(r.Devices), rowShard)
	pool := c.pool
	if pool == nil {
		pool = parallel.New(1)
	}
	pool.For(len(shards), func(si int) {
		for k := shards[si][0]; k < shards[si][1]; k++ {
			if r.Devices[k].Status == diff.Identical {
				continue
			}
			var cell int
			if k < nA {
				cell = cellOf(0, k)
			} else if b := k - nA; b < len(bOnly) {
				cell = cellOf(1, int(bOnly[b]))
			} else {
				continue
			}
			if cell >= 0 {
				diffs[cell].Add(1)
			}
		}
	})
	topo := make([]atomic.Bool, len(out))
	pool.For(len(shards), func(si int) {
		for k := shards[si][0]; k < shards[si][1]; k++ {
			switch r.Devices[k].Status {
			case diff.AOnly, diff.BOnly, diff.Conn:
			default:
				continue
			}
			var cell int
			if k < nA {
				cell = cellOf(0, k)
			} else if b := k - nA; b < len(bOnly) {
				cell = cellOf(1, int(bOnly[b]))
			} else {
				continue
			}
			if cell >= 0 {
				topo[cell].Store(true)
			}
		}
	})
	// Unpaired nets, one cell pair per task.
	m := c.Match
	pool.For(len(c.Cells), func(i int) {
		p := &c.Cells[i]
		if p.State == CellUnused || topo[i].Load() {
			return
		}
		for n := p.netA[0]; n < p.netA[1]; n++ {
			if m.ActiveA[n] && !c.A.Design.Nets[n].Placeholder && m.NetA[n] < 0 {
				topo[i].Store(true)
				return
			}
		}
		for n := p.netB[0]; n < p.netB[1]; n++ {
			if m.ActiveB[n] && !c.B.Design.Nets[n].Placeholder && m.NetB[n] < 0 {
				topo[i].Store(true)
				return
			}
		}
	})
	for i := range out {
		out[i].Differences = int(diffs[i].Load())
		out[i].Topology = topo[i].Load()
		if c.Cells[i].parasitic {
			out[i].Differences, out[i].Topology = 1, true
		}
	}
	for i := range out {
		if out[i].Status == CellCompared {
			out[i].Status = "identical"
			if out[i].Differences > 0 {
				out[i].Status = "differs"
			}
		}
	}
	return out
}

// renamePins renames the pins of the black-box instances of cells whose
// ports are anchored by position.
func renamePins(d *elab.Design, roles map[string]map[string]string, key func(string) string) {
	if len(roles) == 0 {
		return
	}
	for i := range d.Devices {
		dev := &d.Devices[i]
		if dev.Kind != ir.KindBlackBox {
			continue
		}
		m := roles[key(dev.Model)]
		if m == nil {
			continue
		}
		for j := range dev.Pins {
			if r, ok := m[dev.Pins[j].Role]; ok {
				dev.Pins[j].Role = r
			}
		}
	}
}

// foldPins lower-cases the pin roles of black-box devices.
func foldPins(d *elab.Design) {
	for i := range d.Devices {
		dev := &d.Devices[i]
		if dev.Kind != ir.KindBlackBox {
			continue
		}
		for j := range dev.Pins {
			dev.Pins[j].Role = strings.ToLower(dev.Pins[j].Role)
		}
	}
}
