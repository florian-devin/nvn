package synth_test

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/synth"
)

func parasiticNetlist(r *rand.Rand) *synth.Netlist {
	c := synth.RandomConfig(r)
	c.Leaves, c.Blocks, c.Boxes = 1+r.Intn(3), r.Intn(3), false
	n := synth.Generate(r, c)
	synth.AddParasitics(r, n)
	return n
}

// minCap is min_cap in the preset used: a net pair may be left out below.
const minCap = 0.01e-15

// pairTotals wants the capacitance that nvn prints for each net pair of a
// side to be that of the oracle, which flattens the circuit itself.
func pairTotals(o *outcome, a, b *synth.Netlist) string {
	for side, n := range []*synth.Netlist{a, b} {
		want := n.PairCaps()
		for _, c := range o.Capacitance {
			s, got := c.A, c.CA
			if side == 1 {
				s, got = c.B, c.CB
			}
			if s == nil {
				continue
			}
			p := synth.MakePair(s.Nets[0], s.Nets[1])
			if math.Abs(want[p]-got) > 1e-9*math.Abs(got)+1e-21 {
				return fmt.Sprintf("wrong-capacitance: side %c, %v: %g F, want %g F", 'A'+side, p, got, want[p])
			}
			delete(want, p)
		}
		for p, v := range want {
			if v >= minCap {
				return fmt.Sprintf("missing-capacitance: side %c, %v: %g F not reported", 'A'+side, p, v)
			}
		}
	}
	return ""
}

// capsMoved reports whether the capacitance of a net pair moves well
// outside the tolerance of the preset (2 % and 10 aF).
func capsMoved(x, y map[synth.Pair]float64) bool {
	far := func(p synth.Pair) bool {
		d := math.Abs(x[p] - y[p])
		return d > 15e-18 && d > 0.03*math.Max(x[p], y[p])
	}
	for p := range x {
		if far(p) {
			return true
		}
	}
	for p := range y {
		if far(p) {
			return true
		}
	}
	return false
}

// Parasitic capacitors inside cells add up over the instances of the
// cells: flattened, the total of every net pair is exact, also when the
// hierarchy of one side is another; cell by cell, equal cells are equal.
//
// Covers: REQ-CMP-033, REQ-CMP-060, REQ-CMP-022
func TestParasiticsInCells(t *testing.T) {
	for _, mode := range append([]string{"flat"}, cellModes...) {
		t.Run(mode, func(t *testing.T) {
			check(t, property{name: "cell-parasitics/" + mode, seeds: 800, gen: parasiticNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					b := n.Clone()
					synth.Shuffle(r, b)
					synth.SwapPins(r, b)
					if mode != "flat" {
						var v synth.View
						c := cellByCell(r, mode, n, b, &v)
						if c != nil {
							c.want, c.about = same, "shuffled, pins swapped"
						}
						return c
					}
					about := "shuffled, pins swapped"
					if r.Intn(2) == 0 {
						synth.Unroll(r, b)
						about += ", flattened"
					}
					return flatParasitics(r, n, b, same, about)
				}})
		})
	}
}

func flatParasitics(r *rand.Rand, a, b *synth.Netlist, want func(*outcome) string, about string) *comparison {
	da, db := dialect(r), dialect(r)
	return &comparison{a: synth.Write(a, da, "chip", synth.Style{}), b: synth.Write(b, db, "chip", synth.Style{}),
		args:  append(append(workers(r), "--preset", "Post-layout vs post-layout"), dialects(da, db)...),
		about: about, want: func(o *outcome) string {
			if m := want(o); m != "" {
				return m
			}
			return pairTotals(o, a, b)
		}}
}

// A parasitic capacitor changed in one cell is reported, flattened and
// cell by cell.
//
// Covers: REQ-CMP-060, REQ-CMP-022
func TestParasiticsInCellsChanged(t *testing.T) {
	for _, m := range synth.ParasiticMutations {
		for _, mode := range append([]string{"flat"}, cellModes...) {
			t.Run(m.Name+"/"+mode, func(t *testing.T) {
				check(t, property{name: strings.Join([]string{"cell-parasitics-change", m.Name, mode}, "/"), seeds: 400, gen: parasiticNetlist,
					derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
						b := n.Clone()
						what := m.Apply(r, b)
						if what == "" {
							return nil
						}
						if mode == "flat" {
							if !capsMoved(n.PairCaps(), b.PairCaps()) {
								return nil
							}
							return flatParasitics(r, n, b, changed, what)
						}
						moved := false
						cells := b.Used()
						for i, c := range n.Used() {
							moved = moved || capsMoved(n.CellCaps(c), b.CellCaps(cells[i]))
						}
						if !moved {
							return nil
						}
						var v synth.View
						c := cellByCell(r, mode, n, b, &v)
						if c != nil {
							c.want, c.about = changed, what
						}
						return c
					}})
			})
		}
	}
}

// A cell of parasitic capacitors alone, on one side only, is a difference
// although it holds no device.
//
// Covers: REQ-CMP-022
func TestParasiticCellOnOneSide(t *testing.T) {
	check(t, property{name: "cell-parasitics/one-side", seeds: 200, gen: parasiticNetlist,
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			b := n.Clone()
			d := &synth.Dev{Name: "c_par0", Kind: synth.Par, Nets: []string{"a", "b"}}
			d.Set("c", synth.Num(int64(1+r.Intn(900)), -16))
			b.Cells = append(b.Cells, &synth.Cell{Name: "route", Ports: []string{"a", "b"}, Devs: []*synth.Dev{d}})
			var v synth.View
			c := cellByCell(r, "all-cells", n, b, &v)
			if c != nil {
				c.want, c.about = changed, "cell route added"
			}
			return c
		}})
}
