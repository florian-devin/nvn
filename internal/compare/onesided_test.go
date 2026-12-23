package compare_test

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// floating writes a netlist whose device nets have capacitors to nets that
// no device reaches: chains of fill shapes, coupled to each other. Names
// and statement order depend on seed, values are multiplied by
// scale; there are at most kinds values to ground.
func floating(seed int64, shapes, kinds int, scale float64) string {
	r := rand.New(rand.NewSource(seed))
	name := r.Perm(shapes)
	var out []string
	add := func(a, b string, v float64) {
		if r.Intn(2) == 0 {
			a, b = b, a
		}
		out = append(out, fmt.Sprintf("C_par%d %s %s %.6gf", len(out), a, b, v*scale))
	}
	for i := 0; i < shapes; i++ {
		n := fmt.Sprintf("fill%d", name[i])
		add(n, "vss", 1+7*float64(i*41%kinds)/float64(kinds))
		if i%5 == 0 {
			add(n, []string{"a", "b"}[i/5%2], 3+float64(i)/10)
		}
		if i%3 > 0 {
			add(n, fmt.Sprintf("fill%d", name[i-1]), 2)
		}
	}
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return header + ".subckt top a b c vss\nM1 a b c vss nch w=1u l=1u\n" + strings.Join(out, "\n") + "\n.ends\n"
}

// Nets without devices are paired by their capacitance, whatever their
// names: renaming and reordering them changes nothing, and what one of
// them gains or loses is outside the tolerance.
//
// Covers: REQ-CMP-067
func TestFloatingNets(t *testing.T) {
	const n = 300
	a := floating(1, n, 7, 1)
	for _, workers := range []int{1, 2, 4} {
		if r := run(t, a, floating(2, n, 7, 1), workers, "net_names=ports"); r.Summary.Capacitance.Outside != 0 {
			t.Errorf("%d workers, renamed: %+v", workers, r.Summary.Capacitance)
		}
		// Shapes that differ, whose values all move by 0.2 %.
		if r := run(t, floating(1, 60, 60, 1), floating(3, 60, 60, 1.002), workers, "net_names=ports", "cap_tolerance=0.01"); r.Summary.Capacitance.Outside != 0 {
			t.Errorf("%d workers, renamed and scaled: %+v", workers, r.Summary.Capacitance)
		}
		r := run(t, a, strings.Replace(floating(2, n, 7, 1), ".ends", "C_par_x fill3 a 50f\nC_par_y lone b 40f\n.ends", 1), workers, "net_names=ports")
		// The shapes around the changed one may be taken for one another.
		if out := r.Summary.Capacitance.Outside; out < 2 || out > 12 {
			t.Errorf("%d workers, two capacitors added: %+v", workers, r.Summary.Capacitance)
		}
	}
}

// min_cap applies to the sum of a net pair on each side; the totals keep
// everything.
//
// Covers: REQ-CMP-035
func TestMinCapPerPair(t *testing.T) {
	a := sub("M1 a b c d nch w=1u l=1u\nC_1 a b 4a\nC_2 a b 4a\nC_3 b c 4a")
	b := sub("M1 a b c d nch w=1u l=1u\nC_1 a b 4a\nC_3 b c 5a")
	r := run(t, a, b, 1, "min_cap=6a", "cap_abs_tolerance=0")
	if len(r.Capacitance) != 1 || !r.Capacitance[0].Outside || r.Capacitance[0].A.Count != 2 {
		t.Errorf("rows: %+v", r.Capacitance)
	}
	if r.Summary.SidesA.DroppedCaps != 1 || r.Summary.SidesB.DroppedCaps != 1 || fmt.Sprintf("%.3g", r.Summary.Capacitance.TotalA) != "1.2e-17" {
		t.Errorf("summary: %+v, dropped %d and %d", r.Summary.Capacitance, r.Summary.SidesA.DroppedCaps, r.Summary.SidesB.DroppedCaps)
	}
}

// Ground may stand for a port or a global net of the other side, never for
// an internal net, unless that side names none.
//
// Covers: REQ-CMP-048
func TestGroundCounterpart(t *testing.T) {
	cell := func(ports, gnd string) string {
		return header + ".subckt top " + ports + "\nM1 a b " + gnd + " " + gnd + " nch w=1u l=1u\nR1 a b 1k\n.ends\n"
	}
	flat := func(gnd string) string {
		return header + "M1 a b " + gnd + " " + gnd + " nch w=1u l=1u\nR1 a b 1k\n"
	}
	for _, x := range []struct {
		name, a, b string
		set        []string
		conn       int
	}{
		{"port", cell("a b", "0"), cell("a b vsub", "vsub"), nil, 0},
		{"internal net", cell("a b", "0"), cell("a b", "vsub"), nil, 1},
		{"net_map", cell("a b", "0"), cell("a b", "vsub"), []string{"net_map=0=vsub"}, 0},
		{"no named net", flat("0"), flat("vsub"), nil, 0},
	} {
		for _, swap := range []bool{false, true} {
			if swap {
				if x.set != nil {
					continue
				}
				x.a, x.b = x.b, x.a
			}
			if r := run(t, x.a, x.b, 1, x.set...); statuses(r)["conn"] != x.conn || r.Summary.Differences != x.conn {
				t.Errorf("%s (swapped %v): %v", x.name, swap, differences(r))
			}
		}
	}
}

// A substrate given by $SUB= is compared when the other side gives one to
// some device of the model, and only reported when it gives none.
//
// Covers: REQ-CMP-049
func TestSubstrates(t *testing.T) {
	cdl := func(s1, s2 string) string {
		return "* format: cdl\n*.GLOBAL vdd\n.subckt top a b c d\nR1 a b 1k $[rp]" + s1 + "\nR2 c d 1k $[rp]" + s2 + "\n.ends\n"
	}
	for _, x := range []struct {
		a, b string
		conn int
		note bool
	}{
		{cdl(" $SUB=a", " $SUB=a"), cdl(" $SUB=a", " $SUB=b"), 1, false},
		{cdl(" $SUB=a", " $SUB=a"), cdl(" $SUB=a", ""), 1, false},
		{cdl(" $SUB=a", " $SUB=a"), cdl("", ""), 0, true},
	} {
		r := run(t, x.a, x.b, 1)
		if statuses(r)["conn"] != x.conn || r.Summary.Differences != x.conn || hasDiag(r, "CMP-I-SUBSTRATE") != x.note {
			t.Errorf("%q against %q: %v", x.a, x.b, differences(r))
		}
	}
}

// Mutual inductances in two instances and without names in common couple
// the inductors of their own instance; one that is missing is a
// difference by itself, not one of the inductors.
//
// Covers: REQ-CMP-047
func TestMutualInductors(t *testing.T) {
	net := func(k, l1, l2, l3 string) string {
		return header + ".subckt coil a b c vss\n" + l1 + " a vss 1n\n" + l2 + " b vss 1n\n" + l3 + " c vss 1n\n" + k + ".ends\n" +
			".subckt top a b c d\nX1 a b c d coil\nX2 b c a d coil\n.ends\n"
	}
	a := net("K1 L1 L2 0.5\n", "L1", "L2", "L3")
	if r := run(t, a, net("Kab Lb La 0.5\n", "La", "Lb", "Lc"), 1); r.Summary.Differences != 0 {
		t.Errorf("renamed: %v", differences(r))
	}
	if r := run(t, a, net("K1 L1 L2 0.6\n", "L1", "L2", "L3"), 1); statuses(r)["mismatch"] != 2 || r.Summary.Differences != 2 {
		t.Errorf("coupling: %v", differences(r))
	}
	if r := run(t, a, net("K1 L1 L3 0.5\n", "L1", "L2", "L3"), 1); statuses(r)["conn"] != 2 || r.Summary.Differences != 2 {
		t.Errorf("other inductor: %v", differences(r))
	}
	if r := run(t, a, net("", "L1", "L2", "L3"), 1); statuses(r)["a-only"] != 2 || r.Summary.Differences != 2 {
		t.Errorf("no coupling: %v", differences(r))
	}
}

// Cell by cell, an instance whose ports are on one net is a device unless
// its cell shows nothing more than its ports.
//
// Covers: REQ-CMP-036
func TestShortedInstances(t *testing.T) {
	for _, x := range []struct {
		name, cell string
		diffs      int
	}{
		{"device on the ports", "M1 x y x y nch w=1u l=1u", 0},
		{"internal net", "R1 x n 1k\nR2 n y 1k", 1},
		{"ground", "R1 x 0 1k\nR2 x y 1k", 1},
		{"capacitor to an internal net", "M1 x y x y nch w=1u l=1u\nC_1 x n 5f", 1},
		{"cell below, on its ports", "X1 x y in1", 0},
		{"cell below, internal net", "X1 x y in2", 1},
	} {
		lib := header + ".subckt in1 a b\nR1 a b 1k\n.ends\n.subckt in2 a b\nR1 a n 1k\nR2 n b 1k\n.ends\n" +
			".subckt cell x y\n" + x.cell + "\n.ends\n.subckt other a b\nR1 a b 2k\n.ends\n"
		a := lib + ".subckt top a b\nX1 a b cell\nX3 a b other\n.ends\n"
		b := lib + ".subckt top a b\nX1 a b cell\nX2 a a cell\nX3 a b other\n.ends\n"
		if r := run(t, a, b, 1, "hierarchy=per_subckt"); r.Summary.Differences != x.diffs {
			t.Errorf("%s: %v, want %d differences", x.name, differences(r), x.diffs)
		}
	}
}

// The model of an element of kind other is compared, and its state or area
// is a parameter.
//
// Covers: REQ-PAR-039
func TestOtherModels(t *testing.T) {
	models := ".model fast sw vt=1\n.model slow sw vt=2\n"
	for _, x := range []struct {
		a, b string
		diff string // status of the device that differs
	}{
		{"S1 a b c d fast", "S1 a b c d slow", "a-only"},
		{"S1 a b c d fast on", "S1 a b c d fast ON", ""},
		{"S1 a b c d fast on", "S1 a b c d fast off", "mismatch"},
		{"S1 a b c d fast", "S1 a b d c fast", "conn"},
		{"Z1 a b c gaas 2", "Z1 a b c gaas 3", "mismatch"},
		{"T1 a b c d line1", "T1 a b c d line2", "a-only"},
		{"T1 a b c d z0=50", "T1 a b c d z0=75", "mismatch"},
		{"W1 a b c d mname=m1 l=1", "W1 a b d c mname=m1 l=1", "conn"},
	} {
		if r := run(t, models+sub(x.a), models+sub(x.b), 1); r.Summary.Differences > 0 != (x.diff != "") || x.diff != "" && statuses(r)[x.diff] == 0 {
			t.Errorf("%s against %s: %v, want %q", x.a, x.b, differences(r), x.diff)
		}
	}
}
