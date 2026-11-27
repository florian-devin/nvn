// Package item defines the context-free result of parsing a chunk: runs of
// elements and structural directives, in source order. The assembler in
// package parse applies the context (scopes, sections, skipped regions) in
// file and chunk order (specs/parsing/chunked-parsing.md).
package item

import "github.com/florian-devin/nvn/internal/ir"

// Kind is the kind of an item.
type Kind uint8

// Item kinds.
const (
	Run         Kind = iota // consecutive elements (and their diagnostics)
	Subckt                  // .subckt header: Name, Names (ports), Params
	Ends                    // .ends [Name]
	Model                   // .model: Model
	Param                   // .param: Params
	Func                    // .func: Func
	Global                  // .global, *.GLOBAL: Names
	Connect                 // .connect, *.CONNECT: Names (two)
	Include                 // .include, .inc, .lib path [section], .hdl: Path, Section
	LibDef                  // .lib name (section definition): Name
	Endl                    // .endl [Name]
	Option                  // .option: Params
	If                      // .if: Text (condition)
	ElseIf                  // .elseif: Text
	Else                    // .else
	EndIf                   // .endif
	End                     // .end
	Alter                   // .alter
	SkipStart               // .control, .prot/.protect, .data: Name = region
	SkipEnd                 // .endc, .unprot/.unprotect, .enddata: Name = region
	PinInfo                 // *.PININFO: Names "pin:dir"
	Record                  // CDL directive recorded in the options: Name, Text
	Ignored                 // analysis or output statement: Name = keyword
	Unsupported             // recognised but not supported: Name = keyword
	Title                   // title line: Text
)

// Item is one entry of a chunk result.
type Item struct {
	Kind Kind
	Loc  ir.Loc
	// Run
	Elements []ir.Element
	// Directives
	Name    string
	Names   []string
	Params  []ir.ParamDef
	Model   *ir.Model
	Func    *ir.FuncDef
	Path    string
	Section string
	Text    string
	AHDL    bool // .hdl: recorded, not parsed
	// Diags are the diagnostics of the item; they are dropped with it when
	// it falls in a skipped region.
	Diags ir.Diags
}

// Statements is the number of statements an item stands for.
func (it *Item) Statements() int {
	if it.Kind == Run {
		return len(it.Elements)
	}
	return 1
}
