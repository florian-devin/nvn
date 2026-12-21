package compare

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/units"
)

// Options are the comparison options
// (specs/config/presets-and-config.md#comparison-options).
type Options struct {
	Preset string `json:"preset"`

	IgnoreInstanceNames bool   `json:"ignore_instance_names"`
	NetNames            string `json:"net_names"`
	Hierarchy           string `json:"hierarchy"`
	// AllCells is set by Run when a side has no top cell: every
	// subcircuit is compared with the one of the same name (REQ-CMP-022).
	// It is not an option of the configuration.
	AllCells   bool              `json:"all_cells,omitempty"`
	MatchModel bool              `json:"match_model"`
	NetMap     map[string]string `json:"net_map"`
	ModelMap   map[string]string `json:"model_map"`
	CellMap    map[string]string `json:"cell_map"`
	// DeviceMap are the manual device pairs (A path, B path), anchors of
	// matching (specs/comparison/matching.md#manual-device-pairs).
	DeviceMap             [][2]string `json:"device_map,omitempty"`
	PartialMatchThreshold float64     `json:"partial_match_threshold"`

	NameCase           string                        `json:"name_case"`
	PathSeparators     []string                      `json:"path_separators"`
	NormalizeBusbits   bool                          `json:"normalize_busbits"`
	StripBang          bool                          `json:"strip_bang"`
	MergeGroundAliases bool                          `json:"merge_ground_aliases"`
	GroundAliases      []string                      `json:"ground_aliases"`
	Shorts             [][2]string                   `json:"shorts"`
	ParamAliases       map[string]map[string]string  `json:"param_aliases"`
	ParamDefaults      map[string]map[string]float64 `json:"param_defaults"`
	MOSWidthConvention string                        `json:"mos_width_convention"`
	PerFingerModels    []string                      `json:"per_finger_models,omitempty"`
	ApplyScale         bool                          `json:"apply_scale"`

	ParasiticResistors string  `json:"parasitic_resistors"`
	MinCap             float64 `json:"min_cap"`
	DropShortedDevices bool    `json:"drop_shorted_devices"`
	MergeCaps          bool    `json:"merge_caps"`
	MergeSeriesR       bool    `json:"merge_series_r"`
	MergeParallelR     bool    `json:"merge_parallel_r"`
	MergeParallelMOS   bool    `json:"merge_parallel_mos"`
	MergeSeriesMOS     bool    `json:"merge_series_mos"`
	ExcludeSources     bool    `json:"exclude_sources"`

	Tolerance            float64            `json:"tolerance"`
	TolerancePerParam    map[string]float64 `json:"tolerance_per_param"`
	AbsTolerancePerParam map[string]float64 `json:"abs_tolerance_per_param"`
	IgnoreParams         []string           `json:"ignore_params"`
	CompareParams        []string           `json:"compare_params"`
	IgnoreParamsFor      []diff.ModelIgnore `json:"ignore_params_for"`

	// CapTolerance < 0 means "same as tolerance".
	CapTolerance    float64  `json:"cap_tolerance"`
	CapAbsTolerance float64  `json:"cap_abs_tolerance"`
	CapGroundNames  []string `json:"cap_ground_names"`
	// ResTolerance < 0 means "same as tolerance"
	// (specs/comparison/resistance.md#comparison).
	ResTolerance    float64 `json:"res_tolerance"`
	ResAbsTolerance float64 `json:"res_abs_tolerance"`
	TopContributors int     `json:"top_contributors"`

	// Exclude are the scope filter queries (stage 4,
	// specs/filtering/overview.md#scope-filters).
	Exclude []string `json:"exclude"`

	// Library comparison (specs/comparison/model-libraries.md).
	CompareMode          string                  `json:"compare_mode"`
	Sections             []string                `json:"sections"`
	SectionMap           map[string]string       `json:"section_map"`
	BinRangeParams       []string                `json:"bin_range_params"`
	CompareSectionParams bool                    `json:"compare_section_params"`
	ModelParamDefaults   []library.ModelDefaults `json:"model_param_defaults"`
	// ModelCards compares the model cards of paired devices in netlist
	// mode (REQ-CMP-090): ignore, flag or mismatch.
	ModelCards string `json:"model_cards"`

	// Simulator options and global parameters
	// (specs/comparison/options-and-parameters.md, netlist mode).
	CompareSettings      bool              `json:"compare_settings"`
	CompareLibraryParams bool              `json:"compare_library_params"`
	OptionMap            map[string]string `json:"option_map"`
	IgnoreOptions        []string          `json:"ignore_options"`
	IgnoreGlobalParams   []string          `json:"ignore_global_params"`
}

// DefaultPreset is the preset applied when none is chosen
// (default_preset).
const DefaultPreset = "Schematic vs post-layout"

// Presets lists the built-in presets in display order.
var Presets = []string{"Schematic vs post-layout", "Schematic vs schematic", "Post-layout vs post-layout", "Cross-simulator"}

// Defaults returns the built-in defaults, without a preset.
func Defaults() Options {
	return Options{
		IgnoreInstanceNames:   false,
		NetNames:              "exact",
		Hierarchy:             "flatten",
		MatchModel:            true,
		NetMap:                map[string]string{},
		ModelMap:              map[string]string{},
		CellMap:               map[string]string{},
		DeviceMap:             [][2]string{},
		PartialMatchThreshold: 0.5,
		NameCase:              "auto",
		PathSeparators:        []string{".", "/"},
		NormalizeBusbits:      true,
		StripBang:             true,
		MergeGroundAliases:    true,
		GroundAliases:         []string{"0", "gnd", "gnd!"},
		Shorts:                [][2]string{},
		ParamAliases:          map[string]map[string]string{},
		ParamDefaults:         map[string]map[string]float64{"any": {"m": 1}, "mos": {"m": 1, "nf": 1}},
		MOSWidthConvention:    "total",
		ApplyScale:            true,
		ParasiticResistors:    "fold",
		DropShortedDevices:    true,
		MergeCaps:             true,
		MergeParallelMOS:      true,
		ExcludeSources:        true,
		Tolerance:             0.005,
		TolerancePerParam:     map[string]float64{},
		AbsTolerancePerParam:  map[string]float64{},
		IgnoreParams:          []string{},
		CompareParams:         []string{},
		IgnoreParamsFor:       []diff.ModelIgnore{},
		CapTolerance:          -1,
		CapAbsTolerance:       0.01e-15,
		CapGroundNames:        []string{"0", "gnd", "gnd!", "vss", "vss!"},
		ResTolerance:          -1,
		ResAbsTolerance:       1,
		TopContributors:       16,
		Exclude:               []string{},
		CompareMode:           "auto",
		Sections:              []string{},
		SectionMap:            map[string]string{},
		BinRangeParams:        append([]string{}, library.DefaultBinRangeParams...),
		CompareSectionParams:  true,
		ModelParamDefaults:    []library.ModelDefaults{},
		ModelCards:            "flag",
		CompareSettings:       true,
		OptionMap:             map[string]string{},
		IgnoreOptions:         []string{},
		IgnoreGlobalParams:    []string{},
	}
}

var layoutIgnores = []string{"ad", "as", "pd", "ps", "nrd", "nrs", "sa", "sb", "sd"}

// layoutIgnoredOptions are the output and include options that differ
// between a test bench and an extraction (preset Schematic vs
// post-layout).
var layoutIgnoredOptions = []string{"post", "probe", "list", "node", "ingold", "numdgt", "measform", "search"}

// ApplyPreset applies a built-in preset (names compare without case).
func (o *Options) ApplyPreset(name string) error {
	switch strings.ToLower(name) {
	case "schematic vs post-layout":
		o.Preset = Presets[0]
		o.NetNames, o.IgnoreInstanceNames = "exact", false
		o.MergeCaps, o.MergeParallelMOS = true, true
		o.MinCap, o.Tolerance, o.CapTolerance = 0.01e-15, 0.005, 0.005
		o.IgnoreParams = append([]string{}, layoutIgnores...)
		o.IgnoreOptions = append([]string{}, layoutIgnoredOptions...)
	case "schematic vs schematic":
		o.Preset = Presets[1]
		o.NetNames, o.IgnoreInstanceNames = "exact", false
		o.MergeCaps, o.MergeParallelMOS = false, false
		o.MinCap, o.Tolerance, o.CapTolerance = 0, 0, -1
		o.IgnoreParams = []string{}
		o.IgnoreOptions = []string{}
	case "post-layout vs post-layout":
		o.Preset = Presets[2]
		o.NetNames, o.IgnoreInstanceNames = "exact", false
		o.MergeCaps, o.MergeParallelMOS = true, true
		o.MinCap, o.Tolerance, o.CapTolerance = 0.01e-15, 0.01, 0.02
		o.IgnoreParams = append([]string{}, layoutIgnores...)
		o.IgnoreOptions = []string{}
	case "cross-simulator":
		o.Preset = Presets[3]
		o.NetNames, o.IgnoreInstanceNames = "exact", false
		o.MergeCaps, o.MergeParallelMOS = false, false
		o.MinCap, o.Tolerance, o.CapTolerance = 0, 0.0001, -1
		o.IgnoreParams = []string{}
		o.IgnoreOptions = []string{}
	default:
		return fmt.Errorf("unknown preset %q (built-in presets: %s)", name, strings.Join(Presets, ", "))
	}
	o.ParasiticResistors = "fold"
	return nil
}

// EffectiveCapTolerance is cap_tolerance, or tolerance when unset.
func (o *Options) EffectiveCapTolerance() float64 {
	if o.CapTolerance < 0 {
		return o.Tolerance
	}
	return o.CapTolerance
}

// EffectiveResTolerance is res_tolerance, or tolerance when unset.
func (o *Options) EffectiveResTolerance() float64 {
	if o.ResTolerance < 0 {
		return o.Tolerance
	}
	return o.ResTolerance
}

// Keys lists the option keys accepted by Set.
func Keys() []string {
	ks := make([]string, 0, len(setters))
	for k := range setters {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func parseBool(v string) (bool, error) {
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("expected true or false")
	}
	return b, nil
}

// parsePercent reads "0.5%" or a fraction ("0.005").
func parsePercent(v string) (float64, error) {
	s := strings.TrimSpace(v)
	pct := strings.HasSuffix(s, "%")
	s = strings.TrimSuffix(s, "%")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("expected a percentage such as 0.5%%")
	}
	if pct {
		f /= 100
	}
	return f, nil
}

// SameTolerance is the text value of cap_tolerance and res_tolerance
// that makes them follow tolerance.
const SameTolerance = "same"

// parseOwnTolerance reads a percentage, or "same" (follow tolerance).
func parseOwnTolerance(v string) (float64, error) {
	if v == SameTolerance {
		return -1, nil
	}
	f, err := parsePercent(v)
	if err != nil {
		return 0, fmt.Errorf("expected a percentage such as 0.5%%, or same")
	}
	return f, nil
}

func parseValue(v string) (float64, error) {
	f, ok := units.Parse(strings.TrimSpace(v), units.SPICE)
	if !ok || f < 0 {
		return 0, fmt.Errorf("expected a value such as 0.01f")
	}
	return f, nil
}

func parseList(v string) []string {
	out := []string{}
	for _, x := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// parsePairs reads "a=b,c=d".
func parsePairs(v string) ([][2]string, error) {
	out := [][2]string{}
	for _, x := range parseList(v) {
		k, w, ok := strings.Cut(x, "=")
		if !ok || k == "" || w == "" {
			return nil, fmt.Errorf("expected NAME=NAME pairs separated by commas")
		}
		out = append(out, [2]string{k, w})
	}
	return out, nil
}

func parseMap(v string) (map[string]string, error) {
	ps, err := parsePairs(v)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, p := range ps {
		m[p[0]] = p[1]
	}
	return m, nil
}

var setters = map[string]func(o *Options, v string) error{
	"ignore_instance_names": func(o *Options, v string) (err error) { o.IgnoreInstanceNames, err = parseBool(v); return },
	"net_names": func(o *Options, v string) error {
		if v != "exact" && v != "ports" && v != "auto" {
			return fmt.Errorf("expected exact, ports or auto")
		}
		o.NetNames = v
		return nil
	},
	"hierarchy": func(o *Options, v string) error {
		if v != "flatten" && v != "per_subckt" {
			return fmt.Errorf("expected flatten or per_subckt")
		}
		o.Hierarchy = v
		return nil
	},
	"match_model": func(o *Options, v string) (err error) { o.MatchModel, err = parseBool(v); return },
	"net_map":     func(o *Options, v string) (err error) { o.NetMap, err = parseMap(v); return },
	"model_map":   func(o *Options, v string) (err error) { o.ModelMap, err = parseMap(v); return },
	"cell_map":    func(o *Options, v string) (err error) { o.CellMap, err = parseMap(v); return },
	"device_map":  func(o *Options, v string) (err error) { o.DeviceMap, err = parsePairs(v); return },
	"partial_match_threshold": func(o *Options, v string) error {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f > 1 {
			return fmt.Errorf("expected a number between 0 and 1")
		}
		o.PartialMatchThreshold = f
		return nil
	},
	"name_case": func(o *Options, v string) error {
		if v != "auto" && v != "sensitive" && v != "insensitive" {
			return fmt.Errorf("expected auto, sensitive or insensitive")
		}
		o.NameCase = v
		return nil
	},
	"path_separators":      func(o *Options, v string) error { o.PathSeparators = parseList(v); return nil },
	"normalize_busbits":    func(o *Options, v string) (err error) { o.NormalizeBusbits, err = parseBool(v); return },
	"strip_bang":           func(o *Options, v string) (err error) { o.StripBang, err = parseBool(v); return },
	"merge_ground_aliases": func(o *Options, v string) (err error) { o.MergeGroundAliases, err = parseBool(v); return },
	"ground_aliases":       func(o *Options, v string) error { o.GroundAliases = parseList(v); return nil },
	"shorts":               func(o *Options, v string) (err error) { o.Shorts, err = parsePairs(v); return },
	"param_aliases": func(o *Options, v string) error {
		ps, err := parsePairs(v)
		if err != nil {
			return fmt.Errorf("expected KIND.ALIAS=CANONICAL pairs")
		}
		o.ParamAliases = map[string]map[string]string{}
		for _, p := range ps {
			k, alias, ok := strings.Cut(p[0], ".")
			if !ok {
				k, alias = "any", p[0]
			}
			if o.ParamAliases[k] == nil {
				o.ParamAliases[k] = map[string]string{}
			}
			o.ParamAliases[k][strings.ToLower(alias)] = strings.ToLower(p[1])
		}
		return nil
	},
	"param_defaults": func(o *Options, v string) error {
		ps, err := parsePairs(v)
		if err != nil {
			return fmt.Errorf("expected KIND.PARAM=VALUE pairs")
		}
		for _, p := range ps {
			k, name, ok := strings.Cut(p[0], ".")
			if !ok {
				k, name = "any", p[0]
			}
			f, ok := units.Parse(p[1], units.SPICE)
			if !ok {
				return fmt.Errorf("%s: expected a number", p[0])
			}
			if o.ParamDefaults[k] == nil {
				o.ParamDefaults[k] = map[string]float64{}
			}
			o.ParamDefaults[k][strings.ToLower(name)] = f
		}
		return nil
	},
	"mos_width_convention": func(o *Options, v string) error {
		if v != "total" && v != "per_finger" {
			return fmt.Errorf("expected total or per_finger")
		}
		o.MOSWidthConvention = v
		return nil
	},
	"per_finger_models": func(o *Options, v string) error { o.PerFingerModels = parseList(v); return nil },
	"apply_scale":       func(o *Options, v string) (err error) { o.ApplyScale, err = parseBool(v); return },
	"parasitic_resistors": func(o *Options, v string) error {
		if v != "fold" && v != "keep" {
			return fmt.Errorf("expected fold or keep")
		}
		o.ParasiticResistors = v
		return nil
	},
	"min_cap":              func(o *Options, v string) (err error) { o.MinCap, err = parseValue(v); return },
	"drop_shorted_devices": func(o *Options, v string) (err error) { o.DropShortedDevices, err = parseBool(v); return },
	"merge_caps":           func(o *Options, v string) (err error) { o.MergeCaps, err = parseBool(v); return },
	"merge_series_r":       func(o *Options, v string) (err error) { o.MergeSeriesR, err = parseBool(v); return },
	"merge_parallel_r":     func(o *Options, v string) (err error) { o.MergeParallelR, err = parseBool(v); return },
	"merge_parallel_mos":   func(o *Options, v string) (err error) { o.MergeParallelMOS, err = parseBool(v); return },
	"merge_series_mos":     func(o *Options, v string) (err error) { o.MergeSeriesMOS, err = parseBool(v); return },
	"exclude_sources":      func(o *Options, v string) (err error) { o.ExcludeSources, err = parseBool(v); return },
	"tolerance":            func(o *Options, v string) (err error) { o.Tolerance, err = parsePercent(v); return },
	"tolerance_per_param": func(o *Options, v string) error {
		ps, err := parsePairs(v)
		if err != nil {
			return err
		}
		o.TolerancePerParam = map[string]float64{}
		for _, p := range ps {
			f, err := parsePercent(p[1])
			if err != nil {
				return err
			}
			o.TolerancePerParam[strings.ToLower(p[0])] = f
		}
		return nil
	},
	"abs_tolerance_per_param": func(o *Options, v string) error {
		ps, err := parsePairs(v)
		if err != nil {
			return err
		}
		o.AbsTolerancePerParam = map[string]float64{}
		for _, p := range ps {
			f, err := parseValue(p[1])
			if err != nil {
				return err
			}
			o.AbsTolerancePerParam[strings.ToLower(p[0])] = f
		}
		return nil
	},
	"ignore_params":  func(o *Options, v string) error { o.IgnoreParams = parseList(v); return nil },
	"compare_params": func(o *Options, v string) error { o.CompareParams = parseList(v); return nil },
	"ignore_params_for": func(o *Options, v string) error {
		ps, err := parsePairs(v)
		if err != nil {
			return fmt.Errorf("expected MODEL=PARAM|PARAM pairs")
		}
		o.IgnoreParamsFor = []diff.ModelIgnore{}
		for _, p := range ps {
			o.IgnoreParamsFor = append(o.IgnoreParamsFor, diff.ModelIgnore{Model: p[0], Params: strings.Split(p[1], "|")})
		}
		return nil
	},
	"cap_tolerance":     func(o *Options, v string) (err error) { o.CapTolerance, err = parseOwnTolerance(v); return },
	"cap_abs_tolerance": func(o *Options, v string) (err error) { o.CapAbsTolerance, err = parseValue(v); return },
	"cap_ground_names":  func(o *Options, v string) error { o.CapGroundNames = parseList(v); return nil },
	"res_tolerance":     func(o *Options, v string) (err error) { o.ResTolerance, err = parseOwnTolerance(v); return },
	"res_abs_tolerance": func(o *Options, v string) (err error) { o.ResAbsTolerance, err = parseValue(v); return },
	// exclude takes queries separated by ";" (queries contain commas).
	"exclude": func(o *Options, v string) error {
		o.Exclude = []string{}
		for _, q := range strings.Split(v, ";") {
			if q = strings.TrimSpace(q); q != "" {
				o.Exclude = append(o.Exclude, q)
			}
		}
		return CheckScope(o.Exclude, nil)
	},
	"compare_mode": func(o *Options, v string) error {
		if v != "auto" && v != "netlists" && v != "libraries" {
			return fmt.Errorf("expected auto, netlists or libraries")
		}
		o.CompareMode = v
		return nil
	},
	"sections":    func(o *Options, v string) error { o.Sections = parseList(v); return nil },
	"section_map": func(o *Options, v string) (err error) { o.SectionMap, err = parseMap(v); return },
	"bin_range_params": func(o *Options, v string) error {
		l := parseList(v)
		if _, err := library.Dims(l); err != nil {
			return err
		}
		o.BinRangeParams = l
		return nil
	},
	"compare_section_params": func(o *Options, v string) (err error) { o.CompareSectionParams, err = parseBool(v); return },
	// model_param_defaults takes MODEL=NAME:VALUE|NAME:VALUE pairs.
	"model_param_defaults": func(o *Options, v string) error {
		ps, err := parsePairs(v)
		if err != nil {
			return fmt.Errorf("expected MODEL=PARAM:VALUE|PARAM:VALUE pairs")
		}
		o.ModelParamDefaults = []library.ModelDefaults{}
		for _, p := range ps {
			d := library.ModelDefaults{Model: p[0], Params: map[string]float64{}}
			for _, x := range strings.Split(p[1], "|") {
				name, val, ok := strings.Cut(x, ":")
				f, okv := units.Parse(strings.TrimSpace(val), units.SPICE)
				if !ok || strings.TrimSpace(name) == "" || !okv {
					return fmt.Errorf("%s: expected PARAM:VALUE such as vth0:0.4", x)
				}
				d.Params[strings.ToLower(strings.TrimSpace(name))] = f
			}
			o.ModelParamDefaults = append(o.ModelParamDefaults, d)
		}
		return nil
	},
	"model_cards": func(o *Options, v string) error {
		if v != "ignore" && v != "flag" && v != "mismatch" {
			return fmt.Errorf("expected ignore, flag or mismatch")
		}
		o.ModelCards = v
		return nil
	},
	"compare_settings":       func(o *Options, v string) (err error) { o.CompareSettings, err = parseBool(v); return },
	"compare_library_params": func(o *Options, v string) (err error) { o.CompareLibraryParams, err = parseBool(v); return },
	"option_map":             func(o *Options, v string) (err error) { o.OptionMap, err = parseMap(v); return },
	"ignore_options":         func(o *Options, v string) error { o.IgnoreOptions = parseList(v); return nil },
	"ignore_global_params":   func(o *Options, v string) error { o.IgnoreGlobalParams = parseList(v); return nil },
	"top_contributors": func(o *Options, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return fmt.Errorf("expected a positive integer")
		}
		o.TopContributors = n
		return nil
	},
}

// Set sets one option from its text form (--set KEY=VALUE).
func (o *Options) Set(key, value string) error {
	f, ok := setters[key]
	if !ok {
		return fmt.Errorf("unknown comparison option %q", key)
	}
	if err := f(o, strings.TrimSpace(value)); err != nil {
		return fmt.Errorf("%s: %v", key, err)
	}
	return nil
}
