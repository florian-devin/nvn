package trace

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// Schema names the document of nvn trace --json (REQ-CLI-040).
const Schema = "nvn.trace/1"

// Options of a trace.
type Options struct {
	// Depth is the number of stages to walk back (at least 1), MaxStages
	// the number of stages kept for each node (0: all).
	Depth, MaxStages int
	// Supply, Ground and NotSupply name nets (REQ-CLI-034).
	Supply, Ground, NotSupply []string
	// Devices lists the transistors of each stage.
	Devices bool
	// Norm normalises a net name; names are compared normalised.
	Norm func(string) string
	// File gives the path to print for a source file.
	File func(string) string
	Pool *parallel.Pool
}

// Warning is a doubt about the supplies.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Node is the trace of one asked net.
type Node struct {
	Asked string `json:"asked"`
	// Error is set when no net has this name; Closest lists similar ones.
	Error   string   `json:"error,omitempty"`
	Closest []string `json:"closest,omitempty"`
	// Stages are in breadth-first order, the asked net first.
	Stages []*Stage `json:"stages"`
	// NotExpanded are the nets named by the stages and not explained.
	NotExpanded []string `json:"not_expanded,omitempty"`
}

// Result is the answer of nvn trace.
type Result struct {
	Schema   string    `json:"schema"`
	Top      string    `json:"top"`
	High     []string  `json:"high_supplies"`
	Low      []string  `json:"low_supplies"`
	Warnings []Warning `json:"warnings,omitempty"`
	Nodes    []*Node   `json:"nodes"`
	// Unknown are the names given as supplies that are no net.
	Unknown []string `json:"unknown_supplies,omitempty"`
}

type tracer struct {
	g *graph
	o Options
}

func (t *tracer) loc(l ir.Loc) string {
	files := t.g.d.Netlist.Files
	if !l.Valid() || int(l.File) >= len(files) {
		return ""
	}
	p := files[l.File].Path
	if t.o.File != nil {
		p = t.o.File(p)
	}
	return p + ":" + strconv.Itoa(int(l.Line))
}

// Run finds what drives the named nets of a design, normalised as in a
// comparison.
func Run(d *elab.Design, names []string, o Options) *Result {
	if o.Pool == nil {
		o.Pool = parallel.New(1)
	}
	if o.Norm == nil {
		o.Norm = func(s string) string { return s }
	}
	t := &tracer{g: newGraph(d, o.Pool), o: o}
	r := &Result{Schema: Schema, Top: d.Top, High: []string{}, Low: []string{}}
	var asked []string
	for _, l := range [][]string{names, o.Supply, o.Ground, o.NotSupply} {
		asked = append(asked, l...)
	}
	found := t.find(asked)
	take := func(l []string) (out []elab.NetID) {
		for _, x := range l {
			if n := found[o.Norm(x)]; n >= 0 {
				out = append(out, n)
			} else {
				r.Unknown = append(r.Unknown, x)
			}
		}
		return out
	}
	t.g.nameSupplies(o.Pool, take(o.Supply), take(o.Ground), take(o.NotSupply))
	for _, x := range names {
		n := found[o.Norm(x)]
		if n < 0 {
			r.Nodes = append(r.Nodes, &Node{Asked: x, Error: "TRC-E-NODE", Closest: t.closest(x), Stages: []*Stage{}})
			continue
		}
		r.Nodes = append(r.Nodes, t.node(x, n))
	}
	t.supplies(r)
	return r
}

// supplies lists the supplies the trace met, and its doubts.
func (t *tracer) supplies(r *Result) {
	g := t.g
	for n := range g.used {
		if g.checked[n] == high {
			r.High = append(r.High, g.name(n))
		} else {
			r.Low = append(r.Low, g.name(n))
		}
	}
	sort.Strings(r.High)
	sort.Strings(r.Low)
	if !g.hasHigh || !g.hasLow {
		what := "high supply (--supply NET)"
		switch {
		case !g.hasHigh && !g.hasLow:
			what = "supply (--supply NET, --ground NET)"
		case !g.hasLow:
			what = "low supply (--ground NET)"
		}
		r.Warnings = append(r.Warnings, Warning{"TRC-W-NO-SUPPLY", "no net is recognised as a " + what})
	}
	var l []elab.NetID
	for n := range g.warned {
		l = append(l, n)
	}
	sort.Slice(l, func(i, j int) bool { return g.name(l[i]) < g.name(l[j]) })
	for _, n := range l {
		w := Warning{Code: g.warned[n]}
		if w.Code == "TRC-W-SUPPLY-NAME" {
			w.Message = g.name(n) + " has the name of a supply but is used as a signal; if it is a supply, use --supply or --ground"
		} else {
			w.Message = g.name(n) + " looks like a supply (bulk of several transistors, no gate) but is read as a signal; if it is one, use --supply or --ground, else --not-supply"
		}
		r.Warnings = append(r.Warnings, w)
	}
}

// node walks back from a net, breadth first (REQ-CLI-039).
func (t *tracer) node(asked string, n elab.NetID) *Node {
	g := t.g
	out := &Node{Asked: asked, Stages: []*Stage{}}
	type item struct {
		net    elab.NetID
		parent int // index in queue
		depth  int
	}
	queue := []item{{n, -1, 1}}
	at := map[elab.NetID]int{n: 0} // queue index of each net
	left := map[elab.NetID]bool{}
	depth := max(1, t.o.Depth)
	for i := 0; i < len(queue); i++ {
		it := queue[i]
		if it.depth > depth || t.o.MaxStages > 0 && len(out.Stages) == t.o.MaxStages {
			left[it.net] = true
			continue
		}
		s := t.explain(it.net)
		out.Stages = append(out.Stages, s)
		follow, listed := t.sources(s)
		for _, x := range listed {
			if _, ok := at[x]; !ok {
				left[x] = true
			}
		}
		loops, see := map[string]bool{}, map[string]bool{}
		for _, x := range follow {
			if g.side(x) != signal {
				continue
			}
			if _, ok := at[x]; !ok {
				at[x] = len(queue)
				queue = append(queue, item{x, i, it.depth + 1})
				continue
			}
			loop := false
			for a := i; a >= 0; a = queue[a].parent {
				loop = loop || queue[a].net == x
			}
			if loop {
				loops[g.name(x)] = true
			} else {
				see[g.name(x)] = true
			}
		}
		s.Loops, s.See = keys(loops), keys(see)
	}
	names := map[string]bool{}
	for x := range left {
		if j, ok := at[x]; ok && j < len(out.Stages) || g.side(x) != signal {
			continue // explained later, or a supply
		}
		names[g.name(x)] = true
	}
	out.NotExpanded = keys(names)
	return out
}

func keys(m map[string]bool) []string {
	var l []string
	for k := range m {
		l = append(l, k)
	}
	sort.Strings(l)
	return l
}

// sources lists the nets to explain after a stage: the inputs of its
// logic, then the controls and other nets of its pass paths. The pass
// paths beside a gate are listed only: they often lead downstream. So are
// switched rails, which lead to all the gates of their domain.
func (t *tracer) sources(s *Stage) (follow, listed []elab.NetID) {
	seen := map[elab.NetID]bool{}
	gate := false
	for i := range s.Drivers {
		gate = gate || s.Drivers[i].Kind == KindGate
		listed = append(listed, s.Drivers[i].rails...)
		for _, x := range s.Drivers[i].inputs {
			if !seen[x] {
				seen[x] = true
				follow = append(follow, x)
			}
		}
	}
	var pass []elab.NetID
	for i := range s.Passes {
		for _, x := range append(append([]elab.NetID{}, s.Passes[i].gates...), s.Passes[i].net) {
			if !seen[x] {
				seen[x] = true
				pass = append(pass, x)
			}
		}
	}
	if gate {
		return follow, append(listed, pass...)
	}
	return append(follow, pass...), listed
}

// find gives the net of each name (key: the normalised name), -1 without
// one. A net found by its own name wins over an alias.
func (t *tracer) find(names []string) map[string]elab.NetID {
	found := map[string]elab.NetID{}
	for _, x := range names {
		found[t.o.Norm(x)] = -1
	}
	if len(found) == 0 {
		return found
	}
	nets := t.g.d.Nets
	type hit struct {
		key   string
		net   elab.NetID
		alias bool
	}
	sh := parallel.Shards(len(nets), 4096)
	hits := make([][]hit, len(sh))
	t.o.Pool.For(len(sh), func(si int) {
		for i := sh[si][0]; i < sh[si][1]; i++ {
			nt := &nets[i]
			if nt.Placeholder {
				continue
			}
			k := nt.Norm
			if k == "" {
				k = t.o.Norm(nt.Name)
			}
			if _, ok := found[k]; ok {
				hits[si] = append(hits[si], hit{k, elab.NetID(i), false})
			}
			for _, a := range nt.Aliases {
				if k := t.o.Norm(a); k != nt.Norm {
					if _, ok := found[k]; ok {
						hits[si] = append(hits[si], hit{k, elab.NetID(i), true})
					}
				}
			}
		}
	})
	for _, alias := range []bool{false, true} {
		for _, l := range hits {
			for _, h := range l {
				if h.alias == alias && found[h.key] < 0 {
					found[h.key] = h.net
				}
			}
		}
	}
	return found
}

// closest lists up to three names of nets like an unknown one: the same
// last part of the path, then few letters apart.
func (t *tracer) closest(name string) []string {
	want := strings.ToLower(t.o.Norm(name))
	leaf := want[strings.LastIndexByte(want, '.')+1:]
	type cand struct {
		score int
		name  string
	}
	less := func(a, b cand) bool { return a.score < b.score || a.score == b.score && a.name < b.name }
	nets := t.g.d.Nets
	sh := parallel.Shards(len(nets), 4096)
	best := make([][]cand, len(sh))
	keep := func(l []cand, c cand) []cand {
		l = append(l, c)
		sort.Slice(l, func(i, j int) bool { return less(l[i], l[j]) })
		return l[:min(len(l), 3)]
	}
	t.o.Pool.For(len(sh), func(si int) {
		for i := sh[si][0]; i < sh[si][1]; i++ {
			nt := &nets[i]
			if nt.Placeholder {
				continue
			}
			k := strings.ToLower(t.o.Norm(nt.Name))
			score := distance(want, k, 3)
			if score > 3 {
				if k[strings.LastIndexByte(k, '.')+1:] != leaf {
					continue
				}
				score = 4 + abs(strings.Count(k, ".")-strings.Count(want, "."))
			}
			best[si] = keep(best[si], cand{score, nt.Name})
		}
	})
	var all []cand
	for _, l := range best {
		for _, c := range l {
			all = keep(all, c)
		}
	}
	var out []string
	for _, c := range all {
		out = append(out, c.name)
	}
	return out
}

func abs(x int) int { return max(x, -x) }

// distance is the edit distance of a and b, or more than limit when it
// exceeds it.
func distance(a, b string, limit int) int {
	if abs(len(a)-len(b)) > limit {
		return limit + 1
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		low := i
		for j := 1; j <= len(b); j++ {
			c := prev[j-1]
			if a[i-1] != b[j-1] {
				c++
			}
			cur[j] = min(c, prev[j]+1, cur[j-1]+1)
			low = min(low, cur[j])
		}
		if low > limit {
			return limit + 1
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// FileIn returns an Options.File that writes paths relative to dir when
// they are below it.
func FileIn(dir string) func(string) string {
	return func(p string) string {
		if r, err := filepath.Rel(dir, p); err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
		return p
	}
}
