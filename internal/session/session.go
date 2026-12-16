// Package session holds the state of an interactive nvn session: the two
// sides, the jobs that load and compare them, and the comparison results
// with their device store (specs/api/http-api.md). The HTTP server is a
// thin layer over it.
package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/config"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/export"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/parse"
	"github.com/florian-devin/nvn/internal/server/api"
)

// Config configures a session.
type Config struct {
	Version string
	Pool    *parallel.Pool
	// TmpDir is the private temporary directory (uploads, pasted text).
	TmpDir string
	// BaseParse returns the reading options of a side given on the
	// command line (defines, netlist options, memory limit); the session
	// sets the entries, dialect, include paths and pool.
	BaseParse func(side ir.Side) parse.Options
	// Options are the initial comparison options (all configuration
	// layers and the command line, REQ-CFG-001).
	Options compare.Options
	// WorkersSource, MemoryLimit and MemorySource describe the resources
	// in use, for exports.
	WorkersSource string
	MemoryLimit   uint64
	MemorySource  string
	// State is what nvn remembers between sessions (recent paths, last
	// preset); nil keeps nothing.
	State *config.State
	// ConfigFile is the user config file the Settings dialog saves to
	// (--config, else ~/.config/nvn/config.toml); "" when unknown.
	ConfigFile string
	// WaiversFile is the waiver file given with --waivers ("" = the
	// default file of the sides in WaiversDir, REQ-CMP-071).
	WaiversFile string
	// WaiversDir is the folder of the default waiver files
	// (~/.local/nvn/waivers); "" disables them.
	WaiversDir string
	// Presets are the presets offered in the UI; nil is the built-in
	// presets, which cannot be extended.
	Presets PresetStore
	// ProgressEvery is the interval of job.progress events (default
	// 250 ms, REQ-GEN-025).
	ProgressEvery time.Duration
	// Now returns the current time (tests).
	Now func() time.Time
}

// Event is a server-sent event.
type Event struct {
	Name string
	Data any
}

// Error is an error with an API code.
type Error struct {
	Status  int
	Code    string
	Message string
	// Details are extra fields of the error body (api.ErrorDetail).
	Details map[string]string
}

func (e *Error) Error() string { return e.Message }

func errorf(status int, code, format string, a ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, a...)}
}

// Session is the state of one nvn process.
type Session struct {
	cfg Config

	// presetMu serialises preset saves, waiverMu waiver file edits.
	presetMu sync.Mutex
	waiverMu sync.Mutex
	// digests caches the SHA-256 of input files for exports.
	digests export.Digests
	// settingsMu serialises edits of the user config.
	settingsMu sync.Mutex
	// waiversFile is the waiver file chosen with --waivers or in the UI
	// ("" = default); guarded by mu.
	waiversFile string

	mu    sync.Mutex
	sides [2]*side
	// prelude is the Parameters text for both sides; preludes counts the
	// prelude files written, preludeDir holds them without TmpDir.
	prelude    string
	preludes   int
	preludeDir string
	jobs       map[string]*job
	runs       []*run // the latest two, oldest first
	pending    []*run // runs started, the latest four
	nextJob    int
	nextRun    int
	recent     []string
	// lastPreset is the preset of the latest comparison (state file).
	lastPreset string
	state      stateWriter
	subs       map[chan Event]struct{}
	upload     int
	// autoRun starts a comparison when both sides are loaded (--run).
	autoRun bool
}

// side is the state of one side.
type side struct {
	id     ir.Side
	letter string
	st     api.Side
	nl     *ir.Netlist
	// epoch increases with every change of the side's inputs or state
	// (load, patch, unload, swap): a comparison that re-read the side
	// stores its netlist back only when the epoch did not change.
	epoch int
	// browse caches the elaborated side of Browse devices.
	browse *sideBrowse
	// parseKey is the reading options key the netlist was read with.
	parseKey string
	ignored  map[string]bool
	entries  []string // selected entry files, nil = discovery
	cancel   context.CancelFunc
	loadedAt time.Time
	// preludeText and preludePath are the last prelude written for the
	// side (Parameters of the Load screen).
	preludeText string
	preludePath string
	modTimes    map[string]time.Time
	// lib is the side read in library mode (sections, library runs).
	lib *sideLibrary
}

// New creates a session.
func New(cfg Config) *Session {
	if cfg.Pool == nil {
		cfg.Pool = parallel.New(1)
	}
	if cfg.ProgressEvery <= 0 {
		cfg.ProgressEvery = 250 * time.Millisecond
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.BaseParse == nil {
		cfg.BaseParse = func(s ir.Side) parse.Options {
			o := parse.DefaultOptions()
			o.Side = s
			return o
		}
	}
	s := &Session{cfg: cfg, jobs: map[string]*job{}, subs: map[chan Event]struct{}{}, waiversFile: cfg.WaiversFile}
	if cfg.State != nil {
		s.recent = append([]string{}, cfg.State.RecentPaths...)
		s.lastPreset = cfg.State.LastPreset
	}
	for i, id := range []ir.Side{ir.SideA, ir.SideB} {
		s.sides[i] = &side{id: id, letter: string("ab"[i]), ignored: map[string]bool{},
			st: api.Side{State: api.SideEmpty, Paths: []string{}, IncludePaths: []string{}}}
	}
	return s
}

// Workers is the number of workers.
func (s *Session) Workers() int { return s.cfg.Pool.Workers() }

// InitialOptions are the comparison options the session started with.
func (s *Session) InitialOptions() api.CompareOptions { return APIOptions(s.cfg.Options) }

// SetAutoRun makes the session compare as soon as both sides are loaded.
func (s *Session) SetAutoRun(on bool) {
	s.mu.Lock()
	s.autoRun = on
	s.mu.Unlock()
}

// AutoRun reports whether --run was given.
func (s *Session) AutoRun() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.autoRun
}

// Subscribe returns a channel of events and a function to stop.
func (s *Session) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

// publish sends an event to every subscriber; slow subscribers miss
// events rather than block the engine. s.mu must be held.
func (s *Session) publish(name string, data any) {
	for ch := range s.subs {
		select {
		case ch <- Event{Name: name, Data: data}:
		default:
		}
	}
}

func sideIndex(letter string) (int, error) {
	switch letter {
	case "a":
		return 0, nil
	case "b":
		return 1, nil
	}
	return 0, errorf(404, "API-E-NOT-FOUND", "no side %q (expected a or b)", letter)
}

// Sides returns the state of both sides.
func (s *Session) Sides() api.Sides {
	s.mu.Lock()
	defer s.mu.Unlock()
	return api.Sides{A: s.sides[0].public(), B: s.sides[1].public()}
}

func (sd *side) public() api.Side {
	st := sd.st
	st.Paths = append([]string{}, st.Paths...)
	st.IncludePaths = append([]string{}, st.IncludePaths...)
	return st
}

// Side returns the state of one side.
func (s *Session) Side(letter string) (api.Side, error) {
	i, err := sideIndex(letter)
	if err != nil {
		return api.Side{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sides[i].public(), nil
}

// LatestRun returns the latest run ID, nil when none.
func (s *Session) LatestRun() *string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.runs) == 0 {
		return nil
	}
	id := s.runs[len(s.runs)-1].id
	return &id
}

// ---- jobs ----

type job struct {
	s        *Session
	pub      api.Job
	started  time.Time
	cancel   context.CancelFunc
	ctx      context.Context
	progress *parse.Progress
	done     chan struct{}
}

func (s *Session) newJob(kind string) *job {
	s.nextJob++
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{s: s, started: s.cfg.Now(), ctx: ctx, cancel: cancel, progress: &parse.Progress{}, done: make(chan struct{}),
		pub: api.Job{ID: "j" + strconv.Itoa(s.nextJob), Kind: kind, State: "running", Stage: "loading"}}
	s.jobs[j.pub.ID] = j
	// Keep the last 32 jobs.
	if len(s.jobs) > 32 {
		oldest := ""
		for id, o := range s.jobs {
			if o.pub.State != "running" && (oldest == "" || o.started.Before(s.jobs[oldest].started)) {
				oldest = id
			}
		}
		delete(s.jobs, oldest)
	}
	go j.tick()
	return j
}

// snapshot returns the public state; s.mu must be held.
func (j *job) snapshot() api.Job {
	p := j.pub
	p.Files, p.FilesDone = j.progress.Files.Load(), j.progress.FilesDone.Load()
	p.Bytes, p.BytesDone = j.progress.Bytes.Load(), j.progress.BytesDone.Load()
	p.ElapsedMillis = j.s.cfg.Now().Sub(j.started).Milliseconds()
	return p
}

// tick publishes job.progress until the job ends (REQ-GEN-025).
func (j *job) tick() {
	t := time.NewTicker(j.s.cfg.ProgressEvery)
	defer t.Stop()
	for {
		select {
		case <-j.done:
			return
		case <-t.C:
			j.s.mu.Lock()
			if j.pub.State == "running" {
				j.s.publish("job.progress", j.snapshot())
			}
			j.s.mu.Unlock()
		}
	}
}

func (j *job) stage(name string) {
	j.s.mu.Lock()
	j.pub.Stage = name
	j.s.publish("job.progress", j.snapshot())
	j.s.mu.Unlock()
}

// finish ends the job; s.mu must be held.
func (j *job) finish(err error) {
	switch {
	case err == nil:
		j.pub.State = "done"
		j.s.publish("job.done", j.snapshot())
	case errors.Is(err, context.Canceled):
		j.pub.State = "cancelled"
		j.s.publish("job.failed", j.snapshot())
	default:
		j.pub.State = "failed"
		d := &api.ErrorDetail{Code: "API-E-JOB", Message: err.Error()}
		var e *Error
		if errors.As(err, &e) {
			d.Code = e.Code
		}
		j.pub.Error = d
		j.s.publish("job.failed", j.snapshot())
	}
	close(j.done)
	j.cancel()
}

// Job returns the state of a job.
func (s *Session) Job(id string) (api.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	if !ok {
		return api.Job{}, errorf(404, "API-E-NOT-FOUND", "no job %q", id)
	}
	return j.snapshot(), nil
}

// Cancel cancels a job; the previous state of its side or result stays.
func (s *Session) Cancel(id string) error {
	s.mu.Lock()
	j, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return errorf(404, "API-E-NOT-FOUND", "no job %q", id)
	}
	j.cancel()
	return nil
}

// Wait waits for a job to end (tests and --run).
func (s *Session) Wait(id string) api.Job {
	s.mu.Lock()
	j, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return api.Job{}
	}
	<-j.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return j.snapshot()
}

// Close cancels every running job.
func (s *Session) Close() {
	s.mu.Lock()
	for _, j := range s.jobs {
		j.cancel()
	}
	dir := s.preludeDir
	s.mu.Unlock()
	s.state.wg.Wait()
	// Prelude files without a private temporary directory (which the
	// caller removes) live in a directory of their own.
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

// errCancelled stops a comparison between stages.
var errCancelled = context.Canceled

// elaborateOptions are the elaboration options of a side summary.
func elaborateOptions(o *compare.Options, po *parse.Options, top string, pool *parallel.Pool) elab.Options {
	x := elab.DefaultOptions()
	x.Top, x.ApplyScale, x.ExcludeSources, x.Pool = top, o.ApplyScale, o.ExcludeSources, pool
	x.TopContrib = o.TopContributors
	x.BlackboxCells = po.BlackboxCells
	x.PinSwap, _ = classify.ParsePinSwap(po.PinSwap) // validated when set
	x.Rules = po.TypeRules()
	return x
}

type elabDesign = elab.Design
