package diff

import (
	"hash/fnv"
	"math"

	"github.com/florian-devin/nvn/internal/expr"
	"github.com/florian-devin/nvn/internal/ir"
)

// The relative difference of two values that could not be evaluated
// (specs/comparison/parameter-diff.md#expressions-that-cannot-be-evaluated):
// 1p*number against 2p*number is +100 % whatever number is. Both
// expressions are evaluated with every name replaced by the same sample
// value on both sides; when the ratio B / A and the sign of A are the same
// for every sampling, the difference does not depend on the names and
// is reported.

// samplings is the number of name assignments tried.
const samplings = 4

// sampleEnv gives every name a value from its hash and the sampling, the
// same on both sides.
type sampleEnv struct{ k int }

func (e sampleEnv) Param(name string) (float64, error) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	x := float64(h.Sum64()%1000+1) / 1000 // in (0, 1]
	return 0.5 + x*float64(e.k+1)*1.37, nil
}

func (sampleEnv) Func(string) (*expr.Func, bool) { return nil, false }

// symbolicRatio returns b / a and the sign of a when they do not depend on
// the names of the expressions.
func symbolicRatio(a, b ir.Value) (ratio float64, negative bool, ok bool) {
	ea, eb := a.Expr, b.Expr
	if ea == nil && !a.IsNum || eb == nil && !b.IsNum {
		return 0, false, false
	}
	eval := func(v ir.Value, env sampleEnv) (float64, bool) {
		if v.Expr == nil {
			return v.Num, true
		}
		x, err := expr.Eval(v.Expr, env)
		return x, err == nil && !math.IsNaN(x) && !math.IsInf(x, 0)
	}
	for k := 0; k < samplings; k++ {
		env := sampleEnv{k}
		x, okA := eval(a, env)
		y, okB := eval(b, env)
		if !okA || !okB || x == 0 {
			return 0, false, false
		}
		r := y / x
		if k == 0 {
			ratio, negative = r, x < 0
			continue
		}
		if (x < 0) != negative || math.Abs(r-ratio) > 1e-9*math.Max(1, math.Abs(ratio)) {
			return 0, false, false
		}
	}
	return ratio, negative, true
}
