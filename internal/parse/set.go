package parse

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/units"
)

// SetKeys lists the netlist reading options accepted by Set
// (specs/config/presets-and-config.md#netlist-reading-options), plus
// "top", which is not a reading option but is accepted in the same
// places.
func SetKeys() []string {
	ks := []string{"top"}
	for k := range setters {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func splitList(v string) []string {
	out := []string{}
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

var setters = map[string]func(o *Options, v string) error{
	"dialect": func(o *Options, v string) error {
		if v == "" || v == "auto" {
			o.Dialect = ""
			return nil
		}
		d, ok := ir.ParseDialect(v)
		if !ok {
			return fmt.Errorf("expected auto, spice, hspice, eldo, cdl, spectre or dspf")
		}
		o.Dialect = d
		return nil
	},
	// include_paths and defines add to what is already set: the layers
	// of the configuration each contribute their directories.
	"include_paths": func(o *Options, v string) error {
		o.IncludePaths = append(o.IncludePaths, splitList(v)...)
		return nil
	},
	"defines": func(o *Options, v string) error {
		for _, d := range splitList(v) {
			n, val, ok := strings.Cut(d, "=")
			if !ok || strings.TrimSpace(n) == "" {
				return fmt.Errorf("expected NAME=VALUE pairs separated by commas")
			}
			o.Defines = append(o.Defines, Define{Name: strings.TrimSpace(n), Value: strings.TrimSpace(val)})
		}
		return nil
	},
	"recursive": func(o *Options, v string) (err error) { o.Recursive, err = parseBool(v); return },
	"title_line": func(o *Options, v string) error {
		if v != "auto" && v != "always" && v != "never" {
			return fmt.Errorf("expected auto, always or never")
		}
		o.TitleLine = v
		return nil
	},
	"include_once":       func(o *Options, v string) (err error) { o.IncludeOnce, err = parseBool(v); return },
	"cdl_bang_is_global": func(o *Options, v string) (err error) { o.CDLBangIsGlobal, err = parseBool(v); return },
	"max_include_depth": func(o *Options, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return fmt.Errorf("expected a positive integer")
		}
		o.MaxIncludeDepth = n
		return nil
	},
	"model_libraries": func(o *Options, v string) error {
		switch v {
		case "declarations", "full":
			o.ModelLibraries = ir.ReadMode(v)
		case "skip", "skipped":
			o.ModelLibraries = ir.ReadSkipped
		default:
			return fmt.Errorf("expected declarations, full or skip")
		}
		return nil
	},
	"model_library_globs": func(o *Options, v string) error { o.ModelLibraryGlobs = splitList(v); return nil },
	"blackbox_cells":      func(o *Options, v string) error { o.BlackboxCells = splitList(v); return nil },
	"nmos_cells":          func(o *Options, v string) error { return o.SetList("nmos_cells", splitList(v)) },
	"pmos_cells":          func(o *Options, v string) error { return o.SetList("pmos_cells", splitList(v)) },
	"not_mos_cells":       func(o *Options, v string) error { return o.SetList("not_mos_cells", splitList(v)) },
	"pin_swap": func(o *Options, v string) error {
		l := splitList(v)
		if _, err := classify.ParsePinSwap(l); err != nil {
			return err
		}
		o.PinSwap = l
		return nil
	},
	"duplicate_subckt": func(o *Options, v string) error {
		if v != "last" && v != "first" && v != "error" {
			return fmt.Errorf("expected last, first or error")
		}
		o.DuplicateSubckt = v
		return nil
	},
	"scale": func(o *Options, v string) error {
		n, ok := units.Parse(v, units.SPICE)
		if !ok || n <= 0 {
			return fmt.Errorf("expected a positive number")
		}
		o.Scale = n
		return nil
	},
	"parasitic_resistors": func(o *Options, v string) error {
		if v != "fold" && v != "keep" {
			return fmt.Errorf("expected fold or keep")
		}
		o.ParasiticResistors = v
		return nil
	},
	"min_cap": func(o *Options, v string) error {
		n, ok := units.Parse(v, units.SPICE)
		if !ok || n < 0 {
			return fmt.Errorf("expected a capacitance")
		}
		o.MinCap = n
		return nil
	},
	"top_contributors": func(o *Options, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return fmt.Errorf("expected a positive integer")
		}
		o.TopContributors = n
		return nil
	},
	"subnode_pattern": func(o *Options, v string) error { o.SubnodePattern = v; return nil },
	"parasitic_name_patterns": func(o *Options, v string) error {
		o.ParasiticNamePatterns = splitList(v)
		return nil
	},
}

func parseBool(v string) (bool, error) {
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("expected true or false")
	}
	return b, nil
}

// IsListKey reports whether a netlist option is a list (as a TOML array
// in configuration files).
func IsListKey(key string) bool {
	switch key {
	case "include_paths", "model_library_globs", "blackbox_cells", "pin_swap", "nmos_cells", "pmos_cells", "not_mos_cells", "parasitic_name_patterns":
		return true
	}
	return false
}

// SetList sets a list option from its items, which may contain commas
// (a regular expression such as ^r[0-9]{1,3}$, a glob such as
// {a,b}/*.lib). include_paths adds to the paths already set.
func (o *Options) SetList(key string, items []string) error {
	clean := []string{}
	for _, x := range items {
		if x = strings.TrimSpace(x); x != "" {
			clean = append(clean, x)
		}
	}
	switch key {
	case "include_paths":
		o.IncludePaths = append(o.IncludePaths, clean...)
	case "model_library_globs":
		o.ModelLibraryGlobs = clean
	case "blackbox_cells":
		o.BlackboxCells = clean
	case "nmos_cells", "pmos_cells", "not_mos_cells":
		for _, g := range clean {
			if !classify.ValidGlob(g) {
				return fmt.Errorf("invalid pattern %q", g)
			}
		}
		switch key {
		case "nmos_cells":
			o.NMOSCells = clean
		case "pmos_cells":
			o.PMOSCells = clean
		default:
			o.NotMOSCells = clean
		}
	case "pin_swap":
		if _, err := classify.ParsePinSwap(clean); err != nil {
			return err
		}
		o.PinSwap = clean
	case "parasitic_name_patterns":
		o.ParasiticNamePatterns = clean
	default:
		return fmt.Errorf("not a list option")
	}
	return nil
}

// Set sets one netlist reading option from its text form (the value of
// --set netlist.KEY=VALUE). Lists are comma-separated.
func (o *Options) Set(key, value string) error {
	f, ok := setters[key]
	if !ok {
		return fmt.Errorf("unknown netlist option")
	}
	return f(o, strings.TrimSpace(value))
}
