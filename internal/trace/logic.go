package trace

import (
	"math/bits"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/elab"
)

// table is a truth table: one bit per combination of the inputs.
type table []uint64

func newTable(inputs int, v bool) table {
	t := make(table, (1<<inputs+63)/64)
	if v {
		for i := range t {
			t[i] = ^uint64(0)
		}
		if inputs < 6 {
			t[0] = 1<<(1<<inputs) - 1
		}
	}
	return t
}

// inputWords are the first six input columns inside a word.
var inputWords = [6]uint64{0xAAAAAAAAAAAAAAAA, 0xCCCCCCCCCCCCCCCC, 0xF0F0F0F0F0F0F0F0, 0xFF00FF00FF00FF00, 0xFFFF0000FFFF0000, 0xFFFFFFFF00000000}

// and keeps the combinations where input i has the level on.
func (t table) and(i int, on bool) {
	for w := range t {
		c := uint64(0)
		if i < 6 {
			c = inputWords[i]
		} else if w>>(i-6)&1 == 1 {
			c = ^uint64(0)
		}
		if !on {
			c = ^c
		}
		t[w] &= c
	}
}

func (t table) or(o table) {
	for i := range t {
		t[i] |= o[i]
	}
}

func (t table) empty() bool {
	for _, w := range t {
		if w != 0 {
			return false
		}
	}
	return true
}

func (t table) bit(m int) bool { return t[m>>6]>>(m&63)&1 == 1 }

// tableOf is the truth table of the condition "one of the products holds".
func tableOf(products [][]lit, index map[elab.NetID]int) table {
	t := newTable(len(index), false)
	for _, p := range products {
		x := newTable(len(index), true)
		for _, l := range p {
			x.and(index[l.net], l.on)
		}
		t.or(x)
	}
	return t
}

// both returns the combinations in a and b, neither those in no one.
func both(a, b table) table {
	r := make(table, len(a))
	for i := range a {
		r[i] = a[i] & b[i]
	}
	return r
}

func neither(a, b table, inputs int) table {
	r := newTable(inputs, true)
	for i := range r {
		r[i] &^= a[i] | b[i]
	}
	return r
}

// absorb removes the products that another one makes redundant.
func absorb(ps [][]lit) [][]lit {
	ps = append([][]lit{}, ps...)
	sort.SliceStable(ps, func(i, j int) bool { return len(ps[i]) < len(ps[j]) })
	var out [][]lit
next:
	for _, p := range ps {
		for _, q := range out {
			if contains(p, q) {
				continue next
			}
		}
		out = append(out, p)
	}
	return out
}

// contains reports whether the sorted product p has every literal of q.
func contains(p, q []lit) bool {
	i := 0
	for _, l := range q {
		for i < len(p) && p[i].net < l.net {
			i++
		}
		if i == len(p) || p[i] != l {
			return false
		}
	}
	return true
}

// minimize writes a truth table of at most six inputs as products
// (Quine-McCluskey, then a greedy cover).
func minimize(t table, nets []elab.NetID) [][]lit {
	type cube struct{ mask, val int } // mask: inputs that matter
	k := len(nets)
	cur := map[cube]bool{}
	var ones []int
	for m := 0; m < 1<<k; m++ {
		if t.bit(m) {
			cur[cube{1<<k - 1, m}] = true
			ones = append(ones, m)
		}
	}
	var primes []cube
	for len(cur) > 0 {
		next, used := map[cube]bool{}, map[cube]bool{}
		for c := range cur {
			for i := 0; i < k; i++ {
				b := 1 << i
				if c.mask&b == 0 || !cur[cube{c.mask, c.val ^ b}] {
					continue
				}
				used[c] = true
				next[cube{c.mask &^ b, c.val &^ b}] = true
			}
		}
		for c := range cur {
			if !used[c] {
				primes = append(primes, c)
			}
		}
		cur = next
	}
	sort.Slice(primes, func(i, j int) bool {
		a, b := primes[i], primes[j]
		if x, y := bits.OnesCount(uint(a.mask)), bits.OnesCount(uint(b.mask)); x != y {
			return x < y
		}
		return a.mask < b.mask || a.mask == b.mask && a.val < b.val
	})
	left := map[int]bool{}
	for _, m := range ones {
		left[m] = true
	}
	var out [][]lit
	for len(left) > 0 {
		best, n := cube{}, 0
		for _, c := range primes {
			x := 0
			for m := range left {
				if m&c.mask == c.val {
					x++
				}
			}
			if x > n {
				best, n = c, x
			}
		}
		var p []lit
		for i := 0; i < k; i++ {
			if best.mask>>i&1 == 1 {
				p = addLit(p, lit{nets[i], best.val>>i&1 == 1})
			}
		}
		out = append(out, p)
		for m := range left {
			if m&best.mask == best.val {
				delete(left, m)
			}
		}
	}
	return out
}

// maxTerms bounds the terms of a printed expression.
const maxTerms = 24

func (g *graph) lit(l lit) string {
	if l.on {
		return g.name(l.net)
	}
	return "!" + g.name(l.net)
}

// sum writes the condition "one of the products holds"; "" when it is too
// long to be read.
func (g *graph) sum(ps [][]lit) string { return g.expr(ps, " | ", " & ", false) }

// expr joins the groups of ps, the literals negated with neg.
func (g *graph) expr(ps [][]lit, outer, inner string, neg bool) string {
	if len(ps) > maxTerms {
		return ""
	}
	terms := make([]string, len(ps))
	for i, p := range ps {
		if len(p) == 0 {
			return "always"
		}
		ls := make([]string, len(p))
		for j, l := range p {
			ls[j] = g.lit(lit{l.net, l.on != neg})
		}
		sort.Slice(ls, func(a, b int) bool { return strings.TrimPrefix(ls[a], "!") < strings.TrimPrefix(ls[b], "!") })
		terms[i] = strings.Join(ls, inner)
		if len(p) > 1 && len(ps) > 1 {
			terms[i] = "(" + terms[i] + ")"
		}
	}
	sort.Strings(terms)
	return strings.Join(terms, outer)
}

// equation writes the function of a gate from its pull-up and pull-down
// products, in the shorter form, and names it when it has a usual name.
func (g *graph) equation(up, down [][]lit, t table, inputs int) (eq, name string) {
	size := func(ps [][]lit) (n int, pos, neg bool) {
		pos, neg = true, true
		for _, p := range ps {
			n += len(p)
			for _, l := range p {
				pos, neg = pos && l.on, neg && !l.on
			}
		}
		return n, pos, neg
	}
	nu, upPos, upNeg := size(up)
	nd, downPos, _ := size(down)
	not := func(s string) string {
		if s == "" || !strings.ContainsAny(s, " ") && s[0] != '!' {
			return "!" + s
		}
		return "!(" + s + ")"
	}
	switch {
	case upPos:
		eq = g.sum(up)
	case nu < nd || nu == nd && upNeg && !downPos:
		if s := g.expr(up, " & ", " | ", true); s != "" {
			eq = not(s)
		}
	default:
		if s := g.sum(down); s != "" {
			eq = not(s)
		}
	}
	switch {
	case parity(t, inputs, true):
		return eq, "XOR" + strconv.Itoa(inputs)
	case parity(t, inputs, false):
		return eq, "XNOR" + strconv.Itoa(inputs)
	case upPos && nu == 1:
		return eq, "BUF"
	case downPos:
		if name = usual(down, "NAND", "NOR", "AOI"); name == "" && upNeg {
			name = usual(up, "NOR", "NAND", "OAI")
		}
	}
	return eq, name
}

// usual names a function made of products without common inputs: one
// product, products of one input, or both (AOI21).
func usual(ps [][]lit, one, single, mixed string) string {
	seen := map[elab.NetID]bool{}
	var sizes []int
	for _, p := range ps {
		for _, l := range p {
			if seen[l.net] {
				return ""
			}
			seen[l.net] = true
		}
		sizes = append(sizes, len(p))
	}
	sort.Sort(sort.Reverse(sort.IntSlice(sizes)))
	n := strconv.Itoa(len(seen))
	switch {
	case len(seen) == 1:
		return "INV"
	case len(sizes) == 1:
		return one + n
	case sizes[0] == 1:
		return single + n
	case len(sizes) > 4:
		return ""
	}
	for _, s := range sizes {
		if s > 9 {
			return ""
		}
		mixed += strconv.Itoa(s)
	}
	return mixed
}

// parity reports whether t is the exclusive or of at least two inputs, or
// its complement.
func parity(t table, inputs int, odd bool) bool {
	if inputs < 2 {
		return false
	}
	for m := 0; m < 1<<inputs; m++ {
		if t.bit(m) != (bits.OnesCount(uint(m))&1 == 1 == odd) {
			return false
		}
	}
	return true
}
