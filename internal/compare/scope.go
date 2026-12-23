package compare

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
)

// ScopeRule is one exclusion query of the scope filter and what it
// excluded (REQ-FLT-001).
type ScopeRule struct {
	Query     string `json:"query"`
	ExcludedA int    `json:"excluded_a"`
	ExcludedB int    `json:"excluded_b"`
	// Examples are the first excluded device paths, prefixed with the side.
	Examples []string `json:"examples,omitempty"`
}

// maxScopeExamples is the number of excluded paths listed per rule.
const maxScopeExamples = 20

// CheckScope parses and checks exclusion queries; params are the
// parameter names accepted as fields (nil accepts none).
func CheckScope(rules []string, params map[string]bool) error {
	s := query.ScopeSchema(params)
	s.AnyParam = params == nil
	for _, r := range rules {
		n, err := query.Parse(r)
		if err != nil {
			return fmt.Errorf("exclude %q: %s", r, err.Message)
		}
		if errs := query.Check(n, s); len(errs) > 0 {
			return fmt.Errorf("exclude %q: %s", r, errs[0].Message)
		}
	}
	return nil
}

// scopeParams lists the parameter names of both designs.
func scopeParams(ds ...*elab.Design) map[string]bool {
	ps := map[string]bool{}
	for _, d := range ds {
		for i := range d.Devices {
			for _, p := range d.Devices[i].Params {
				if p.Name != "" {
					ps[p.Name] = true
				}
			}
		}
	}
	return ps
}

// applyScope removes the devices matched by an exclusion rule from both
// designs (stage 4) and returns the per-rule counts.
// The rules are evaluated in parallel over fixed shards of devices; the
// removal pass is a linear scan in device order, so the result does not
// depend on the number of workers (REQ-GEN-037, REQ-GEN-038).
func applyScope(rules []string, fold bool, a, b *elab.Design, diags *ir.Diags, pool *parallel.Pool) ([]ScopeRule, bool) {
	if len(rules) == 0 {
		return nil, true
	}
	schema := query.ScopeSchema(scopeParams(a, b))
	schema.AnyParam = true
	out := make([]ScopeRule, len(rules))
	preds := make([][2]query.Predicate, len(rules))
	for i, r := range rules {
		out[i].Query = r
		n, perr := query.Parse(r)
		if perr != nil {
			diags.Addf("FLT-E-QUERY", nil, "exclude %q: %s", r, perr.Message)
			return out, false
		}
		for k, d := range []*elab.Design{a, b} {
			p, err := query.Compile(n, schema, newScopeBinder(d, k), query.Options{CaseSensitive: !fold})
			if err != nil {
				diags.Addf("FLT-E-QUERY", nil, "exclude %q: %v", r, err)
				return out, false
			}
			preds[i][k] = p
		}
	}
	if pool == nil {
		pool = parallel.New(1)
	}
	for k, d := range []*elab.Design{a, b} {
		// hits[i] is the first matching rule of device i, -1 for none.
		hits := make([]int32, len(d.Devices))
		shards := parallel.Shards(len(d.Devices), rowShard)
		pool.For(len(shards), func(si int) {
			for i := shards[si][0]; i < shards[si][1]; i++ {
				hits[i] = -1
				for ri := range rules {
					if preds[ri][k](i) {
						hits[i] = int32(ri)
						break
					}
				}
			}
		})
		kept := d.Devices[:0]
		for i := range d.Devices {
			hit := int(hits[i])
			if hit < 0 {
				kept = append(kept, d.Devices[i])
				continue
			}
			r := &out[hit]
			if k == 0 {
				r.ExcludedA++
			} else {
				r.ExcludedB++
			}
			if len(r.Examples) < maxScopeExamples {
				r.Examples = append(r.Examples, string("ab"[k])+": "+d.Devices[i].Path)
			}
		}
		// Clear the tail so that dropped devices can be collected.
		for i := len(kept); i < len(d.Devices); i++ {
			d.Devices[i] = elab.Device{}
		}
		d.Devices = kept
	}
	return out, true
}

// scopeBinder evaluates scope queries on the devices of one design.
type scopeBinder struct {
	d     *elab.Design
	side  string
	cells map[string]string // instance path → cell
}

func newScopeBinder(d *elab.Design, k int) *scopeBinder {
	b := &scopeBinder{d: d, side: string("ab"[k]), cells: make(map[string]string, len(d.Instances))}
	for _, in := range d.Instances {
		b.cells[in.Path] = in.Cell
	}
	return b
}

func (b *scopeBinder) cell(path string) string {
	if k := strings.LastIndexByte(path, '.'); k >= 0 {
		return b.cells[path[:k]]
	}
	return b.d.Top
}

func (b *scopeBinder) file(dev *elab.Device) (string, int32) {
	if len(dev.Origin) == 0 {
		return "", 0
	}
	l := dev.Origin[0].Loc
	if int(l.File) < 0 || int(l.File) >= len(b.d.Netlist.Files) {
		return "", l.Line
	}
	return filepath.Base(b.d.Netlist.Files[l.File].Path), l.Line
}

func (b *scopeBinder) Text(r query.Ref) func(int, func(string) bool) bool {
	return func(i int, y func(string) bool) bool {
		dev := &b.d.Devices[i]
		switch r.Field.Name {
		case "side":
			return y(b.side)
		case "type":
			return y(query.DeviceType(string(dev.Kind)))
		case "name":
			return y(dev.Path[strings.LastIndexByte(dev.Path, '.')+1:])
		case "path":
			return y(dev.Path)
		case "cell":
			return y(b.cell(dev.Path))
		case "model":
			return y(dev.Model)
		case "file":
			f, _ := b.file(dev)
			return y(f)
		case "has":
			for _, p := range dev.Params {
				if p.Name != "" && y(p.Name) {
					return true
				}
			}
			return false
		case "net", "pin":
			for _, p := range dev.Terminals() {
				if p.Net < 0 || r.Field.Name == "pin" && !query.PinMatches(r.Arg, p.Role) {
					continue
				}
				if y(b.d.Nets[p.Net].Name) {
					return true
				}
			}
		}
		return false
	}
}

func (b *scopeBinder) Number(r query.Ref) func(int, func(float64) bool) bool {
	return func(i int, y func(float64) bool) bool {
		dev := &b.d.Devices[i]
		switch r.Field.Name {
		case "line":
			_, l := b.file(dev)
			return y(float64(l))
		case query.ParamField:
			v, ok := normalize.Get(dev, r.Arg)
			return ok && v.IsNum && y(v.Num)
		}
		return false
	}
}

func (b *scopeBinder) Bool(query.Ref) func(int) bool { return func(int) bool { return false } }

func (b *scopeBinder) FreeText() func(int, func(string) bool) bool {
	return func(i int, y func(string) bool) bool {
		dev := &b.d.Devices[i]
		if y(dev.Path) || y(dev.Model) {
			return true
		}
		for _, p := range dev.Terminals() {
			if p.Net >= 0 && y(b.d.Nets[p.Net].Name) {
				return true
			}
		}
		return false
	}
}
