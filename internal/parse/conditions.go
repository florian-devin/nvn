package parse

import (
	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/units"
)

// Conditional blocks (REQ-PAR-027). A condition that only uses global
// parameters is evaluated here, and the other branches are not read. One
// that uses the parameters of the cell it is written in has a value per
// instance: every branch is read, and the block is recorded in the cell
// (ir.CondBlock) for elaboration to choose.

// openBranch is a branch being read whose choice is left to elaboration.
type openBranch struct {
	scope *ir.Subckt
	block *ir.CondBlock
	from  int // first element of the branch
}

// conditionExpr parses the condition of an If or ElseIf item.
func conditionExpr(it *item.Item) (*expr.Node, error) {
	fam := units.SPICE
	if it.Spectre {
		fam = units.Spectre
	}
	return expr.Parse(it.Text, fam)
}

// branch starts the branch of an If, ElseIf or Else item whose previous
// branches were not taken.
func (a *assembler) branch(st *ifState, it *item.Item, f *frame) {
	if f.mode == ir.ReadDeclarations && len(a.scopes) > 1 {
		st.active = true // nothing is kept of the body
		return
	}
	if st.block == nil && !a.perInstance(it) {
		st.active = it.Kind == item.Else || a.condition(it)
		st.taken = st.active
		return
	}
	st.active = true
	br := &ir.CondBranch{Loc: it.Loc, Elements: [][2]int{}}
	if it.Kind != item.Else {
		n, err := conditionExpr(it)
		if err != nil {
			a.condition(it) // reports it; the branch is used
			n = &expr.Node{Op: expr.OpNum, Num: 1}
		}
		br.Text, br.Expr = it.Text, n
	}
	s := a.scope()
	if st.block == nil {
		st.block = &ir.CondBlock{Loc: it.Loc}
		if in := a.openBranch(); in != nil {
			in.Blocks = append(in.Blocks, st.block)
		} else {
			s.Conds = append(s.Conds, st.block)
		}
	}
	st.block.Branches = append(st.block.Branches, br)
	a.conds = append(a.conds, openBranch{scope: s, block: st.block, from: a.elements(s)})
}

// perInstance reports whether a condition depends on the parameters of the
// cell being read: it names one, or a parameter that is not defined, which
// an instance may set.
func (a *assembler) perInstance(it *item.Item) bool {
	if len(a.scopes) == 1 || it.Kind == item.Else {
		return false
	}
	n, err := conditionExpr(it)
	if err != nil {
		return false
	}
	out := false
	n.Idents(func(name string) {
		out = out || localDefines(a.scope(), name) || !a.global.Defines(name)
	})
	return out
}

// elements counts the elements read so far in a cell.
func (a *assembler) elements(s *ir.Subckt) int {
	n := len(s.Elements)
	for _, r := range a.runs[s] {
		n += len(r)
	}
	return n
}

// openBranch returns the innermost open branch of the current cell, nil
// when there is none.
func (a *assembler) openBranch() *ir.CondBranch {
	if n := len(a.conds); n > 0 && a.conds[n-1].scope == a.scope() {
		return a.conds[n-1].branch()
	}
	return nil
}

func (o openBranch) branch() *ir.CondBranch { return o.block.Branches[len(o.block.Branches)-1] }

// endBranch ends the current branch of a conditional, unless the cell or
// the file it is in ended first.
func (a *assembler) endBranch(st *ifState) {
	if n := len(a.conds); st.block != nil && n > 0 && a.conds[n-1].block == st.block {
		a.closeBranches(n - 1)
	}
}

// closeBranches ends the open branches from the n-th one.
func (a *assembler) closeBranches(n int) {
	for i := len(a.conds) - 1; i >= n; i-- {
		o := a.conds[i]
		if to := a.elements(o.scope); to > o.from {
			br := o.branch()
			br.Elements = append(br.Elements, [2]int{o.from, to})
		}
		a.conds = a.conds[:i]
	}
}

// guard returns the definition of a parameter of the cell s, set in the
// branches being read: with a condition c, its value v becomes
// c ? v : the value it has without the branch.
func (a *assembler) guard(s *ir.Subckt, p ir.ParamDef) ir.ParamDef {
	if a.openBranch() == nil || !p.Default.IsNum && p.Default.Expr == nil {
		return p
	}
	var cond *expr.Node
	and := func(n *expr.Node) {
		if cond != nil {
			n = &expr.Node{Op: expr.OpAnd, Args: []*expr.Node{cond, n}}
		}
		cond = n
	}
	for _, o := range a.conds {
		if o.scope != s {
			continue
		}
		last := len(o.block.Branches) - 1
		for i, br := range o.block.Branches {
			switch {
			case i < last:
				and(&expr.Node{Op: expr.OpNot, Args: []*expr.Node{br.Expr}})
			case br.Expr != nil:
				and(br.Expr)
			}
		}
	}
	if cond == nil {
		return p
	}
	node := func(v ir.Value) *expr.Node {
		if v.IsNum {
			return &expr.Node{Op: expr.OpNum, Num: v.Num}
		}
		return v.Expr
	}
	other := &expr.Node{Op: expr.OpOuter, Name: p.Name}
	for _, q := range s.Params {
		if ir.KeyIn(q.Name, s.Spectre) == ir.KeyIn(p.Name, s.Spectre) {
			if n := node(q.Default); n != nil {
				other = n
			}
		}
	}
	n := &expr.Node{Op: expr.OpCond, Args: []*expr.Node{cond, node(p.Default), other}}
	p.Default = ir.Value{Raw: n.Short(), Expr: n}
	return p
}

// hasParas reports whether the body of a cell holds parasitic elements.
func (a *assembler) hasParas(s *ir.Subckt) bool {
	found := len(a.paras[s]) > 0
	s.EachBranch(func(br *ir.CondBranch) { found = found || len(a.condParas[br]) > 0 })
	return found
}
