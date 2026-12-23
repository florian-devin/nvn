package synth_test

import (
	"math/rand"
	"testing"

	"github.com/florian-devin/nvn/internal/synth"
)

var libraryDialects = []synth.Dialect{synth.HSpice, synth.Eldo, synth.Spectre}

// libraries compares two libraries in random dialects.
func libraries(r *rand.Rand, a, b *synth.Library) *comparison {
	da, db := libraryDialects[r.Intn(3)], libraryDialects[r.Intn(3)]
	style := func() synth.Style {
		s := synth.RandomStyle(r)
		s.Comments = false // the included files are detected one by one
		return s
	}
	force := func(d synth.Dialect) string {
		if d == synth.Eldo && synth.Avoid("eldo-lib-section") {
			return "auto"
		}
		return string(d)
	}
	return &comparison{a: synth.WriteLibrary(a, da, style()), b: synth.WriteLibrary(b, db, style()),
		args: append(workers(r), "--libraries", "--dialect-a", force(da), "--dialect-b", force(db)),
		want: func(o *outcome) string {
			if o.Library == nil {
				return "mode: not a library comparison"
			}
			return same(o)
		}}
}

// A library written in another order, with other bin numbers, in another
// dialect, has no difference.
//
// Covers: REQ-CMP-081, REQ-CMP-084, REQ-CMP-085
func TestSameLibrary(t *testing.T) {
	check(t, property{name: "library/same", seeds: 1000,
		gen: func(*rand.Rand) *synth.Netlist { return &synth.Netlist{} },
		derive: func(r *rand.Rand, _ *synth.Netlist) *comparison {
			a := synth.GenerateLibrary(r)
			b := a.Clone()
			b.Reorder(r)
			c := libraries(r, a, b)
			c.about = "reordered, bins numbered again"
			return c
		}})
}

// Every change of a library is reported.
//
// Covers: REQ-CMP-083, REQ-CMP-084, REQ-CMP-085
func TestLibraryChanges(t *testing.T) {
	for _, m := range synth.LibraryMutations {
		t.Run(m.Name, func(t *testing.T) {
			check(t, property{name: "library/" + m.Name, seeds: 300,
				gen: func(*rand.Rand) *synth.Netlist { return &synth.Netlist{} },
				derive: func(r *rand.Rand, _ *synth.Netlist) *comparison {
					a := synth.GenerateLibrary(r)
					b := a.Clone()
					what := m.Apply(r, b)
					if what == "" {
						return nil
					}
					b.Reorder(r)
					c := libraries(r, a, b)
					c.about, c.want = what, changed
					return c
				}})
		})
	}
}
