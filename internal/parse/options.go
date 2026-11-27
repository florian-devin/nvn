// Package parse loads the netlist of one side: it reads entry and included
// files in parallel chunks, parses them with the dialect parsers, and
// assembles the results in file and chunk order (specs/parsing/).
package parse

import (
	"os"
	"path"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/include"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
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
	// BlackboxCells are glob patterns of subcircuits kept as black boxes.
	BlackboxCells []string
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
	if o.Expander.LookupEnv == nil {
		o.Expander = d.Expander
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
