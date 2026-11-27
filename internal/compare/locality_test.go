package compare_test

import (
	"math/rand"
	"strings"
	"testing"
)

// Covers: REQ-CMP-042
//
// One mutation (a rewired pin, a removed device, a changed parameter) in
// a random circuit compared with a renamed, shuffled copy must stay
// local: at most two rows differ. The heuristics can still be misled by
// a coincidence (a net that looks unique on both sides after the
// change); this deterministic sample allows one such case in 200.
func TestSingleMutationsStayLocal(t *testing.T) {
	bad := 0
	total := 0
	for seed := int64(1); seed <= 100; seed++ {
		c := newCircuit(seed, 150, 60)
		r := rand.New(rand.NewSource(seed * 31))
		k := r.Intn(len(c.lines))
		lines := append([]string{}, c.lines...)
		f := strings.Fields(lines[k])
		mut := r.Intn(3)
		switch mut {
		case 0: // rewire one node
			f[1] = c.nets[r.Intn(len(c.nets))]
			lines[k] = strings.Join(f, " ")
		case 1: // remove
			lines = append(lines[:k], lines[k+1:]...)
		case 2: // param change
			if f[0][0] == 'M' {
				f[5] = "w=9.99u"
			} else {
				f[3] = "77"
			}
			lines[k] = strings.Join(f, " ")
		}
		b := &circuit{lines: lines, nets: c.nets}
		for _, mode := range []string{"ports", "auto"} {
			res := run(t, c.text(), b.renamed(seed), 1, "net_names="+mode)
			d := differences(res)
			total++
			if len(d) > 2 {
				bad++
				t.Logf("seed %d mut %d mode %s line %q: %d diffs: %v", seed, mut, mode, c.lines[k], len(d), d[:min(6, len(d))])
			}
		}
	}
	if bad*200 > total {
		t.Errorf("%d of %d mutations were not local", bad, total)
	}
}
