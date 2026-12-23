package synth_test

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/synth"
)

func anyNetlist(r *rand.Rand) *synth.Netlist {
	if r.Intn(12) == 0 {
		return synth.Array(r, 1+r.Intn(3), 1+r.Intn(4))
	}
	return synth.Generate(r, synth.RandomConfig(r))
}

// presets are the built-in presets with the view of the oracle.
var presets = []struct {
	name string
	view synth.View
}{
	{"Schematic vs post-layout", synth.PostLayout},
	{"Schematic vs schematic", synth.Exact},
	{"Post-layout vs post-layout", synth.PostLayout},
	{"Cross-simulator", synth.Exact},
}

func workers(r *rand.Rand) []string { return []string{"-j", fmt.Sprint(1 + r.Intn(3))} }

func set(kv ...string) []string {
	var out []string
	for _, x := range kv {
		out = append(out, "--set", x)
	}
	return out
}

// dialects forces the dialect of both sides, and the netlist mode: a file
// of model cards and subcircuits looks like a library.
func dialects(a, b synth.Dialect) []string {
	return []string{"--netlists", "--dialect-a", string(a), "--dialect-b", string(b)}
}

func dialect(r *rand.Rand) synth.Dialect { return synth.Dialects[r.Intn(len(synth.Dialects))] }

// The same netlist written twice, in any two dialects and any two
// styles, has no difference, in every preset and hierarchy mode.
//
// Covers: REQ-PAR-020, REQ-PAR-022, REQ-PAR-030, REQ-PAR-031, REQ-CMP-011
func TestSameCircuitAcrossDialects(t *testing.T) {
	check(t, property{name: "dialects", seeds: 1500, gen: anyNetlist,
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			da, db := dialect(r), dialect(r)
			sa, sb := synth.RandomStyle(r), synth.RandomStyle(r)
			if r.Intn(3) == 0 {
				sa.Implicit, sb.Implicit = true, true
			}
			p := presets[r.Intn(len(presets))]
			args := append(workers(r), "--preset", p.name)
			if r.Intn(4) == 0 {
				args = append(args, set("net_names="+[]string{"ports", "auto"}[r.Intn(2)])...)
			}
			return &comparison{a: synth.Write(n, da, "top", sa), b: synth.Write(n, db, "top", sb), args: append(args, dialects(da, db)...),
				want: same0, about: fmt.Sprintf("%s and %s of one netlist", da, db)}
		}})
}

// Rewrites that keep the circuit give no difference.
//
// Covers: REQ-CMP-032, REQ-CMP-041, REQ-PAR-022, REQ-PAR-025
func TestEquivalentRewrites(t *testing.T) {
	for _, rw := range synth.Rewrites {
		t.Run(rw.Name, func(t *testing.T) {
			check(t, property{name: "rewrite/" + rw.Name, seeds: 300, gen: anyNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					return rewritten(r, n, []synth.Rewrite{rw})
				}})
		})
	}
	t.Run("several", func(t *testing.T) {
		check(t, property{name: "rewrite/several", seeds: 1500, gen: anyNetlist,
			derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
				var rws []synth.Rewrite
				for i, k := 0, 2+r.Intn(4); i < k; i++ {
					rws = append(rws, synth.Rewrites[r.Intn(len(synth.Rewrites))])
				}
				return rewritten(r, n, rws)
			}})
	})
}

func rewritten(r *rand.Rand, n *synth.Netlist, rws []synth.Rewrite) *comparison {
	if synth.Avoid("cap-mult-merge") && synth.Multiplied(n, synth.Cap) {
		for _, rw := range rws {
			if rw.Name == "split-caps" {
				return nil
			}
		}
	}
	b := n.Clone()
	var names []string
	structure := false
	for _, rw := range rws {
		rw.Apply(r, b)
		names = append(names, rw.Name)
		structure = structure || rw.Structure
	}
	p := presets[r.Intn(len(presets))]
	if structure {
		p = presets[[]int{0, 2}[r.Intn(2)]]
	}
	modes := []string{"exact", "ports", "auto"}
	mode := modes[r.Intn(3)]
	port := func(x string) bool { return x == "0" || contains(n.Top.Ports, x) || contains(n.Globals, x) }
	if synth.Hash(n, p.view, port) != synth.Hash(b, p.view, port) {
		return &comparison{a: synth.Write(n, synth.Spice, "top", synth.Style{}), b: synth.Write(b, synth.Spice, "top", synth.Style{}),
			want:  func(*outcome) string { return "oracle: the rewrite changed the circuit" },
			about: strings.Join(names, ", ")}
	}
	want := same
	if synth.Avoid("tie-break") && renamedAndMoved(rws) {
		anchored := port
		switch mode {
		case "exact":
			anchored = sharedNets(n, b)
		case "auto":
			anchored = func(x string) bool { return x == "0" }
		}
		if synth.Symmetric(n, p.view, anchored) {
			want = sameButTies
		}
	}
	d := dialect(r)
	return &comparison{a: synth.Write(n, d, "top", synth.Style{}), b: synth.Write(b, d, "top", synth.Style{}),
		args: append(workers(r), append([]string{"--preset", p.name}, append(set("net_names="+mode), dialects(d, d)...)...)...),
		want: want, about: strings.Join(names, ", ")}
}

// renamedAndMoved tells the rewrites after which the tie-break defect
// shows in a symmetric circuit: one of them changes names, and another
// the order of the devices or of their pins. Neither alone does.
func renamedAndMoved(rws []synth.Rewrite) bool {
	for i, x := range rws {
		for j, y := range rws {
			if i != j && x.Names && y.Order {
				return true
			}
		}
	}
	return false
}

// sameButTies wants as many devices left alone on one side as on the
// other: a tie broken the wrong way pairs a device with another of its
// kind and model, whose nets and parameters may not be the same.
func sameButTies(o *outcome) string {
	c := o.Summary.Devices
	if c.DevicesA != c.DevicesB || c.ByStatus[diff.AOnly] != c.ByStatus[diff.BOnly] {
		return "false-difference: " + o.describe()
	}
	return ""
}

func contains(s []string, x string) bool {
	for _, y := range s {
		if x == y {
			return true
		}
	}
	return false
}

// Every injected change that changes the circuit is reported, with the
// names kept or not, in every preset.
//
// Covers: REQ-CMP-042, REQ-CMP-050
func TestInjectedChanges(t *testing.T) {
	for _, m := range synth.Mutations {
		t.Run(m.Name, func(t *testing.T) {
			check(t, property{name: "change/" + m.Name, seeds: seedsFor(m), gen: anyNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					return mutated(r, n, m, false)
				}})
		})
	}
}

// The same with the names and the writing of side B changed too, so that
// only the circuit can tell.
//
// Covers: REQ-CMP-040
func TestInjectedChangesRenamed(t *testing.T) {
	for _, m := range synth.Mutations {
		t.Run(m.Name, func(t *testing.T) {
			check(t, property{name: "change-renamed/" + m.Name, seeds: seedsFor(m), gen: anyNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					return mutated(r, n, m, true)
				}})
		})
	}
}

// seedsFor draws more netlists for the changes that few have a place for.
func seedsFor(m synth.Mutation) int {
	switch m.Name {
	case "res-width", "perimeter", "ind-value", "default", "global", "override", "master":
		return 1500
	}
	return 300
}

func mutated(r *rand.Rand, n *synth.Netlist, m synth.Mutation, rename bool) *comparison {
	b := n.Clone()
	what := m.Apply(r, b)
	if what == "" {
		return nil
	}
	b.Prune() // a cell no longer used would be another top cell
	before := b.Clone()
	p := presets[r.Intn(len(presets))]
	args := append(workers(r), "--preset", p.name)
	c := &comparison{about: m.Name + ": " + what}
	if rename {
		mode := []string{"ports", "auto"}[r.Intn(2)]
		args = append(args, set("net_names="+mode)...)
		// A global net that one side does not use is matched like any other.
		shared := sharedNets(n, b)
		anchored := func(x string) bool {
			return shared(x) && (x == "0" || mode == "ports" && (contains(n.Top.Ports, x) || contains(n.Globals, x)))
		}
		if synth.Hash(n, p.view, anchored) == synth.Hash(b, p.view, anchored) {
			return nil // equal, or too symmetric to tell
		}
		synth.Rename(r, b, true)
		synth.Shuffle(r, b)
		if !m.Topology && synth.Moved(n, before, p.view) < 0.03 {
			return nil // within the tolerance
		}
		c.want = changed
	} else {
		if synth.SameNamed(n, b, p.view) || !m.Topology && synth.Moved(n, b, p.view) < 0.03 {
			return nil // equal, or within the tolerance
		}
		if shared := sharedNets(n, b); m.Topology && synth.Hash(n, p.view, shared) == synth.Hash(b, p.view, shared) {
			// The change only gives a net another name.
			return nil
		}
		c.want = changed
		if p.view == synth.Exact {
			changes, least := synth.Changes(n, b, p.view), 0.0
			if p.name == "Cross-simulator" {
				least = 1e-3 // its tolerance is 0.01 %
			}
			c.want = func(o *outcome) string {
				if m := changed(o); m != "" {
					return m
				}
				if m.Topology {
					return ""
				}
				return exactly(o, changes, least)
			}
		}
	}
	da, db := dialect(r), dialect(r)
	c.a, c.b = synth.Write(n, da, "top", synth.Style{}), synth.Write(b, db, "top", synth.Style{})
	c.args = append(args, dialects(da, db)...)
	return c
}

// sharedNets tells the nets of the flattened circuits whose name both
// sides have.
func sharedNets(a, b *synth.Netlist) func(string) bool {
	nets := func(n *synth.Netlist) map[string]bool {
		m := map[string]bool{}
		for _, d := range n.Flatten() {
			for _, x := range d.Nets {
				m[x] = true
			}
		}
		return m
	}
	x, y := nets(a), nets(b)
	return func(s string) bool { return x[s] && y[s] }
}

// exactly wants the rows that differ to be those of the devices changed.
// A device that changed by no more than least may be in the tolerance.
func exactly(o *outcome, changes map[string]float64, least float64) string {
	want := map[string]bool{}
	for p := range changes {
		want[p] = true
	}
	for i := range o.Devices {
		d := &o.Devices[i]
		if d.Status == "identical" {
			continue
		}
		s := d.A
		if s == nil {
			s = d.B
		}
		if !want[s.Path] {
			return fmt.Sprintf("wrong-device: %s did not change (changed: %v): %s", s.Path, changes, o.describe())
		}
		delete(want, s.Path)
	}
	for p := range want {
		if changes[p] <= least {
			continue
		}
		return fmt.Sprintf("missed-device: %s changed and is not reported: %s", p, o.describe())
	}
	return ""
}
