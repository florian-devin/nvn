package session

import (
	"sync"

	"github.com/florian-devin/nvn/internal/config"
)

// stateWriter writes the state file in the background: the latest
// snapshot wins, and Close waits for the last write.
type stateWriter struct {
	mu      sync.Mutex
	gen     int // snapshots taken
	written int // latest snapshot written
	wg      sync.WaitGroup
	onError func(error)
}

// saveState records the recent paths and the last preset in the state
// file (s.mu held).
func (s *Session) saveState() {
	if s.cfg.State == nil || s.cfg.State.Path == "" {
		return
	}
	snap := config.State{Path: s.cfg.State.Path, LastPreset: s.lastPreset, RecentPaths: append([]string{}, s.recent...)}
	w := &s.state
	w.gen++
	gen := w.gen
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		w.mu.Lock()
		defer w.mu.Unlock()
		if gen <= w.written {
			return
		}
		w.written = gen
		if err := snap.Save(); err != nil && w.onError != nil {
			w.onError(err)
		}
	}()
}
