package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/waiver"
)

// DeviceMatcher compiles queries of the Devices view against the rows
// of a result, as they are when it is called (the store is built on the
// first query), with no default status rule: query waivers use it, on
// the underlying statuses.
func DeviceMatcher(c *compare.Compare, nls [2]*ir.Netlist, res *compare.Result, pool *parallel.Pool) func(q string) (func(int) bool, error) {
	var once sync.Once
	var st *store
	return func(q string) (func(int) bool, error) {
		once.Do(func() { st = storeFor(c, nls, res, pool) })
		n, perr := query.Parse(q)
		if perr != nil {
			return nil, perr
		}
		if errs := query.Check(n, st.schema); len(errs) > 0 {
			return nil, &errs[0]
		}
		p, err := query.Compile(n, st.schema, st, query.Options{CaseSensitive: !st.fold})
		if err != nil {
			return nil, err
		}
		return func(i int) bool { return p(i) }, nil
	}
}

// ViewMatcher compiles a query as the Devices view applies it to a
// result after waivers: without a status clause only unwaived
// differences match. nvn compare --view and the exports of the UI use
// it, so that both keep the same rows.
func ViewMatcher(c *compare.Compare, nls [2]*ir.Netlist, res *compare.Result, pool *parallel.Pool) func(q string) (func(int) bool, error) {
	var once sync.Once
	var st *store
	return func(q string) (func(int) bool, error) {
		once.Do(func() { st = storeFor(c, nls, res, pool) })
		return st.match(q)
	}
}

// ApplyWaivers applies a waiver file to a classified result (stage 9);
// query waivers are evaluated like a query of the Devices view, on the
// underlying statuses. nvn compare and sessions use it.
func ApplyWaivers(c *compare.Compare, nls [2]*ir.Netlist, res *compare.Result, f *waiver.File, pool *parallel.Pool) {
	if f == nil || c.Fatal {
		return
	}
	waiver.Apply(res, f, DeviceMatcher(c, nls, res, pool), pool)
}

// runWaivers is the waiver file of a run and what loading it gave.
type runWaivers struct {
	path      string
	isDefault bool
	file      *waiver.File // nil when there is no file or it is invalid
	err       string
}

// defaultWaiversPath is the default waiver file of the loaded sides:
// WaiversDir/<A stem>-vs-<B stem>.toml with the stems of the first path
// of each side (REQ-CMP-071). s.mu is held.
func (s *Session) defaultWaiversPath() string {
	if s.cfg.WaiversDir == "" {
		return ""
	}
	var stems [2]string
	for i, sd := range s.sides {
		if len(sd.st.Paths) == 0 {
			return ""
		}
		base := filepath.Base(strings.TrimRight(sd.st.Paths[0], "/"))
		if ext := filepath.Ext(base); ext != "" && ext != base {
			base = strings.TrimSuffix(base, ext)
		}
		stems[i] = safeStem(base)
	}
	return filepath.Join(s.cfg.WaiversDir, stems[0]+"-vs-"+stems[1]+".toml")
}

// safeStem keeps a file stem usable as a file name.
func safeStem(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '/' || r == 0 || r < 0x20 {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "netlist"
	}
	return b.String()
}

// waiversPathLocked is the waiver file in use: the chosen one, else the
// default one of the sides. s.mu is held.
func (s *Session) waiversPathLocked() (path string, isDefault bool) {
	if s.waiversFile != "" {
		return s.waiversFile, false
	}
	return s.defaultWaiversPath(), true
}

// applyWaivers reads the run's waiver file and applies it to r.res
// (r.mu is held for writing). An unreadable or invalid file is reported
// in the waiver list and not applied.
func (s *Session) applyWaivers(r *run) {
	w := &r.waivers
	w.file, w.err = nil, ""
	if w.path == "" || r.res == nil {
		return
	}
	f, err := waiver.Load(w.path)
	if err != nil {
		w.err = err.Error()
		return
	}
	w.file = f
	if r.lib != nil {
		waiver.Apply(r.res, f, nil, s.cfg.Pool)
		return
	}
	ApplyWaivers(r.cmp, r.nls, r.res, f, s.cfg.Pool)
}

// rewaive re-classifies the runs that use a waiver file after it
// changed, and tells the UI (run.updated).
func (s *Session) rewaive(path string) {
	s.mu.Lock()
	runs := append([]*run{}, s.runs...)
	s.mu.Unlock()
	for _, r := range runs {
		r.mu.Lock()
		if r.state != "done" || r.res == nil || r.waivers.path != path {
			r.mu.Unlock()
			continue
		}
		s.classify(r)
		r.version++
		ev := api.RunEvent{Run: r.id, Version: r.version}
		r.mu.Unlock()
		s.mu.Lock()
		s.publish("run.updated", ev)
		s.mu.Unlock()
	}
}

// latestDone returns the latest finished run, or nil.
func (s *Session) latestDone() *run {
	s.mu.Lock()
	runs := append([]*run{}, s.runs...)
	s.mu.Unlock()
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		r.mu.RLock()
		done := r.state == "done" && r.res != nil
		r.mu.RUnlock()
		if done {
			return r
		}
	}
	return nil
}

// Waivers lists the waiver file of a run ("" = the latest run, or the
// file in use when there is no run) with the state of every waiver.
func (s *Session) Waivers(runID string) (api.WaiverList, error) {
	var r *run
	if runID != "" {
		var err error
		if r, err = s.doneRun(runID); err != nil {
			return api.WaiverList{}, err
		}
	} else {
		r = s.latestDone()
	}
	out := api.WaiverList{Waivers: []api.Waiver{}, Counts: map[string]int{}, Warnings: []string{}}
	if r == nil {
		s.mu.Lock()
		out.File, out.Default = s.waiversPathLocked()
		s.mu.Unlock()
		if out.File == "" {
			return out, nil
		}
		f, err := waiver.Load(out.File)
		if err != nil {
			out.Error = err.Error()
			return out, nil
		}
		out.Exists, out.Warnings = f.Exists, append(out.Warnings, f.Warnings...)
		for _, w := range f.Waivers {
			out.Waivers = append(out.Waivers, apiWaiver(&w))
		}
		return out, nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out.Run, out.File, out.Default, out.Error = r.id, r.waivers.path, r.waivers.isDefault, r.waivers.err
	f := r.waivers.file
	if f == nil {
		return out, nil
	}
	out.Exists, out.Warnings = f.Exists, append(out.Warnings, f.Warnings...)
	states := map[string]compare.WaiverState{}
	for _, st := range r.res.Waivers {
		states[st.ID] = st
	}
	for _, w := range f.Waivers {
		a := apiWaiver(&w)
		st := states[w.ID]
		a.Status, a.Message, a.Rows = st.Status, st.Message, st.Rows
		out.Counts[st.Status]++
		out.Waivers = append(out.Waivers, a)
	}
	return out, nil
}

func apiWaiver(w *waiver.Waiver) api.Waiver {
	a := api.Waiver{ID: w.ID, Query: w.Query, Param: w.Param, Reason: w.Reason, Created: w.Created, Line: w.Line}
	if w.Target != nil {
		a.Target = &api.WaiverTarget{Kind: w.Target.Kind, A: append([]string{}, w.Target.A...), B: append([]string{}, w.Target.B...),
			Section: w.Target.Section, Name: w.Target.Name, Ordinal: w.Target.Ordinal}
		var rs []string
		for _, b := range w.Target.Range {
			rs = append(rs, b[0]+"="+b[1])
		}
		a.Target.Range = strings.Join(rs, " ")
	}
	if w.Expect != nil {
		a.Expect = &api.WaiverExpect{A: w.Expect.A, B: w.Expect.B}
	}
	return a
}

// MarkExpected creates waivers for a device row (Mark as expected): one
// value-locked waiver per differing parameter of a parameter mismatch,
// else one waiver for the device pair. The file is created on the first
// waiver (REQ-CMP-071).
func (s *Session) MarkExpected(req api.MarkExpectedRequest) (api.WaiverList, error) {
	r, err := s.doneRun(req.Run)
	if err != nil {
		return api.WaiverList{}, err
	}
	if req.Library {
		return s.markLibrary(r, req)
	}
	if req.Setting {
		return s.markSetting(r, req)
	}
	r.mu.RLock()
	if req.Row < 0 || req.Row >= len(r.res.Devices) {
		r.mu.RUnlock()
		return api.WaiverList{}, errorf(404, "API-E-NOT-FOUND", "no device row %d", req.Row)
	}
	row := r.res.Devices[req.Row]
	path := r.waivers.path
	r.mu.RUnlock()
	switch {
	case path == "":
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVER-FILE", "no waiver file: choose one in the waivers panel")
	case row.Waived:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "this pair is already marked as expected")
	case row.UnderlyingStatus == diff.Identical:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "this pair is identical: there is nothing to mark")
	}
	s.waiverMu.Lock()
	defer s.waiverMu.Unlock()
	f, err := waiver.Load(path)
	if err != nil {
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVER-FILE", "%v", err)
	}
	t := &waiver.Target{Kind: waiver.KindDevice}
	if row.A != nil {
		t.A = []string{row.A.Path}
	}
	if row.B != nil {
		t.B = []string{row.B.Path}
	}
	created := s.cfg.Now().Format("2006-01-02")
	reason := strings.TrimSpace(req.Reason)
	var ws []waiver.Waiver
	if row.UnderlyingStatus == diff.Mismatch && len(row.Changed) > 0 {
		for _, p := range row.Changed {
			if hasParamWaiver(f, t, p) {
				continue
			}
			x := &waiver.Expect{}
			for _, pr := range row.Params {
				if strings.EqualFold(pr.Name, p) {
					x.A, x.B = waiver.ExpectText(pr.A), waiver.ExpectText(pr.B)
				}
			}
			ws = append(ws, waiver.Waiver{Target: t, Param: p, Expect: x, Reason: reason, Created: created})
		}
	} else {
		ws = append(ws, waiver.Waiver{Target: t, Reason: reason, Created: created})
	}
	if len(ws) == 0 {
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "every differing parameter already has a waiver; see the waivers panel")
	}
	if _, err := f.Add(ws...); err != nil {
		return api.WaiverList{}, errorf(500, "CMP-E-WAIVER-FILE", "cannot write %s: %v", path, err)
	}
	s.rewaive(path)
	return s.Waivers(r.id)
}

// markSetting writes a waiver for a settings row: an option or param
// target by its A name (B name for a B-only row), locked to the values
// of the run (specs/comparison/waivers.md#settings-targets).
func (s *Session) markSetting(r *run, req api.MarkExpectedRequest) (api.WaiverList, error) {
	r.mu.RLock()
	if r.lib != nil || req.Row < 0 || req.Row >= len(r.res.Settings) {
		r.mu.RUnlock()
		return api.WaiverList{}, errorf(404, "API-E-NOT-FOUND", "no settings row %d", req.Row)
	}
	row := r.res.Settings[req.Row]
	path := r.waivers.path
	r.mu.RUnlock()
	switch {
	case path == "":
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVER-FILE", "no waiver file: choose one in the waivers panel")
	case row.Waived:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "this setting is already marked as expected")
	case row.UnderlyingStatus == diff.Identical:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "this setting is identical: there is nothing to mark")
	case row.Ignored:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVED", "this setting is ignored: there is nothing to mark")
	}
	s.waiverMu.Lock()
	defer s.waiverMu.Unlock()
	f, err := waiver.Load(path)
	if err != nil {
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVER-FILE", "%v", err)
	}
	t := &waiver.Target{Kind: waiver.KindOption}
	if row.Kind == compare.SettingParam {
		t.Kind = "param"
	}
	if row.NameA != "" {
		t.A = []string{row.NameA}
	} else {
		t.B = []string{row.NameB}
	}
	text := func(v *compare.SettingValue, flag bool, name string) string {
		switch {
		case name == "":
			return ""
		case flag:
			return "flag"
		case v == nil:
			return ""
		case v.Num != nil:
			return waiver.ExpectText(*v.Num)
		}
		return v.Raw
	}
	w := waiver.Waiver{Target: t, Expect: &waiver.Expect{A: text(row.ValueA, row.FlagA, row.NameA), B: text(row.ValueB, row.FlagB, row.NameB)},
		Reason: strings.TrimSpace(req.Reason), Created: s.cfg.Now().Format("2006-01-02")}
	if _, err := f.Add(w); err != nil {
		return api.WaiverList{}, errorf(500, "CMP-E-WAIVER-FILE", "cannot write %s: %v", path, err)
	}
	s.rewaive(path)
	return s.Waivers(r.id)
}

func hasParamWaiver(f *waiver.File, t *waiver.Target, p string) bool {
	for _, w := range f.Waivers {
		if w.Target != nil && w.Target.Kind == waiver.KindDevice && strings.EqualFold(w.Param, p) &&
			strings.Join(w.Target.A, "\x00") == strings.Join(t.A, "\x00") && strings.Join(w.Target.B, "\x00") == strings.Join(t.B, "\x00") {
			return true
		}
	}
	return false
}

// activeWaiversPath is the waiver file of the latest run, else the file
// in use.
func (s *Session) activeWaiversPath() string {
	if r := s.latestDone(); r != nil {
		r.mu.RLock()
		defer r.mu.RUnlock()
		return r.waivers.path
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, _ := s.waiversPathLocked()
	return p
}

// editWaiver changes or deletes a waiver of the file in use.
func (s *Session) editWaiver(id string, edit func(f *waiver.File) error) (api.WaiverList, error) {
	path := s.activeWaiversPath()
	if path == "" {
		return api.WaiverList{}, errorf(404, "API-E-NOT-FOUND", "no waiver file")
	}
	s.waiverMu.Lock()
	f, err := waiver.Load(path)
	if err == nil {
		err = edit(f)
	}
	s.waiverMu.Unlock()
	switch {
	case errors.Is(err, waiver.ErrNotFound):
		return api.WaiverList{}, errorf(404, "API-E-NOT-FOUND", "no waiver %q in %s", id, path)
	case err != nil:
		return api.WaiverList{}, errorf(409, "CMP-E-WAIVER-FILE", "%v", err)
	}
	s.rewaive(path)
	return s.Waivers("")
}

// SetWaiverReason changes the reason of a waiver.
func (s *Session) SetWaiverReason(id string, p api.WaiverPatch) (api.WaiverList, error) {
	return s.editWaiver(id, func(f *waiver.File) error { return f.SetReason(id, strings.TrimSpace(p.Reason)) })
}

// DeleteWaiver deletes a waiver.
func (s *Session) DeleteWaiver(id string) (api.WaiverList, error) {
	return s.editWaiver(id, func(f *waiver.File) error { return f.Delete(id) })
}

// SetWaiversFile chooses the waiver file ("" = the default file of the
// sides) and re-applies the waivers of the kept runs.
func (s *Session) SetWaiversFile(req api.WaiverFileRequest) (api.WaiverList, error) {
	path := strings.TrimSpace(req.Path)
	if path != "" {
		if !filepath.IsAbs(path) {
			return api.WaiverList{}, errorf(400, "CMP-E-WAIVER-FILE", "give an absolute path")
		}
		path = filepath.Clean(path)
		if fi, err := os.Stat(path); err == nil && fi.IsDir() {
			return api.WaiverList{}, errorf(400, "CMP-E-WAIVER-FILE", "%s is a folder", path)
		}
		if _, err := waiver.Load(path); err != nil {
			return api.WaiverList{}, errorf(400, "CMP-E-WAIVER-FILE", "%v", err)
		}
	}
	s.mu.Lock()
	s.waiversFile = path
	newPath, isDefault := s.waiversPathLocked()
	runs := append([]*run{}, s.runs...)
	s.mu.Unlock()
	for _, r := range runs {
		r.mu.Lock()
		r.waivers.path, r.waivers.isDefault = newPath, isDefault
		r.mu.Unlock()
	}
	s.rewaive(newPath)
	return s.Waivers("")
}
