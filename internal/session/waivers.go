package session

import (
	"sync"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/waiver"
)

// ApplyWaivers applies a waiver file to a classified result (stage 9);
// query waivers are evaluated like a query of the Devices view, on the
// underlying statuses. nvn compare and sessions use it.
func ApplyWaivers(c *compare.Compare, nls [2]*ir.Netlist, res *compare.Result, f *waiver.File, pool *parallel.Pool) {
	if f == nil || c.Fatal {
		return
	}
	var once sync.Once
	var st *store
	match := func(q string) (func(int) bool, error) {
		once.Do(func() { st = storeFor(c, nls, res, pool) })
		n, perr := query.Parse(q)
		if perr != nil {
			return nil, perr
		}
		if errs := query.Check(n, st.schema); len(errs) > 0 {
			return nil, &errs[0]
		}
		p, err := query.Compile(n, st.schema, st, query.Options{CaseSensitive: !st.fold})
		if err != nil {
			return nil, err
		}
		return func(i int) bool { return p(i) }, nil
	}
	waiver.Apply(res, f, match)
}
