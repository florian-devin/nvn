package compare_test

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// repetitive draws a regular circuit of about n MOS: the structures where
// every device looks like its neighbours.
func repetitive(family string, n int) *circuit {
	c := &circuit{nets: []string{"0", "vdd"}}
	nets := map[string]bool{"0": true, "vdd": true}
	k := 0
	mos := func(d, g, s string, p bool, w float64) {
		model, bulk := "nch", "0"
		if p {
			model, bulk = "pch", "vdd"
		}
		c.lines = append(c.lines, fmt.Sprintf("M%d %s %s %s %s %s w=%gu l=0.1u", k, d, g, s, bulk, model, w))
		k++
		for _, x := range []string{d, g, s} {
			if !nets[x] {
				nets[x] = true
				c.nets = append(c.nets, x)
			}
		}
	}
	inv := func(in, out string) {
		mos(out, in, "vdd", true, 1)
		mos(out, in, "0", false, 0.5)
	}
	nand := func(x, y, out, mid string) {
		mos(out, x, "vdd", true, 1)
		mos(out, y, "vdd", true, 1)
		mos(out, x, mid, false, 1)
		mos(mid, y, "0", false, 1)
	}
	chain := func(tag, in, out string, len int) {
		for i := 0; i < len; i++ {
			a, b := fmt.Sprintf("n%s_%d", tag, i), fmt.Sprintf("n%s_%d", tag, i+1)
			if i == 0 {
				a = in
			}
			if i == len-1 {
				b = out
			}
			inv(a, b)
		}
	}
	switch family {
	case "chain":
		chain("c", "in0", "out0", n/2)
	case "slices": // identical chains between the same two nets
		for i := 0; i < n/64; i++ {
			chain(fmt.Sprint("s", i), "in0", "out0", 32)
		}
	case "rings": // oscillators that touch no port
		for i := 0; i < n/22; i++ {
			chain(fmt.Sprint("r", i), fmt.Sprintf("nr%d_x", i), fmt.Sprintf("nr%d_x", i), 11)
		}
	case "sram": // 6T cells, word lines driven by a chain, bit lines internal
		rows := 8
		for rows*rows*6 < n {
			rows *= 2
		}
		cols := n / 6 / rows
		chain("wl", "in0", "out0", rows+1)
		for i := 0; i < rows; i++ {
			for j := 0; j < cols; j++ {
				q, qb := fmt.Sprintf("nq%d_%d", i, j), fmt.Sprintf("nb%d_%d", i, j)
				wl := fmt.Sprintf("nwl_%d", i+1)
				if i == rows-1 {
					wl = fmt.Sprintf("nwl_%d", rows)
				}
				inv(q, qb)
				inv(qb, q)
				mos(fmt.Sprintf("nbl%d", j), wl, q, false, 0.3)
				mos(fmt.Sprintf("nbr%d", j), wl, qb, false, 0.3)
			}
		}
		for j := 0; j < cols; j++ { // column chain, so that columns differ
			mos(fmt.Sprintf("nbl%d", j), "in1", fmt.Sprintf("nbl%d", j+1), false, 2)
			mos(fmt.Sprintf("nbr%d", j), "in1", "vdd", true, 2)
		}
	case "nands": // two chains crossed by NAND gates
		p, q := "in0", "in1"
		for i := 0; i < n/8; i++ {
			a, b := fmt.Sprintf("na%d", i), fmt.Sprintf("nb%d", i)
			nand(p, q, a, fmt.Sprintf("nm%d", i))
			nand(a, q, b, fmt.Sprintf("nk%d", i))
			p, q = a, b
		}
	case "shift": // dynamic shift register: pass gate and inverter
		p := "in0"
		for i := 0; i < n/6; i++ {
			clk, clkb := "in1", "out1"
			if i%2 == 1 {
				clk, clkb = clkb, clk
			}
			s, o := fmt.Sprintf("ns%d", i), fmt.Sprintf("no%d", i)
			mos(p, clk, s, false, 0.5)
			mos(s, clkb, p, true, 1)
			inv(s, o)
			nn := fmt.Sprintf("nx%d", i)
			inv(o, nn)
			p = nn
		}
	case "mirror": // branches of a current mirror, each of its own size
		for i := 0; i < n/2; i++ {
			mos(fmt.Sprintf("nm%d", i), "in0", "0", false, 1+0.1*float64(i))
			mos(fmt.Sprintf("no%d", i), "in1", fmt.Sprintf("nm%d", i), false, 2+0.1*float64(i))
		}
	case "buffers": // two stages from the same input, each of its own size
		for i := 0; i < n/4; i++ {
			x, y, w := fmt.Sprintf("nx%d", i), fmt.Sprintf("ny%d", i), 0.2+0.01*float64(i)
			mos(x, "in0", "vdd", true, 2*w)
			mos(x, "in0", "0", false, w)
			mos(y, x, "vdd", true, 4*w)
			mos(y, x, "0", false, 2*w)
		}
	case "resistors": // stacked devices: a long series of switches
		p := "in0"
		for i := 0; i < n; i++ {
			q := fmt.Sprintf("nt%d", i)
			mos(q, "in1", p, false, 1)
			p = q
		}
		mos("out0", "in1", p, false, 1)
	}
	return c
}

var families = []string{"chain", "slices", "rings", "sram", "nands", "shift", "resistors", "mirror", "buffers"}

func (c *circuit) mutate(kind string, count int, seed int64) *circuit {
	r := rand.New(rand.NewSource(seed))
	lines := append([]string{}, c.lines...)
	for _, k := range r.Perm(len(lines))[:count] {
		f := strings.Fields(lines[k])
		switch kind {
		case "remove":
			lines[k] = ""
		case "rewire":
			f[1+r.Intn(3)] = c.nets[r.Intn(len(c.nets))]
			lines[k] = strings.Join(f, " ")
		case "add":
			f[0] = fmt.Sprintf("Mx%d", k)
			f[1+r.Intn(3)] = c.nets[r.Intn(len(c.nets))]
			lines = append(lines, strings.Join(f, " "))
		case "resize":
			f[6] = "w=77u" // the size of no other device, which would be a tie
			lines[k] = strings.Join(f, " ")
		}
	}
	out := &circuit{nets: c.nets}
	for _, l := range lines {
		if l != "" {
			out.lines = append(out.lines, l)
		}
	}
	return out
}

// Covers: REQ-CMP-054
//
// Changes in regular circuits compared with a renamed, shuffled copy stay
// local, although every device looks like its neighbours. Before extension
// (specs/comparison/matching.md, step 6), one missing device made about
// half of the devices differ.
func TestChangesInRegularCircuitsStayLocal(t *testing.T) {
	seeds := int64(4)
	if raceEnabled {
		seeds = 1
	}
	for _, fam := range families {
		c := repetitive(fam, 300)
		for _, kind := range []string{"remove", "add", "rewire", "resize"} {
			for _, mode := range []string{"ports", "auto"} {
				for _, count := range []int{1, 5} {
					for seed := int64(1); seed <= seeds; seed++ {
						b := c.mutate(kind, count, seed)
						d := differences(run(t, c.text(), b.renamed(seed), 1, "net_names="+mode))
						// Several changes may meet: a part cut off on both
						// ends has no position of its own.
						limit := 1
						if count > 1 {
							limit = 3 * count
						}
						if len(d) > limit {
							t.Errorf("%s, %d × %s, seed %d, mode %s: %d differences, at most %d expected: %v",
								fam, count, kind, seed, mode, len(d), limit, d[:min(6, len(d))])
						}
					}
				}
			}
		}
	}
}

// Covers: REQ-CMP-054
//
// Among the many devices of a supply net, the candidates are those with the
// closest sizes; ignored parameters (ad and as, that only one side has or
// that differ) have no part in it.
func TestIgnoredParametersDoNotHideCandidates(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	junction := func() string { return fmt.Sprintf(" ad=%.3fp as=%.3fp", 0.05+r.Float64(), 0.05+r.Float64()) }
	for _, both := range []bool{false, true} {
		a, b := &circuit{nets: []string{"0"}}, &circuit{nets: []string{"0"}}
		for i := 0; i < 1100; i++ {
			d, g := fmt.Sprintf("nd%d", i), fmt.Sprintf("ng%d", i)
			a.nets, b.nets = append(a.nets, d, g), append(b.nets, d, g)
			l := fmt.Sprintf("M%d %s %s 0 0 nch w=%.2fu l=0.1u", i, d, g, 0.2+0.01*float64(i))
			if i%300 != 7 {
				b.lines = append(b.lines, l+junction())
			}
			if both {
				l += junction()
			}
			a.lines = append(a.lines, l)
		}
		if d := differences(run(t, a.text(), b.renamed(1), 1)); len(d) != 4 {
			t.Errorf("4 devices removed, junctions on both sides %v: %d differences: %v", both, len(d), d[:min(6, len(d))])
		}
	}
}

// Covers: REQ-CMP-054, REQ-CMP-043
//
// Comparing large regular circuits takes a time that grows with their size,
// not with its square: these cases took minutes. The limit is generous, to
// hold on a busy machine.
func TestLargeRegularCircuits(t *testing.T) {
	if raceEnabled {
		t.Skip("timing")
	}
	const n = 20000
	chain := repetitive("chain", n)
	start := time.Now()
	d := differences(run(t, chain.text(), chain.mutate("remove", 20, 1).renamed(1), 2))
	if len(d) > 60 {
		t.Errorf("20 devices removed from a chain: %d differences", len(d))
	}
	// Two circuits that have nothing in common but their models.
	run(t, chain.text(), repetitive("nands", n).renamed(1), 2)
	if took := time.Since(start); took > 40*time.Second {
		t.Errorf("%v for %d devices", took, n)
	}
}

// Loops of equal inverters between the same supplies are paired by their
// length, which refinement does not see.
//
// Covers: REQ-CMP-041, REQ-CMP-055
func TestLoopsOfDifferentLengths(t *testing.T) {
	c := &circuit{nets: []string{"0", "vdd"}}
	k := 0
	for i := 0; i < 40; i++ {
		n := 5 + 2*(i/20)
		net := func(j int) string { return fmt.Sprintf("nr%d_%d", i, j%n) }
		for j := 0; j < n; j++ {
			c.nets = append(c.nets, net(j))
			c.lines = append(c.lines,
				fmt.Sprintf("M%d %s %s vdd vdd pch w=1u l=0.1u", k, net(j+1), net(j)),
				fmt.Sprintf("M%d %s %s 0 0 nch w=1u l=0.1u", k+1, net(j+1), net(j)))
			k += 2
		}
	}
	for seed := int64(1); seed <= 5; seed++ {
		if d := differences(run(t, c.text(), c.renamed(seed), 1, "net_names=ports")); len(d) > 0 {
			t.Errorf("seed %d: %d differences: %v", seed, len(d), d[:min(len(d), 5)])
		}
	}
}

// Equal devices in parallel in front of devices of different sizes: the
// sizes behind them decide, rounded on one side or not.
//
// Covers: REQ-CMP-041, REQ-CMP-055
func TestSizesBehindEqualDevices(t *testing.T) {
	for _, scale := range []float64{1, 1.0004, 1.01} {
		sides := [2]*circuit{}
		for s, f := range []float64{1, scale} {
			c := &circuit{nets: []string{"in0", "0"}}
			for i := 0; i < 12; i++ {
				x := fmt.Sprintf("nx%d", i)
				c.nets = append(c.nets, x)
				c.lines = append(c.lines,
					fmt.Sprintf("R%d in0 %s 51k", i, x),
					fmt.Sprintf("M%d %s %s 0 0 nch w=%.6gu l=0.1u", i, x, x, f*(1+0.2*float64(i))))
			}
			sides[s] = c
		}
		for seed := int64(1); seed <= 5; seed++ {
			d := differences(run(t, sides[0].text(), sides[1].renamed(seed), 1, "net_names=ports", "tolerance=2%"))
			if len(d) > 0 {
				t.Errorf("scale %g, seed %d: %v", scale, seed, d)
			}
		}
	}
}
