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
// value on both sides, positive, negative, near zero, large and tiny;
// when the ratio B / A is the same for every sampling, it does not depend
// on the names and gives the difference. Negative and near-zero samples catch
// abs(), max() and conditions, whose ratio only looks constant for
// positive names. Tiny samples let a small term show next to a name:
// cpar+1f against cpar+2f, whose ratio is 1 to 1e-15 for the others.

// samplings is the number of name assignments tried.
const samplings = 6

// sampleEnv gives every name a value from its hash and the sampling, the
// same on both sides.
type sampleEnv struct{ k int }

func (e sampleEnv) Param(name string) (float64, error) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	x := float64(h.Sum64()%1000+1) / 1000 // in (0, 1]
	switch e.k {
	case 0:
		return 0.5 + 1.37*x, nil
	case 1:
		return -(0.5 + 2.11*x), nil
	case 2:
		return 1e-3 * x, nil
	case 3:
		return -1e-3 * x, nil
	case 4:
		return 1e-30 * x, nil
	}
	return 3 + 5*x, nil
}

func (sampleEnv) Func(string) (*expr.Func, bool) { return nil, false }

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
	for k := 0; k < samplings; k++ {
		env := sampleEnv{k}
		x, okA := eval(a, env)
		y, okB := eval(b, env)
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
