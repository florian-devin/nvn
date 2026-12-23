package synth_test

import (
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"testing"

	"github.com/florian-devin/nvn/internal/synth"
)

func mutation(name string) synth.Mutation {
	for _, m := range synth.Mutations {
		if m.Name == name {
			return m
		}
	}
	panic("no mutation " + name)
}

func anyMutation(r *rand.Rand) synth.Mutation { return synth.Mutations[r.Intn(len(synth.Mutations))] }

// secondTop adds a cell that nothing uses, so that no top cell stands out
// and every cell is compared with the one of the same name.
func secondTop(n *synth.Netlist) {
	n.Cells = append(n.Cells, &synth.Cell{Name: "spare", Ports: []string{"a", "b"},
		Devs: []*synth.Dev{{Name: "r1", Kind: synth.Res, Nets: []string{"a", "b"}, Params: []synth.Param{{Name: "r", Val: synth.Num(1, 3)}}}}})
}

// flat reports whether the top cell instantiates no definition, which
// nvn refuses to compare cell by cell.
func flat(n *synth.Netlist) bool {
	return !slices.ContainsFunc(n.Top.Devs, func(d *synth.Dev) bool { return d.Kind == synth.Inst })
}

// cellModes are the ways to compare cell by cell.
var cellModes = []string{"per_subckt", "all-cells"}

// shortedInstance reports an instance whose pins are all on one net.
func shortedInstance(n *synth.Netlist) bool {
	found := false
	n.Walk(func(c *synth.Cell) {
		for _, d := range c.Devs {
			found = found || d.Kind == synth.Inst && len(d.Nets) > 1 && synth.ShortedDev(d)
		}
	})
	return found
}

func cellByCell(r *rand.Rand, mode string, a, b *synth.Netlist, view *synth.View) *comparison {
	if synth.Avoid("shorted-instance") && (shortedInstance(a) || shortedInstance(b)) {
		return nil
	}
	p := presets[r.Intn(len(presets))]
	*view = p.view
	args := append(workers(r), "--preset", p.name)
	if mode == "per_subckt" {
		if flat(a) || flat(b) {
			return nil // refused with CMP-E-FLAT
		}
		args = append(args, set("hierarchy=per_subckt")...)
	} else {
		secondTop(a)
		secondTop(b)
	}
	da, db := dialect(r), dialect(r)
	return &comparison{a: synth.Write(a, da, "chip", synth.Style{}), b: synth.Write(b, db, "chip", synth.Style{}),
		args: append(args, dialects(da, db)...)}
}

// Compared cell by cell, a netlist whose statements are shuffled and
// whose pins are swapped has no difference, nested cells included.
//
// Covers: REQ-CMP-022, REQ-CMP-041
func TestCellByCellSame(t *testing.T) {
	for _, mode := range cellModes {
		t.Run(mode, func(t *testing.T) {
			check(t, property{name: "cells-same/" + mode, seeds: 600, gen: anyNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					b := n.Clone()
					synth.Shuffle(r, b)
					synth.SwapPins(r, b)
					var v synth.View
					c := cellByCell(r, mode, n, b, &v)
					if c == nil {
						return nil
					}
					c.want, c.about = same, "shuffled, pins swapped"
					return c
				}})
		})
	}
}

// Compared cell by cell, every change of the circuit is still reported,
// in nested cells too.
//
// Covers: REQ-CMP-022, REQ-CMP-050
func TestCellByCellChanges(t *testing.T) {
	for _, mode := range cellModes {
		t.Run(mode, func(t *testing.T) {
			check(t, property{name: "cells-change/" + mode, seeds: 3000, gen: anyNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					b := n.Clone()
					m := anyMutation(r)
					what := m.Apply(r, b)
					if what == "" {
						return nil
					}
					n0, b0 := n.Clone(), b.Clone()
					var v synth.View
					c := cellByCell(r, mode, n, b, &v)
					if c == nil || synth.SameNamed(n0, b0, v) {
						return nil
					}
					if m.Topology && !synth.CellsDiffer(n0, b0, v) || !m.Topology && synth.Moved(n0, b0, v) < 0.03 {
						return nil
					}
					c.want, c.about = changed, m.Name+": "+what
					return c
				}})
		})
	}
}

// The comparison of B with A mirrors the comparison of A with B.
//
// Covers: REQ-CMP-001
func TestSidesExchanged(t *testing.T) {
	check(t, property{name: "exchanged", seeds: 1500, gen: anyNetlist,
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			rename := r.Intn(2) == 0
			c := mutated(r, n, anyMutation(r), rename)
			if c == nil || rename && synth.Avoid("tie-break") && synth.Symmetric(n, synth.PostLayout, func(x string) bool { return x == "0" }) {
				return nil
			}
			var first *outcome
			c.want = func(o *outcome) string { first = o; return "" }
			c.also = func(_ string, again func(bool, ...string) (*outcome, string)) string {
				args := append([]string{}, c.args...)
				for i, a := range args {
					args[i] = map[string]string{"--dialect-a": "--dialect-b", "--dialect-b": "--dialect-a"}[a]
					if args[i] == "" {
						args[i] = a
					}
				}
				o, msg := again(true, args...)
				if o == nil {
					return msg
				}
				// Partial matching looks for the devices of A in B, so that
				// the rows of a difference may not be the same.
				x, y := first.Summary, o.Summary
				if x.Topology != y.Topology || (x.Differences == 0) != (y.Differences == 0) || first.code != o.code ||
					x.Devices.DevicesA != y.Devices.DevicesB || x.Devices.DevicesB != y.Devices.DevicesA {
					return fmt.Sprintf("not-mirrored: A with B: %s; B with A: %s", first.describe(), o.describe())
				}
				return ""
			}
			return c
		}})
}

// The number of workers changes nothing in the result.
//
// Covers: REQ-CMP-001, REQ-GEN-038
func TestWorkersSameResult(t *testing.T) {
	check(t, property{name: "workers", seeds: 600, gen: anyNetlist,
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			c := mutated(r, n, anyMutation(r), true)
			if c == nil {
				return nil
			}
			c.args = c.args[2:] // without -j
			args := append([]string{}, c.args...)
			c.args = append([]string{"-j", "1"}, args...)
			c.want = func(*outcome) string { return "" }
			c.also = func(first string, again func(bool, ...string) (*outcome, string)) string {
				for _, j := range []string{"2", "8"} {
					if _, out := again(false, append([]string{"-j", j}, args...)...); out != first {
						return "workers: -j " + j + " does not give the result of -j 1"
					}
				}
				return ""
			}
			return c
		}})
}

// A value that moves within the tolerance is equal, and one that moves
// outside is not, for any tolerance.
//
// Covers: REQ-CMP-050, REQ-CMP-061
func TestToleranceBoundary(t *testing.T) {
	check(t, property{name: "tolerance", seeds: 2500,
		gen: func(r *rand.Rand) *synth.Netlist {
			return synth.Generate(r, synth.Config{Devices: 2 + r.Intn(5), Passive: true, Leaves: r.Intn(2), Blocks: r.Intn(2), Fan: 1})
		},
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			b := n.Clone()
			// One device of the top cell, so that one row changes.
			var all []*synth.Dev
			for _, d := range b.Top.Devs {
				if d.Kind.MOS() || d.Kind.ValueParam() != "" {
					all = append(all, d)
				}
			}
			if len(all) == 0 {
				return nil
			}
			d := all[r.Intn(len(all))]
			name := d.Kind.ValueParam()
			if d.Kind.MOS() {
				name = []string{"w", "l"}[r.Intn(2)]
			}
			v, _ := d.Get(name)
			if v.Expr != nil || synth.ShortedDev(d) {
				return nil
			}
			// tolerance and change in 1/10000; the change is never close to
			// the tolerance itself, whose side depends on the definition of
			// the relative difference.
			tol := int64(1 + r.Intn(1000))
			delta := int64(r.Intn(2500))
			if delta*10 > tol*8 && delta*10 < tol*13 {
				return nil
			}
			d.Set(name, synth.Num(v.Mant*(10000+delta), v.Exp-4))
			da, db := dialect(r), dialect(r)
			c := &comparison{a: synth.Write(n, da, "top", synth.Style{}), b: synth.Write(b, db, "top", synth.Style{}),
				about: fmt.Sprintf("%s of %s moved by %g%%, tolerance %g%%", name, d.Name, float64(delta)/100, float64(tol)/100),
				args: append(append(workers(r), "--preset", "Schematic vs schematic"),
					append(set(fmt.Sprintf("tolerance=%g%%", float64(tol)/100)), dialects(da, db)...)...), want: same}
			if delta > tol {
				c.want = changed
			}
			return c
		}})
}

// ignore_params hides a change of the parameter and nothing else.
//
// Covers: REQ-CMP-050
func TestIgnoredParameters(t *testing.T) {
	check(t, property{name: "ignored-params", seeds: 1200, gen: anyNetlist,
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			names := []string{"mos-w", "mos-l", "mos-nf", "ind-value", "area"}
			m := names[r.Intn(len(names))]
			param := map[string]string{"mos-w": "w", "mos-l": "l", "mos-nf": "nf", "ind-value": "l", "area": "area"}[m]
			b := n.Clone()
			what := mutation(m).Apply(r, b)
			if what == "" || synth.SameNamed(n, b, synth.Exact) {
				return nil
			}
			ignored, want := param, same
			if r.Intn(2) == 0 {
				ignored, want = "wrong", changed
			}
			d := dialect(r)
			return &comparison{a: synth.Write(n, d, "top", synth.Style{}), b: synth.Write(b, d, "top", synth.Style{}), want: want,
				about: what + ", ignore_params=" + ignored,
				args:  append(append(workers(r), "--preset", "Schematic vs schematic"), append(set("ignore_params="+ignored), dialects(d, d)...)...)}
		}})
}

// Resistors split in series or in parallel are the same with the option
// that merges them, and are reported without it.
//
// Covers: REQ-CMP-034
func TestResistorMerges(t *testing.T) {
	for _, how := range []string{"series", "parallel"} {
		t.Run(how, func(t *testing.T) {
			check(t, property{name: "resistors/" + how, seeds: 1000, gen: anyNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					if synth.Multiplied(n, synth.Res) && (how == "series" || synth.Avoid("cap-mult-merge")) {
						return nil
					}
					pins, others := map[string]int{}, map[string]bool{"0": true}
					for _, p := range append(append([]string{}, n.Top.Ports...), n.Globals...) {
						others[p] = true
					}
					for _, d := range n.Flatten() {
						if d.Kind == synth.Res && d.Nets[0] == d.Nets[1] {
							return nil // dropped when it is one resistor
						}
						for _, x := range d.Nets {
							pins[x]++
							others[x] = others[x] || d.Kind != synth.Res
						}
					}
					for x, k := range pins {
						if how == "series" && k == 2 && !others[x] {
							return nil // already in series, maybe in a loop
						}
					}
					b := n.Clone()
					if !synth.SplitResistor(r, b, how == "series") {
						return nil
					}
					d := dialect(r)
					c := &comparison{a: synth.Write(n, d, "top", synth.Style{}), b: synth.Write(b, d, "top", synth.Style{}),
						about: "a resistor in two, in " + how, want: changed}
					// Not a preset with zero tolerance: thirds are not exact.
					args := append(workers(r), "--preset", "Cross-simulator")
					if r.Intn(3) > 0 {
						args = append(args, set("merge_"+how+"_r=true")...)
						c.want = same
					}
					c.args = append(args, dialects(d, d)...)
					return c
				}})
		})
	}
}

var busBit = regexp.MustCompile(`\[(\d+)\]`)

// Paths written with "/" are the paths written with ".", and bus bits
// with < > those with [ ].
//
// Covers: REQ-CMP-030, REQ-CMP-031
func TestNamesNormalised(t *testing.T) {
	check(t, property{name: "names", seeds: 1000, gen: anyNetlist,
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			b := n.Clone()
			synth.Unroll(r, b)
			synth.Separator(b, "/")
			d := []synth.Dialect{synth.Spice, synth.HSpice, synth.CDL}[r.Intn(3)]
			fb := synth.Write(b, d, "top", synth.Style{})
			if r.Intn(2) == 0 {
				for k, v := range fb.Data {
					fb.Data[k] = busBit.ReplaceAllString(v, "<$1>")
				}
			}
			return &comparison{a: synth.Write(n, d, "top", synth.Style{}), b: fb, want: same, about: "flattened with / in names",
				args: append(append(workers(r), "--preset", presets[r.Intn(2)].name), dialects(d, d)...)}
		}})
}

// Without any option about dialects, a change is reported and
// the same circuit is equal: what nvn detects must not hide anything.
//
// Covers: REQ-DIA-001, REQ-CMP-050
func TestDetectedInputs(t *testing.T) {
	for _, want := range []string{"same", "changed"} {
		t.Run(want, func(t *testing.T) {
			check(t, property{name: "detected/" + want, seeds: 1500, gen: anyNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					da, db := dialect(r), dialect(r)
					sa, sb := synth.RandomStyle(r), synth.RandomStyle(r)
					if synth.Avoid("comment-detection") {
						// "!" and "$" remarks are read as text in a file that is
						// taken for another dialect.
						sa.Comments, sb.Comments = false, false
					}
					p := presets[r.Intn(len(presets))]
					c := &comparison{args: append(workers(r), "--preset", p.name, "--netlists"), want: same,
						about: fmt.Sprintf("%s and %s", da, db)}
					b := n
					if want == "changed" {
						b = n.Clone()
						m := anyMutation(r)
						what := m.Apply(r, b)
						b.Prune()
						if what == "" {
							return nil
						}
						shared := sharedNets(n, b)
						if synth.Hash(n, p.view, shared) == synth.Hash(b, p.view, shared) || !m.Topology && synth.Moved(n, b, p.view) < 0.03 {
							return nil
						}
						c.want = changed
						c.about += ", " + m.Name + ": " + what
					}
					c.a, c.b = synth.Write(n, da, "top", sa), synth.Write(b, db, "top", sb)
					return c
				}})
		})
	}
}
