package diff

import (
	"hash/fnv"
	"maps"
	"math"
	"strings"

	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
)

// The relative difference of two values that could not be evaluated
// (specs/comparison/parameter-diff.md#expressions-that-cannot-be-evaluated):
// 1p*number against 2p*number is +100 % whatever number is. Both
// expressions are evaluated with every name replaced by the same sample
// value on both sides, positive, negative, near zero and large; when the
// ratio B / A is the same for every sampling, it does not depend on the
// names and gives the difference. Negative and near-zero samples catch
// abs(), max() and conditions, whose ratio only looks constant for
// positive names.
//
// These samples hide a small term next to a name: cpar+1f against cpar+2f
// has a ratio of 1 to 1e-15. Each term of a sum is thus also seen alone,
// the names it is multiplied by near 1 and those of the other terms near 0
// (seenAlone). The arguments of max() and min() hide each other likewise.

// samplings is the number of assignments that treat all names alike.
const samplings = 5

// maxTerms bounds the terms that are seen alone, for each side.
const maxTerms = 64

// vanish is the scale of the names that make a term vanish.
const vanish = 1e-30

// sampleEnv gives every name a value from its hash and the sampling, the
// same on both sides, times its scale if it has one.
type sampleEnv struct {
	k     int
	scale map[string]float64
}

func (e sampleEnv) Param(name string) (float64, error) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	x := float64(h.Sum64()%1000+1) / 1000 // in (0, 1]
	switch e.k {
	case 0:
		v := 0.5 + 1.37*x
		if f, ok := e.scale[name]; ok {
			v *= f
		}
		return v, nil
	case 1:
		return -(0.5 + 2.11*x), nil
	case 2:
		return 1e-3 * x, nil
	case 3:
		return -1e-3 * x, nil
	}
	return 3 + 5*x, nil
}

func (sampleEnv) Func(string) (*expr.Func, bool) { return nil, false }

// seenAlone lists, for each term of each sum of n, the scales that make
// the other terms vanish: in k*1f + cpar, cpar is near 0 for the first
// term and k for the second one. The arguments of max() are treated like
// terms; those of min() are hidden by smaller ones, so that the others are
// made very large too. ok is false with too many terms.
func seenAlone(n *expr.Node) (scales []map[string]float64, ok bool) {
	ok = true
	seen := 0 // also counts the terms without a scale, which bounds the work
	var visit func(n *expr.Node, outer map[string]float64)
	visit = func(n *expr.Node, outer map[string]float64) {
		if !ok {
			return
		}
		terms, aways := n.Args, []float64{vanish}
		switch {
		case n.Op == expr.OpAdd || n.Op == expr.OpSub:
			terms = sumTerms(n, nil)
		case isCall(n, "max", "dmax"):
		case isCall(n, "min", "dmin"):
			aways = []float64{vanish, 1 / vanish}
		default:
			for _, x := range n.Args {
				visit(x, outer)
			}
			return
		}
		if seen += len(terms) * len(aways); seen > maxTerms {
			ok = false
			return
		}
		for _, away := range aways {
			for i, t := range terms {
				scale := maps.Clone(outer)
				if scale == nil {
					scale = map[string]float64{}
				}
				for j, other := range terms {
					if j != i {
						scaleTerm(other, away, scale)
					}
				}
				eachName(t, func(name string) { delete(scale, name) })
				if len(scale) > 0 {
					scales = append(scales, scale)
				}
				visit(t, scale)
			}
		}
	}
	visit(n, nil)
	return scales, ok
}

// isCall reports whether n calls one of the named functions.
func isCall(n *expr.Node, names ...string) bool {
	if n.Op != expr.OpCall {
		return false
	}
	for _, name := range names {
		if strings.EqualFold(n.Name, name) {
			return true
		}
	}
	return false
}

// sumTerms appends the terms of nested additions and subtractions.
func sumTerms(n *expr.Node, terms []*expr.Node) []*expr.Node {
	switch n.Op {
	case expr.OpAdd, expr.OpSub, expr.OpNeg, expr.OpPlus:
		for _, x := range n.Args {
			terms = sumTerms(x, terms)
		}
		return terms
	}
	return append(terms, n)
}

// scaleTerm sets the scales that bring a term near 0 or make it very large,
// as f is: its names are scaled by f, but for those it is divided by, or
// these by 1/f when it has no other name.
func scaleTerm(t *expr.Node, f float64, scale map[string]float64) {
	var over []*expr.Node
	found := false
	var walk func(n *expr.Node)
	walk = func(n *expr.Node) {
		switch n.Op {
		case expr.OpDiv:
			walk(n.Args[0])
			over = append(over, n.Args[1])
		case expr.OpPow:
			walk(n.Args[0])
		case expr.OpMul, expr.OpNeg, expr.OpPlus:
			for _, x := range n.Args {
				walk(x)
			}
		default:
			eachName(n, func(name string) { scale[name], found = f, true })
		}
	}
	walk(t)
	if !found {
		for _, n := range over {
			eachName(n, func(name string) { scale[name] = 1 / f })
		}
	}
}

// eachName calls f with every name of n.
func eachName(n *expr.Node, f func(string)) {
	if n.Op == expr.OpIdent {
		f(n.Name)
	}
	for _, x := range n.Args {
		eachName(x, f)
	}
}

// symbolicRatio returns b / a when it does not depend on the names of
// the expressions, and the sign of a: +1 or -1 when it is the same for
// every sampling, 0 when it depends on the names.
func symbolicRatio(a, b ir.Value) (ratio float64, sign int, ok bool) {
	if a.Expr == nil && !a.IsNum || b.Expr == nil && !b.IsNum || a.IsNum && b.IsNum {
		return 0, 0, false
	}
	eval := func(v ir.Value, env sampleEnv) (float64, bool) {
		if v.Expr == nil {
			return v.Num, true
		}
		x, err := expr.Eval(v.Expr, env)
		return x, err == nil && !math.IsNaN(x) && !math.IsInf(x, 0)
	}
	envs := make([]sampleEnv, samplings)
	for k := range envs {
		envs[k].k = k
	}
	for _, v := range []ir.Value{a, b} {
		if v.Expr == nil {
			continue
		}
		scales, ok := seenAlone(v.Expr)
		if !ok {
			return 0, 0, false
		}
		for _, s := range scales {
			envs = append(envs, sampleEnv{scale: s})
		}
	}
	for k, env := range envs {
		x, okA := eval(a, env)
		y, okB := eval(b, env)
		if k >= samplings && okA && okB && x == 0 && y == 0 {
			continue // the terms cancel out: this sampling tells nothing
		}
		if !okA || !okB || x == 0 {
			return 0, 0, false
		}
		r, sx := y/x, 1
		if x < 0 {
			sx = -1
		}
		if k == 0 {
			ratio, sign = r, sx
			continue
		}
		if math.Abs(r-ratio) > 1e-9*math.Max(1, math.Abs(ratio)) {
			return 0, 0, false
		}
		if sx != sign {
			sign = 0
		}
	}
	return ratio, sign, true
}
