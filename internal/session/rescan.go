package session

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/reduce"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/server/api"
)

// The capacitance re-scan (REQ-CMP-061): a pair keeps only its
// top_contributors largest capacitors; the full list is found again by
// reading the side once more. Parasitic capacitors are aggregated by
// candidate node names while a chunk is parsed, and candidates are only
// resolved to nets once the side is read, so the re-scan reads the side
// twice:
//
//  0. elaborate the stored netlist and note which parasitic pairs of which
//     cell bodies land on the pair's flat nets (and under which instance
//     paths);
//  1. read the side with a probe on those cells' nets: the fold lists the
//     candidate names that resolve to them;
//  2. read it again, keeping every capacitor whose two candidates are in
//     that list; the fold resolves them to net pairs.
//
// Memory stays bounded by the pair's capacitors. Designed capacitors are
// taken from the elaborated design. The result is kept with the run.

// rescan is a re-scan job and its result.
type rescan struct {
	job      *job
	done     bool
	err      error
	elements []api.CapElement
	count    int64
	complete bool
}

// rescans are the re-scans of a run by side, ground merge and pair; they
// belong to one classification version.
type rescans struct {
	mu      sync.Mutex
	version int
	byKey   map[string]*rescan
}

func rescanKey(side int, ground bool, pair int) string {
	return fmt.Sprintf("%d|%t|%d", side, ground, pair)
}

// rescanOf returns the re-scan of a pair, nil when none was started.
func (r *run) rescanOf(key string) *rescan {
	r.scans.mu.Lock()
	defer r.scans.mu.Unlock()
	if r.scans.version != r.version {
		return nil
	}
	return r.scans.byKey[key]
}

// Rescan starts the re-scan of one side of a capacitance pair, or returns
// the running or finished one (POST /runs/{run}/caps/{pair}/rescan).
func (s *Session) Rescan(id string, pair int, side string, ground bool) (api.JobStarted, error) {
	r, err := s.netlistRun(id)
	if err != nil {
		return api.JobStarted{}, err
	}
	k, err := sideIndex(strings.ToLower(side))
	if err != nil {
		return api.JobStarted{}, err
	}
	r.mu.RLock()
	cv := s.capViewOf(r, ground)
	if pair < 0 || pair >= len(cv.rows) {
		r.mu.RUnlock()
		return api.JobStarted{}, errorf(404, "API-E-NOT-FOUND", "no capacitance pair %d", pair)
	}
	// The flat pairs of the row on that side.
	var targets [][2]string
	for _, p := range cv.parts[pair] {
		cs := r.res.Capacitance[p].A
		if k == 1 {
			cs = r.res.Capacitance[p].B
		}
		if cs != nil && cs.Count > 0 {
			targets = append(targets, cs.Nets)
		}
	}
	factor := cv.rows[pair].Factor
	version := r.version
	r.mu.RUnlock()
	key := rescanKey(k, ground, pair)
	r.scans.mu.Lock()
	if r.scans.version != version || r.scans.byKey == nil {
		r.scans.version, r.scans.byKey = version, map[string]*rescan{}
	}
	if x := r.scans.byKey[key]; x != nil && (x.err == nil || !x.done) {
		r.scans.mu.Unlock()
		return api.JobStarted{Job: x.job.pub.ID}, nil
	}
	s.mu.Lock()
	j := s.newJob("rescan")
	j.pub.Run = r.id
	s.mu.Unlock()
	x := &rescan{job: j}
	r.scans.byKey[key] = x
	r.scans.mu.Unlock()
	go func() {
		els, count, complete, err := s.runRescan(j, r, k, targets, factor)
		r.scans.mu.Lock()
		x.done, x.err, x.elements, x.count, x.complete = true, err, els, count, complete
		r.scans.mu.Unlock()
		s.mu.Lock()
		j.finish(err)
		s.mu.Unlock()
	}()
	return api.JobStarted{Job: j.pub.ID}, nil
}

// occurrence is a parasitic pair of a cell body that lands on a target
// flat pair, under one instance path.
type occurrence struct {
	part   int // index in AllParasitics of the cell
	cell   string
	prefix string
	local  [2]string
	mult   float64 // of the instance
}

// runRescan runs the three steps on side k for the flat pairs named
// targets (net names of the run's design). With a factor, only the
// capacitors that are multiples of it are listed; they are designed
// devices, so that no file is read.
func (s *Session) runRescan(j *job, r *run, k int, targets [][2]string, factor string) ([]api.CapElement, int64, bool, error) {
	r.mu.RLock()
	nl, d, cmp := r.nls[k], r.cmp.A.Design, r.cmp
	if k == 1 {
		d = r.cmp.B.Design
	}
	co, po := r.cmpOptions, r.po[k]
	st := r.st
	r.mu.RUnlock()
	if po.Entries == nil {
		return nil, 0, false, errorf(409, "API-E-CONFLICT", "this run cannot be re-scanned")
	}
	for _, f := range nl.Files {
		if fi, err := statFile(f.Path); err != nil || fi.Size() != f.Size && !f.Gzip || !fi.ModTime().Equal(f.ModTime) {
			return nil, 0, false, errorf(409, "API-E-CONFLICT", "%s changed since the comparison: re-run it first", filepath.Base(f.Path))
		}
	}
	// Net indexes, keys and names of the design.
	byName := make(map[string]int32, len(d.Nets))
	for i, n := range d.Nets {
		byName[n.Name] = int32(i)
	}
	keysOf := func(n *elab.Net, cell string) map[string]bool {
		ks := map[string]bool{n.Key: true}
		for _, a := range n.Aliases {
			local := a
			if cell != "" {
				local = strings.TrimPrefix(a, cell+".")
			}
			ks[local], ks[strings.ToLower(local)] = true, true
		}
		return ks
	}
	type target struct {
		ids  [2]int32
		keys [2]map[string]bool
		cell string // per-subcircuit mode: the cell of the pair
	}
	cells := comparedCells(cmp, k)
	var ts []target
	for _, p := range targets {
		i0, ok0 := byName[p[0]]
		i1, ok1 := byName[p[1]]
		if !ok0 || !ok1 {
			continue
		}
		t := target{ids: [2]int32{i0, i1}}
		if perCell(&co) {
			t.cell, _ = cutCell(p[0], cells)
		}
		t.keys = [2]map[string]bool{keysOf(&d.Nets[i0], t.cell), keysOf(&d.Nets[i1], t.cell)}
		ts = append(ts, t)
	}
	// Step 0: which cell bodies hold the pairs.
	j.stage("locating")
	var mu sync.Mutex
	var occ []occurrence
	var exprs []ir.Contributor
	probe := map[string]map[string]bool{}
	elaborate := func(cell string, ti []int) {
		eo := compare.ElabOptions(co, s.cfg.Pool, d.Top, &po)
		if cell != "" || perCell(&co) {
			c := findCell(nl, cell)
			if c == nil {
				return
			}
			eo.Cell, eo.Leaves = c, true
		}
		eo.CapHook = func(c *ir.Subckt, part int, prefix string, local, flat [2]string, mult float64) {
			if perCell(&co) && cell != "" {
				// Per-subcircuit mode: names are prefixed with the cell.
				prefix = cell
			}
			for _, i := range ti {
				t := &ts[i]
				if t.keys[0][flat[0]] && t.keys[1][flat[1]] || t.keys[0][flat[1]] && t.keys[1][flat[0]] {
					mu.Lock()
					occ = append(occ, occurrence{cell: c.Path(), part: part, prefix: prefix, local: local, mult: mult})
					if probe[c.Name] == nil {
						probe[c.Name] = map[string]bool{}
					}
					probe[c.Name][ir.KeyIn(local[0], c.Spectre)] = true
					probe[c.Name][ir.KeyIn(local[1], c.Spectre)] = true
					mu.Unlock()
					return
				}
			}
		}
		// The capacitors whose value depends on the parameters of their
		// cell are known here: the scan does not list them.
		eo.ExprHook = func(flat [2]string, c ir.Contributor, f string) {
			if perCell(&co) && cell != "" {
				c.Name = cell + "." + c.Name
			}
			for _, i := range ti {
				t := &ts[i]
				if t.keys[0][flat[0]] && t.keys[1][flat[1]] || t.keys[0][flat[1]] && t.keys[1][flat[0]] {
					if reduce.SameFactor(f, factor, co.EffectiveCapTolerance()) {
						mu.Lock()
						exprs = append(exprs, c)
						mu.Unlock()
					}
					return
				}
			}
		}
		elab.Elaborate(nl, eo)
	}
	byCell := map[string][]int{}
	var bodies []string
	for i, t := range ts {
		if _, ok := byCell[t.cell]; !ok {
			bodies = append(bodies, t.cell)
		}
		byCell[t.cell] = append(byCell[t.cell], i)
	}
	for _, c := range bodies {
		elaborate(c, byCell[c])
		if err := j.ctx.Err(); err != nil {
			return nil, 0, false, err
		}
	}
	if factor != "" {
		occ = nil // values in farads: no file to read
	}
	// scan runs passes 1 and 2 on the files of p and returns the
	// parasitic capacitors of the located pairs.
	scan := func(p parse.Options) ([]ir.Contributor, error) {
		var out []ir.Contributor
		// Step 1: the candidate names of the cells' nets.
		j.stage("probing")
		p1 := p
		p1.Ctx, p1.Progress = j.ctx, j.progress
		p1.CapProbe = probe
		nl1 := parse.Load(p1)
		if err := j.ctx.Err(); err != nil {
			return nil, err
		}
		collect := map[string]bool{}
		eachScope(nl1, func(sc *ir.Subckt) {
			for _, p := range sc.AllParasitics() {
				for _, m := range p.Members {
					collect[m] = true
				}
			}
		})
		// Step 2: every capacitor between those candidates.
		j.stage("scanning")
		// The second pass counts its files and bytes from zero.
		s.mu.Lock()
		j.progress = &parse.Progress{}
		s.mu.Unlock()
		p2 := p
		p2.Ctx, p2.Progress = j.ctx, j.progress
		p2.CapCollect = collect
		nl2 := parse.Load(p2)
		if err := j.ctx.Err(); err != nil {
			return nil, err
		}
		seen := map[occurrence]bool{}
		for _, o := range occ {
			if seen[o] {
				continue
			}
			seen[o] = true
			sc := findCell(nl2, o.cell)
			if sc == nil {
				continue
			}
			parts := sc.AllParasitics()
			if o.part >= len(parts) {
				continue
			}
			for _, cp := range parts[o.part].Collected {
				if !samePair(cp.Nets, o.local, sc.Spectre) {
					continue
				}
				for _, c := range cp.Top {
					if o.prefix != "" {
						c.Name = o.prefix + "." + c.Name
					}
					c.Value *= o.mult
					out = append(out, c)
				}
			}
		}
		return out, nil
	}
	// The capacitors the comparison aggregated for the targets.
	var expected int64
	r.mu.RLock()
	for _, p := range targets {
		for i := range r.res.Capacitance {
			x := &r.res.Capacitance[i]
			cs := x.A
			if k == 1 {
				cs = x.B
			}
			if cs != nil && cs.Nets == p && x.Factor == factor {
				expected += cs.Count
			}
		}
	}
	r.mu.RUnlock()
	designed := designedCaps(d, factor, co.EffectiveCapTolerance(), func(yield func([2]int32)) {
		for _, t := range ts {
			yield(t.ids)
		}
	})
	var contribs []ir.Contributor
	if len(occ) > 0 {
		done := false
		// A DSPF side: read only the header and the two nets' sections
		// (REQ-CMP-061); the full two passes run when the excerpt does
		// not find every capacitor.
		if !perCell(&co) {
			var keys []map[string]bool
			for _, t := range ts {
				keys = append(keys, t.keys[0], t.keys[1])
			}
			if ex, err := dspfExcerpt(nl, keys); err == nil && ex != nil {
				pe := po
				pe.Entries = []string{ex.path}
				pe.Dialect = ir.DSPF
				cs, err := scan(pe)
				ex.remove()
				if err != nil {
					return nil, 0, false, err
				}
				if int64(len(cs)+len(designed)+len(exprs)) >= expected {
					for i := range cs {
						cs[i].Loc = ex.origin(cs[i].Loc)
					}
					contribs, done = cs, true
					rescanExcerpts.Add(1)
				}
			}
		}
		if !done {
			cs, err := scan(po)
			if err != nil {
				return nil, 0, false, err
			}
			contribs = cs
		}
	}
	// Designed capacitors, from the design.
	contribs = append(append(contribs, designed...), exprs...)
	sort.SliceStable(contribs, func(a, b int) bool {
		if x, y := math.Abs(contribs[a].Value), math.Abs(contribs[b].Value); x != y {
			return x > y
		}
		return contribs[a].Name < contribs[b].Name
	})
	// The re-scan is complete when it finds as many capacitors as the
	// comparison aggregated.
	els := make([]api.CapElement, len(contribs))
	for i, c := range contribs {
		els[i] = s.capElement(r, st, cmp, k, nl, c)
	}
	return els, int64(len(els)), int64(len(els)) >= expected, nil
}

// designedCaps returns the designed capacitors of d between the net pairs
// that pairs yields, whose values are multiples of factor ("" for
// farads).
func designedCaps(d *elab.Design, factor string, rel float64, pairs func(yield func([2]int32))) []ir.Contributor {
	want := map[[2]int32]bool{}
	pairs(func(ids [2]int32) {
		want[[2]int32{min(ids[0], ids[1]), max(ids[0], ids[1])}] = true
	})
	// near are the capacitors whose factor is the row's within the
	// tolerance: they count when the side does not have the factor itself.
	var out, near []ir.Contributor
	for di := range d.Devices {
		dev := &d.Devices[di]
		if dev.Kind != ir.KindCap || !dev.TwoNodes() {
			continue
		}
		a, b := dev.Pins[0].Net, dev.Pins[1].Net
		if !want[[2]int32{min(a, b), max(a, b)}] {
			continue
		}
		v, f, ok := reduce.CapTerm(dev)
		if !ok || !reduce.SameFactor(f, factor, rel) {
			continue
		}
		c := ir.Contributor{Name: dev.Path, Value: v, Loc: dev.Origin[0].Loc}
		if f == factor {
			out = append(out, c)
		} else {
			near = append(near, c)
		}
	}
	if len(out) == 0 {
		return near
	}
	return out
}

// capElement converts a contributor for the API.
func (s *Session) capElement(_ *run, st *store, cmp *compare.Compare, k int, nl *ir.Netlist, c ir.Contributor) api.CapElement {
	e := api.CapElement{Name: c.Name, Value: c.Value, DeviceID: -1, Location: "-"}
	if c.Loc.Valid() && int(c.Loc.File) < len(nl.Files) {
		f := nl.Files[c.Loc.File]
		e.File, e.Line, e.Location = f.Path, int(c.Loc.Line), fmt.Sprintf("%s:%d", filepath.Base(f.Path), c.Loc.Line)
	}
	lk := st.lookups(cmp)
	byPath := lk.rowOfA
	if k == 1 {
		byPath = lk.rowOfB
	}
	if d, ok := byPath[c.Name]; ok && st.rows[d].typ == "cap" {
		e.DeviceID = d
	}
	return e
}

func perCell(o *compare.Options) bool { return o.Hierarchy == "per_subckt" }

// cellNames are the cell names of both sides of a per-subcircuit result.
func cellNames(rows []compare.CellRow) map[string]bool {
	out := map[string]bool{}
	for _, x := range rows {
		out[x.CellA], out[x.CellB] = true, true
	}
	return out
}

// cutCell splits a cell-prefixed name of the per-subcircuit mode after the
// longest cell name that prefixes it ("outer.inner" for a net of the cell
// inner nested in outer); cell is "" when there is none.
func cutCell(name string, cells map[string]bool) (cell, local string) {
	for k := strings.LastIndexByte(name, '.'); k > 0; k = strings.LastIndexByte(name[:k], '.') {
		if cells[name[:k]] {
			return name[:k], name[k+1:]
		}
	}
	return "", name
}

// comparedCells are the names of the compared cells of side k.
func comparedCells(c *compare.Compare, k int) map[string]bool {
	out := map[string]bool{}
	for _, p := range c.Cells {
		if k == 0 {
			out[p.A] = true
		} else {
			out[p.B] = true
		}
	}
	return out
}

// findCell returns a cell definition by path ("" for the top level).
func findCell(nl *ir.Netlist, path string) *ir.Subckt {
	if path == "" {
		return nl.Top
	}
	return nl.SubcktByPath(path)
}

// eachScope calls f on the top level and every definition, nested ones
// too.
func eachScope(nl *ir.Netlist, f func(*ir.Subckt)) {
	f(nl.Top)
	var walk func(m map[string]*ir.Subckt)
	walk = func(m map[string]*ir.Subckt) {
		for _, c := range m {
			f(c)
			walk(c.Subckts)
		}
	}
	walk(nl.Subckts)
}

func samePair(a, b [2]string, spectre bool) bool {
	k := func(s string) string { return ir.KeyIn(s, spectre) }
	return k(a[0]) == k(b[0]) && k(a[1]) == k(b[1]) || k(a[0]) == k(b[1]) && k(a[1]) == k(b[0])
}
