package compare_test

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// memory draws an SRAM: address inverters, a NAND decoder with a driver per
// word line, 6T cells, precharge, column multiplexers and sense amplifiers.
// Only the ports keep their names in a renamed copy. With buffered, two more
// inverters drive each word line.
func memory(address, columns int, buffered bool) *circuit {
	const mux = 4
	c := &circuit{}
	seen := map[string]bool{}
	k := 0
	mos := func(d, g, s string, p bool, w float64) {
		model, bulk := "nch", "0"
		if p {
			model, bulk = "pch", "vdd"
		}
		c.lines = append(c.lines, fmt.Sprintf("M%d %s %s %s %s %s w=%gu l=0.1u", k, d, g, s, bulk, model, w))
		k++
		for _, x := range []string{d, g, s, bulk} {
			if !seen[x] {
				seen[x] = true
				c.nets = append(c.nets, x)
			}
		}
	}
	inv := func(in, out string, w float64) {
		mos(out, in, "vdd", true, 2*w)
		mos(out, in, "0", false, w)
	}
	n := func(name string, i ...int) string { return "n" + name + strings.Trim(fmt.Sprint(i), "[]") }
	n2 := func(name string, i, j int) string { return fmt.Sprintf("n%s%d_%d", name, i, j) }
	for i := 0; i < address; i++ {
		inv(fmt.Sprintf("in%d", i), n("low", i), 1)
		inv(n("low", i), n("high", i), 1)
	}
	rows := 1 << address
	for r := 0; r < rows; r++ {
		row, below := n("row", r), "0"
		for i := 0; i < address; i++ {
			bit := n("low", i)
			if r>>i&1 == 1 {
				bit = n("high", i)
			}
			at := n2("stack", r, i)
			if i == address-1 {
				at = row
			}
			mos(row, bit, "vdd", true, 1)
			mos(at, bit, below, false, 1)
			below = at
		}
		if buffered {
			inv(row, n("x", r), 2)
			inv(n("x", r), n("y", r), 2)
			row = n("y", r)
		}
		inv(row, n("wl", r), 4)
	}
	for j := 0; j < columns; j++ {
		bl, br := n("bl", j), n("br", j)
		mos(bl, "in20", "vdd", true, 1)
		mos(br, "in20", "vdd", true, 1)
		for r := 0; r < rows; r++ {
			q, qb := n2("q", r, j), n2("b", r, j)
			inv(q, qb, 0.2)
			inv(qb, q, 0.2)
			mos(bl, n("wl", r), q, false, 0.3)
			mos(br, n("wl", r), qb, false, 0.3)
		}
		sel := fmt.Sprintf("in%d", 30+j%mux)
		mos(bl, sel, n("sl", j/mux), false, 2)
		mos(br, sel, n("sr", j/mux), false, 2)
	}
	for g := 0; g < columns/mux; g++ {
		sl, sr, tail := n("sl", g), n("sr", g), n("tail", g)
		mos(sl, sr, "vdd", true, 1)
		mos(sr, sl, "vdd", true, 1)
		mos(sl, sr, tail, false, 1)
		mos(sr, sl, tail, false, 1)
		mos(tail, "in21", "0", false, 3)
		inv(sl, fmt.Sprintf("out%d", g), 2)
	}
	return c
}

// withPorts makes ports of all nets that a renamed copy keeps.
func (c *circuit) withPorts(netlist string) string {
	const header = ".subckt top in0 in1 out0 out1 vdd"
	line := ".subckt top"
	for _, n := range c.nets {
		if n != "0" && !strings.HasPrefix(n, "n") {
			line += " " + n
		}
	}
	return strings.Replace(netlist, header, line, 1)
}

// Covers: REQ-CMP-054, REQ-CMP-057
//
// The decoder tells the rows of a memory apart, although no address bit
// alone does, and although word lines have lost devices. Before nets were
// paired by all their paired neighbours, a cell chosen at random shifted
// the array.
func TestDamagedMemoryKeepsItsRows(t *testing.T) {
	a := memory(5, 32, false)
	for _, share := range []int{100, 33} {
		n := len(a.lines) / share
		for seed := int64(1); seed <= 3; seed++ {
			b := a.withPorts(a.mutate("remove", n, seed).renamed(seed))
			d := differences(run(t, a.withPorts(a.text()), b, 1, "net_names=ports"))
			if len(d) < n || len(d) > n+n/10 {
				t.Errorf("%d of %d devices removed, seed %d: %d differences", n, len(a.lines), seed, len(d))
			}
			if w := differences(run(t, a.withPorts(a.text()), b, 4, "net_names=ports")); fmt.Sprint(w) != fmt.Sprint(d) {
				t.Errorf("seed %d: the result depends on the number of workers", seed)
			}
		}
	}
}

// Covers: REQ-CMP-057
//
// A buffer in front of each word line: the word line must not be paired
// with the inside of the buffer, which cuts the array off.
func TestBufferedWordLines(t *testing.T) {
	for _, address := range []int{4, 5} {
		a, b := memory(address, 32, false), memory(address, 32, true)
		// Four devices more per row, and the two gates of the last driver.
		want := 6 << address
		for seed := int64(1); seed <= 3; seed++ {
			if d := differences(run(t, a.withPorts(a.text()), a.withPorts(b.renamed(seed)), 1, "net_names=ports")); len(d) != want {
				t.Errorf("%d rows, seed %d: %d differences, %d expected", 1<<address, seed, len(d), want)
			}
		}
	}
}

// Covers: REQ-CMP-057
//
// Nets of very different sizes are still paired when nothing contradicts
// it: many loads added to one net are the only differences.
func TestLoadsAddedToANet(t *testing.T) {
	a := memory(4, 16, false)
	r := rand.New(rand.NewSource(1))
	for _, net := range []string{"nrow3", "nlow1", "nsl2", "nwl5"} {
		b := &circuit{nets: a.nets, lines: append([]string{}, a.lines...)}
		for i := 0; i < 100; i++ {
			load := fmt.Sprintf("nload%d", i)
			b.nets = append(b.nets, load)
			b.lines = append(b.lines, fmt.Sprintf("Mload%d %s %s 0 0 nch w=1u l=0.1u", i, load, net))
		}
		if d := differences(run(t, a.withPorts(a.text()), a.withPorts(b.renamed(r.Int63())), 1, "net_names=ports")); len(d) != 100 {
			t.Errorf("100 loads on %s: %d differences", net, len(d))
		}
	}
}
