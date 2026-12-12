package compare

import (
	"fmt"

	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// Comparison modes (compare_mode).
const (
	ModeAuto      = "auto"
	ModeNetlists  = "netlists"
	ModeLibraries = "libraries"
)

// Mode is the outcome of the choice of the comparison mode (REQ-CMP-080).
type Mode struct {
	Libraries bool
	// Reason says why, for LIB-I-MODE.
	Reason string
}

// TopElements says why a pair of netlists read in netlist mode cannot be
// libraries: a side with elements outside subcircuit definitions, or that
// parse.Prescreen rules out, is not a library (REQ-CMP-080); "" when
// library detection must decide, on both sides read in library mode.
func TopElements(a, b *ir.Netlist) string {
	for _, nl := range []*ir.Netlist{a, b} {
		if n := len(nl.Top.Elements); n > 0 {
			return fmt.Sprintf("netlists: %s has %s outside subcircuit definitions", nl.Side, plural(n, "element"))
		}
	}
	for _, nl := range []*ir.Netlist{a, b} {
		if d, ok := parse.Prescreen(nl); ok && !d.Library {
			return fmt.Sprintf("netlists: %s is not a library (%s)", nl.Side, d.Reason)
		}
	}
	return ""
}

// ChooseMode applies library detection to both sides read in library
// mode: libraries when both are libraries.
func ChooseMode(a, b *parse.Library) Mode {
	da, db := a.Detect(), b.Detect()
	if da.Library && db.Library {
		return Mode{true, fmt.Sprintf("libraries: A is a library (%s) and B is a library (%s)", da.Reason, db.Reason)}
	}
	for _, x := range []struct {
		side string
		d    parse.Detection
	}{{"A", da}, {"B", db}} {
		if !x.d.Library {
			return Mode{false, fmt.Sprintf("netlists: %s is not a library (%s)", x.side, x.d.Reason)}
		}
	}
	return Mode{}
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// LibraryCompare is a library comparison: both sides read and paired,
// and the options it is classified with.
type LibraryCompare struct {
	Lib     *library.Compare
	Options Options
	// Diags are the diagnostics of the run itself (LIB-I-MODE).
	Diags ir.Diags
}

// fold says whether names compare without case (name_case; auto: when a
// file of either side is in a SPICE family dialect).
func fold(o Options, libs ...*parse.Library) bool {
	switch o.NameCase {
	case "insensitive":
		return true
	case "sensitive":
		return false
	}
	for _, l := range libs {
		for _, f := range l.Files {
			if f.Dialect.SpiceFamily() {
				return true
			}
		}
	}
	return false
}

// RunLibraries reads the sections of both sides and pairs them and their
// items (specs/comparison/model-libraries.md).
func RunLibraries(a, b *parse.Library, o Options, pool *parallel.Pool) *LibraryCompare {
	if pool == nil {
		pool = parallel.New(1)
	}
	lo := library.Options{Fold: fold(o, a, b), Sections: o.Sections, SectionMap: o.SectionMap, ModelMap: o.ModelMap,
		BinRangeParams: o.BinRangeParams, SectionParams: o.CompareSectionParams, Pool: pool}
	return &LibraryCompare{Lib: library.Run(a, b, lo), Options: o}
}

// libInfo describes the files of a side read in library mode.
func libInfo(l *parse.Library) SideInfo {
	s := SideInfo{Files: []FileInfo{}}
	for _, f := range l.Files {
		s.Files = append(s.Files, FileInfo{Path: f.Path, Dialect: f.Dialect, Size: f.Size, Entry: f.IsEntry(), Mode: f.Mode})
	}
	return s
}

// Classify compares the stored pairs with the classification options and
// builds the result document (REQ-CMP-002 applies: it can run again
// after the options change).
func (lc *LibraryCompare) Classify(version string) *Result {
	o := lc.Options
	r := &Result{Schema: Schema, Version: version, Mode: ModeLibraries, Options: o,
		Inputs: map[string]SideInfo{"a": libInfo(lc.Lib.A), "b": libInfo(lc.Lib.B)}, Diagnostics: []ir.Diagnostic{},
		Devices: []DeviceRow{}, Nets: []NetRow{}, Capacitance: []CapRow{}, Subcircuits: []SubcktRow{}}
	r.Options.CapTolerance = o.EffectiveCapTolerance()
	r.Diagnostics = append(r.Diagnostics, lc.Diags.List...)
	r.Diagnostics = append(r.Diagnostics, lc.Lib.Diags.List...)
	do := o.diffOptions()
	do.Defaults = nil // model cards use model_param_defaults
	r.Library = lc.Lib.Classify(library.Classification{Diff: do, ModelDefaults: o.ModelParamDefaults})
	r.Summary = Summary{Devices: DeviceCounts{ByStatus: map[string]int{}, ByMethod: map[string]int{}},
		Nets: NetCounts{ByMethod: map[string]int{}}, Scope: []ScopeRule{}, Matching: match.Stats{}}
	r.libraryVerdict()
	return r
}

// libraryVerdict sets the topology verdict and the number of differences
// of a library result from its summary: the topology differs when
// --fail-on topology selects a row (one-sided rows, structural and
// coverage changes).
func (r *Result) libraryVerdict() {
	s := r.Library.Summary
	r.Summary.Differences = s.Differences
	r.Summary.Topology = "matches"
	if s.Topology > 0 {
		r.Summary.Topology = "differs"
	}
}
