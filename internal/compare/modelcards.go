package compare

import (
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// Model cards in netlist comparisons (REQ-CMP-090,
// specs/comparison/model-libraries.md#model-cards-in-netlist-comparisons).

// loadCards evaluates the model cards both sides load. Cards are compared
// only when both sides load some, and never for the macro-model cells of
// a library comparison. They are loaded whatever model_cards says, so
// that changing it reclassifies without re-running (REQ-CMP-002).
func (c *Compare) loadCards(a, b *ir.Netlist, fold bool, env Env) {
	if env.namedCells {
		return
	}
	var cs [2]*library.Cards
	nls := [2]*ir.Netlist{a, b}
	env.Pool.For(2, func(i int) { cs[i] = library.NetlistCards(nls[i], fold, c.Options.BinRangeParams) })
	if cs[0] != nil && cs[1] != nil {
		c.cards = cs
	}
}

// cardSelector returns the normalisation hook that selects the card of
// each device, nil when no cards are compared.
func (c *Compare) cardSelector() func(d *elab.Design, dev *elab.Device, perFinger bool) int32 {
	if c.cards[0] == nil {
		return nil
	}
	cards := c.cards
	return func(d *elab.Design, dev *elab.Device, perFinger bool) int32 {
		cs := cards[0]
		if d.Side == ir.SideB {
			cs = cards[1]
		}
		return cs.Select(dev.Model, dev.Spectre, func(p string) (float64, bool) { return geometry(dev, p, perFinger) })
	}
}

// geometry returns an instance geometry parameter of a device for bin
// selection: w is the total width of the instance (w × nf with the
// per-finger convention, OQ-19) and nf is 1 when not written.
func geometry(dev *elab.Device, p string, perFinger bool) (float64, bool) {
	get := func(n string) (float64, bool, bool) {
		v, ok := normalize.Get(dev, n)
		return v.Num, ok, v.IsNum
	}
	switch p {
	case "nf":
		x, ok, num := get("nf")
		if !ok {
			return 1, true
		}
		return x, num
	case "w":
		x, ok, num := get("w")
		if !ok || !num {
			return 0, false
		}
		if perFinger {
			nf, ok, num := get("nf")
			if ok && !num {
				return 0, false
			}
			if ok {
				x *= nf
			}
		}
		return x, true
	}
	x, ok, num := get(p)
	return x, ok && num
}

// cardDiffs compares the distinct card pairs of the paired devices, in
// parallel; nil when cards are not compared.
func (c *Compare) cardDiffs(pool *parallel.Pool) map[[2]int32]library.CardDiff {
	if c.cards[0] == nil || c.Options.ModelCards == "ignore" {
		return nil
	}
	a, b, m := c.A.Design, c.B.Design, c.Match
	shards := parallel.Shards(len(a.Devices), rowShard)
	sets := make([]map[[2]int32]bool, len(shards))
	pool.For(len(shards), func(si int) {
		set := map[[2]int32]bool{}
		for i := shards[si][0]; i < shards[si][1]; i++ {
			j := m.DevA[i]
			if j < 0 {
				continue
			}
			if ca, cb := a.Devices[i].Card, b.Devices[j].Card; ca > 0 && cb > 0 {
				set[[2]int32{ca, cb}] = true
			}
		}
		sets[si] = set
	})
	all := map[[2]int32]bool{}
	for _, s := range sets {
		for k := range s {
			all[k] = true
		}
	}
	keys := make([][2]int32, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][0] < keys[j][0] || keys[i][0] == keys[j][0] && keys[i][1] < keys[j][1]
	})
	o := library.Classification{Diff: c.Options.diffOptions(), ModelDefaults: c.Options.ModelParamDefaults}
	diffs := make([]library.CardDiff, len(keys))
	pool.For(len(keys), func(i int) {
		diffs[i] = library.CompareCards(c.cards[0], keys[i][0], c.cards[1], keys[i][1], o)
	})
	out := make(map[[2]int32]library.CardDiff, len(keys))
	for i, k := range keys {
		out[k] = diffs[i]
	}
	return out
}

// applyCards sets the model card fields of a device pair whose devices
// selected the cards ca and cb; with model_cards = mismatch, a pair whose
// cards differ becomes mismatch.
func (c *Compare) applyCards(row *diff.Row, ca, cb int32, diffs map[[2]int32]library.CardDiff) {
	if ca <= 0 || cb <= 0 {
		row.ModelCardReason = cardReason(ca, cb)
		return
	}
	d := diffs[[2]int32{ca, cb}]
	if len(d.Changed) == 0 {
		return
	}
	row.ModelChanged, row.ModelCard, row.ModelCardSummary = true, d.Changed, d.Summary
	row.CardA, row.CardB = d.CardA, d.CardB
	if c.Options.ModelCards != "mismatch" {
		return
	}
	row.Changed = append(row.Changed, "modelcard")
	if row.Status == diff.Identical {
		row.Status = diff.Mismatch
	}
	part := "model card: " + d.Summary
	if row.Summary == "" {
		row.Summary = part
	} else {
		row.Summary += ", " + part
	}
}

// cardReason says why the cards of a pair are not compared, given the
// card of each side (one at least is not a card number): the reason of
// each side that has one, "card not loaded" for a side without a card
// when the other has one, and "" when neither side has a card.
func cardReason(ca, cb int32) string {
	if ca == elab.CardNone && cb == elab.CardNone {
		return ""
	}
	if ca == cb {
		return library.CardReason(ca)
	}
	var parts []string
	for i, n := range []int32{ca, cb} {
		if n <= 0 {
			parts = append(parts, library.CardReason(n)+" in "+"AB"[i:i+1])
		}
	}
	return strings.Join(parts, ", ")
}
