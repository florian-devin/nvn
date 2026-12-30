// Package compare runs the comparison pipeline on two parsed netlists:
// elaboration, normalisation, reduction, matching, parameter diff and
// capacitance (specs/comparison/pipeline.md), and builds the result
// written by `nvn compare --json` (specs/reports/exports.md#json).
package compare

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/library"
	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/compare/reduce"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
)

// Schema is the identifier of the result document.
const Schema = "nvn.result/1"

// Env are the run settings that are not comparison options.
type Env struct {
	Pool       *parallel.Pool
	TopA, TopB string
	// Progress, when set, is called at the start of every stage.
	Progress func(stage string)
	// Parse holds the reading options of each side (for black-box cells
	// and device type rules).
	ParseA, ParseB *parse.Options
	// Cancelled, when set, is polled inside elaboration and matching:
	// once it returns true, Run stops within the current stage and
	// returns a Compare with Cancelled set, which must be discarded
	// (REQ-GEN-025).
	Cancelled func() bool

	// mosNames are the ambiguous names both sides read as transistors
	// (see agreeAmbiguous); set by Run.
	mosNames map[string]ir.DeviceKind
	// namedCells compares definitions named like a device as cells (the
	// macro-model wrappers of a library comparison).
	namedCells bool
}

// agreeAmbiguous makes both sides read an ambiguous name the same way
// (specs/parsing/device-classification.md#ambiguous-names): parsing
// decides each side by its own devices, so a cell-level side and a
// transistor-level side can disagree, and the devices would then never
// pair. When one side reads a name as a transistor and the other as a
// cell, both read it as the transistor, with CMP-W-AMBIGUOUS-NAME.
func agreeAmbiguous(a, b *ir.Netlist, diags *ir.Diags) map[string]ir.DeviceKind {
	var keys []string
	for k := range a.AmbiguousNames {
		if _, ok := b.AmbiguousNames[k]; ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out map[string]ir.DeviceKind
	for _, k := range keys {
		x, y := a.AmbiguousNames[k], b.AmbiguousNames[k]
		if x.MOS == y.MOS || x.Kind != y.Kind {
			continue
		}
		if out == nil {
			out = map[string]ir.DeviceKind{}
		}
		out[k] = x.Kind
		mos, cell := "A", "B"
		if y.MOS {
			mos, cell = "B", "A"
		}
		diags.Addf("CMP-W-AMBIGUOUS-NAME", nil, "%s was read as %s on %s and as a cell on %s (PAR-W-AMBIGUOUS-NAME): it is read as %s on both sides. Set netlist.not_mos_cells to read it as a cell on both",
			x.Name, x.Kind, mos, cell, x.Kind)
	}
	return out
}

// ApplyToParse copies the comparison options that act while parsing
// (parasitic_resistors, min_cap, top_contributors) into reading options.
func (o *Options) ApplyToParse(po *parse.Options) {
	po.ParasiticResistors = o.ParasiticResistors
	po.MinCap = 0 // applied to the flat net pairs (REQ-CMP-035)
	po.TopContributors = o.TopContributors
}

// Side is the state of one side after the per-side stages.
type Side struct {
	Design    *elab.Design
	NetStats  normalize.NetStats
	Reduction reduce.Stats
}

// Compare is a comparison: both sides, the matching, and the options it
// was classified with. Classify can be called again with other
// classification options without re-matching (REQ-CMP-002).
type Compare struct {
	A, B    Side
	Match   *match.Result
	Options Options
	Diags   ir.Diags
	Fatal   bool
	// Scope lists what each exclusion rule removed (REQ-FLT-001).
	Scope []ScopeRule
	// Cells are the cell pairs of the per-subcircuit mode (nil in
	// flatten mode); cellDevs the merged device ranges of each compared
	// pair.
	Cells    []CellPair
	cellDevs [][2][2]int
	cellNets [][2][2]int
	pool     *parallel.Pool
	// Cancelled is set when Env.Cancelled stopped the run.
	Cancelled bool
	// cards are the model cards of each side, when both sides load some
	// (REQ-CMP-090).
	cards [2]*library.Cards
	// deviceMapShown are the device_map entries as written, when
	// Options.DeviceMap holds them without their cell prefixes
	// (per-subcircuit mode).
	deviceMapShown [][2]string
	// manualEntry is the device_map entry (as written) that made the
	// manual pair of each A device.
	manualEntry map[int32][2]string
	// belowMin counts the capacitors of the net pairs that min_cap left
	// out, per side (REQ-CMP-035).
	belowMin [2]int64
	// sides are the simulator options and global parameters of each
	// side (REQ-CMP-100).
	sides [2]sideSettings
}

// rowShard is the number of rows per classification task, fixed so that
// results do not depend on the number of workers (REQ-GEN-038).
const rowShard = 4096

// Run runs stages 1 to 6 (elaboration to matching).
func Run(a, b *ir.Netlist, o Options, env Env) *Compare {
	if env.Pool == nil {
		env.Pool = parallel.New(1)
	}
	progress := func(s string) {
		if env.Progress != nil {
			env.Progress(s)
		}
	}
	var agreed ir.Diags
	env.mosNames = agreeAmbiguous(a, b, &agreed)
	// A side without a top cell: compare every subcircuit with the one of
	// the same name (REQ-CMP-022).
	var noTop [2][]string
	noTop[0] = elab.NoTop(a, elabOptions(o, env, env.TopA, env.ParseA))
	noTop[1] = elab.NoTop(b, elabOptions(o, env, env.TopB, env.ParseB))
	if noTop[0] != nil || noTop[1] != nil {
		o.Hierarchy, o.AllCells = "per_subckt", true
	}
	c := &Compare{Options: o, pool: env.Pool, sides: [2]sideSettings{gatherSettings(a), gatherSettings(b)}}
	c.Diags.Append(&agreed)
	for i, roots := range noTop {
		if roots != nil {
			c.Diags.Addf("CMP-I-ALL-CELLS", nil, "%s has no top cell (%d subcircuits are not instantiated: %s): every subcircuit is compared with the subcircuit of the same name; choose a top cell to compare one cell",
				"AB"[i:i+1], len(roots), clipList(roots, 8))
		}
	}
	if o.Hierarchy == "per_subckt" {
		c.runPerSubckt(a, b, env, progress)
		return c
	}
	progress("elaborate")
	c.A.Design = elab.Elaborate(a, elabOptions(o, env, env.TopA, env.ParseA))
	if c.cancelled(env) {
		return c
	}
	c.B.Design = elab.Elaborate(b, elabOptions(o, env, env.TopB, env.ParseB))
	if c.cancelled(env) {
		return c
	}
	if c.A.Design.Fatal || c.B.Design.Fatal {
		c.Fatal = true
		return c
	}
	fold := o.NameCase == "insensitive" || o.NameCase == "auto" && (c.A.Design.SpiceFamily || c.B.Design.SpiceFamily)
	c.loadCards(a, b, fold, env)
	if !c.stages(fold, env, progress) {
		c.Fatal = true
		return c
	}
	if c.Match.Cancelled {
		c.Cancelled = true
		return c
	}
	c.matchDiags()
	return c
}

// matchDiags reports what matching could not decide.
func (c *Compare) matchDiags() {
	if h := c.Match.Stats.Heuristic; h > 0 {
		c.Diags.Addf("CMP-W-PARTIAL-MATCH", nil, "%d device pairs depend on tie-breaking or partial matching", h)
	}
	if n := len(c.Match.Groups); n > 0 {
		s := "s"
		if n == 1 {
			s = ""
		}
		c.Diags.Addf("CMP-I-INTERCHANGEABLE", nil, "%d group%s of devices or nets that nothing tells apart: the pairs made inside a group are arbitrary", n, s)
	}
}

// clipList joins names, at most n of them.
func clipList(names []string, n int) string {
	if len(names) <= n {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:n], ", ") + fmt.Sprintf(" and %d more", len(names)-n)
}

// cancelled records and reports a cancellation requested by env.
func (c *Compare) cancelled(env Env) bool {
	for _, s := range []*Side{&c.A, &c.B} {
		if s.Design != nil && s.Design.Cancelled {
			c.Cancelled = true
		}
	}
	if !c.Cancelled && env.Cancelled != nil && env.Cancelled() {
		c.Cancelled = true
	}
	return c.Cancelled
}

// ElabOptions are the elaboration options of a side, as a comparison
// uses them (capacitance re-scan).
func ElabOptions(o Options, pool *parallel.Pool, top string, po *parse.Options) elab.Options {
	return elabOptions(o, Env{Pool: pool}, top, po)
}

// pinSwapItems are the pin_swap items of a side: in a comparison, the
// union of both sides' items (A's first), so that the pins of a cell get
// the same classes on both sides and devices still pair up when only one
// side sets the option (REQ-PAR-037). own marks the items of the union
// that this side declared. Elaborating one side alone (side summary,
// capacitance re-scan) uses that side's items: pin classes only matter
// to matching.
func pinSwapItems(env Env, po *parse.Options) (items []string, own []bool) {
	if env.ParseA == nil || env.ParseB == nil {
		return po.PinSwap, nil
	}
	items = classify.Union(env.ParseA.PinSwap, env.ParseB.PinSwap)
	mine := map[string]bool{}
	for _, it := range classify.Union(po.PinSwap) {
		mine[classify.ItemKey(it)] = true
	}
	own = make([]bool, len(items))
	for i, it := range items {
		own[i] = mine[classify.ItemKey(it)]
	}
	return items, own
}

// elabOptions are the elaboration options of a side.
func elabOptions(o Options, env Env, top string, po *parse.Options) elab.Options {
	x := elab.DefaultOptions()
	x.Top, x.ApplyScale, x.ExcludeSources, x.Pool = top, o.ApplyScale, o.ExcludeSources, env.Pool
	x.Cancelled = env.Cancelled
	x.TopContrib = o.TopContributors
	x.NamedCells = env.namedCells
	if po != nil {
		x.BlackboxCells, x.NetsOnly = po.BlackboxCells, po.NetsOnly
		items, own := pinSwapItems(env, po)
		x.PinSwap, _ = classify.ParsePinSwap(items) // validated when set
		x.PinSwapOwn = own
		x.MOSNames = env.mosNames
		x.Rules = po.TypeRules()
	}
	return x
}

// normalizeOptions are the normalisation options.
func (o *Options) normalizeOptions(fold bool, pool *parallel.Pool) normalize.Options {
	return normalize.Options{
		Fold: fold, PathSeparators: o.PathSeparators, BusBits: o.NormalizeBusbits, StripBang: o.StripBang,
		MergeGround: o.MergeGroundAliases, GroundAliases: o.GroundAliases, Shorts: o.Shorts,
		ParamAliases: o.ParamAliases, PerFinger: o.MOSWidthConvention == "per_finger", PerFingerModels: o.PerFingerModels,
		MOSTotals: o.MergeParallelMOS, ModelMap: o.ModelMap, TopContributors: o.TopContributors, Pool: pool,
	}
}

// stages runs stages 4 to 6 (normalisation, scope, reduction, matching)
// on the elaborated designs; false when a scope rule is invalid.
func (c *Compare) stages(fold bool, env Env, progress func(string)) bool {
	o := &c.Options
	progress("normalize")
	no := o.normalizeOptions(fold, env.Pool)
	no.Card = c.cardSelector()
	for _, s := range []*Side{&c.A, &c.B} {
		s.NetStats = normalize.Nets(s.Design, &no)
		normalize.Devices(s.Design, &no)
	}
	if len(o.Exclude) > 0 {
		progress("scope")
		rules, ok := applyScope(o.Exclude, fold, c.A.Design, c.B.Design, &c.Diags, env.Pool)
		c.Scope = rules
		if !ok {
			return false
		}
	}
	c.alignSubstrates()
	progress("reduce")
	ro := reduce.Options{
		DropShorted: o.DropShortedDevices, MergeCaps: o.MergeCaps, MergeSeriesR: o.MergeSeriesR,
		MergeParallelR: o.MergeParallelR, MergeParallelMOS: o.MergeParallelMOS,
		MergeSeriesMOS: o.MergeSeriesMOS, Tolerance: o.Tolerance, Pool: env.Pool,
	}
	for _, s := range []*Side{&c.A, &c.B} {
		s.Reduction = reduce.Run(s.Design, ro)
	}
	progress("match")
	netMap := map[string]string{}
	for k, v := range o.NetMap {
		netMap[normalize.Name(k, &no)] = normalize.Name(v, &no)
	}
	shown := c.deviceMapShown
	if shown == nil {
		shown = o.DeviceMap
	}
	devPairs := c.resolveDeviceMap(o.DeviceMap, shown, &no, env.Pool)
	compared := o.diffOptions()
	c.Match = match.Match(c.A.Design, c.B.Design, match.Options{
		NetNames: o.NetNames, IgnoreInstanceNames: o.IgnoreInstanceNames, MatchModel: o.MatchModel,
		NetMap: netMap, DevicePairs: devPairs, PartialThreshold: o.PartialMatchThreshold, Pool: env.Pool, Cancelled: env.Cancelled,
		Ignored: func(name, a, b string) bool { return compared.Ignored(name, a, b) }, Default: compared.Default,
	})
	return true
}

// alignSubstrates leaves out the substrate net of the resistors,
// capacitors, inductors and diodes (CDL $SUB=) of a kind and model when
// the other side has such devices and gives none of them a substrate: a
// SPICE netlist does not write it (REQ-CMP-049).
func (c *Compare) alignSubstrates() {
	type group struct {
		kind  ir.DeviceKind
		model string
	}
	key := func(dev *elab.Device) group {
		if c.Options.MatchModel {
			return group{dev.Kind, dev.ModelKey}
		}
		return group{dev.Kind, ""}
	}
	designs := [2]*elab.Design{c.A.Design, c.B.Design}
	var devs, subs [2]map[group]int
	for s, d := range designs {
		devs[s], subs[s] = map[group]int{}, map[group]int{}
		for i := range d.Devices {
			switch dev := &d.Devices[i]; dev.Kind {
			case ir.KindRes, ir.KindCap, ir.KindInd, ir.KindDiode:
				k := key(dev)
				devs[s][k]++
				if dev.Sub() != elab.NoNet {
					subs[s][k]++
				}
			}
		}
	}
	for s, d := range designs {
		n, first := 0, ""
		for i := range d.Devices {
			dev := &d.Devices[i]
			if dev.Kind == ir.KindBlackBox || dev.Sub() == elab.NoNet {
				continue
			}
			k := key(dev)
			if devs[1-s][k] == 0 || subs[1-s][k] > 0 {
				continue
			}
			dev.Pins = slices.DeleteFunc(dev.Pins, func(p elab.Pin) bool { return p.Role == elab.RoleSub })
			if n++; first == "" {
				first = dev.Path
			}
		}
		if n > 0 {
			c.Diags.Addf("CMP-I-SUBSTRATE", nil, "the substrate net ($SUB) of %d devices of side %s is not compared: side %s gives none to devices of their model (first: %s)",
				n, "AB"[s:s+1], "BA"[s:s+1], first)
		}
	}
}

// diffOptions returns the classification options.
func (o *Options) diffOptions() *diff.Options {
	return &diff.Options{
		Tolerance: o.Tolerance, TolerancePerParam: o.TolerancePerParam, AbsPerParam: o.AbsTolerancePerParam,
		IgnoreParams: o.IgnoreParams, CompareParams: o.CompareParams, IgnoreFor: o.IgnoreParamsFor,
		Defaults: o.ParamDefaults,
	}
}

// SideInfo describes the inputs of one side.
type SideInfo struct {
	Files     []FileInfo `json:"files"`
	Top       string     `json:"top"`
	TopReason string     `json:"top_reason"`
}

// FileInfo is one file read for a side.
type FileInfo struct {
	Path    string      `json:"path"`
	Dialect ir.Dialect  `json:"dialect"`
	Size    int64       `json:"size"`
	Entry   bool        `json:"entry,omitempty"`
	Mode    ir.ReadMode `json:"mode"`
	// SHA256 is the digest of the file and Modified its modification
	// time (RFC 3339), filled for exports (specs/reports/exports.md).
	SHA256   string `json:"sha256,omitempty"`
	Modified string `json:"modified,omitempty"`
}

// DeviceSide is one side of a device row.
type DeviceSide struct {
	Path   string            `json:"path"`
	Model  string            `json:"model,omitempty"`
	Kind   ir.DeviceKind     `json:"kind"`
	Nets   map[string]string `json:"nets"`
	Merged int               `json:"merged,omitempty"`
	Source []string          `json:"source"`
	Origin []string          `json:"origin,omitempty"`
	// Parasitic marks a parasitic resistor kept as a device.
	Parasitic bool `json:"parasitic,omitempty"`
}

// DeviceRow is a row of the Devices view.
type DeviceRow struct {
	ID               int           `json:"id"`
	UnderlyingStatus string        `json:"underlying_status"`
	Kind             ir.DeviceKind `json:"kind"`
	A                *DeviceSide   `json:"a"`
	B                *DeviceSide   `json:"b"`
	Method           match.Method  `json:"method,omitempty"`
	ClassSize        int32         `json:"class_size,omitempty"`
	Score            float64       `json:"score,omitempty"`
	Closest          string        `json:"closest_candidate,omitempty"`
	// Waived is set when waivers cover the row's difference (status
	// waived, UnderlyingStatus kept); WaivedBy lists the waivers that
	// cover the row or one of its parameters (stage 9, REQ-CMP-070).
	Waived   bool     `json:"waived,omitempty"`
	WaivedBy []string `json:"waived_by,omitempty"`
	// Section is the library section of a device of a macro-model
	// subcircuit in a library comparison (REQ-CMP-087).
	Section string `json:"section,omitempty"`
	// Group is the interchangeable group of the row, from 1; 0 for none
	// (REQ-CMP-058).
	Group int32 `json:"group,omitempty"`
	// DeviceMapEntry is the device_map entry, as written, that made a
	// manual pair (method manual); it may differ from the row's paths
	// (case, separators, merged element).
	DeviceMapEntry *[2]string `json:"device_map_entry,omitempty"`
	diff.Row
}

// NetRow is a row of the Net mapping view.
type NetRow struct {
	A       string       `json:"net_a,omitempty"`
	B       string       `json:"net_b,omitempty"`
	Method  match.Method `json:"method,omitempty"`
	Port    bool         `json:"port,omitempty"`
	Global  bool         `json:"global,omitempty"`
	Ground  bool         `json:"ground,omitempty"`
	PinsA   int          `json:"pins_a"`
	PinsB   int          `json:"pins_b"`
	CTotalA float64      `json:"ctotal_a"`
	CTotalB float64      `json:"ctotal_b"`
	Aliases []string     `json:"aliases_a,omitempty"`
	// RTotalA and RTotalB are the total parasitic resistance of the net
	// in ohms, RCountA and RCountB the number of resistors
	// (specs/comparison/resistance.md). ROutside is set when the
	// resistance is compared and outside tolerance; RWaived when a
	// waiver covers it (ROutside is then false).
	RTotalA   float64  `json:"rtotal_a"`
	RTotalB   float64  `json:"rtotal_b"`
	RCountA   int64    `json:"rcount_a"`
	RCountB   int64    `json:"rcount_b"`
	ROutside  bool     `json:"r_outside,omitempty"`
	RWaived   bool     `json:"r_waived,omitempty"`
	RWaivedBy []string `json:"r_waived_by,omitempty"`
	// Group is the interchangeable group of the row, from 1; 0 for none
	// (REQ-CMP-058).
	Group int32 `json:"group,omitempty"`
}

// SubcktRow is a row of the Subcircuits view in flatten mode: one
// instance path of side A with the differences below it.
type SubcktRow struct {
	Path        string `json:"path"`
	Cell        string `json:"cell"`
	DevicesA    int    `json:"devices_a"`
	DevicesB    int    `json:"devices_b"`
	Differences int    `json:"differences"`
}

// Summary is the run summary (specs/comparison/pipeline.md#result-summary).
type Summary struct {
	Topology    string       `json:"topology"`
	Differences int          `json:"differences"`
	Devices     DeviceCounts `json:"devices"`
	Nets        NetCounts    `json:"nets"`
	Capacitance CapSummary   `json:"capacitance"`
	Resistance  ResSummary   `json:"resistance"`
	Matching    match.Stats  `json:"matching"`
	// Interchangeable counts the rows whose pairing is one choice among
	// equals (REQ-CMP-058); it is left out when there is none.
	Interchangeable GroupCounts `json:"interchangeable,omitzero"`
	Scope           []ScopeRule `json:"scope"`
	SidesA          SideSummary `json:"a"`
	SidesB          SideSummary `json:"b"`
	// Settings counts the settings rows (netlist mode).
	Settings *SettingsSummary `json:"settings,omitempty"`
}

// DeviceCounts counts device rows by status.
type DeviceCounts struct {
	Total    int            `json:"total"`
	Matched  int            `json:"matched"`
	ByStatus map[string]int `json:"by_status"`
	DevicesA int            `json:"devices_a"`
	DevicesB int            `json:"devices_b"`
	ByMethod map[string]int `json:"by_method"`
}

// GroupCounts counts the interchangeable groups, and the device and net
// rows in them.
type GroupCounts struct {
	Groups  int `json:"groups"`
	Devices int `json:"devices"`
	Nets    int `json:"nets"`
}

// NetCounts counts nets.
type NetCounts struct {
	NetsA     int            `json:"nets_a"`
	NetsB     int            `json:"nets_b"`
	Paired    int            `json:"paired"`
	UnpairedA int            `json:"unpaired_a"`
	UnpairedB int            `json:"unpaired_b"`
	ByMethod  map[string]int `json:"by_method"`
}

// SideSummary is what the per-side stages did.
type SideSummary struct {
	Elaboration elab.Stats         `json:"elaboration"`
	Nets        normalize.NetStats `json:"normalization"`
	Reduction   reduce.Stats       `json:"reduction"`
	Parasitics  ir.FoldCounts      `json:"parasitic_endpoints"`
	FoldedR     int64              `json:"parasitic_resistors"`
	DroppedCaps int64              `json:"caps_below_min_cap"`
}

// Result is the document written by nvn compare --json.
type Result struct {
	Schema  string `json:"schema"`
	Version string `json:"version"`
	// Mode is "libraries" for a library comparison, empty for netlists.
	Mode string `json:"mode,omitempty"`
	// Detail is the JSON detail level when it is not "all", Omitted
	// what that level or the view query left out (REQ-CLI-024).
	Detail  string              `json:"detail,omitempty"`
	Omitted *Omitted            `json:"omitted,omitempty"`
	Inputs  map[string]SideInfo `json:"inputs"`
	// Options is left out by the summary detail level (REQ-CLI-024).
	Options Options `json:"options,omitzero"`
	// Run records how the result was made, for exports.
	Run         *RunInfo        `json:"run,omitempty"`
	Summary     Summary         `json:"summary"`
	Diagnostics []ir.Diagnostic `json:"diagnostics"`
	Devices     []DeviceRow     `json:"devices"`
	Nets        []NetRow        `json:"nets"`
	Capacitance []CapRow        `json:"capacitance"`
	Subcircuits []SubcktRow     `json:"subcircuits"`
	// Cells are the cell pairs of the per-subcircuit mode.
	Cells []CellRow `json:"cells,omitempty"`
	// Settings are the simulator options and global parameters compared
	// (netlist mode, REQ-EXP-002).
	Settings []SettingRow `json:"settings,omitempty"`
	// WaiversFile and Waivers are the waiver file and the state of each
	// of its waivers (stage 9); empty without a waiver file.
	WaiversFile string        `json:"waivers_file,omitempty"`
	Waivers     []WaiverState `json:"waivers,omitempty"`
	// Library is the result of a library comparison.
	Library *library.Result `json:"library,omitempty"`
}

// RunInfo records how a result was made (specs/reports/exports.md).
// Date and Resources change from one run to the next: nvn compare writes
// them only with --timestamps (REQ-CLI-006).
type RunInfo struct {
	Date      string        `json:"date,omitempty"`
	Resources *RunResources `json:"resources,omitempty"`
	// OptionOrigins names the layer that set each option set by a layer
	// (REQ-CFG-001), e.g. "preset \"Schematic vs post-layout\"".
	OptionOrigins map[string]string `json:"option_origins,omitempty"`
	// View is the view query applied to the exported rows.
	View string `json:"view,omitempty"`
}

// RunResources are the workers and memory limit used, with their source.
type RunResources struct {
	Workers       int    `json:"workers"`
	WorkersSource string `json:"workers_source"`
	MemoryLimit   uint64 `json:"memory_limit,omitempty"`
	MemorySource  string `json:"memory_source,omitempty"`
}

// WaiverState is the state of one waiver for a result
// (specs/comparison/waivers.md#semantics).
type WaiverState struct {
	ID string `json:"id"`
	// Status is applied (it covers at least one difference), unused
	// (its target exists but has no difference to cover), stale (its
	// target is gone or its expected values changed) or invalid.
	Status  string `json:"status"`
	Rows    int    `json:"rows"`
	Message string `json:"message,omitempty"`
	Line    int    `json:"line"`
}

// Waiver states.
const (
	WaiverApplied = "applied"
	WaiverUnused  = "unused"
	WaiverStale   = "stale"
	WaiverInvalid = "invalid"
)

// Recount recomputes the device counts, the number of differences, the
// topology verdict and the capacitance pairs outside tolerance from the
// rows, after waivers changed statuses. Waived rows count as waived and
// not as differences.
func (r *Result) Recount() {
	if r.Summary.Topology == "error" {
		return
	}
	if r.Library != nil {
		r.Library.Recount()
		r.libraryVerdict()
		return
	}
	by := map[string]int{}
	diffs := 0
	for i := range r.Devices {
		st := r.Devices[i].Status
		by[st]++
		if st != diff.Identical && st != diff.Waived {
			diffs++
		}
	}
	r.Summary.Devices.ByStatus = by
	cells := r.parasiticCells()
	r.Summary.Differences = diffs + cells
	topo := "matches"
	if cells > 0 || by[diff.AOnly]+by[diff.BOnly]+by[diff.Conn] > 0 || r.Summary.Nets.UnpairedA+r.Summary.Nets.UnpairedB > 0 {
		topo = "differs"
	}
	r.Summary.Topology = topo
	out := 0
	for i := range r.Capacitance {
		if r.Capacitance[i].Outside {
			out++
		}
	}
	r.Summary.Capacitance.Outside = out
	out = 0
	for i := range r.Nets {
		if r.Nets[i].ROutside {
			out++
		}
	}
	r.Summary.Resistance.Outside = out
	r.recountSettings()
}

func sideInfo(d *elab.Design) SideInfo {
	s := SideInfo{Top: d.Top, TopReason: d.TopReason, Files: []FileInfo{}}
	for _, f := range d.Netlist.Files {
		s.Files = append(s.Files, FileInfo{Path: f.Path, Dialect: f.Dialect, Size: f.Size, Entry: f.IsEntry(), Mode: f.Mode})
	}
	return s
}

// locString writes a location as "file:line:col" where file is the index
// of the file in the side's inputs, as in nvn parse --json.
func locString(_ *ir.Netlist, l ir.Loc) string { return l.String() }

func deviceSide(d *elab.Design, i int32) *DeviceSide {
	dev := &d.Devices[i]
	s := &DeviceSide{Path: dev.Path, Model: dev.Model, Kind: dev.Kind, Nets: map[string]string{}, Parasitic: dev.Parasitic}
	for _, p := range dev.Terminals() {
		name := ""
		if p.Net >= 0 {
			name = d.Nets[p.Net].Name
		}
		if _, ok := s.Nets[p.Role]; !ok {
			s.Nets[p.Role] = name
		}
	}
	if len(dev.Origin) > 1 {
		s.Merged = len(dev.Origin)
		for _, o := range dev.Origin {
			s.Origin = append(s.Origin, o.Path)
		}
	}
	for _, o := range dev.Origin {
		s.Source = append(s.Source, locString(d.Netlist, o.Loc))
	}
	return s
}

// Classify runs stages 7 to 10 on the stored matching and builds the
// result document.
func (c *Compare) Classify(version string) *Result {
	r := &Result{Schema: Schema, Version: version, Options: c.Options,
		Inputs: map[string]SideInfo{}, Diagnostics: []ir.Diagnostic{},
		Devices: []DeviceRow{}, Nets: []NetRow{}, Capacitance: []CapRow{}, Subcircuits: []SubcktRow{}}
	r.Options.CapTolerance = c.Options.EffectiveCapTolerance()
	r.Options.ResTolerance = c.Options.EffectiveResTolerance()
	c.diagnostics(r)
	if c.A.Design != nil {
		r.Inputs["a"] = sideInfo(c.A.Design)
	}
	if c.B.Design != nil {
		r.Inputs["b"] = sideInfo(c.B.Design)
	}
	if c.Fatal {
		r.Summary.Topology = "error"
		return r
	}
	a, b, m := c.A.Design, c.B.Design, c.Match
	ctx := &diff.Context{A: a, B: b, M: m, O: c.Options.diffOptions()}
	counts := DeviceCounts{ByStatus: map[string]int{}, ByMethod: map[string]int{}, DevicesA: len(a.Devices), DevicesB: len(b.Devices)}
	// Rows: every A device, then the B devices without a pair. Rows are
	// classified in parallel over fixed shards and kept in this order.
	type job struct{ a, b int32 }
	jobs := make([]job, 0, len(a.Devices)+len(b.Devices))
	for i := range a.Devices {
		jobs = append(jobs, job{int32(i), m.DevA[i]})
	}
	for i := range b.Devices {
		if m.DevB[i] < 0 {
			jobs = append(jobs, job{-1, int32(i)})
		}
	}
	rows := make([]DeviceRow, len(jobs))
	pool := c.pool
	if pool == nil {
		pool = parallel.New(1)
	}
	cardDiffs := c.cardDiffs(pool)
	shards := parallel.Shards(len(jobs), rowShard)
	pool.For(len(shards), func(si int) {
		for k := shards[si][0]; k < shards[si][1]; k++ {
			ia, ib := jobs[k].a, jobs[k].b
			var row DeviceRow
			if ia >= 0 {
				row = DeviceRow{Row: ctx.Device(ia, ib), Kind: a.Devices[ia].Kind, A: deviceSide(a, ia)}
				if ib >= 0 {
					row.B = deviceSide(b, ib)
					row.Method, row.ClassSize = m.DevMethod[ia], m.DevClass[ia]
					if row.Method == match.Partial {
						row.Score = m.DevScore[ia]
					}
					if e, ok := c.manualEntry[int32(ia)]; ok && row.Method == match.Manual {
						row.DeviceMapEntry = &e
					}
				} else if cl := m.ClosestA[ia]; cl >= 0 {
					row.Closest = b.Devices[cl].Path
				}
			} else {
				row = DeviceRow{Row: ctx.Device(-1, ib), Kind: b.Devices[ib].Kind, B: deviceSide(b, ib)}
				if cl := m.ClosestB[ib]; cl >= 0 {
					row.Closest = a.Devices[cl].Path
				}
			}
			if cardDiffs != nil && ia >= 0 && ib >= 0 {
				c.applyCards(&row.Row, a.Devices[ia].Card, b.Devices[ib].Card, cardDiffs)
			}
			row.ID, row.Group = k, m.DevGroup(ia, ib)
			row.UnderlyingStatus = row.Status
			rows[k] = row
		}
	})
	r.Devices = rows
	for _, row := range rows {
		counts.ByStatus[row.Status]++
		if row.Method != "" {
			counts.ByMethod[string(row.Method)]++
		}
		if row.A != nil && row.B != nil {
			counts.Matched++
		}
	}
	r.Summary.Interchangeable.Groups = len(m.Groups)
	for i := range rows {
		if rows[i].Group > 0 {
			r.Summary.Interchangeable.Devices++
		}
	}
	counts.Total = len(r.Devices)
	r.Summary.Devices = counts
	for _, row := range r.Devices {
		if row.Status != diff.Identical {
			r.Summary.Differences++
		}
	}
	caps := c.capacitance(r)
	c.nets(r, caps)
	c.resistance(r)
	if c.Cells != nil {
		r.Cells = c.cellRows(r)
		r.Summary.Differences += r.parasiticCells()
	} else {
		c.subcircuits(r)
	}
	topo := "matches"
	if r.parasiticCells() > 0 || counts.ByStatus[diff.AOnly]+counts.ByStatus[diff.BOnly]+counts.ByStatus[diff.Conn] > 0 ||
		r.Summary.Nets.UnpairedA+r.Summary.Nets.UnpairedB > 0 {
		topo = "differs"
	}
	r.Summary.Topology = topo
	r.Summary.Matching = m.Stats
	r.Summary.Scope = c.Scope
	if r.Summary.Scope == nil {
		r.Summary.Scope = []ScopeRule{}
	}
	r.Summary.SidesA = sideSummary(&c.A)
	r.Summary.SidesB = sideSummary(&c.B)
	r.Summary.SidesA.DroppedCaps, r.Summary.SidesB.DroppedCaps = c.belowMin[0], c.belowMin[1]
	c.settings(r)
	return r
}

func sideSummary(s *Side) SideSummary {
	ss := SideSummary{Elaboration: s.Design.Stats, Nets: s.NetStats, Reduction: s.Reduction}
	walk := func(s *ir.Subckt) {
		for _, p := range s.AllParasitics() {
			ss.Parasitics.Section += p.Endpoints.Section
			ss.Parasitics.Naming += p.Endpoints.Naming
			ss.Parasitics.Network += p.Endpoints.Network
			ss.FoldedR += p.Resistors
		}
	}
	nl := s.Design.Netlist
	walk(nl.Top)
	keys := make([]string, 0, len(nl.Subckts))
	for k := range nl.Subckts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		walk(nl.Subckts[k])
	}
	return ss
}

func (c *Compare) diagnostics(r *Result) {
	add := func(side ir.Side, ds []ir.Diagnostic) {
		for _, d := range ds {
			if d.Side == ir.SideNone {
				d.Side = side
			}
			r.Diagnostics = append(r.Diagnostics, d)
		}
	}
	if c.A.Design != nil {
		add(ir.SideA, c.A.Design.Netlist.Diags)
		add(ir.SideA, c.A.Design.Diags.List)
	}
	if c.B.Design != nil {
		add(ir.SideB, c.B.Design.Netlist.Diags)
		add(ir.SideB, c.B.Design.Diags.List)
	}
	add(ir.SideNone, c.Diags.List)
}

func (c *Compare) nets(r *Result, totals [2][]float64) {
	a, b, m := c.A.Design, c.B.Design, c.Match
	pins := func(d *elab.Design) []int {
		out := make([]int, len(d.Nets))
		for _, dev := range d.Devices {
			for _, p := range dev.Pins {
				if p.Net >= 0 {
					out[p.Net]++
				}
			}
		}
		return out
	}
	pa, pb := pins(a), pins(b)
	nc := NetCounts{ByMethod: map[string]int{}}
	for i := range a.Nets {
		n := &a.Nets[i]
		if !m.ActiveA[i] || n.Placeholder {
			continue
		}
		nc.NetsA++
		row := NetRow{A: n.Name, Port: n.Port, Global: n.Global, Ground: n.Ground, PinsA: pa[i], CTotalA: totals[0][i], Aliases: n.Aliases,
			RTotalA: n.Res.Float64(), RCountA: n.ResCount}
		if j := m.NetA[i]; j >= 0 {
			row.B, row.Method, row.PinsB, row.CTotalB = b.Nets[j].Name, m.NetMethod[i], pb[j], totals[1][j]
			row.RTotalB, row.RCountB = b.Nets[j].Res.Float64(), b.Nets[j].ResCount
			nc.Paired++
			nc.ByMethod[string(row.Method)]++
		} else {
			nc.UnpairedA++
		}
		if row.Group = m.NetGroup(int32(i), m.NetA[i]); row.Group > 0 {
			r.Summary.Interchangeable.Nets++
		}
		r.Nets = append(r.Nets, row)
	}
	for j := range b.Nets {
		n := &b.Nets[j]
		if !m.ActiveB[j] || n.Placeholder {
			continue
		}
		nc.NetsB++
		if m.NetB[j] >= 0 {
			continue
		}
		nc.UnpairedB++
		group := m.NetGroup(-1, int32(j))
		if group > 0 {
			r.Summary.Interchangeable.Nets++
		}
		r.Nets = append(r.Nets, NetRow{Group: group, B: n.Name, Port: n.Port, Global: n.Global, Ground: n.Ground, PinsB: pb[j], CTotalB: totals[1][j],
			RTotalB: n.Res.Float64(), RCountB: n.ResCount})
	}
	r.Summary.Nets = nc
}

func (c *Compare) subcircuits(r *Result) {
	a := c.A.Design
	idx := map[string]int{}
	for _, in := range a.Instances {
		idx[in.Path] = len(r.Subcircuits)
		r.Subcircuits = append(r.Subcircuits, SubcktRow{Path: in.Path, Cell: in.Cell})
	}
	if len(idx) == 0 {
		return
	}
	for _, row := range r.Devices {
		if row.A == nil {
			continue
		}
		p := row.A.Path
		for {
			k := strings.LastIndexByte(p, '.')
			if k < 0 {
				break
			}
			p = p[:k]
			if i, ok := idx[p]; ok {
				s := &r.Subcircuits[i]
				s.DevicesA++
				if row.B != nil {
					s.DevicesB++
				}
				if row.Status != diff.Identical {
					s.Differences++
				}
			}
		}
	}
}
