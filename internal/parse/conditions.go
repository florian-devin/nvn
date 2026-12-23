package parse

import (
	"strings"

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
	// before is that of the ifState of the block.
	before map[string]*expr.Node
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
	if st.block == nil && !a.perInstance(it, f) {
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
		br.Text, br.Expr = it.Text, valuesBefore(n, st.before, a.scope().Spectre)
	}
	s := a.scope()
	if st.block == nil {
		st.block, st.before = &ir.CondBlock{Loc: it.Loc}, map[string]*expr.Node{}
		if in := a.openBranch(); in != nil {
			in.Blocks = append(in.Blocks, st.block)
		} else {
			s.Conds = append(s.Conds, st.block)
		}
	}
	st.block.Branches = append(st.block.Branches, br)
	a.conds = append(a.conds, openBranch{scope: s, block: st.block, from: a.elements(s), before: st.before})
}

// perInstance reports whether a condition depends on the parameters of the
// cell being read: it names one, or a parameter that is not defined, which
// an instance may set.
func (a *assembler) perInstance(it *item.Item, f *frame) bool {
	if len(a.scopes) == 1 || it.Kind == item.Else {
		return false
	}
	n, err := conditionExpr(it)
	if err != nil {
		return false
	}
	s := a.scope()
	var used []string // global parameters
	out := false
	seen := map[*expr.Func]bool{}
	var walk func(n *expr.Node, args []string)
	walk = func(n *expr.Node, args []string) {
		n.Idents(func(name string) {
			for _, arg := range args {
				if strings.EqualFold(arg, name) {
					return
				}
			}
			if localDefines(s, name) || a.definedAhead(f)[ir.Key(name)] || !a.global.Defines(name) {
				out = true
			}
			used = append(used, ir.Key(name))
		})
		n.Calls(func(name string) {
			if localFunc(s, name) != nil || a.definedAhead(f)[funcKey(name)] {
				out = true
			} else if fn, ok := a.global.Func(name); ok && !seen[fn] {
				seen[fn] = true
				walk(fn.Body, fn.Args)
			}
		})
	}
	walk(n, nil)
	if !out {
		for _, c := range a.scopes[1:] {
			if a.decided[c] == nil {
				a.decided[c] = map[string]bool{}
			}
			for _, k := range used {
				a.decided[c][k] = true
			}
		}
	}
	return out
}

// funcKey is the key of a function in definedAhead.
func funcKey(name string) string { return ir.Key(name) + "()" }

// definedAhead returns the keys of the parameters and functions that the
// rest of the file defines in the cell being read and in those that
// enclose it: the order of definitions does not matter.
func (a *assembler) definedAhead(f *frame) map[string]bool {
	s := a.scope()
	if m, ok := f.ahead[s]; ok {
		return m
	}
	m := map[string]bool{}
	level, nested := len(a.scopes)-1, 0
	for ci := f.at[0]; ci < len(f.res.chunks) && level > 0; ci++ {
		items := f.res.chunks[ci].items
		from := 0
		if ci == f.at[0] {
			from = f.at[1]
		}
		for _, it := range items[from:] {
			switch it.Kind {
			case item.Subckt:
				nested++
			case item.Ends:
				if nested > 0 {
					nested--
				} else {
					level--
				}
			case item.Param:
				for _, p := range it.Params {
					if nested == 0 {
						m[ir.Key(p.Name)] = true
					}
				}
			case item.Func:
				if nested == 0 {
					m[funcKey(it.Func.Name)] = true
				}
			}
			if level == 0 || it.Kind == item.Endl {
				level = 0
				break
			}
		}
	}
	if f.ahead == nil {
		f.ahead = map[*ir.Subckt]map[string]bool{}
	}
	f.ahead[s] = m
	return m
}

// lateParam reports a parameter of a cell defined after a condition that
// used the global parameter of that name: definedAhead does not see the
// other files.
func (a *assembler) lateParam(s *ir.Subckt, p ir.ParamDef) {
	if k := ir.Key(p.Name); a.decided[s][k] {
		delete(a.decided[s], k)
		l := p.Loc
		a.diags.Addf("LEX-W-CONDITION", &l, "parameter %s of cell %s is defined after a condition that used the global parameter %s", p.Name, s.Name, p.Name)
	}
}

// inBranch reports a definition that belongs to one branch of a block
// chosen per instance, but that every instance gets.
func (a *assembler) inBranch(it *item.Item, what string) {
	if a.openBranch() != nil {
		l := it.Loc
		a.diags.Addf("PAR-W-CONDITION", &l, "%s is defined in a conditional branch that depends on the parameters of cell %s; it is used whatever the branch", what, a.scope().Name)
	}
}

// valuesBefore returns a condition with the parameters its block sets
// replaced by what they are before it.
func valuesBefore(n *expr.Node, before map[string]*expr.Node, spectre bool) *expr.Node {
	if len(before) == 0 {
		return n
	}
	return n.Replace(func(name string) *expr.Node { return before[ir.KeyIn(name, spectre)] })
}

// sharedNodes returns the keys of the parasitic nodes that several
// conditional blocks of a cell use, which an instance may take together.
func (a *assembler) sharedNodes(s *ir.Subckt) map[string]bool {
	shared := map[string]bool{}
	var walk func(bs []*ir.CondBlock) map[string]bool
	walk = func(bs []*ir.CondBlock) map[string]bool {
		all := map[string]bool{}
		for _, b := range bs {
			keys := map[string]bool{}
			for _, br := range b.Branches {
				for _, r := range a.condParas[br] {
					for k := range r.Keys {
						keys[k] = true
					}
				}
				for k := range walk(br.Blocks) {
					keys[k] = true
				}
			}
			for k := range keys {
				if all[k] {
					shared[k] = true
				}
				all[k] = true
			}
		}
		return all
	}
	walk(s.Conds)
	return shared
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
// c ? v : the value it has without the branch. The conditions of the
// blocks being read then use the value the parameter had before them.
func (a *assembler) guard(s *ir.Subckt, p ir.ParamDef) ir.ParamDef {
	if a.openBranch() == nil || !p.Default.IsNum && p.Default.Expr == nil {
		return p
	}
	node := func(v ir.Value) *expr.Node {
		if v.IsNum {
			return &expr.Node{Op: expr.OpNum, Num: v.Num}
		}
		return v.Expr
	}
	key := ir.KeyIn(p.Name, s.Spectre)
	other := &expr.Node{Op: expr.OpOuter, Name: p.Name}
	for _, q := range s.Params {
		if ir.KeyIn(q.Name, s.Spectre) == key {
			if n := node(q.Default); n != nil {
				other = n
			}
		}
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
		if o.before[key] == nil {
			b := &expr.Node{Op: expr.OpBefore, Name: p.Name, Args: []*expr.Node{other}}
			o.before[key] = b
			for _, br := range o.block.Branches {
				if br.Expr != nil {
					br.Expr = valuesBefore(br.Expr, map[string]*expr.Node{key: b}, s.Spectre)
				}
			}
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
