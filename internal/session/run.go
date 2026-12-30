package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/compare/match"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/units"
)

// APIOptions converts comparison options for the API.
func APIOptions(o compare.Options) api.CompareOptions {
	out := api.CompareOptions{
		Preset: o.Preset, IgnoreInstanceNames: o.IgnoreInstanceNames, NetNames: o.NetNames, Hierarchy: o.Hierarchy,
		FoldParasitics: o.ParasiticResistors != "keep", MergeCaps: o.MergeCaps, MergeParallelMOS: o.MergeParallelMOS,
		MergeSeriesR: o.MergeSeriesR, MergeSeriesMOS: o.MergeSeriesMOS, MinCap: o.MinCap, Tolerance: o.Tolerance,
		IgnoreParams: append([]string{}, o.IgnoreParams...), IgnoreParamsFor: []api.ModelIgnore{},
		Exclude: append([]string{}, o.Exclude...), Extra: []string{},
	}
	out.MatchModel = &o.MatchModel
	out.PathSeparators = append([]string{}, o.PathSeparators...)
	for _, m := range o.IgnoreParamsFor {
		out.IgnoreParamsFor = append(out.IgnoreParamsFor, api.ModelIgnore{Model: m.Model, Params: append([]string{}, m.Params...)})
	}
	out.CompareMode = o.CompareMode
	out.Sections = append([]string{}, o.Sections...)
	out.SectionMap, out.ModelMap = map[string]string{}, map[string]string{}
	for k, v := range o.SectionMap {
		out.SectionMap[k] = v
	}
	for k, v := range o.ModelMap {
		out.ModelMap[k] = v
	}
	out.BinRangeParams = append([]string{}, o.BinRangeParams...)
	out.DeviceMap = []api.DevicePair{}
	for _, p := range o.DeviceMap {
		out.DeviceMap = append(out.DeviceMap, api.DevicePair{A: p[0], B: p[1]})
	}
	csp := o.CompareSectionParams
	out.CompareSectionParams = &csp
	out.Values = config.TextOptions(o)
	for _, k := range fieldKeys {
		delete(out.Values, k)
	}
	return out
}

// fieldKeys are the options with their own field in api.CompareOptions;
// the others are in its Values.
var fieldKeys = []string{"ignore_instance_names", "match_model", "path_separators", "net_names", "hierarchy",
	"parasitic_resistors", "merge_caps", "merge_parallel_mos", "merge_series_r", "merge_series_mos", "min_cap",
	"tolerance", "ignore_params", "ignore_params_for", "exclude", "compare_mode", "sections", "section_map",
	"model_map", "bin_range_params", "compare_section_params", "device_map"}

// applyValues sets the options of a request's Values. A value equal to
// the one o already has is skipped, so that names the text form cannot
// express (from a TOML file) are kept.
func applyValues(o *compare.Options, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	have := config.TextOptions(*o)
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := values[k]
		if h, ok := have[k]; ok && h == strings.TrimSpace(v) {
			continue
		}
		if k == "param_defaults" {
			// Set adds to the defaults; the control holds all of them.
			o.ParamDefaults = map[string]map[string]float64{}
		}
		if err := o.Set(k, v); err != nil {
			return errorf(400, "CFG-E-OPTION", "%v", err)
		}
	}
	return nil
}

// setValue records an option changed on the results screen in the options
// of a run, and drops the extra lines that would override it.
func setValue(a *api.CompareOptions, key, value string) {
	values := map[string]string{key: value}
	for k, v := range a.Values {
		if k != key {
			values[k] = v
		}
	}
	a.Values = values
	extra := []string{}
	for _, x := range a.Extra {
		if k, _, _ := strings.Cut(x, "="); strings.TrimSpace(k) != key {
			extra = append(extra, x)
		}
	}
	a.Extra = extra
}

// Preset is a preset offered in the UI with the options it results in
// (on top of the user config).
type Preset struct {
	Name        string
	Description string
	User        bool
	Options     compare.Options
}

// BuiltinPresets returns the built-in presets with their options.
func BuiltinPresets() []Preset {
	var out []Preset
	for _, name := range compare.Presets {
		o := compare.Defaults()
		_ = o.ApplyPreset(name)
		out = append(out, Preset{Name: name, Options: o})
	}
	return out
}

// Presets returns the built-in presets with their options.
func Presets() []api.Preset {
	return apiPresets(BuiltinPresets())
}

func apiPresets(ps []Preset) []api.Preset {
	out := []api.Preset{}
	for _, p := range ps {
		out = append(out, api.Preset{Name: p.Name, Description: p.Description, User: p.User, Options: APIOptions(p.Options)})
	}
	return out
}

// PresetStore lists the presets and saves user presets.
type PresetStore interface {
	// List returns the built-in then the user presets.
	List() []Preset
	// Save writes a user preset with the options o, based on the
	// built-in preset that from (the preset the options were edited
	// from) is based on, and returns its path. It returns
	// config.ErrExists when the preset exists and overwrite is false.
	Save(name, description, from string, o compare.Options, overwrite bool) (string, error)
	// Delete removes a user preset; Rename changes its name.
	Delete(name string) error
	Rename(name, to string) error
	// Export returns the file of a user preset; Import adds one from a
	// file's content and returns its name.
	Export(name string) ([]byte, error)
	Import(fileName string, data []byte, overwrite bool) (string, error)
}

// StaticPresets is a store of fixed presets that cannot be saved to.
type StaticPresets []Preset

// List returns the presets.
func (p StaticPresets) List() []Preset { return p }

// Save refuses to save.
func (p StaticPresets) Save(string, string, string, compare.Options, bool) (string, error) {
	return "", errors.New("presets cannot be saved in this session (no config directory)")
}

// Delete refuses to delete.
func (p StaticPresets) Delete(string) error {
	return errors.New("presets cannot be changed in this session")
}

// Export refuses to export.
func (p StaticPresets) Export(string) ([]byte, error) {
	return nil, errors.New("presets cannot be exported in this session")
}

// Import refuses to import.
func (p StaticPresets) Import(string, []byte, bool) (string, error) {
	return "", errors.New("presets cannot be imported in this session")
}

// Rename refuses to rename.
func (p StaticPresets) Rename(string, string) error {
	return errors.New("presets cannot be changed in this session")
}

func (s *Session) presetList() []Preset {
	if s.cfg.Presets == nil {
		return BuiltinPresets()
	}
	return s.cfg.Presets.List()
}

// Presets returns the presets of the session (built-in and user).
func (s *Session) Presets() []api.Preset {
	return apiPresets(s.presetList())
}

// SavePreset saves the options of the Load screen as a user preset
// (specs/ui/screens/load-and-configure.md#footer-bar).
func (s *Session) SavePreset(name string, req api.SavePresetRequest) (api.SavePresetResponse, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return api.SavePresetResponse{}, errorf(400, "CFG-E-PRESET-NAME", "a preset needs a name")
	case len(name) > 100:
		return api.SavePresetResponse{}, errorf(400, "CFG-E-PRESET-NAME", "the preset name is too long (100 characters at most)")
	case strings.ContainsAny(name, "\x00\n\r"):
		return api.SavePresetResponse{}, errorf(400, "CFG-E-PRESET-NAME", "the preset name must be on one line")
	}
	for _, b := range compare.Presets {
		if strings.EqualFold(b, name) {
			return api.SavePresetResponse{}, errorf(400, "CFG-E-PRESET-NAME", "%q is a built-in preset: choose another name", b)
		}
	}
	if config.IsReserved(name) {
		return api.SavePresetResponse{}, errorf(400, "CFG-E-PRESET-NAME", "%q is a reserved name: choose another name", name)
	}
	co, err := compareOptions(req.Options, s.presetBase)
	if err != nil {
		return api.SavePresetResponse{}, err
	}
	if s.cfg.Presets == nil {
		return api.SavePresetResponse{}, errorf(409, "CFG-E-PRESET-SAVE", "presets cannot be saved in this session")
	}
	co.Preset = name
	s.presetMu.Lock()
	defer s.presetMu.Unlock()
	path, err := s.cfg.Presets.Save(name, req.Description, req.Options.Preset, co, req.Overwrite)
	if errors.Is(err, config.ErrExists) {
		return api.SavePresetResponse{}, errorf(409, "CFG-E-PRESET-EXISTS", "a preset named %q already exists", name)
	}
	if err != nil {
		return api.SavePresetResponse{}, errorf(500, "CFG-E-PRESET-SAVE", "cannot save the preset: %v", err)
	}
	out := api.SavePresetResponse{Path: path, Presets: s.Presets()}
	for _, p := range out.Presets {
		if strings.EqualFold(p.Name, name) {
			out.Preset = p
		}
	}
	return out, nil
}

// CompareOptions converts API options with the built-in presets.
func CompareOptions(a api.CompareOptions) (compare.Options, error) {
	return compareOptions(a, nil)
}

// presetBase returns the options a preset starts from: the session's
// initial options when it is the preset they were computed with (they
// include the options file and command line), else the preset of the
// list, else a built-in preset.
func (s *Session) presetBase(name string) (compare.Options, bool) {
	if strings.EqualFold(name, s.cfg.Options.Preset) && s.cfg.Options.Preset != "" {
		return s.cfg.Options, true
	}
	for _, p := range s.presetList() {
		if strings.EqualFold(p.Name, name) {
			return p.Options, true
		}
	}
	return compare.Options{}, false
}

// compareOptions converts API options: the preset first, then every
// field, the values by key, then the extra KEY=VALUE lines. base returns the options of a
// preset by name; nil or a miss falls back to the built-in presets.
func compareOptions(a api.CompareOptions, base func(string) (compare.Options, bool)) (compare.Options, error) {
	o := compare.Defaults()
	preset := a.Preset
	if preset == "" {
		preset = compare.DefaultPreset
	}
	if b, ok := lookup(base, preset); ok {
		o = cloneOptions(b)
	} else if err := o.ApplyPreset(preset); err != nil {
		return o, errorf(400, "CFG-E-OPTION", "%v", err)
	}
	o.IgnoreInstanceNames = a.IgnoreInstanceNames
	if a.MatchModel != nil {
		o.MatchModel = *a.MatchModel
	}
	if a.PathSeparators != nil {
		o.PathSeparators = []string{}
		for _, sep := range a.PathSeparators {
			if sep = strings.TrimSpace(sep); sep != "" && !slices.Contains(o.PathSeparators, sep) {
				o.PathSeparators = append(o.PathSeparators, sep)
			}
		}
	}
	switch a.NetNames {
	case "exact", "ports", "auto":
		o.NetNames = a.NetNames
	case "":
	default:
		return o, errorf(400, "CFG-E-OPTION", "net_names: expected exact, ports or auto")
	}
	switch a.Hierarchy {
	case "", "flatten":
		o.Hierarchy = "flatten"
	case "per_subckt":
		o.Hierarchy = "per_subckt"
	default:
		return o, errorf(400, "CFG-E-OPTION", "hierarchy: expected flatten or per_subckt")
	}
	o.ParasiticResistors = "keep"
	if a.FoldParasitics {
		o.ParasiticResistors = "fold"
	}
	o.MergeCaps, o.MergeParallelMOS, o.MergeSeriesR = a.MergeCaps, a.MergeParallelMOS, a.MergeSeriesR
	o.MergeSeriesMOS = a.MergeSeriesMOS
	if a.MinCap < 0 || math.IsNaN(a.MinCap) {
		return o, errorf(400, "CFG-E-OPTION", "min_cap must not be negative")
	}
	if a.Tolerance < 0 || a.Tolerance > 1 || math.IsNaN(a.Tolerance) {
		return o, errorf(400, "CFG-E-OPTION", "tolerance must be between 0 %% and 100 %%")
	}
	o.MinCap, o.Tolerance = a.MinCap, a.Tolerance
	o.IgnoreParams = normaliseParams(a.IgnoreParams)
	o.IgnoreParamsFor = []diff.ModelIgnore{}
	for _, m := range a.IgnoreParamsFor {
		o.IgnoreParamsFor = append(o.IgnoreParamsFor, diff.ModelIgnore{Model: m.Model, Params: m.Params})
	}
	o.Exclude = []string{}
	for _, q := range a.Exclude {
		if q = strings.TrimSpace(q); q != "" {
			o.Exclude = append(o.Exclude, q)
		}
	}
	if err := libraryOptions(a, &o); err != nil {
		return o, err
	}
	if a.DeviceMap != nil {
		o.DeviceMap = [][2]string{}
		for _, p := range a.DeviceMap {
			pa, pb := strings.TrimSpace(p.A), strings.TrimSpace(p.B)
			if pa == "" || pb == "" {
				return o, errorf(400, "CFG-E-OPTION", "device_map: expected an A path and a B path")
			}
			o.DeviceMap = append(o.DeviceMap, [2]string{pa, pb})
		}
	}
	if err := applyValues(&o, a.Values); err != nil {
		return o, err
	}
	for _, line := range a.Extra {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return o, errorf(400, "CFG-E-OPTION", "%q: expected KEY = VALUE", line)
		}
		if err := o.Set(strings.TrimSpace(k), v); err != nil {
			return o, errorf(400, "CFG-E-OPTION", "%v", err)
		}
	}
	if err := compare.CheckScope(o.Exclude, nil); err != nil {
		return o, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	return o, nil
}

func lookup(base func(string) (compare.Options, bool), name string) (compare.Options, bool) {
	if base == nil {
		return compare.Options{}, false
	}
	return base(name)
}

// cloneOptions copies options deeply (maps and slices are shared
// otherwise).
func cloneOptions(o compare.Options) compare.Options {
	data, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	var c compare.Options
	if err := json.Unmarshal(data, &c); err != nil {
		panic(err)
	}
	return c
}

// normaliseParams lower-cases and trims parameter names, and drops empty
// and repeated ones.
func normaliseParams(ps []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, p := range ps {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// run is a comparison and its result.
type run struct {
	id         string
	created    time.Time
	opts       api.CompareOptions
	cmpOptions compare.Options
	inputs     [2]api.RunInput
	job        *job

	mu      sync.RWMutex // guards the fields below (reclassification)
	state   api.JobState
	err     *api.ErrorDetail
	elapsed time.Duration
	version int
	cmp     *compare.Compare
	// lib is set instead of cmp for a library comparison.
	lib *compare.LibraryCompare
	res *compare.Result
	st  *store
	vw  *views
	// waivers is the waiver file the run applies (stage 9).
	waivers runWaivers
	// po are the reading options of each side (capacitance re-scan);
	// scans the re-scans of the current classification.
	po    [2]parse.Options
	scans rescans
	nls   [2]*ir.Netlist
	// files are the files of each side with their unused cells, worked
	// out once (it walks the whole netlist).
	filesOnce sync.Once
	files     [2][]api.RunFile
}

// Run starts a comparison of the loaded sides.
func (s *Session) Run(req api.RunRequest) (api.RunStarted, error) {
	co, err := compareOptions(req.Options, s.presetBase)
	if err != nil {
		return api.RunStarted{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startRun(req.Options, co)
}

// startRun starts a run, s.mu held.
func (s *Session) startRun(ao api.CompareOptions, co compare.Options) (api.RunStarted, error) {
	for _, sd := range s.sides {
		if sd.st.State != api.SideLoaded || sd.nl == nil {
			return api.RunStarted{}, errorf(409, "API-E-CONFLICT", "load netlist %s before comparing", strings.ToUpper(sd.letter))
		}
	}
	noTop := false
	for _, sd := range s.sides {
		noTop = noTop || sd.st.Summary != nil && sd.st.Summary.NoTop
	}
	// Without a top cell, flat sides are compared cell by cell
	// (REQ-CMP-022).
	if co.Hierarchy == "per_subckt" && !noTop {
		for _, sd := range s.sides {
			if sd.st.Summary != nil && sd.st.Summary.Flat {
				return api.RunStarted{}, errorf(400, "CMP-E-FLAT", "%s is flat: only Flatten both is available", strings.ToUpper(sd.letter))
			}
		}
	}
	// Everything that can fail is done before the job exists, so that a
	// refused run leaves no job behind.
	key := parseKey(&co)
	type sideIn struct {
		nl     *ir.Netlist
		reload bool
		po     parse.Options
		top    string
		epoch  int
		gen    int
	}
	var in [2]sideIn
	for i, sd := range s.sides {
		po, err := s.readOptions(sd, &co)
		if err != nil {
			return api.RunStarted{}, err
		}
		in[i] = sideIn{nl: sd.nl, reload: sd.parseKey != key || changedOnDisk(sd), po: po, top: sd.st.Top,
			epoch: sd.epoch, gen: sd.st.Generation}
	}
	s.nextRun++
	r := &run{id: "r" + strconv.Itoa(s.nextRun), created: s.cfg.Now(), opts: ao, cmpOptions: co, state: "running"}
	r.waivers.path, r.waivers.isDefault = s.waiversPathLocked()
	if co.Preset != "" && co.Preset != s.lastPreset {
		s.lastPreset = co.Preset
		s.saveState()
	}
	j := s.newJob("compare")
	j.pub.Run = r.id
	r.job = j
	for i := range in {
		r.inputs[i] = api.RunInput{Generation: in[i].gen}
		r.po[i] = in[i].po
	}
	s.pendingRun(r)
	go func() {
		start := s.cfg.Now()
		err := func() (err error) {
			defer func() {
				if x := recover(); x != nil {
					if x == errCancelled {
						err = errCancelled
						return
					}
					err = fmt.Errorf("internal error: %v", x)
				}
			}()
			for i := range in {
				if !in[i].reload {
					continue
				}
				sd := s.sides[i]
				nl, sum, err := s.read(j, in[i].po, co, in[i].top, sd)
				if err != nil {
					return err
				}
				s.mu.Lock()
				// The side may have been swapped, unloaded or replaced while
				// it was re-read: then the run keeps its netlist but the side
				// is left alone, and the result shows as stale.
				if sd.epoch == in[i].epoch {
					sd.epoch++
					in[i].epoch = sd.epoch
					sd.nl, sd.parseKey, sd.st.Summary, sd.loadedAt = nl, key, sum, s.cfg.Now()
					sd.modTimes = modTimes(nl)
					sd.st.Generation++
					r.inputs[i].Generation = sd.st.Generation
					s.publish("side.changed", api.SideEvent{Side: sd.letter, State: sd.st.State})
				}
				s.mu.Unlock()
				in[i].nl = nl
			}
			// compare_mode (REQ-CMP-080): libraries when forced, or in auto
			// mode when both sides are libraries.
			libs, modeReason, err := s.libraryMode(co, [2]*ir.Netlist{in[0].nl, in[1].nl}, [2]parse.Options{in[0].po, in[1].po})
			if err != nil {
				return err
			}
			if libs[0] != nil {
				return s.runLibraries(j, r, libs, [2]parse.Options{in[0].po, in[1].po}, co, modeReason)
			}
			if co.CompareMode != compare.ModeAuto && co.CompareMode != "" {
				modeReason = ""
			}
			stages := map[string]string{"elaborate": "elaborating", "normalize": "normalising", "scope": "scope",
				"reduce": "reducing", "match": "matching"}
			poA, poB := in[0].po, in[1].po
			cmp := compare.Run(in[0].nl, in[1].nl, co, compare.Env{Pool: s.cfg.Pool, TopA: in[0].top, TopB: in[1].top,
				ParseA: &poA, ParseB: &poB, Progress: func(stage string) {
					if j.ctx.Err() != nil {
						panic(errCancelled)
					}
					j.stage(stages[stage])
				}, Cancelled: func() bool { return j.ctx.Err() != nil }})
			if cmp.Cancelled || j.ctx.Err() != nil {
				return errCancelled
			}
			if modeReason != "" {
				cmp.Diags.Addf("LIB-I-MODE", nil, "%s", modeReason)
			}
			if len(co.Sections) > 0 || len(co.SectionMap) > 0 {
				cmp.Diags.Addf("LIB-W-SECTION", nil, "sections and section_map apply to library comparisons only; ignored in this netlist comparison")
			}
			j.stage("diffing")
			res := cmp.Classify(s.cfg.Version)
			if cmp.Fatal {
				var msgs []string
				for _, d := range res.Diagnostics {
					if d.Severity == ir.SevError {
						msgs = append(msgs, fmt.Sprintf("%s [%s]", d.Message, d.Code))
					}
				}
				if len(msgs) == 0 {
					msgs = []string{"the comparison failed"}
				}
				return errorf(422, "CMP-E-FAILED", "%s", strings.Join(msgs, "; "))
			}
			r.mu.Lock()
			r.cmp, r.res, r.nls = cmp, res, [2]*ir.Netlist{in[0].nl, in[1].nl}
			if cmp.Options.AllCells {
				// No top cell on a side: the run compared every cell
				// (REQ-CMP-022); the views follow the per-subcircuit mode.
				r.cmpOptions.Hierarchy, r.cmpOptions.AllCells = "per_subckt", true
				r.opts.AllCells = true
			}
			s.applyWaivers(r)
			r.st = s.buildStore(r)
			r.vw = &views{}
			r.elapsed = s.cfg.Now().Sub(start)
			r.mu.Unlock()
			return nil
		}()
		s.mu.Lock()
		defer s.mu.Unlock()
		r.mu.Lock()
		switch {
		case err == nil:
			r.state = "done"
		case errors.Is(err, errCancelled):
			r.state = "cancelled"
		default:
			r.state = "failed"
			r.err = &api.ErrorDetail{Code: "CMP-E-FAILED", Message: err.Error()}
			if e, ok := err.(*Error); ok {
				r.err.Code = e.Code
			}
		}
		r.mu.Unlock()
		if err == nil {
			s.runs = append(s.runs, r)
			if len(s.runs) > 2 {
				s.runs = s.runs[len(s.runs)-2:]
			}
		}
		r.mu.RLock()
		v := r.version
		r.mu.RUnlock()
		s.publish("run.updated", api.RunEvent{Run: r.id, Version: v})
		j.finish(err)
	}()
	return api.RunStarted{Job: j.pub.ID, Run: r.id}, nil
}

// changedOnDisk reports whether a file of the side changed since it was
// read (Re-run reloads it, specs/input/sources.md#side-operations).
func changedOnDisk(sd *side) bool {
	if sd.nl == nil {
		return false
	}
	for _, f := range sd.nl.Files {
		if st, err := statFile(f.Path); err == nil {
			if st.Size() != f.Size && !f.Gzip || !st.ModTime().Equal(sd.modTimes[f.Path]) {
				return true
			}
		}
	}
	return false
}

// pendingRun records a running run, s.mu held.
func (s *Session) pendingRun(r *run) {
	s.pending = append(s.pending, r)
	if len(s.pending) > 4 {
		s.pending = s.pending[len(s.pending)-4:]
	}
}

func (s *Session) buildStore(r *run) *store {
	if r.lib != nil {
		return libraryStore(r.res, s.cfg.Pool)
	}
	return storeFor(r.cmp, r.nls, r.res, s.cfg.Pool)
}

// classify classifies the stored pairs of a run again and applies its
// waivers (r.mu held for writing).
func (s *Session) classify(r *run) {
	if r.lib != nil {
		r.res = r.lib.Classify(s.cfg.Version)
	} else {
		r.res = r.cmp.Classify(s.cfg.Version)
	}
	s.applyWaivers(r)
	r.st = s.buildStore(r)
	r.vw = &views{}
}

// storeFor builds the Devices store of a result.
func storeFor(c *compare.Compare, nls [2]*ir.Netlist, res *compare.Result, pool *parallel.Pool) *store {
	a, b := c.A.Design, c.B.Design
	cells := [2]map[string]string{{}, {}}
	for i, d := range [2]*elabDesign{a, b} {
		for _, in := range d.Instances {
			cells[i][in.Path] = in.Cell
		}
	}
	tops := [2]string{a.Top, b.Top}
	cell := func(side int, path string) string {
		if k := strings.LastIndexByte(path, '.'); k >= 0 {
			return cells[side][path[:k]]
		}
		return tops[side]
	}
	fileName := func(side int, loc string) (string, int) { return fileOf(nls[side], loc) }
	return newStore(res.Devices, pool, res.Options.NameCase == "sensitive", cell, fileName)
}

// runByID returns a finished or running run.
func (s *Session) runByID(id string) (*run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		if r.id == id {
			return r, nil
		}
	}
	for _, r := range s.pending {
		if r.id == id {
			r.mu.RLock()
			state := r.state
			r.mu.RUnlock()
			if state != "done" {
				return r, nil
			}
		}
	}
	if strings.HasPrefix(id, "r") {
		if n, err := strconv.Atoi(id[1:]); err == nil && n > 0 && n <= s.nextRun {
			return nil, errorf(410, "API-E-GONE", "run %s is no longer kept: only the latest two runs are", id)
		}
	}
	return nil, errorf(404, "API-E-NOT-FOUND", "no run %q", id)
}

// doneRun returns a run with a result.
func (s *Session) doneRun(id string) (*run, error) {
	r, err := s.runByID(id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.state != "done" {
		return nil, errorf(409, "API-E-CONFLICT", "run %s has no result (%s)", id, r.state)
	}
	return r, nil
}

// RunSummary returns the summary of a run.
func (s *Session) RunSummary(id string) (api.RunSummary, error) {
	r, err := s.runByID(id)
	if err != nil {
		return api.RunSummary{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := api.RunSummary{ID: r.id, Version: r.version, State: r.state, Error: r.err, Created: r.created.UTC().Format(time.RFC3339),
		ElapsedMillis: r.elapsed.Milliseconds(), Workers: s.Workers(), Options: r.opts, A: r.inputs[0], B: r.inputs[1],
		ByStatus: map[string]int{}, Params: []string{}, Scope: []api.ScopeRule{}, Diagnostics: []string{}, Waivers: map[string]int{}}
	if r.res == nil {
		return out, nil
	}
	sum := r.res.Summary
	out.CaseSensitive = r.cmpOptions.NameCase == "sensitive"
	out.Topology, out.Differences = sum.Topology, sum.Differences
	for k, v := range sum.Devices.ByStatus {
		out.ByStatus[k] = v
	}
	out.Matched, out.Total = sum.Devices.Matched, sum.Devices.Total
	out.CapPairs, out.CapOutside = sum.Capacitance.Pairs, sum.Capacitance.Outside
	for _, w := range r.res.Waivers {
		out.Waivers[w.Status]++
	}
	out.CapsA, out.CapsB = int(sum.Capacitance.CapsA), int(sum.Capacitance.CapsB)
	out.NetsPaired, out.NetsUnpairedA, out.NetsUnpairedB = sum.Nets.Paired, sum.Nets.UnpairedA, sum.Nets.UnpairedB
	out.Interchangeable = api.GroupCounts(sum.Interchangeable)
	if ss := sum.Settings; ss != nil {
		out.SettingsCompared, out.SettingsDiffer = ss.Compared, ss.Differences
	}
	out.Params = append(out.Params, r.st.params...)
	for _, sr := range sum.Scope {
		ex := append([]string{}, sr.Examples...)
		out.Scope = append(out.Scope, api.ScopeRule{Query: sr.Query, ExcludedA: sr.ExcludedA, ExcludedB: sr.ExcludedB, Examples: ex})
	}
	red := func(ss compare.SideSummary) api.Reduction {
		return api.Reduction{MergedCaps: ss.Reduction.MergedCaps, MergedMOS: ss.Reduction.MergedMOS,
			MergedSeriesR: ss.Reduction.MergedSeriesR, MergedStacks: ss.Reduction.MergedStacks, DroppedShorted: ss.Reduction.Shorted,
			FoldedR: ss.FoldedR, DroppedCaps: ss.DroppedCaps}
	}
	out.ReductionA, out.ReductionB = red(sum.SidesA), red(sum.SidesB)
	for _, d := range r.res.Diagnostics {
		switch d.Severity {
		case ir.SevError:
			out.Errors++
		case ir.SevWarning:
			out.Warnings++
		default:
			continue
		}
		if len(out.Diagnostics) < 20 {
			out.Diagnostics = append(out.Diagnostics, fmt.Sprintf("%s: %s [%s]", strings.ToUpper(string(d.Side)), d.Message, d.Code))
		}
	}
	out.Mode = compare.ModeNetlists
	if r.lib != nil {
		s.libraryRunSummary(r, &out)
		return out, nil
	}
	for i, d := range [2]*elabDesign{r.cmp.A.Design, r.cmp.B.Design} {
		in := &out.A
		if i == 1 {
			in = &out.B
		}
		in.Top, in.Devices, in.Nets = d.Top, len(d.Devices), len(d.Nets)
		in.Files = r.runFiles(s.cfg.Pool)[i]
		for _, f := range d.Netlist.Files {
			if f.IsEntry() {
				in.Entry, in.EntryName, in.Dialect = f.Path, filepath.Base(f.Path), string(f.Dialect)
				break
			}
		}
	}
	return out, nil
}

// runFiles returns the files of both sides, each with the line ranges of
// the definitions the top cell does not reach (specs/ui/screens/source.md).
func (r *run) runFiles(pool *parallel.Pool) [2][]api.RunFile {
	r.filesOnce.Do(func() {
		for i, d := range [2]*elabDesign{r.cmp.A.Design, r.cmp.B.Design} {
			unused := map[ir.FileID][]api.LineRange{}
			for _, s := range elab.Unreached(d.Netlist, d.Top, d.TopReason, pool) {
				end := max(s.End.EndLine, s.End.Line)
				unused[s.Loc.File] = append(unused[s.Loc.File], api.LineRange{From: int64(s.Loc.Line), To: int64(end), Cell: s.Name, Cells: 1})
			}
			r.files[i] = []api.RunFile{}
			for _, f := range d.Netlist.Files {
				u := mergeUnused(f, unused[f.ID])
				r.files[i] = append(r.files[i], api.RunFile{Path: f.Path, Name: filepath.Base(f.Path), Dialect: string(f.Dialect),
					Lines: f.Lines, Entry: f.IsEntry(), Unused: u})
			}
		}
	})
	return r.files
}

// mergeUnused joins consecutive unused definitions of a file that only
// blank or comment lines separate (at most 20), so that a library of
// unused cells folds into one row. Gaps of a compressed file are not read
// (each read would decompress it from the start).
func mergeUnused(f *ir.File, rs []api.LineRange) []api.LineRange {
	out := []api.LineRange{}
	for _, x := range rs {
		if n := len(out); n > 0 {
			last := &out[n-1]
			gap := x.From - last.To - 1
			if gap >= 0 && gap <= 20 && (gap == 0 || !f.Gzip && onlyComments(readLines(f, last.To+1, int(gap)))) {
				if last.Cells == 1 {
					last.Cell += " … "
				} else {
					last.Cell = last.Cell[:strings.LastIndex(last.Cell, " … ")+len(" … ")]
				}
				last.To, last.Cell, last.Cells = x.To, last.Cell+x.Cell, last.Cells+x.Cells
				continue
			}
		}
		out = append(out, x)
	}
	return out
}

// onlyComments reports whether every line is blank or a comment.
func onlyComments(lines []string) bool {
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" && l[0] != '*' && l[0] != '$' && !strings.HasPrefix(l, "//") {
			return false
		}
	}
	return lines != nil
}

// Reclassify changes the tolerance or the ignored parameters of a run and
// re-runs stages 7–10 on the stored matching (REQ-CMP-002).
func (s *Session) Reclassify(id string, p api.ClassificationPatch) (api.RunSummary, error) {
	r, err := s.doneRun(id)
	if err != nil {
		return api.RunSummary{}, err
	}
	r.mu.Lock()
	var o compare.Options
	if r.lib != nil {
		o = r.lib.Options
	} else {
		o = r.cmp.Options
	}
	if p.Tolerance != nil {
		if *p.Tolerance < 0 || *p.Tolerance > 1 || math.IsNaN(*p.Tolerance) {
			r.mu.Unlock()
			return api.RunSummary{}, errorf(400, "CFG-E-OPTION", "tolerance must be between 0 %% and 100 %%")
		}
		o.Tolerance = *p.Tolerance
		r.opts.Tolerance = *p.Tolerance
	}
	if p.IgnoreParams != nil {
		o.IgnoreParams = normaliseParams(*p.IgnoreParams)
		r.opts.IgnoreParams = append([]string{}, o.IgnoreParams...)
	}
	if p.IgnoreParamsFor != nil {
		o.IgnoreParamsFor = []diff.ModelIgnore{}
		r.opts.IgnoreParamsFor = []api.ModelIgnore{}
		for _, m := range *p.IgnoreParamsFor {
			m.Params = normaliseParams(m.Params)
			if strings.TrimSpace(m.Model) == "" || len(m.Params) == 0 {
				continue
			}
			o.IgnoreParamsFor = append(o.IgnoreParamsFor, diff.ModelIgnore{Model: m.Model, Params: m.Params})
			r.opts.IgnoreParamsFor = append(r.opts.IgnoreParamsFor, m)
		}
	}
	if p.ModelCards != nil {
		if err := o.Set("model_cards", *p.ModelCards); err != nil {
			r.mu.Unlock()
			return api.RunSummary{}, errorf(400, "CFG-E-OPTION", "%v", err)
		}
		setValue(&r.opts, "model_cards", o.ModelCards)
		r.cmpOptions.ModelCards = o.ModelCards
	}
	setList := func(key string, list []string) error {
		v := strings.Join(list, ",")
		if err := o.Set(key, v); err != nil {
			return err
		}
		setValue(&r.opts, key, v)
		return nil
	}
	if p.IgnoreOptions != nil {
		if err := setList("ignore_options", *p.IgnoreOptions); err != nil {
			r.mu.Unlock()
			return api.RunSummary{}, errorf(400, "CFG-E-OPTION", "%v", err)
		}
		r.cmpOptions.IgnoreOptions = o.IgnoreOptions
	}
	if p.IgnoreGlobalParams != nil {
		if err := setList("ignore_global_params", *p.IgnoreGlobalParams); err != nil {
			r.mu.Unlock()
			return api.RunSummary{}, errorf(400, "CFG-E-OPTION", "%v", err)
		}
		r.cmpOptions.IgnoreGlobalParams = o.IgnoreGlobalParams
	}
	if r.lib != nil {
		r.lib.Options = o
	} else {
		r.cmp.Options = o
	}
	r.cmpOptions.Tolerance, r.cmpOptions.IgnoreParams, r.cmpOptions.IgnoreParamsFor = o.Tolerance, o.IgnoreParams, o.IgnoreParamsFor
	s.classify(r)
	r.version++
	v := r.version
	r.mu.Unlock()
	s.mu.Lock()
	s.publish("run.updated", api.RunEvent{Run: id, Version: v})
	s.mu.Unlock()
	return s.RunSummary(id)
}

// utf16Range converts a byte range of q to UTF-16 code units.
func utf16Range(q string, start, end int) (int, int) {
	conv := func(b int) int {
		if b > len(q) {
			b = len(q)
		}
		n := 0
		for _, r := range q[:b] {
			n += len(utf16.Encode([]rune{r}))
		}
		return n
	}
	return conv(start), conv(end)
}

// byteOffset converts a UTF-16 offset of q to bytes.
func byteOffset(q string, u int) int {
	n := 0
	for i, r := range q {
		if n >= u {
			return i
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return len(q)
}

func apiQueryError(q string, e query.Error) *api.QueryError {
	s, en := utf16Range(q, e.Start, e.End)
	return &api.QueryError{Start: s, End: en, Message: e.Message, Suggestion: e.Suggestion}
}

// DeviceQuery are the parameters of a device listing.
type DeviceQuery struct {
	Q      string
	Sort   string
	Desc   bool
	Offset int
	Limit  int
	Facets []string
}

// Devices lists device rows (GET /runs/{run}/devices).
func (s *Session) Devices(id string, dq DeviceQuery) (api.DevicePage, error) {
	r, err := s.doneRun(id)
	if err != nil {
		return api.DevicePage{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return devicePage(r.st, r.version, dq)
}

// devicePage lists the rows of a device store.
func devicePage(st *store, version int, dq DeviceQuery) (api.DevicePage, error) {
	start := time.Now()
	if dq.Limit <= 0 {
		dq.Limit = 100
	}
	if dq.Limit > 1000 {
		dq.Limit = 1000
	}
	if dq.Offset < 0 {
		dq.Offset = 0
	}
	if dq.Sort == "" {
		dq.Sort = "status"
	}
	ok := false
	for _, k := range SortKeys {
		ok = ok || k == dq.Sort
	}
	if !ok {
		return api.DevicePage{}, errorf(400, "API-E-BAD-REQUEST", "cannot sort by %q (expected %s)", dq.Sort, strings.Join(SortKeys, ", "))
	}
	for _, f := range dq.Facets {
		known := false
		for _, k := range FacetNames {
			known = known || k == f
		}
		if !known {
			return api.DevicePage{}, errorf(400, "API-E-BAD-REQUEST", "unknown facet %q (expected %s)", f, strings.Join(FacetNames, ", "))
		}
	}
	page := api.DevicePage{Version: version, Offset: dq.Offset, Rows: []api.DeviceRow{}, Facets: map[string][]api.FacetValue{}}
	n, perr := query.Parse(dq.Q)
	var qerr *query.Error
	if perr != nil {
		qerr = perr
	} else if errs := query.Check(n, st.schema); len(errs) > 0 {
		qerr = &errs[0]
	}
	if qerr != nil {
		// The last valid query stays applied in the UI; the server answers
		// with the error and the rows of the empty query.
		page.Error = apiQueryError(dq.Q, *qerr)
		n = nil
	}
	l, err := st.list(n, dq.Sort, dq.Desc, dq.Offset, dq.Limit, dq.Facets)
	if err != nil {
		return api.DevicePage{}, errorf(400, "FLT-E-QUERY", "%v", err)
	}
	page.Total, page.Facets, page.DefaultStatus = l.total, l.facets, l.defaultStatus
	for _, i := range l.rows {
		page.Rows = append(page.Rows, st.apiRow(i))
	}
	page.ElapsedMicros = time.Since(start).Microseconds()
	return page, nil
}

// devIndex finds the design devices of row k: rows are every A device in
// order, then the unpaired B devices in order (compare.Classify).
func devIndex(c *compare.Compare, st *store, k int) (ia, ib int32) {
	a, m := c.A.Design, c.Match
	if k < len(a.Devices) {
		return int32(k), m.DevA[k]
	}
	if n := k - len(a.Devices); n < len(st.lookups(c).bOnly) {
		return -1, st.lookups(c).bOnly[n]
	}
	return -1, -1
}

// DeviceDetail returns the detail of one row.
func (s *Session) DeviceDetail(id string, row int) (api.DeviceDetail, error) {
	r, err := s.netlistRun(id)
	if err != nil {
		return api.DeviceDetail{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if row < 0 || row >= len(r.res.Devices) {
		return api.DeviceDetail{}, errorf(404, "API-E-NOT-FOUND", "no device row %d", row)
	}
	src := &r.res.Devices[row]
	d := api.DeviceDetail{Row: r.st.apiRow(row), Explanation: src.Explanation, Closest: src.Closest, ClosestID: -1,
		WaivedBy:  append([]string{}, src.WaivedBy...),
		Terminals: []api.Terminal{}, Params: []api.Param{}, OriginsA: []api.Origin{}, OriginsB: []api.Origin{}, Score: src.Score}
	if src.ModelChanged || src.ModelCardReason != "" {
		d.ModelCard = &api.ModelCard{CardA: src.CardA, CardB: src.CardB, Changed: append([]string{}, src.ModelCard...),
			Summary: src.ModelCardSummary, Reason: src.ModelCardReason}
	}
	ia, ib := devIndex(r.cmp, r.st, row)
	a, b := r.cmp.A.Design, r.cmp.B.Design
	// Terminals: from the diff for differing rows, from the pins otherwise.
	if len(src.Terminals) > 0 {
		for _, t := range src.Terminals {
			d.Terminals = append(d.Terminals, api.Terminal{Role: t.Role, A: t.A, B: t.B, Paired: t.Paired,
				AutoMapped: t.Paired && autoMapped(t.Method)})
		}
	} else if ia >= 0 && ib >= 0 {
		corr := match.Correspondence(&a.Devices[ia], &b.Devices[ib], func(n int32) int32 {
			if n < 0 || int(n) >= len(r.cmp.Match.NetA) {
				return -1
			}
			return r.cmp.Match.NetA[n]
		})
		for i, p := range a.Devices[ia].Terminals() {
			t := api.Terminal{Role: p.Role, Paired: true}
			if p.Net >= 0 {
				t.A = a.Nets[p.Net].Name
				if int(p.Net) < len(r.cmp.Match.NetMethod) {
					t.AutoMapped = autoMapped(r.cmp.Match.NetMethod[p.Net])
				}
			}
			if j := corr[i]; j >= 0 && b.Devices[ib].Pins[j].Net >= 0 {
				t.B = b.Nets[b.Devices[ib].Pins[j].Net].Name
			}
			d.Terminals = append(d.Terminals, t)
		}
	}
	for _, p := range src.Params {
		ap := api.Param{Name: p.Name, A: display(p.A), B: display(p.B), Equal: p.Equal, Ignored: p.Ignored, Default: p.Default,
			Delta: p.Delta, New: p.New}
		if v, ok := p.A.(float64); ok {
			ap.ANum = &v
		}
		if v, ok := p.B.(float64); ok {
			ap.BNum = &v
		}
		d.Params = append(d.Params, ap)
	}
	origins := func(nl *ir.Netlist, ds *compare.DeviceSide, dev int32, design *elabDesign) []api.Origin {
		out := []api.Origin{}
		if dev < 0 {
			return out
		}
		for _, o := range design.Devices[dev].Origin {
			x := api.Origin{Path: o.Path, Location: "-"}
			if o.Loc.Valid() && int(o.Loc.File) < len(nl.Files) {
				f := nl.Files[o.Loc.File]
				x.File, x.Line = f.Path, int(o.Loc.Line)
				x.Location = fmt.Sprintf("%s:%d", filepath.Base(f.Path), o.Loc.Line)
				x.Text = readLine(f, int64(o.Loc.Line))
			}
			out = append(out, x)
			if len(out) == 50 {
				break
			}
		}
		return out
	}
	d.OriginsA = origins(r.nls[0], src.A, ia, a)
	d.OriginsB = origins(r.nls[1], src.B, ib, b)
	if src.Closest != "" {
		// The closest candidate is a device of the other side: find its row.
		lk := r.st.lookups(r.cmp)
		byPath := lk.rowOfA
		if ib < 0 {
			byPath = lk.rowOfB
		}
		if k, ok := byPath[src.Closest]; ok {
			d.ClosestID = k
		}
	}
	return d, nil
}

func autoMapped(m match.Method) bool {
	return m != match.AnchorName && m != match.AnchorPort && m != match.AnchorUser && m != ""
}

func display(v any) string {
	switch x := v.(type) {
	case float64:
		return units.Format(x)
	case string:
		return x
	}
	return ""
}

// Validate checks a query (POST /query/validate).
func (s *Session) Validate(req api.QueryRequest) api.QueryValidation {
	schema := s.schema(req.View, req.Run)
	out := api.QueryValidation{OK: true, Errors: []api.QueryError{}}
	n, perr := query.Parse(req.Q)
	if perr != nil {
		out.OK = false
		out.Errors = append(out.Errors, *apiQueryError(req.Q, *perr))
		return out
	}
	for _, e := range query.Check(n, schema) {
		out.OK = false
		out.Errors = append(out.Errors, *apiQueryError(req.Q, e))
	}
	return out
}

func (s *Session) schema(view, runID string) *query.Schema {
	var params map[string]bool
	var st *store
	if view == "models" {
		if r, err := s.libraryRun(runID); err == nil {
			r.mu.RLock()
			defer r.mu.RUnlock()
			return s.libViewOf(r).flat.schema
		}
		return query.ModelSchema(nil)
	}
	if runID != "" {
		if r, err := s.doneRun(runID); err == nil {
			r.mu.RLock()
			st = r.st
			r.mu.RUnlock()
			params = map[string]bool{}
			for _, p := range st.params {
				params[p] = true
			}
		}
	}
	switch view {
	case "scope":
		sc := query.ScopeSchema(params)
		sc.AnyParam = true
		return sc
	case "capacitance":
		return query.CapacitanceSchema()
	case "nets":
		return query.NetSchema()
	case "subckts":
		return query.SubcktSchema()
	case "settings":
		return query.SettingsSchema()
	}
	if st != nil {
		return st.schema
	}
	sc := query.DeviceSchema(params)
	return sc
}

// Complete completes a query at a UTF-16 cursor (GET /query/complete).
func (s *Session) Complete(view, runID, q string, cursor int) api.QueryCompletion {
	schema := s.schema(view, runID)
	var st *store
	if r, err := s.doneRun(runID); err == nil {
		r.mu.RLock()
		st = r.st
		r.mu.RUnlock()
	}
	var lv *libView
	if view == "models" {
		if r, err := s.libraryRun(runID); err == nil {
			r.mu.RLock()
			lv = s.libViewOf(r)
			r.mu.RUnlock()
		}
	}
	values := func(ref query.Ref) []string {
		if lv != nil {
			return lv.values(ref.Field.Name)
		}
		if st == nil {
			return nil
		}
		switch ref.Field.Name {
		case "has", "changed":
			return st.params
		case "model", "net", "pin", "cell":
			return st.values(ref.Field.Name)
		}
		return nil
	}
	c := query.Complete(schema, q, byteOffset(q, cursor), values)
	start, end := utf16Range(q, c.Start, c.End)
	out := api.QueryCompletion{Start: start, End: end, Candidates: []api.QueryCandidate{}}
	for _, x := range c.Candidates {
		out.Candidates = append(out.Candidates, api.QueryCandidate{Text: x.Text, Kind: x.Kind, Doc: x.Doc})
	}
	return out
}

// values lists the distinct values of a text field (completion), most
// frequent first, at most 2,000.
func (st *store) values(field string) []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	counts := map[string]int{}
	for i := range st.rows {
		for _, e := range st.rows[i].sides {
			if e == nil {
				continue
			}
			switch field {
			case "model":
				counts[e.model]++
			case "cell":
				counts[e.cell]++
			default:
				for _, n := range e.nets {
					counts[n]++
				}
			}
		}
	}
	delete(counts, "")
	out := make([]string, 0, len(counts))
	for k := range counts {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if counts[out[i]] != counts[out[j]] {
			return counts[out[i]] > counts[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > 2000 {
		out = out[:2000]
	}
	return out
}

// maybeAutoRun starts the comparison of --run once both sides are
// loaded, s.mu held.
func (s *Session) maybeAutoRun() {
	if !s.autoRun {
		return
	}
	for _, sd := range s.sides {
		if sd.st.State != api.SideLoaded {
			if sd.st.State == api.SideError {
				s.autoRun = false
			}
			return
		}
	}
	s.autoRun = false
	if _, err := s.startRun(APIOptions(s.cfg.Options), s.cfg.Options); err != nil {
		return
	}
}

// WriteResult writes the full result of a run as compact JSON, as nvn
// compare --json does (specs/reports/exports.md#json).
func (s *Session) WriteResult(id string, w io.Writer) error {
	r, err := s.doneRun(id)
	if err != nil {
		return err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	bw := bufio.NewWriterSize(w, 1<<20)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r.res); err != nil {
		return err
	}
	return bw.Flush()
}
