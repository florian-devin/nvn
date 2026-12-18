package cli

import (
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/parse"
)

// progressInterval is the longest time between two progress lines.
const progressInterval = 5 * time.Second

// progressLine is one line of --progress json (REQ-CLI-027).
type progressLine struct {
	Progress struct {
		Stage     string `json:"stage"`
		Files     int64  `json:"files,omitempty"`
		FilesDone int64  `json:"files_done,omitempty"`
		Bytes     int64  `json:"bytes,omitempty"`
		BytesDone int64  `json:"bytes_done,omitempty"`
		ElapsedMS int64  `json:"elapsed_ms"`
		// ExitCode is the exit code of the command, on the done line.
		ExitCode *int `json:"exit_code,omitempty"`
	} `json:"progress"`
}

// progressReporter writes a JSON line on standard error when a stage
// starts and every progressInterval while it runs, so that a script or an
// AI agent can tell a long run from a stuck one. A nil reporter does
// nothing.
type progressReporter struct {
	mu    sync.Mutex
	w     io.Writer
	start time.Time
	stage string
	read  *parse.Progress
	code  *int
	stop  chan struct{}
	done  sync.WaitGroup
}

// newProgress returns a reporter when --progress json is given.
func newProgress(env Env, o options) *progressReporter {
	if o.progress != "json" {
		return nil
	}
	p := &progressReporter{w: env.Stderr, start: time.Now(), stop: make(chan struct{})}
	p.done.Add(1)
	go func() {
		defer p.done.Done()
		t := time.NewTicker(progressInterval)
		defer t.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-t.C:
				p.mu.Lock()
				p.write()
				p.mu.Unlock()
			}
		}
	}()
	return p
}

// Stage starts a stage; read, when set, counts the files and bytes read.
func (p *progressReporter) Stage(stage string, read *parse.Progress) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage, p.read = stage, read
	p.write()
}

// Stop ends the reporter after a last "done" line with the exit code.
func (p *progressReporter) Stop(code int) {
	if p == nil {
		return
	}
	close(p.stop)
	p.done.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage, p.read, p.code = "done", nil, &code
	p.write()
}

func (p *progressReporter) write() {
	if p.stage == "" {
		return
	}
	var l progressLine
	l.Progress.Stage = p.stage
	l.Progress.ElapsedMS = time.Since(p.start).Milliseconds()
	l.Progress.ExitCode = p.code
	if r := p.read; r != nil {
		l.Progress.Files, l.Progress.FilesDone = r.Files.Load(), r.FilesDone.Load()
		l.Progress.Bytes, l.Progress.BytesDone = r.Bytes.Load(), r.BytesDone.Load()
	}
	b, _ := json.Marshal(l)
	_, _ = p.w.Write(append(b, '\n'))
}
