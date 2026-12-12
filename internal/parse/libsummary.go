package parse

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/florian-devin/nvn/internal/ir"
)

// SectionCounts are the counts nvn parse --sections prints for a section
// (specs/cli/nvn-command.md#inspect-mode-nvn-parse).
type SectionCounts struct {
	// Params counts the distinct global parameter names.
	Params int `json:"params"`
	// Models counts the top-level models, bins included; Bins the models
	// named like a bin (nch.1) and Families their distinct families.
	Models   int `json:"models"`
	Bins     int `json:"bins"`
	Families int `json:"families"`
	// Subckts counts the top-level subcircuit definitions.
	Subckts int `json:"subckts"`
	// Encrypted counts the encrypted blocks and AHDL the Verilog-A
	// includes reached.
	Encrypted int `json:"encrypted"`
	AHDL      int `json:"ahdl"`
}

// Counts counts what reading the section defines.
func (s *Section) Counts() SectionCounts {
	nl := s.Netlist
	var c SectionCounts
	params := map[string]bool{}
	for _, p := range nl.Params {
		params[ir.Key(p.Name)] = true
	}
	c.Params = len(params)
	fams := map[string]bool{}
	for _, m := range nl.Models {
		c.Models++
		if m.BinOf != "" {
			c.Bins++
			fams[ir.KeyIn(m.BinOf, m.Spectre)] = true
		}
	}
	c.Families = len(fams)
	c.Subckts = len(nl.Subckts)
	for _, d := range nl.Diags {
		if d.Code == "INC-W-ENCRYPTED" {
			c.Encrypted++
		}
	}
	c.Encrypted += nl.DiagOverflow["INC-W-ENCRYPTED"]
	for _, inc := range nl.Includes {
		if inc.Status == ir.IncAHDL {
			c.AHDL++
		}
	}
	return c
}

// SectionSummary describes one section for nvn parse --sections --json
// and the library golden tests.
type SectionSummary struct {
	Name     string `json:"name"`
	Implicit bool   `json:"implicit,omitempty"`
	// Defined is path:line of the section statement.
	Defined string        `json:"defined,omitempty"`
	Files   []string      `json:"files"`
	Counts  SectionCounts `json:"counts"`
	// Params lists name = value of each parameter (its last definition),
	// Models name type, Subckts the cell names; all sorted.
	Params      []string        `json:"params"`
	Models      []string        `json:"models"`
	Subckts     []string        `json:"subckts"`
	Diagnostics []ir.Diagnostic `json:"diagnostics"`
	Overflow    map[string]int  `json:"diagnostic_overflow,omitempty"`
}

// LibrarySummary describes a side read in library mode.
type LibrarySummary struct {
	Side        ir.Side          `json:"side"`
	Library     bool             `json:"library"`
	Reason      string           `json:"reason"`
	Files       []string         `json:"files"`
	Sections    []SectionSummary `json:"sections"`
	Diagnostics []ir.Diagnostic  `json:"diagnostics"`
	Overflow    map[string]int   `json:"diagnostic_overflow,omitempty"`
}

// Summary summarises the library.
func (lib *Library) Summary() LibrarySummary {
	det := lib.Detect()
	out := LibrarySummary{Side: lib.Side, Library: det.Library, Reason: det.Reason, Files: []string{},
		Sections: []SectionSummary{}, Diagnostics: lib.Diags, Overflow: lib.DiagOverflow}
	for _, f := range lib.Files {
		out.Files = append(out.Files, f.Path)
	}
	for _, s := range lib.Sections {
		nl := s.Netlist
		ss := SectionSummary{Name: s.Name, Implicit: s.Implicit, Files: []string{}, Counts: s.Counts(),
			Params: []string{}, Models: []string{}, Subckts: []string{}, Diagnostics: nl.Diags, Overflow: nl.DiagOverflow}
		if s.Loc != nil {
			ss.Defined = fmt.Sprintf("%s:%d", nl.FilePath(s.Loc.File), s.Loc.Line)
		}
		for _, id := range s.Files {
			ss.Files = append(ss.Files, nl.FilePath(id))
		}
		last := map[string]ir.ParamDef{}
		for _, p := range nl.Params {
			last[ir.Key(p.Name)] = p
		}
		for _, p := range last {
			ss.Params = append(ss.Params, p.Name+" = "+p.Default.Raw)
		}
		for _, m := range nl.Models {
			ss.Models = append(ss.Models, m.Name+" "+m.Type)
		}
		for _, c := range nl.Subckts {
			ss.Subckts = append(ss.Subckts, c.Name)
		}
		sort.Strings(ss.Params)
		sort.Strings(ss.Models)
		sort.Strings(ss.Subckts)
		out.Sections = append(out.Sections, ss)
	}
	return out
}

// WriteJSON writes the summary as indented JSON.
func (s LibrarySummary) WriteJSON(w io.Writer) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(s)
}
