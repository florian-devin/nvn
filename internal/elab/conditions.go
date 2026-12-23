package elab

import (
	"fmt"
	"sort"

	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
)

// condDiag is a diagnostic on a conditional block, reported once whatever
// the number of instances and shards that meet it.
type condDiag struct {
	loc  ir.Loc
	code string
	msg  string
}

// part is a parasitic aggregate of a body with its index in AllParasitics.
type part struct {
	p     *ir.Parasitics
	index int
}

// body expands the elements [from, to) of the frame's cell and, with
// paras, its parasitics, leaving out the conditional branches that this
// instance does not take (REQ-PAR-027).
func (sh *shard) body(f *frame, from, to, depth int, paras bool) {
	off, parts := sh.choose(f)
	for i := from; i < to; i++ {
		for len(off) > 0 && off[0][1] <= i {
			off = off[1:]
		}
		if len(off) > 0 && i >= off[0][0] {
			i = off[0][1] - 1
			continue
		}
		sh.element(f, &f.cell.Elements[i], depth)
	}
	if paras {
		for _, p := range parts {
			sh.parasitics(f, p.p, p.index)
		}
	}
}

// choose evaluates the conditional blocks of the frame's cell in its
// scope. It returns the element ranges left out, in order, and the
// parasitic aggregates that remain.
func (sh *shard) choose(f *frame) (off [][2]int, parts []part) {
	c := f.cell
	index := 0
	if c.Parasitics != nil {
		parts = append(parts, part{c.Parasitics, 0})
		index++
	}
	if len(c.Conds) == 0 {
		return nil, parts
	}
	unused := false
	var walk func(blocks []*ir.CondBlock, on bool)
	walk = func(blocks []*ir.CondBlock, on bool) {
		for _, b := range blocks {
			taken := -1
			if on {
				taken = sh.taken(f, b)
			}
			for i, br := range b.Branches {
				if br.Parasitics != nil {
					if i == taken {
						parts = append(parts, part{br.Parasitics, index})
					}
					index++
				}
				if i != taken {
					off = append(off, br.Elements...)
					unused = unused || len(br.Elements) > 0 || br.Parasitics != nil
				}
				walk(br.Blocks, i == taken)
			}
		}
	}
	walk(c.Conds, true)
	if unused && c == sh.e.o.Cell {
		sh.condDiags = append(sh.condDiags, condDiag{c.Conds[0].Loc, "ELAB-W-CONDITION",
			fmt.Sprintf("cell %s is compared on its own, with its default parameters: the conditional branches that they do not select are not compared", c.Path())})
	}
	// Ranges are nested or disjoint: only the outermost ones are kept.
	sort.Slice(off, func(i, j int) bool {
		if off[i][0] != off[j][0] {
			return off[i][0] < off[j][0]
		}
		return off[i][1] > off[j][1]
	})
	kept := off[:0]
	for _, r := range off {
		if n := len(kept); n == 0 || r[0] >= kept[n-1][1] {
			kept = append(kept, r)
		}
	}
	return kept, parts
}

// taken returns the branch of a block that an instance takes: the first
// one whose condition is true or cannot be evaluated; -1 for none.
func (sh *shard) taken(f *frame, b *ir.CondBlock) int {
	for i, br := range b.Branches {
		if br.Expr == nil {
			return i
		}
		v, err := expr.Eval(br.Expr, f.scope)
		if err != nil {
			sh.condDiags = append(sh.condDiags, condDiag{br.Loc, "LEX-W-CONDITION",
				fmt.Sprintf("condition %q of cell %s could not be evaluated (%v); branch used", br.Text, f.cell.Path(), err)})
			return i
		}
		if v != 0 {
			return i
		}
	}
	return -1
}
