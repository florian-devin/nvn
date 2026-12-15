package compare

import (
	"testing"

	"github.com/florian-devin/nvn/internal/elab"
)

// Covers: REQ-CMP-090
func TestCardReason(t *testing.T) {
	cases := []struct {
		a, b int32
		want string
	}{
		{elab.CardNone, elab.CardNone, ""},
		{elab.CardNoBin, elab.CardNoBin, "no bin"},
		{elab.CardNoBin, elab.CardOverlap, "no bin in A, bins overlap in B"},
		{3, elab.CardNoGeometry, "geometry not evaluated in B"},
		{2, elab.CardNone, "card not loaded in B"},
		{elab.CardLocal, elab.CardNone, "local model card in A, card not loaded in B"},
		{elab.CardLocal, elab.CardLocal, "local model card"},
	}
	for _, c := range cases {
		if got := cardReason(c.a, c.b); got != c.want {
			t.Errorf("cardReason(%d, %d) = %q, want %q", c.a, c.b, got, c.want)
		}
	}
}
