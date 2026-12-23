package synth_test

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/synth"
)

// smallest is the smallest parasitic capacitor, in aF: above the min_cap
// of the presets, which is 10 aF.
const smallest = 20

func pexNetlist(r *rand.Rand) *synth.Netlist {
	for {
		c := synth.RandomConfig(r)
		c.Devices = 2 + r.Intn(4)
		c.Layout, c.NoGround, c.Boxes = false, true, false
		n := synth.Generate(r, c)
		if len(n.Flatten()) < 200 {
			return n
		}
	}
}

// sections tells the formats with net sections, where an instance pin is
// a node of its own.
func sections(f synth.Format) bool { return f == synth.DSPF || f == synth.SPEF }

func dialectOf(f synth.Format) synth.Dialect { return synth.Dialect(f) }

// near compares a sum in units with a value printed by nvn.
func near(units int64, unit, got float64) bool {
	want := float64(units) * unit
	return math.Abs(want-got) <= 1e-9*math.Max(math.Abs(want), math.Abs(got))+1e-3*unit
}

// sums wants the totals that nvn prints for each side to be those of the
// extractions, net by net.
func sums(o *outcome, a, b *synth.Extraction, designed bool) string {
	dot := func(s string) string { return strings.ReplaceAll(s, "/", ".") }
	caps := func(x *synth.Extraction) map[synth.Pair]int64 {
		m := map[synth.Pair]int64{}
		for p, v := range x.Caps() {
			m[synth.MakePair(dot(p[0]), dot(p[1]))] += v
		}
		if designed {
			for p, v := range x.DesignedCaps() {
				m[synth.MakePair(dot(p[0]), dot(p[1]))] += v
			}
		}
		return m
	}
	for side, x := range []*synth.Extraction{a, b} {
		if x == nil {
			continue
		}
		want := caps(x)
		for _, c := range o.Capacitance {
			s, got := c.A, c.CA
			if side == 1 {
				s, got = c.B, c.CB
			}
			if s == nil {
				continue
			}
			p := synth.MakePair(ground(dot(s.Nets[0])), ground(dot(s.Nets[1])))
			if !near(want[p], 1e-18, got) {
				return fmt.Sprintf("wrong-capacitance: side %c, %v: %g F, want %d aF", 'A'+side, p, got, want[p])
			}
			delete(want, p)
		}
		for p, v := range want {
			if v != 0 {
				return fmt.Sprintf("missing-capacitance: side %c, %v: %d aF not reported", 'A'+side, p, v)
			}
		}
		rs := map[string]int64{}
		for n, v := range x.Resistances() {
			rs[dot(n)] += v
		}
		for i := range o.Nets {
			name, got := dot(o.Nets[i].A), o.Nets[i].RTotalA
			if side == 1 {
				name, got = dot(o.Nets[i].B), o.Nets[i].RTotalB
			}
			if name != "" && !near(rs[name], 1e-3, got) {
				return fmt.Sprintf("wrong-resistance: side %c, net %s: %g ohm, want %d mohm", 'A'+side, name, got, rs[name])
			}
			delete(rs, name)
		}
		for n := range rs {
			return fmt.Sprintf("missing-net: side %c, net %s has resistance and is not reported", 'A'+side, n)
		}
	}
	return ""
}

// ground gives the ground of SPEF the name it has in the other formats.
func ground(s string) string {
	if s == "0" {
		return synth.Ground
	}
	return s
}

func sameSums(a, b *synth.Extraction, designed bool) func(*outcome) string {
	return func(o *outcome) string {
		if m := same(o); m != "" {
			return m
		}
		return sums(o, a, b, designed)
	}
}

func pexArgs(r *rand.Rand, fa, fb synth.Format) []string {
	return append(append(workers(r), "--preset", "Post-layout vs post-layout"), dialects(dialectOf(fa), dialectOf(fb))...)
}

// ambiguous reports ties that names do not break: device names are not
// the same in a schematic and in an extraction.
func ambiguous(n *synth.Netlist) bool {
	return synth.Avoid("tie-break") && synth.Symmetric(n, synth.PostLayout, func(string) bool { return true })
}

// One extraction written in two formats has no difference, and the total
// capacitance of every net pair and resistance of every net are exact.
//
// Covers: REQ-DIA-001, REQ-CMP-030, REQ-CMP-060, REQ-CMP-062, REQ-CMP-063, REQ-CMP-064
func TestExtractionFormats(t *testing.T) {
	check(t, property{name: "extraction/formats", seeds: 1200, gen: pexNetlist,
		derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
			fa, fb := synth.DeviceFormats[r.Intn(5)], synth.DeviceFormats[r.Intn(5)]
			x := synth.Extract(r, n, smallest, sections(fa) && sections(fb))
			return &comparison{a: synth.WriteExtraction(x, fa, "top", synth.Style{}), b: synth.WriteExtraction(x, fb, "top", synth.Style{}),
				args: pexArgs(r, fa, fb), about: fmt.Sprintf("%s and %s of one extraction", fa, fb), want: sameSums(x, x, true)}
		}})
}

// The parasitic networks cut in other pieces, numbered and ordered in
// another way, keep their totals.
//
// Covers: REQ-CMP-030, REQ-CMP-060, REQ-CMP-063, REQ-DIA-014
func TestExtractionRebuilt(t *testing.T) {
	for _, spef := range []bool{false, true} {
		name := map[bool]string{false: "devices", true: "spef"}[spef]
		t.Run(name, func(t *testing.T) {
			check(t, property{name: "extraction/rebuilt-" + name, seeds: 1000, gen: pexNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					fa, fb := synth.SPEF, synth.SPEF
					if !spef {
						fa, fb = synth.DeviceFormats[r.Intn(5)], synth.DeviceFormats[r.Intn(5)]
					}
					x := synth.Extract(r, n, smallest, sections(fa) && sections(fb))
					if spef && !x.Connected() {
						return nil
					}
					y := x.Clone()
					y.Rebuild(r, smallest)
					return &comparison{a: synth.WriteExtraction(x, fa, "top", synth.Style{}), b: synth.WriteExtraction(y, fb, "top", synth.Style{}),
						args: pexArgs(r, fa, fb), about: fmt.Sprintf("%s and %s, rebuilt", fa, fb), want: sameSums(x, y, !spef)}
				}})
		})
	}
}

// Every change of the parasitics or of the devices of an extraction is
// reported.
//
// Covers: REQ-CMP-060, REQ-CMP-065, REQ-CMP-042
func TestExtractionChanges(t *testing.T) {
	for _, m := range synth.PexMutations {
		t.Run(m.Name, func(t *testing.T) {
			check(t, property{name: "extraction/" + m.Name, seeds: 400, gen: pexNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					fa, fb := synth.DeviceFormats[r.Intn(5)], synth.DeviceFormats[r.Intn(5)]
					if r.Intn(4) == 0 && !strings.HasPrefix(m.Name, "device") {
						fa, fb = synth.SPEF, synth.SPEF
					}
					x := synth.Extract(r, n, smallest, sections(fa) && sections(fb))
					y := x.Clone()
					what := m.Apply(r, y)
					if what == "" || fa == synth.SPEF && !x.Connected() {
						return nil
					}
					if !strings.HasPrefix(m.Name, "device") && !totalsMoved(x, y, fa != synth.SPEF) {
						return nil // within the tolerances
					}
					if strings.HasPrefix(m.Name, "device") && synth.SameNamed(x.Netlist(), y.Netlist(), synth.PostLayout) {
						return nil
					}
					if synth.Avoid("cap-one-sided-net") && oneSided(x, y, fa) {
						return nil
					}
					y.Rebuild(r, smallest)
					return &comparison{a: synth.WriteExtraction(x, fa, "top", synth.Style{}), b: synth.WriteExtraction(y, fb, "top", synth.Style{}),
						args: pexArgs(r, fa, fb), about: fmt.Sprintf("%s and %s: %s", fa, fb, what), want: func(o *outcome) string {
							if msg := changed(o); msg != "" || strings.HasPrefix(m.Name, "device") {
								return msg
							}
							return sums(o, x, y, fa != synth.SPEF)
						}}
				}})
		})
	}
}

// oneSided reports whether a net with capacitance is on one side only.
func oneSided(a, b *synth.Extraction, f synth.Format) bool {
	nets := func(x *synth.Extraction) map[string]bool {
		m := x.NetNames()
		if f == synth.SPEF {
			// A net without a listed pin only exists through its
			// capacitors, the ground above all.
			m = map[string]bool{}
			for _, n := range x.Nets {
				if len(n.Pins) > 0 {
					m[n.Name] = true
				}
			}
		}
		for p := range x.Caps() {
			m[p[0]], m[p[1]] = true, true
		}
		return m
	}
	x, y := nets(a), nets(b)
	for n := range x {
		if !y[n] {
			return true
		}
	}
	return len(x) != len(y)
}

// totalsMoved reports whether a total moves well outside the tolerances
// of the preset (2 % and 10 aF, 1 % and 1 ohm).
func totalsMoved(a, b *synth.Extraction, designed bool) bool {
	far := func(x, y, least int64) bool {
		d := math.Abs(float64(x - y))
		return d > float64(least) && d > 0.03*math.Max(float64(x), float64(y))
	}
	ca, cb := a.Caps(), b.Caps()
	if designed {
		for p, v := range a.DesignedCaps() {
			ca[p] += v
		}
		for p, v := range b.DesignedCaps() {
			cb[p] += v
		}
	}
	for p := range ca {
		if far(ca[p], cb[p], 15) {
			return true
		}
	}
	for p := range cb {
		if far(ca[p], cb[p], 15) {
			return true
		}
	}
	ra, rb := a.Resistances(), b.Resistances()
	for n := range ra {
		if ra[n] > 0 && far(ra[n], rb[n], 1100) {
			return true
		}
	}
	return false
}

// A hierarchical schematic and its extraction have the same devices on
// the same nets; only capacitance is new. A device changed in the
// extraction is reported.
//
// Covers: REQ-CMP-030, REQ-CMP-031, REQ-CMP-040
func TestSchematicAndExtraction(t *testing.T) {
	for _, change := range []string{"", "device-value", "device-pin"} {
		name := "same"
		if change != "" {
			name = change
		}
		t.Run(name, func(t *testing.T) {
			check(t, property{name: "layout/" + name, seeds: 1000, gen: pexNetlist,
				derive: func(r *rand.Rand, n *synth.Netlist) *comparison {
					n.Walk(func(c *synth.Cell) {
						for _, d := range c.Devs {
							if d.Kind.ValueParam() != "" && d.Model == "" {
								d.Model = map[synth.Kind]string{synth.Res: "rppoly", synth.Cap: "cmom", synth.Ind: "lspiral"}[d.Kind]
							}
						}
					})
					if ambiguous(n) {
						return nil
					}
					d, f := dialect(r), synth.DeviceFormats[r.Intn(5)]
					x := synth.Extract(r, n, smallest, sections(f))
					want := func(o *outcome) string {
						s := &o.Summary
						if s.Topology != "matches" || s.Devices.ByStatus[diff.Identical] != len(o.Devices) {
							return "false-difference: " + o.describe()
						}
						return ""
					}
					about := "schematic and extraction"
					for _, m := range synth.PexMutations {
						if m.Name != change {
							continue
						}
						y := x.Clone()
						what := m.Apply(r, y)
						if what == "" || synth.SameNamed(x.Netlist(), y.Netlist(), synth.PostLayout) {
							return nil
						}
						x = y
						about += ": " + what
						want = func(o *outcome) string {
							s := &o.Summary
							if s.Topology == "matches" && s.Devices.ByStatus[diff.Identical] == len(o.Devices) {
								return "false-zero: every device is identical between different circuits"
							}
							return ""
						}
					}
					return &comparison{a: synth.Write(n, d, "top", synth.Style{}), b: synth.WriteExtraction(x, f, "top", synth.Style{}),
						args:  append(append(workers(r), "--preset", "Schematic vs post-layout"), dialects(d, dialectOf(f))...),
						about: about + fmt.Sprintf(" (%s, %s)", d, f), want: want}
				}})
		})
	}
}
