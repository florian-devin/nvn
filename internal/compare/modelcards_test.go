package compare_test

import (
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

const cardsA = `.model nch.1 nmos level=54 lmin=0 lmax=1u vth0=0.42
.model nch.2 nmos level=54 lmin=1u lmax=10u vth0=0.40
.model rp r rsh=100
.subckt top a b c d
M1 a b c d nch w=1u l=100n
M2 b a c d nch w=1u l=2u
R1 a d rp l=10u w=1u
.ends
`

func row(r *compare.Result, path string) *compare.DeviceRow {
	for i := range r.Devices {
		if d := &r.Devices[i]; d.A != nil && d.A.Path == path {
			return d
		}
	}
	return nil
}

// Covers: REQ-CMP-090
func TestModelCards(t *testing.T) {
	b := `.model nch.1 nmos level=54 lmin=0 lmax=1u vth0=0.42
.model nch.2 nmos level=54 lmin=1u lmax=10u vth0=0.45 toxe=2n
.model rp r rsh=120
.subckt top a b c d
M1 a b c d nch w=1u l=100n
M2 b a c d nch w=1u l=2u
R1 a d rp l=10u w=1u
.ends
`
	for _, workers := range []int{1, 4} {
		r := run(t, cardsA, b, workers)
		m1, m2, r1 := row(r, "M1"), row(r, "M2"), row(r, "R1")
		if m1.ModelChanged || m1.ModelCardReason != "" {
			t.Errorf("M1 (equal bins): %+v", m1.Row)
		}
		if !m2.ModelChanged || m2.Status != diff.Identical || m2.CardA != "nch.2" || len(m2.ModelCard) != 2 ||
			m2.ModelCard[0] != "toxe" || m2.ModelCard[1] != "vth0" {
			t.Errorf("M2: %+v", m2.Row)
		}
		if !r1.ModelChanged || r1.ModelCardSummary != "rsh 100 → 120" {
			t.Errorf("R1 (unbinned card): %+v", r1.Row)
		}
	}
	r := run(t, cardsA, b, 2, "model_cards=mismatch")
	if m2 := row(r, "M2"); m2.Status != diff.Mismatch || m2.Changed[len(m2.Changed)-1] != "modelcard" {
		t.Errorf("mismatch mode: %+v", m2.Row)
	}
	r = run(t, cardsA, b, 2, "model_cards=ignore")
	if m2 := row(r, "M2"); m2.ModelChanged || m2.Status != diff.Identical {
		t.Errorf("ignore mode: %+v", m2.Row)
	}
	// Tolerance and ignored parameters reclassify the cards (REQ-CMP-002).
	r = run(t, cardsA, b, 2, "tolerance=20%", "ignore_params=toxe,rsh")
	if m2, r1 := row(r, "M2"), row(r, "R1"); m2.ModelChanged || r1.ModelChanged {
		t.Errorf("tolerance and ignores: %+v %+v", m2.Row, r1.Row)
	}
}

// Covers: REQ-CMP-090
func TestModelCardsReclassify(t *testing.T) {
	b := `.model nch.1 nmos level=54 lmin=0 lmax=1u vth0=0.40
.model nch.2 nmos level=54 lmin=1u lmax=10u vth0=0.40
.model rp r rsh=100
.subckt top a b c d
M1 a b c d nch w=1u l=100n
M2 b a c d nch w=1u l=2u
R1 a d rp l=10u w=1u
.ends
`
	o := compare.Defaults()
	_ = o.ApplyPreset(compare.DefaultPreset)
	c := compare.Run(load(t, "a.cir", cardsA, ir.SideA, 1), load(t, "b.cir", b, ir.SideB, 1), o, compare.Env{Pool: parallel.New(2)})
	if m1 := row(c.Classify("test"), "M1"); !m1.ModelChanged || m1.Status != diff.Identical {
		t.Fatalf("flag: %+v", m1.Row)
	}
	c.Options.ModelCards = "mismatch"
	if m1 := row(c.Classify("test"), "M1"); m1.Status != diff.Mismatch || m1.Summary != "model card: vth0 0.42 → 0.4" {
		t.Errorf("mismatch after reclassification: %+v", m1.Row)
	}
}

// Covers: REQ-CMP-090
func TestModelCardBinSelection(t *testing.T) {
	cards := `.model nch.1 nmos level=54 lmin=0 lmax=1u nfinmin=1 nfinmax=4 vth0=0.42
.model nch.2 nmos level=54 lmin=0 lmax=1u nfinmin=4 nfinmax=9 vth0=0.40
.model nch.3 nmos level=54 lmin=0 lmax=2u nfinmin=8 nfinmax=20 vth0=0.40
.subckt top a b c d
M1 a b c d nch l=100n nfin=2
M2 a c b d nch l=100n nfin=4
M3 b a c d nch l=100n nfin=8.5
M4 b c a d nch l=3u nfin=2
M5 c a b d nch l=100n
.ends
`
	r := run(t, cards, cards, 1)
	want := map[string]string{"M1": "", "M2": "", "M3": "bins overlap", "M4": "no bin", "M5": "geometry not evaluated"}
	for p, w := range want {
		if d := row(r, p); d.ModelCardReason != w || d.ModelChanged {
			t.Errorf("%s: reason %q, want %q", p, d.ModelCardReason, w)
		}
	}
	// A bin compares with an unbinned card of the same model name.
	r = run(t, cards, header+".subckt top a b c d\nM1 a b c d nch l=100n nfin=2\n.ends\n", 1)
	if d := row(r, "M1"); !d.ModelChanged || d.CardA != "nch.1" || d.CardB != "nch" || d.ModelCard[0] != "level" {
		t.Errorf("bin against an unbinned card: %+v", d.Row)
	}
}
