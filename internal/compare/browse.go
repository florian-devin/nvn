package compare

import (
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/query"
)

// Browse is one side elaborated and normalised as a comparison reads it,
// before scope filters and reduction: the devices of Browse devices
// (specs/filtering/overview.md#exploring-one-side).
type Browse struct {
	Design *elab.Design
	Fold   bool
	side   int
	schema *query.Schema
	binder *scopeBinder
	names  normalize.Options
}

// Name normalises a name as the names of the side were.
func (b *Browse) Name(s string) string { return normalize.Name(s, &b.names) }

// BrowseSide elaborates and normalises the netlist of one side (0 = A,
// 1 = B).
func BrowseSide(nl *ir.Netlist, o Options, pool *parallel.Pool, top string, po *parse.Options, side int) *Browse {
	d := elab.Elaborate(nl, elabOptions(o, Env{Pool: pool}, top, po))
	fold := o.NameCase == "insensitive" || o.NameCase == "auto" && d.SpiceFamily
	b := &Browse{Design: d, Fold: fold, side: side}
	if d.Fatal {
		return b
	}
	no := o.normalizeOptions(fold, pool)
	b.names = no
	normalize.Nets(d, &no)
	normalize.Devices(d, &no)
	b.schema = query.ScopeSchema(scopeParams(d))
	b.schema.AnyParam = true
	b.binder = newScopeBinder(d, side)
	return b
}

// Schema is the query schema of the side's devices (the fields of scope
// filters).
func (b *Browse) Schema() *query.Schema { return b.schema }

// Match compiles a parsed query against the side's devices.
func (b *Browse) Match(n query.Node) (query.Predicate, error) {
	return query.Compile(n, b.schema, b.binder, query.Options{CaseSensitive: !b.Fold})
}
