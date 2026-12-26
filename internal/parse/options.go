// Package parse loads the netlist of one side: it reads entry and included
// files in parallel chunks, parses them with the dialect parsers, and
// assembles the results in file and chunk order (specs/parsing/).
package parse

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync/atomic"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse/para"
	"github.com/florian-devin/nvn/internal/source"
)

// Define is a command-line parameter override (-D NAME=VALUE).
type Define struct {
	Name  string
	Value string
}

// Options are the netlist reading options of one side
// (specs/config/presets-and-config.md#netlist-reading-options).
type Options struct {
	Side    ir.Side
	Entries []string
	// Prelude are files read before the entry files, as if their text were
	// written at the start of the netlist (the Load screen's Parameters,
	// specs/input/sources.md#parameters). They are not entry files.
	Prelude []string
	// Dialect forces the dialect of the entry files; "" detects it.
	Dialect ir.Dialect
	// IncludePaths are the user search directories, in order.
	IncludePaths []string
	Defines      []Define
	// TitleLine is "auto" (default), "always" or "never".
	TitleLine string
	// IncludeOnce reads a file and section once (default true).
	IncludeOnce bool
	// MaxIncludeDepth limits nesting (default 64).
	MaxIncludeDepth int
	// ModelLibraries is how model libraries are read (default
	// declarations).
	ModelLibraries ir.ReadMode
	// ModelLibraryGlobs select model library files by path.
	ModelLibraryGlobs []string
	// DuplicateSubckt is "last" (default), "first" or "error".
	DuplicateSubckt string
	// BlackboxCells are glob patterns of subcircuits kept as black
	// boxes, by name or, for a nested definition, by path (outer.inner).
	BlackboxCells []string
	// PinSwap declares permutable pins of black-box cells, as
	// "CELL:ROLE/ROLE" items (classify.ParsePinSwapItem).
	PinSwap []string
	// NMOSCells, PMOSCells and NotMOSCells are glob patterns of cell and
	// model names the user declares as NMOS, as PMOS, or as not a MOS.
	// They come before DeviceTypeRules (see TypeRules).
	NMOSCells, PMOSCells, NotMOSCells []string
	// DeviceTypeRules default to classify.DefaultRules.
	DeviceTypeRules []classify.Rule
	// CDLBangIsGlobal makes names ending in '!' global in CDL files.
	CDLBangIsGlobal bool
	// Scale is the geometry scale used when the netlist has none (0 =
	// none), REQ-PAR-024.
	Scale float64
	// ChunkSize is the nominal chunk size (default source.DefaultChunkSize;
	// tests lower it to stress chunk boundaries).
	ChunkSize int64
	// Pool runs the parallel work; nil means one worker.
	Pool *parallel.Pool
	// Cwd is the working directory for include resolution.
	Cwd      string
	Expander include.Expander

	// ParasiticResistors is "fold" (default) or "keep" (REQ-CMP-030).
	ParasiticResistors string
	// MinCap drops parasitic capacitors below this value (farads).
	MinCap float64
	// TopContributors is the number of largest capacitors kept per net
	// pair (default 16).
	TopContributors int
	// CapProbe and CapCollect are the two passes of a capacitance
	// re-scan (para.Rules.Probe, para.Rules.Collect).
	CapProbe   map[string]map[string]bool
	CapCollect map[string]bool
	// NetsOnly does not read the values of the parasitic elements
	// (para.Rules.NetsOnly).
	NetsOnly bool
	// SubnodePattern is the sub-node regular expression; "" is the
	// default (para.DefaultSubnodePattern).
	SubnodePattern string
	// ParasiticNamePatterns are the parasitic element name patterns; nil
	// is the default (para.DefaultNamePatterns).
	ParasiticNamePatterns []string
	// Recursive scans folder entry paths recursively (REQ-IN-004).
	Recursive bool
	// MemoryLimit is the memory limit of the job in bytes (0 = unknown),
	// for the memory pre-check (REQ-GEN-035).
	MemoryLimit int64
	// MemoryLimitSource says where the limit comes from.
	MemoryLimitSource string

	// Ctx cancels loading: chunks are no longer parsed once it is done,
	// and the caller discards the result. nil never cancels.
	Ctx context.Context
	// Progress, when set, counts the files and bytes read (REQ-GEN-025).
	Progress *Progress
	// Seen, when set, is told each file, folder and include path looked up
	// and what was found there (nil: nothing), before it is read: the same
	// options read the same netlist as long as none of them changes. It may
	// be called concurrently.
	Seen func(path string, st fs.FileInfo)

	rules para.Rules
}

// Progress counts what loading has done so far; it is safe for concurrent
// use.
type Progress struct {
	// Files is the number of files opened and FilesDone of files parsed.
	Files, FilesDone atomic.Int64
	// Bytes is the total size of the files opened and BytesDone the bytes
	// parsed.
	Bytes, BytesDone atomic.Int64
	// Reparsed is the number of chunks parsed a second time because their
	// start context was not the assumed one.
	Reparsed atomic.Int64
}

// Cancelled reports whether loading was cancelled.
func (o *Options) Cancelled() bool { return o.Ctx != nil && o.Ctx.Err() != nil }

// TypeRules returns the device type rules to apply to names: the user's
// exclusions and declarations first, then DeviceTypeRules.
func (o *Options) TypeRules() []classify.Rule {
	base := o.DeviceTypeRules
	if base == nil {
		base = classify.DefaultRules
	}
	u := classify.UserRules(o.NotMOSCells, o.NMOSCells, o.PMOSCells)
	if len(u) == 0 {
		return base
	}
	return append(u, base...)
}

// Validate checks the options that can be invalid: the regular
// expressions and the parasitic mode.
func (o *Options) Validate() error {
	if _, err := para.SubnodeMatcher(o.SubnodePattern); err != nil {
		return fmt.Errorf("subnode_pattern: %v", err)
	}
	if _, err := para.NameMatcher(o.ParasiticNamePatterns); err != nil {
		return fmt.Errorf("parasitic_name_patterns: %v", err)
	}
	// A fixed order, so that the same options always give the same error.
	for _, l := range []struct {
		key   string
		globs []string
	}{{"nmos_cells", o.NMOSCells}, {"pmos_cells", o.PMOSCells}, {"not_mos_cells", o.NotMOSCells}} {
		for _, g := range l.globs {
			if !classify.ValidGlob(g) {
				return fmt.Errorf("%s: invalid pattern %q", l.key, g)
			}
		}
	}
	if _, err := classify.ParsePinSwap(o.PinSwap); err != nil {
		return fmt.Errorf("pin_swap: %v", err)
	}
	switch o.ParasiticResistors {
	case "", "fold", "keep":
	default:
		return fmt.Errorf("parasitic_resistors: expected fold or keep, not %q", o.ParasiticResistors)
	}
	return nil
}

// DefaultOptions returns the defaults of the spec.
func DefaultOptions() Options {
	cwd, _ := os.Getwd()
	return Options{
		TitleLine:       "auto",
		IncludeOnce:     true,
		MaxIncludeDepth: 64,
		ModelLibraries:  ir.ReadDeclarations,
		DuplicateSubckt: "last",
		DeviceTypeRules: classify.DefaultRules,
		CDLBangIsGlobal: true,
		ChunkSize:       source.DefaultChunkSize,
		Cwd:             cwd,
		Expander:        include.SystemExpander(),

		ParasiticResistors: "fold",
		TopContributors:    para.DefaultTop,
	}
}

func (o *Options) fill() {
	d := DefaultOptions()
	if o.TitleLine == "" {
		o.TitleLine = d.TitleLine
	}
	if o.MaxIncludeDepth <= 0 {
		o.MaxIncludeDepth = d.MaxIncludeDepth
	}
	if o.ModelLibraries == "" {
		o.ModelLibraries = d.ModelLibraries
	}
	if o.DuplicateSubckt == "" {
		o.DuplicateSubckt = d.DuplicateSubckt
	}
	if o.DeviceTypeRules == nil {
		o.DeviceTypeRules = d.DeviceTypeRules
	}
	if o.ChunkSize <= 0 {
		o.ChunkSize = d.ChunkSize
	}
	if o.Pool == nil {
		o.Pool = parallel.New(1)
	}
	if o.Progress == nil {
		o.Progress = &Progress{}
	}
	if o.Expander.LookupEnv == nil {
		o.Expander = d.Expander
	}
	if o.ParasiticResistors == "" {
		o.ParasiticResistors = d.ParasiticResistors
	}
	if o.TopContributors <= 0 {
		o.TopContributors = d.TopContributors
	}
	o.rules = para.DefaultRules()
	o.rules.Fold = o.ParasiticResistors != "keep"
	o.rules.MinCap = o.MinCap
	o.rules.Top = o.TopContributors
	o.rules.NetsOnly = o.NetsOnly
	o.rules.Probe, o.rules.Collect = o.CapProbe, o.CapCollect
	if m, err := para.SubnodeMatcher(o.SubnodePattern); err == nil {
		o.rules.Subnode = m
		o.rules.Magic = o.SubnodePattern == "" || o.SubnodePattern == para.DefaultSubnodePattern
	}
	if m, err := para.NameMatcher(o.ParasiticNamePatterns); err == nil {
		o.rules.Name = m
	}
}

// matchGlobs reports whether p matches one of the globs. "**" matches any
// number of path elements.
func matchGlobs(globs []string, p string) bool {
	for _, g := range globs {
		if globMatch(g, p) {
			return true
		}
	}
	return false
}

func globMatch(g, p string) bool {
	if !strings.Contains(g, "**") {
		ok, _ := path.Match(g, p)
		return ok
	}
	prefix, rest, _ := strings.Cut(g, "**")
	if !strings.HasPrefix(p, prefix) {
		return false
	}
	tail := strings.TrimPrefix(rest, "/")
	p = p[len(prefix):]
	if tail == "" {
		return true
	}
	for {
		if globMatch(tail, p) {
			return true
		}
		i := strings.IndexByte(p, '/')
		if i < 0 {
			return false
		}
		p = p[i+1:]
	}
}
