package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/server/api"
)

// parseKey identifies the comparison options that act while reading.
func parseKey(o *compare.Options) string {
	return fmt.Sprintf("%s|%g|%d", o.ParasiticResistors, o.MinCap, o.TopContributors)
}

// readOptions are the reading options of a side, s.mu held.
func (s *Session) readOptions(sd *side, co *compare.Options) (parse.Options, error) {
	po := s.cfg.BaseParse(sd.id)
	po.Side = sd.id
	po.Entries = append([]string{}, sd.st.Paths...)
	if sd.entries != nil {
		po.Entries = append([]string{}, sd.entries...)
	}
	if d := sd.st.Dialect; d != "" && d != "auto" {
		dd, ok := ir.ParseDialect(d)
		if !ok {
			return po, errorf(400, "API-E-BAD-REQUEST", "unknown dialect %q (expected auto, spice, hspice, eldo, cdl, spectre, dspf or spef)", d)
		}
		po.Dialect = dd
	} else {
		po.Dialect = ""
	}
	po.IncludePaths = append(append([]string{}, po.IncludePaths...), sd.st.IncludePaths...)
	po.Recursive = sd.st.Recursive
	po.Prelude = nil
	if p, err := s.writePrelude(sd); err != nil {
		return po, err
	} else if p != "" {
		po.Prelude = []string{p}
	}
	co.ApplyToParse(&po)
	po.Pool = s.cfg.Pool
	return po, nil
}

// Load loads a side from paths on the file system and returns the job.
func (s *Session) Load(letter string, req api.LoadRequest) (string, error) {
	return s.load(letter, req, "path")
}

func (s *Session) load(letter string, req api.LoadRequest, source string) (string, error) {
	i, err := sideIndex(letter)
	if err != nil {
		return "", err
	}
	var paths []string
	for _, p := range req.Paths {
		if p = strings.TrimSpace(p); p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return "", errorf(400, "API-E-BAD-REQUEST", "no path given")
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return "", errorf(400, "IN-E-NOT-FOUND", "%s: cannot read: %v", p, unwrap(err))
		}
	}
	// Validate before changing the side: a refused request leaves it as
	// it was.
	if err := checkDialect(req.Dialect); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sd := s.sides[i]
	sd.epoch++
	sd.st.Paths, sd.st.Source = paths, source
	sd.st.Dialect, sd.st.Top, sd.st.Recursive = req.Dialect, req.Top, req.Recursive
	sd.st.IncludePaths = append([]string{}, req.IncludePaths...)
	sd.entries, sd.ignored = nil, map[string]bool{}
	if source == "path" {
		s.remember(paths...)
	}
	return s.startLoad(sd)
}

// checkDialect validates a dialect choice ("" and "auto" detect it).
func checkDialect(d string) error {
	if d == "" || d == "auto" {
		return nil
	}
	if _, ok := ir.ParseDialect(d); !ok {
		return errorf(400, "API-E-BAD-REQUEST", "unknown dialect %q (expected auto, spice, hspice, eldo, cdl, spectre, dspf or spef)", d)
	}
	return nil
}

func unwrap(err error) error {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err
	}
	return err
}

// remember records recently loaded paths (last 20), s.mu held.
func (s *Session) remember(paths ...string) {
	for _, p := range paths {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		out := []string{p}
		for _, r := range s.recent {
			if r != p && len(out) < config.MaxRecent {
				out = append(out, r)
			}
		}
		s.recent = out
	}
	s.saveState()
}

// startLoad starts the loading job of a side, s.mu held.
func (s *Session) startLoad(sd *side) (string, error) {
	co := s.parseOptions()
	po, err := s.readOptions(sd, &co)
	if err != nil {
		return "", err
	}
	if sd.cancel != nil {
		sd.cancel()
	}
	j := s.newJob("load-" + sd.letter)
	sd.cancel = j.cancel
	sd.st.State, sd.st.Job, sd.st.Error = api.SideLoading, j.pub.ID, nil
	s.publish("side.changed", api.SideEvent{Side: sd.letter, State: sd.st.State})
	top := sd.st.Top
	key := parseKey(&co)
	go func() {
		nl, sum, err := s.read(j, po, co, top, sd)
		s.mu.Lock()
		defer s.mu.Unlock()
		if sd.st.Job != j.pub.ID {
			// Replaced by a newer load: drop this one.
			j.finish(context.Canceled)
			return
		}
		sd.st.Job, sd.cancel = "", nil
		switch {
		case err == nil:
			sd.nl, sd.parseKey, sd.loadedAt = nl, key, s.cfg.Now()
			sd.st.State, sd.st.Summary, sd.st.Error = api.SideLoaded, sum, nil
			sd.st.Generation++
			sd.modTimes = modTimes(nl)
		case j.ctx.Err() != nil:
			// Cancelled: keep what was loaded before.
			if sd.nl != nil {
				sd.st.State = api.SideLoaded
			} else if len(sd.st.Paths) > 0 {
				sd.st.State = api.SidePending
			} else {
				sd.st.State = api.SideEmpty
			}
		default:
			sd.nl, sd.st.Summary = nil, nil
			sd.st.State = api.SideError
			sd.st.Error = &api.ErrorDetail{Code: "IN-E-LOAD", Message: err.Error()}
			if e, ok := err.(*Error); ok {
				sd.st.Error.Code = e.Code
			}
			sd.st.Generation++
		}
		s.publish("side.changed", api.SideEvent{Side: sd.letter, State: sd.st.State})
		j.finish(err)
		s.maybeAutoRun()
	}()
	return j.pub.ID, nil
}

// parseOptions are the comparison options sides are read with: those of
// the latest run, else the initial ones. s.mu held.
func (s *Session) parseOptions() compare.Options {
	if len(s.runs) > 0 {
		return s.runs[len(s.runs)-1].cmpOptions
	}
	return s.cfg.Options
}

func modTimes(nl *ir.Netlist) map[string]time.Time {
	m := map[string]time.Time{}
	for _, f := range nl.Files {
		m[f.Path] = f.ModTime
	}
	return m
}

// read parses a side and builds its summary (runs in the job goroutine).
func (s *Session) read(j *job, po parse.Options, co compare.Options, top string, sd *side) (*ir.Netlist, *api.SideSummary, error) {
	start := s.cfg.Now()
	po.Ctx, po.Progress = j.ctx, j.progress
	j.stage("loading")
	nl := parse.Load(po)
	if err := j.ctx.Err(); err != nil {
		return nil, nil, err
	}
	for _, d := range nl.Diags {
		if d.Code == "IN-E-NOT-FOUND" || d.Code == "IN-E-BINARY" {
			where := ""
			if d.Loc != nil {
				where = nl.FormatLoc(*d.Loc) + ": "
			}
			return nil, nil, errorf(400, d.Code, "%s%s", where, d.Message)
		}
	}
	// The Parameters prelude is not a netlist: a side needs an entry file.
	entries := 0
	for _, f := range nl.Files {
		if f.IsEntry() {
			entries++
		}
	}
	if entries == 0 {
		return nil, nil, errorf(400, "IN-E-NOT-FOUND", "no netlist found")
	}
	j.stage("elaborating")
	eo := elaborateOptions(&co, &po, top, s.cfg.Pool)
	d := elab.Elaborate(nl, eo)
	if err := j.ctx.Err(); err != nil {
		return nil, nil, err
	}
	sum := s.summary(nl, d, sd)
	if roots := elab.NoTop(nl, eo); roots != nil {
		sum.NoTop, sum.RootCells = true, roots
	}
	sum.LoadMillis = s.cfg.Now().Sub(start).Milliseconds()
	return nl, sum, nil
}

// summary builds the side summary (specs/input/sources.md#side-summary).
func (s *Session) summary(nl *ir.Netlist, d *elab.Design, sd *side) *api.SideSummary {
	sum := &api.SideSummary{EntryFiles: []string{}, Roots: []string{}, Dialects: []string{}, TopCandidates: []string{},
		LoadedAt: s.cfg.Now().UTC().Format(time.RFC3339)}
	dialects := map[string]bool{}
	for _, f := range nl.Files {
		if f.Resolution == ir.ResolutionPrelude {
			continue // the Parameters text is not part of the netlist
		}
		sum.Files++
		sum.Size += f.Size
		dialects[string(f.Dialect)] = true
		if f.IsEntry() {
			sum.EntryFiles = append(sum.EntryFiles, f.Path)
			if sum.Entry == "" {
				sum.Entry, sum.EntryName = f.Path, filepath.Base(f.Path)
				sum.Dialect, sum.Confidence = string(f.Dialect), string(f.Confidence)
			}
		}
	}
	for k := range dialects {
		sum.Dialects = append(sum.Dialects, k)
	}
	sort.Strings(sum.Dialects)
	for _, f := range nl.Folders {
		for _, ff := range f.Files {
			if ff.Role == "entry" {
				sum.Roots = append(sum.Roots, ff.Path)
			}
		}
	}
	sum.Devices, sum.Nets, sum.Subckts = len(d.Devices), len(d.Nets), len(nl.Subckts)
	// A side is flat when its top cell instantiates no subcircuit: the
	// per-subcircuit mode is then refused (REQ-CMP-021).
	sum.Flat = d.Stats.Instances == 0
	sum.Top, sum.TopReason = d.Top, d.TopReason
	sum.RootCells = []string{}
	for _, sc := range nl.Subckts {
		sum.TopCandidates = append(sum.TopCandidates, sc.Name)
	}
	sort.Strings(sum.TopCandidates)
	sum.Includes = len(nl.Includes)
	for _, inc := range nl.Includes {
		if missing(inc.Status) && !sd.ignored[inc.Path] {
			sum.MissingIncludes++
		}
	}
	count := func(ds []ir.Diagnostic) {
		for _, x := range ds {
			switch x.Severity {
			case ir.SevError:
				sum.Errors++
			case ir.SevWarning:
				sum.Warnings++
			default:
				sum.Infos++
			}
			if x.Code == "RES-W-MEMORY" {
				sum.Memory = x.Message
			}
		}
	}
	count(nl.Diags)
	count(d.Diags.List)
	walk := func(p *ir.Parasitics) {
		if p == nil {
			return
		}
		sum.Parasitics.BySection += p.Endpoints.Section
		sum.Parasitics.ByNaming += p.Endpoints.Naming
		sum.Parasitics.ByNetwork += p.Endpoints.Network
		sum.Parasitics.FoldedResistors += p.Resistors
		sum.Parasitics.DroppedCaps += p.BelowMinCap
	}
	walk(nl.Top.Parasitics)
	for _, sc := range nl.Subckts {
		walk(sc.Parasitics)
	}
	return sum
}

func missing(st ir.IncludeStatus) bool {
	switch st {
	case ir.IncOK, ir.IncDuplicate, ir.IncSkipped, ir.IncAHDL:
		return false
	}
	return true
}

// Paste loads netlist text: it is written to the private temporary
// directory and read from there.
func (s *Session) Paste(letter string, req api.PasteRequest) (string, error) {
	if _, err := sideIndex(letter); err != nil {
		return "", err
	}
	if strings.TrimSpace(req.Text) == "" {
		return "", errorf(400, "API-E-BAD-REQUEST", "the pasted text is empty")
	}
	dir, err := s.NewUploadDir(letter)
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "pasted.sp")
	if err := os.WriteFile(p, []byte(req.Text), 0o600); err != nil {
		return "", errorf(500, "API-E-INTERNAL", "cannot write the pasted text: %v", err)
	}
	return s.load(letter, api.LoadRequest{Paths: []string{p}, Dialect: req.Dialect}, "paste")
}

// NewUploadDir creates a directory in the private temporary directory for
// an upload or pasted text.
func (s *Session) NewUploadDir(letter string) (string, error) {
	if s.cfg.TmpDir == "" {
		return "", errorf(500, "API-E-INTERNAL", "no temporary directory")
	}
	s.mu.Lock()
	s.upload++
	n := s.upload
	s.mu.Unlock()
	dir := filepath.Join(s.cfg.TmpDir, "side-"+letter+"-"+strconv.Itoa(n))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errorf(500, "API-E-INTERNAL", "cannot create %s: %v", dir, err)
	}
	return dir, nil
}

// LoadUpload loads a side from an upload directory written by the server.
func (s *Session) LoadUpload(letter, dir string, single string) (string, error) {
	p := dir
	if single != "" {
		p = single
	}
	return s.load(letter, api.LoadRequest{Paths: []string{p}, Recursive: true}, "upload")
}

// Patch changes the reading choices of a side and reloads it when needed.
func (s *Session) Patch(letter string, p api.SidePatch) (string, error) {
	i, err := sideIndex(letter)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sd := s.sides[i]
	if len(sd.st.Paths) == 0 {
		return "", errorf(409, "API-E-CONFLICT", "side %s is not loaded", strings.ToUpper(letter))
	}
	// Validate everything before changing the side.
	if p.Dialect != nil {
		if err := checkDialect(*p.Dialect); err != nil {
			return "", err
		}
	}
	if p.EntryFiles != nil && len(*p.EntryFiles) == 0 {
		return "", errorf(400, "API-E-BAD-REQUEST", "select at least one entry file")
	}
	sd.epoch++
	reload := false
	if p.Dialect != nil && *p.Dialect != sd.st.Dialect {
		sd.st.Dialect, reload = *p.Dialect, true
	}
	if p.Top != nil && *p.Top != sd.st.Top {
		sd.st.Top, reload = *p.Top, true
	}
	if p.IncludePaths != nil {
		sd.st.IncludePaths, reload = append([]string{}, (*p.IncludePaths)...), true
	}
	if p.EntryFiles != nil {
		sd.entries, reload = append([]string{}, (*p.EntryFiles)...), true
	}
	if p.Prelude != nil && *p.Prelude != sd.st.Prelude {
		sd.st.Prelude, reload = *p.Prelude, true
	}
	if p.IgnoreIncludes != nil {
		for _, w := range *p.IgnoreIncludes {
			sd.ignored[w] = true
		}
		if sd.nl != nil && sd.st.Summary != nil && !reload {
			n := 0
			for _, inc := range sd.nl.Includes {
				if missing(inc.Status) && !sd.ignored[inc.Path] {
					n++
				}
			}
			sum := *sd.st.Summary
			sum.MissingIncludes = n
			sd.st.Summary = &sum
			s.publish("side.changed", api.SideEvent{Side: sd.letter, State: sd.st.State})
		}
	}
	if !reload {
		return "", nil
	}
	return s.startLoad(sd)
}

// Unload empties a side.
func (s *Session) Unload(letter string) error {
	i, err := sideIndex(letter)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sd := s.sides[i]
	if sd.cancel != nil {
		sd.cancel()
	}
	gen, epoch := sd.st.Generation+1, sd.epoch+1
	*sd = side{id: sd.id, letter: sd.letter, ignored: map[string]bool{}, epoch: epoch,
		st: api.Side{State: api.SideEmpty, Paths: []string{}, IncludePaths: []string{}, Generation: gen}}
	s.publish("side.changed", api.SideEvent{Side: sd.letter, State: api.SideEmpty})
	return nil
}

// Swap exchanges A and B, with their dialect and top-cell choices.
func (s *Session) Swap() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, b := s.sides[0], s.sides[1]
	if a.st.Job != "" || b.st.Job != "" {
		return errorf(409, "API-E-CONFLICT", "wait for loading to end before swapping")
	}
	a.st, b.st = b.st, a.st
	a.nl, b.nl = b.nl, a.nl
	a.parseKey, b.parseKey = b.parseKey, a.parseKey
	a.ignored, b.ignored = b.ignored, a.ignored
	a.entries, b.entries = b.entries, a.entries
	a.loadedAt, b.loadedAt = b.loadedAt, a.loadedAt
	a.modTimes, b.modTimes = b.modTimes, a.modTimes
	a.epoch, b.epoch = max(a.epoch, b.epoch)+1, max(a.epoch, b.epoch)+1
	// A netlist knows its side; the generations change so that the
	// result is invalidated.
	for _, sd := range []*side{a, b} {
		if sd.nl != nil {
			sd.nl = withSide(sd.nl, sd.id)
		}
		sd.st.Generation = max(a.st.Generation, b.st.Generation) + 1
		s.publish("side.changed", api.SideEvent{Side: sd.letter, State: sd.st.State})
	}
	return nil
}

// withSide returns a shallow copy of a netlist with another side.
func withSide(nl *ir.Netlist, id ir.Side) *ir.Netlist {
	c := *nl
	c.Side = id
	diags := make([]ir.Diagnostic, len(nl.Diags))
	for i, d := range nl.Diags {
		d.Side = id
		diags[i] = d
	}
	c.Diags = diags
	return &c
}

// netlist returns the loaded netlist of a side.
func (s *Session) netlist(letter string) (*ir.Netlist, *side, error) {
	i, err := sideIndex(letter)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sd := s.sides[i]
	if sd.nl == nil {
		return nil, nil, errorf(409, "API-E-CONFLICT", "side %s is not loaded", strings.ToUpper(letter))
	}
	return sd.nl, sd, nil
}

// Includes returns the include tree of a side (REQ-INC-008).
func (s *Session) Includes(letter string) (api.IncludeTree, error) {
	nl, sd, err := s.netlist(letter)
	if err != nil {
		return api.IncludeTree{}, err
	}
	s.mu.Lock()
	ignored := map[string]bool{}
	for k := range sd.ignored {
		ignored[k] = true
	}
	s.mu.Unlock()
	t := api.IncludeTree{Roots: []api.IncludeNode{}, Ignored: []api.IgnoredFile{}}
	byFile := map[ir.FileID][]ir.Include{}
	for _, inc := range nl.Includes {
		byFile[inc.At.File] = append(byFile[inc.At.File], inc)
	}
	seen := map[ir.FileID]bool{}
	var node func(f *ir.File, status string, depth int) api.IncludeNode
	node = func(f *ir.File, status string, depth int) api.IncludeNode {
		n := api.IncludeNode{Path: f.Path, Written: f.Path, Dialect: string(f.Dialect), Size: f.Size, Status: status,
			Mode: string(f.Mode), Children: []api.IncludeNode{}}
		if seen[f.ID] || depth > 64 {
			return n
		}
		seen[f.ID] = true
		for _, inc := range byFile[f.ID] {
			at := fmt.Sprintf("%s:%d", filepath.Base(f.Path), inc.At.Line)
			if inc.File != ir.NoFile && int(inc.File) < len(nl.Files) && inc.Status == ir.IncOK {
				c := node(nl.Files[inc.File], "ok", depth+1)
				c.Written, c.Section, c.At = inc.Path, inc.Section, at
				n.Children = append(n.Children, c)
				continue
			}
			st := string(inc.Status)
			if missing(inc.Status) && ignored[inc.Path] {
				st = "ignored"
			}
			c := api.IncludeNode{Path: inc.Path, Written: inc.Path, Section: inc.Section, Status: st, At: at, Children: []api.IncludeNode{}}
			if inc.File != ir.NoFile && int(inc.File) < len(nl.Files) {
				f := nl.Files[inc.File]
				c.Path, c.Dialect, c.Size, c.Mode = f.Path, string(f.Dialect), f.Size, string(f.Mode)
			}
			n.Children = append(n.Children, c)
		}
		return n
	}
	for _, f := range nl.Files {
		if f.IsEntry() {
			t.Roots = append(t.Roots, node(f, "entry", 0))
		}
	}
	for _, fo := range nl.Folders {
		for _, ff := range fo.Files {
			if ff.Role == "ignored" {
				t.Ignored = append(t.Ignored, api.IgnoredFile{Path: ff.Path, Reason: ff.Reason})
			}
		}
	}
	return t, nil
}

// Diagnostics returns a page of the diagnostics of a side.
func (s *Session) Diagnostics(letter string, offset, limit int, severity string) (api.DiagnosticPage, error) {
	nl, _, err := s.netlist(letter)
	if err != nil {
		return api.DiagnosticPage{}, err
	}
	page := api.DiagnosticPage{Rows: []api.Diagnostic{}}
	for _, d := range nl.Diags {
		if severity != "" && string(d.Severity) != severity {
			continue
		}
		if page.Total >= offset && len(page.Rows) < limit {
			page.Rows = append(page.Rows, diagnostic(nl, d))
		}
		page.Total++
	}
	return page, nil
}

func diagnostic(nl *ir.Netlist, d ir.Diagnostic) api.Diagnostic {
	out := api.Diagnostic{Code: d.Code, Severity: api.Severity(d.Severity), Message: d.Message, Location: "-"}
	if d.Loc != nil && d.Loc.Valid() {
		out.File = nl.FilePath(d.Loc.File)
		out.Line = int(d.Loc.Line)
		out.Location = fmt.Sprintf("%s:%d:%d", filepath.Base(out.File), d.Loc.Line, d.Loc.Col)
	}
	return out
}

// Recent returns the recently loaded paths.
func (s *Session) Recent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.recent...)
}
