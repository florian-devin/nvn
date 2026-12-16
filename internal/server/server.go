// Package server is the local HTTP server: authentication, request
// validation, the JSON API, server-sent events and the embedded UI.
// See specs/architecture/security.md and specs/api/http-api.md.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/session"
)

// StopReason says why the server asks the process to stop (REQ-CLI-005).
type StopReason string

// Stop reasons.
const (
	StopQuit StopReason = "quit" // the user chose Quit in the UI
	StopIdle StopReason = "idle" // no tab connected for the idle timeout
)

// Config configures a Server.
type Config struct {
	// Token is the 256-bit session secret, hex encoded.
	Token string
	// SessionID identifies this process; it names the session cookie.
	SessionID string
	// AllowRemote disables the Host header check (--allow-remote).
	AllowRemote bool
	// Assets is the built front end (index.html at its root).
	Assets fs.FS
	// Session returns the current session state for GET /session.
	Session func() api.Session
	// IdleTimeout stops the server when no tab has been connected for this
	// long; 0 disables it.
	IdleTimeout time.Duration
	// Heartbeat is the interval of SSE heartbeats (default 15 s).
	Heartbeat time.Duration
	// Logger receives request errors; never the token.
	Logger *slog.Logger
	// App is the session state behind the sides, jobs and runs endpoints;
	// nil answers them with 503 (tests of the security layer).
	App *session.Session
}

// Server is the nvn HTTP server.
type Server struct {
	cfg     Config
	handler http.Handler
	http    *http.Server
	ctx     context.Context // cancelled on shutdown, ends event streams
	cancel  context.CancelFunc
	stop    chan StopReason
	once    sync.Once

	mu      sync.Mutex
	streams int         // open event streams (connected tabs)
	idle    *time.Timer // running while streams == 0
}

// NewToken returns a new 256-bit random token, hex encoded (REQ-GEN-011).
func NewToken() (string, error) { return randomHex(32) }

// NewSessionID returns a random, non-secret 64-bit identifier.
func NewSessionID() (string, error) { return randomHex(8) }

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// New creates a server. Call Serve to start it.
func New(cfg Config) *Server {
	if cfg.Heartbeat <= 0 {
		cfg.Heartbeat = 15 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{cfg: cfg, ctx: ctx, cancel: cancel, stop: make(chan StopReason, 1)}
	s.handler = s.secure(s.routes())
	s.http = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          slog.NewLogLogger(cfg.Logger.Handler(), slog.LevelDebug),
	}
	s.mu.Lock()
	s.armIdle()
	s.mu.Unlock()
	return s
}

// Handler returns the complete HTTP handler (for tests).
func (s *Server) Handler() http.Handler { return s.handler }

// Stopped delivers the reason when the UI or the idle timeout asks the
// process to stop.
func (s *Server) Stopped() <-chan StopReason { return s.stop }

// Serve accepts connections on l until Shutdown.
func (s *Server) Serve(l net.Listener) error {
	err := s.http.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown ends event streams and stops the server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.cancel()
	s.mu.Lock()
	if s.idle != nil {
		s.idle.Stop()
	}
	s.mu.Unlock()
	if err := s.http.Shutdown(ctx); err != nil {
		// Browsers keep pre-connected sockets that Shutdown waits for: close
		// whatever is left once the grace period is over.
		return s.http.Close()
	}
	return nil
}

func (s *Server) requestStop(r StopReason) {
	s.once.Do(func() { s.stop <- r })
}

// armIdle starts the idle timer; s.mu must be held.
func (s *Server) armIdle() {
	if s.cfg.IdleTimeout <= 0 || s.ctx.Err() != nil {
		return
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idle = time.AfterFunc(s.cfg.IdleTimeout, func() { s.requestStop(StopIdle) })
}

// Streams is the number of open event streams (connected tabs and
// windows).
func (s *Server) Streams() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.streams
}

func (s *Server) streamOpened() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.streams++
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
}

func (s *Server) streamClosed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.streams--
	if s.streams == 0 {
		s.armIdle()
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(api.Prefix+"/session", method(http.MethodGet, s.handleSession))
	mux.HandleFunc(api.Prefix+"/events", method(http.MethodGet, s.handleEvents))
	mux.HandleFunc(api.Prefix+"/quit", method(http.MethodPost, s.handleQuit))
	s.appRoutes(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "API-E-NOT-FOUND", "no such API endpoint")
	})
	mux.HandleFunc("/docs", s.handleDocs)
	mux.HandleFunc("/docs/", s.handleDocs)
	mux.Handle("/", s.static())
	return mux
}

func method(m string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != m {
			w.Header().Set("Allow", m)
			writeError(w, http.StatusMethodNotAllowed, "API-E-METHOD", "method "+r.Method+" is not allowed here")
			return
		}
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, api.Error{Error: api.ErrorDetail{Code: code, Message: msg}})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	sess := s.cfg.Session()
	sess.Client = s.client(r)
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, api.QuitResponse{Stopping: true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	s.requestStop(StopQuit)
}

// handleEvents streams server-sent events. Each open stream counts as a
// connected tab for the idle timeout.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "API-E-STREAM", "streaming unsupported")
		return
	}
	s.streamOpened()
	defer s.streamClosed()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	beat, _ := json.Marshal(api.Heartbeat{SessionID: s.cfg.SessionID})
	send := func() bool {
		if _, err := w.Write([]byte("event: heartbeat\ndata: " + string(beat) + "\n\n")); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send() {
		return
	}
	var events <-chan session.Event
	if s.cfg.App != nil {
		ch, stop := s.cfg.App.Subscribe()
		defer stop()
		events = ch
	}
	t := time.NewTicker(s.cfg.Heartbeat)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case <-t.C:
			if !send() {
				return
			}
		case ev := <-events:
			if writeEvent(w, ev.Name, ev.Data) != nil {
				return
			}
			flusher.Flush()
		}
	}
}
