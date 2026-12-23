package parse

import (
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/item"
	"github.com/florian-devin/nvn/internal/parse/spice"
	"github.com/florian-devin/nvn/internal/units"
)

// spectreBlocks turns the marks of Spectre if, else and function statements
// into the If, Else, EndIf and Func items that the SPICE family
// uses (REQ-PAR-026, REQ-PAR-027). It runs once per file, over all its
// chunks, as a block may span several of them; files without such
// statements are left as they are.
func spectreBlocks(chunks []chunkResult) {
	found := false
	for i := range chunks {
		found = found || chunks[i].blocks
	}
	if !found {
		return
	}
	p := &blockPass{chunks: chunks}
	for ci := range chunks {
		p.ci = ci
		in := chunks[ci].items
		p.out = make([]*item.Item, 0, len(in)+4)
		for _, it := range in {
			p.item(it)
		}
		chunks[ci].items = p.out
	}
	p.function(nil)
	p.settle(nil)
}

type blockPass struct {
	chunks []chunkResult
	ci     int
	out    []*item.Item
	ifs    []*spectreIf
	skip   int // depth of the other blocks (statistics, sweeps)
	fn     *funcDef
}

// spectreIf is an if statement being read.
type spectreIf struct {
	state blockState
	last  bool // the branch is the else
	// end and chunk are the place of the end of the last branch.
	end   ir.Loc
	chunk int
}

type blockState uint8

const (
	wantBody blockState = iota // after if (…) or else
	inBlock                    // between { and }
	bodyDone                   // an else may follow
)

// funcDef is a function definition being read.
type funcDef struct {
	it     *item.Item
	depth  int
	opened bool
	body   *item.Item
	other  bool // the body holds something else than one return
}

func (p *blockPass) top() *spectreIf {
	if len(p.ifs) == 0 {
		return nil
	}
	return p.ifs[len(p.ifs)-1]
}

func (p *blockPass) item(it *item.Item) {
	if p.fn != nil && p.function(it) {
		return
	}
	if p.skip > 0 {
		switch it.Kind {
		case item.BlockOpen:
			p.skip++
		case item.BlockClose:
			p.skip--
		case item.SpectreIf, item.SpectreElse, item.SpectreStmtEnd, item.SpectreFunc, item.SpectreReturn:
			return // skipped with the block
		}
		p.out = append(p.out, it)
		return
	}
	if p.settle(it) {
		return
	}
	switch it.Kind {
	case item.SpectreIf:
		it.Kind = item.If
		p.ifs = append(p.ifs, &spectreIf{})
	case item.SpectreElse:
		it.Kind = item.Else // without an if: reported by the assembly
	case item.SpectreStmtEnd:
		p.done(it)
		return
	case item.SpectreFunc:
		p.fn = &funcDef{it: it}
	case item.SpectreReturn:
		it.Kind = item.Unsupported
		it.Name = "return"
		l := it.Loc
		it.Diags.Addf("PAR-E-SYNTAX", &l, "return outside a function")
	case item.BlockOpen:
		if s := p.top(); s != nil && s.state == wantBody {
			s.state = inBlock
			return
		}
		p.skip++
	case item.BlockClose:
		if s := p.top(); s != nil && s.state == inBlock {
			p.done(it)
			return
		}
	}
	p.out = append(p.out, it)
}

// done ends a branch of the innermost if at the item it.
func (p *blockPass) done(it *item.Item) {
	if s := p.top(); s != nil {
		s.state, s.end, s.chunk = bodyDone, it.Loc, p.ci
	}
}

// settle closes the if statements that end before next, the next item (nil
// at the end of the file): those whose branch is complete and that no else
// continues. An if that is the whole body of another one ends the body of
// that one. It reports whether next was used.
func (p *blockPass) settle(next *item.Item) bool {
	for {
		s := p.top()
		if s == nil || s.state != bodyDone {
			return false
		}
		if next != nil && next.Kind == item.SpectreElse && !s.last {
			next.Kind = item.Else
			p.out = append(p.out, next)
			s.state, s.last = wantBody, true
			return true
		}
		end := &item.Item{Kind: item.EndIf, Loc: s.end, Spectre: true}
		if s.chunk == p.ci && next != nil {
			p.out = append(p.out, end)
		} else {
			// Nothing follows in that chunk.
			p.chunks[s.chunk].items = append(p.chunks[s.chunk].items, end)
		}
		p.ifs = p.ifs[:len(p.ifs)-1]
		if o := p.top(); o != nil && o.state == wantBody {
			o.state, o.end, o.chunk = bodyDone, s.end, s.chunk
		}
	}
}

// function reads the items after a function header and reports whether it
// used it.
func (p *blockPass) function(it *item.Item) bool {
	f := p.fn
	if f == nil {
		return false
	}
	l := f.it.Loc
	unsupported := func(why string) {
		f.it.Kind = item.Unsupported
		f.it.Diags.Addf("PAR-W-UNSUPPORTED", &l, "function %s: %s; expressions that use it are kept as written", f.it.Name, why)
		p.fn = nil
	}
	if !f.opened {
		if it == nil || it.Kind != item.BlockOpen {
			unsupported("definition without a body")
			return false
		}
		f.opened, f.depth = true, 1
		return true
	}
	if it == nil {
		unsupported("block '{' without '}'")
		return false
	}
	switch it.Kind {
	case item.BlockOpen:
		f.depth++
		f.other = true
	case item.BlockClose:
		if f.depth--; f.depth > 0 {
			return true
		}
		if f.other || f.body == nil || f.it.Name == "" {
			unsupported("only a body of one return statement is supported")
			return true
		}
		def, err := spice.MakeFunc(f.it.Name, f.it.Names, f.body.Text, units.Spectre)
		if err != nil {
			unsupported("invalid expression (" + err.Error() + ")")
			return true
		}
		def.Loc, def.Func.Case = l, true
		f.it.Kind, f.it.Func, f.it.Names = item.Func, def, nil
		p.fn = nil
	case item.SpectreReturn:
		f.other = f.other || f.body != nil
		f.body = it
	default:
		f.other = true
	}
	return true
}
