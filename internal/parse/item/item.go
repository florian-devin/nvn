// Package item defines the context-free result of parsing a chunk: runs of
// elements and structural directives, in source order. The assembler in
// package parse applies the context (scopes, sections, skipped regions) in
// file and chunk order (specs/parsing/chunked-parsing.md).
package item

import (
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse/para"
)

// Kind is the kind of an item.
type Kind uint8

// Item kinds.
const (
	Run             Kind = iota // consecutive elements (and their diagnostics)
	Subckt                      // .subckt header: Name, Names (ports), Params
	Ends                        // .ends [Name]
	Model                       // .model: Model
	Param                       // .param: Params
	Func                        // .func: Func
	Global                      // .global, *.GLOBAL: Names
	Connect                     // .connect, *.CONNECT: Names (two)
	Include                     // .include, .inc, .lib path [section], .hdl: Path, Section
	LibDef                      // .lib name (section definition): Name
	Endl                        // .endl [Name]
	Option                      // .option, .temp, Spectre options: Options
	If                          // .if: Text (condition)
	ElseIf                      // .elseif: Text
	Else                        // .else
	EndIf                       // .endif
	End                         // .end
	Alter                       // .alter
	SkipStart                   // .control, .prot/.protect, .data: Name = region
	SkipEnd                     // .endc, .unprot/.unprotect, .enddata: Name = region
	PinInfo                     // *.PININFO: Names "pin:dir"
	Record                      // CDL directive recorded in the options: Name, Text
	Ignored                     // analysis or output statement: Name = keyword
	Unsupported                 // recognised but not supported: Name = keyword
	Title                       // title line: Text
	BlockOpen                   // Spectre '{': blocks are skipped as a whole
	BlockClose                  // Spectre '}'
	DSPFHeader                  // DSPF header record: Name (keyword), Text (value)
	DSPFNet                     // *|NET: Name, Text (total capacitance)
	DSPFNode                    // consecutive *|P, *|I (SPEF *P, *I): Names [node, kind, inst, pin, cell]…, Locs
	DSPFSubNode                 // consecutive *|S: Count, Names (nodes not named net<delim>index)
	InstanceSection             // DSPF instance section starts
	SPEFPort                    // consecutive SPEF *PORTS entries: Names [name, dir]…, Locs

	// Spectre statements that span others. They are context-free marks: the
	// chunks of a file are joined, then turned into If, Else, EndIf
	// and Func items (package parse, spectreBlocks).
	SpectreIf      // if (cond): Text
	SpectreElse    // else
	SpectreStmtEnd // end of the statement that is the whole body of an if or else
	SpectreFunc    // real name(real a, …): Name, Names (arguments)
	SpectreReturn  // return expr: Text
)

// NodeFields is the number of Names of one DSPFNode record.
const NodeFields = 5

// Item is one entry of a chunk result.
type Item struct {
	Kind Kind
	Loc  ir.Loc
	// Run
	Elements []ir.Element
	// Para aggregates the parasitic elements of the run, which are not in
	// Elements (REQ-CMP-033).
	Para *para.Run
	// Directives
	Name   string
	Names  []string
	Params []ir.ParamDef
	// Options are the options of an Option item, flags included
	// (REQ-PAR-060).
	Options []ir.OptionDef
	Model   *ir.Model
	Func    *ir.FuncDef
	Path    string
	Section string
	Text    string
	AHDL    bool // .hdl: recorded, not parsed
	// BareLib marks an Eldo ".lib name" without quotes: a section
	// definition when an .endl closes it, else an included file.
	BareLib bool
	// Dialect is the language in effect at an include statement; it is
	// the starting dialect of the included file unless the file decides
	// otherwise (REQ-PAR-011).
	Dialect ir.Dialect
	// Spectre marks definitions written in Spectre syntax (case-sensitive
	// names); Inline marks a Spectre inline subckt.
	Spectre bool
	Inline  bool
	// Count and Locs belong to DSPF record blocks.
	Count int
	Locs  []ir.Loc
	// Diags are the diagnostics of the item; they are dropped with it when
	// it falls in a skipped region.
	Diags ir.Diags
}

// Statements is the number of statements an item stands for.
func (it *Item) Statements() int {
	if it.Kind == Run {
		n := len(it.Elements)
		if it.Para != nil {
			n += int(it.Para.Resistors + it.Para.Inductors + it.Para.Capacitors)
		}
		return n
	}
	switch it.Kind {
	case DSPFSubNode:
		return it.Count
	case DSPFNode, SPEFPort:
		return len(it.Locs)
	}
	return 1
}

// Rebase points the runs at elems, the final element buffer of a chunk,
// when the buffer grew while the chunk was parsed: runs closed before the
// last growth would otherwise keep the older, smaller buffers alive. Runs
// hold consecutive parts of elems, in order.
func Rebase(items []*Item, elems []ir.Element) {
	off := 0
	for _, it := range items {
		if it.Kind != Run || len(it.Elements) == 0 {
			continue
		}
		n := len(it.Elements)
		it.Elements = elems[off : off+n : off+n]
		off += n
	}
}

// Compact moves the elements of the runs into a right-sized array when
// the chunk's element buffer is much larger than what it holds (most
// statements of an extraction output are parasitic elements, which are
// reduced, not stored): the runs would otherwise keep the whole buffer
// alive. Runs hold consecutive parts of elems, in order.
func Compact(items []*Item, elems []ir.Element) {
	if cap(elems)-len(elems) < 64 || cap(elems) < 2*len(elems) {
		return
	}
	fresh := make([]ir.Element, len(elems))
	copy(fresh, elems)
	off := 0
	for _, it := range items {
		if it.Kind != Run {
			continue
		}
		if len(it.Elements) == 0 {
			it.Elements = nil // an empty slice would keep the buffer alive
			continue
		}
		n := len(it.Elements)
		it.Elements = fresh[off : off+n : off+n]
		off += n
	}
}
