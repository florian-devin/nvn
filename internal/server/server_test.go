package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/florian-devin/nvn/internal/server/api"
)

const testToken = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

func newTestServer(t *testing.T, mod func(*Config)) *Server {
	t.Helper()
	cfg := Config{
		Token:     testToken,
		SessionID: "0123456789abcdef",
		Assets: fstest.MapFS{
			"index.html":            {Data: []byte("<!doctype html><title>nvn</title>")},
			"assets/index-abc.js":   {Data: []byte("console.log(1)")},
			"fonts/inter-400.woff2": {Data: []byte("wOF2")},
			"favicon.ico":           {Data: []byte("ico")},
		},
		Session: func() api.Session {
			return api.Session{Version: "1.2.3", SessionID: "0123456789abcdef",
				Resources: api.Resources{Notes: []api.Note{}},
				Sides:     api.Sides{A: api.Side{State: api.SideEmpty, Paths: []string{}}, B: api.Side{State: api.SideEmpty, Paths: []string{}}}}
		},
	}
	if mod != nil {
		mod(&cfg)
	}
	s := New(cfg)
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	return s
}

type req struct {
	method, target string
	host           string
	cookie         string
	bearer         string
	origin         string
}

func do(s *Server, q req) *httptest.ResponseRecorder {
	if q.method == "" {
		q.method = http.MethodGet
	}
	r := httptest.NewRequest(q.method, q.target, nil)
	r.Host = "127.0.0.1:43127"
	if q.host != "" {
		r.Host = q.host
	}
	if q.cookie != "" {
		r.AddCookie(&http.Cookie{Name: s.CookieName(), Value: q.cookie})
	}
	if q.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+q.bearer)
	}
	if q.origin != "" {
		r.Header.Set("Origin", q.origin)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestNewToken(t *testing.T) {
	a, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewToken()
	// Covers: REQ-GEN-011 (256 bits, hex encoded)
	if len(a) != 64 || a == b {
		t.Fatalf("tokens %q %q", a, b)
	}
}

// Covers: REQ-GEN-011
func TestTokenMovesToCookie(t *testing.T) {
	s := newTestServer(t, nil)
	w := do(s, req{target: "/?t=" + testToken})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("status %d, location %q", w.Code, w.Header().Get("Location"))
	}
	c := w.Result().Cookies()
	if len(c) != 1 || c[0].Name != "nvn_session_0123456789abcdef" || c[0].Value != testToken ||
		!c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode || c[0].Path != "/" {
		t.Fatalf("cookie %+v", c)
	}
	// Other query parameters are kept.
	w = do(s, req{target: "/results?tab=caps&t=" + testToken})
	if w.Header().Get("Location") != "/results?tab=caps" {
		t.Fatalf("location %q", w.Header().Get("Location"))
	}
	// A wrong token is refused and sets no cookie.
	w = do(s, req{target: "/?t=deadbeef"})
	if w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Fatalf("status %d", w.Code)
	}
}

// Covers: REQ-UI-023
func TestWindowClientMark(t *testing.T) {
	s := newTestServer(t, nil)
	w := do(s, req{target: "/?t=" + testToken + "&client=window"})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("status %d, location %q", w.Code, w.Header().Get("Location"))
	}
	var mark *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "nvn_client_0123456789abcdef" {
			mark = c
		}
	}
	if mark == nil || mark.Value != "window" || !mark.HttpOnly || mark.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookies %+v", w.Result().Cookies())
	}
	client := func(extra *http.Cookie) api.Client {
		r := httptest.NewRequest("GET", "/api/v1/session", nil)
		r.Host = "127.0.0.1:43127"
		r.AddCookie(&http.Cookie{Name: s.CookieName(), Value: testToken})
		if extra != nil {
			r.AddCookie(extra)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		var sess api.Session
		if err := json.Unmarshal(w.Body.Bytes(), &sess); err != nil {
			t.Fatal(err)
		}
		return sess.Client
	}
	if c := client(mark); c != api.ClientWindow {
		t.Errorf("window profile: %q", c)
	}
	// A browser tab of the same session has no mark.
	if c := client(nil); c != api.ClientBrowser {
		t.Errorf("browser tab: %q", c)
	}
	// Without a valid token, client=window sets nothing.
	if w := do(s, req{target: "/?t=deadbeef&client=window"}); len(w.Result().Cookies()) != 0 {
		t.Errorf("cookies without a token: %+v", w.Result().Cookies())
	}
}

// Covers: REQ-GEN-012
func TestEveryRequestAuthenticated(t *testing.T) {
	s := newTestServer(t, nil)
	for _, target := range []string{"/", "/index.html", "/assets/index-abc.js", "/fonts/inter-400.woff2", "/api/v1/session", "/api/v1/events", "/anything"} {
		w := do(s, req{target: target})
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", target, w.Code)
		}
	}
	// Explanation page for the UI, JSON for the API.
	if w := do(s, req{target: "/"}); !strings.Contains(w.Body.String(), "printed in the terminal") {
		t.Errorf("401 page: %s", w.Body)
	}
	var e api.Error
	w := do(s, req{target: "/api/v1/session", cookie: "wrong"})
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || e.Error.Code != "API-E-UNAUTHORIZED" {
		t.Errorf("api 401: %s", w.Body)
	}
	// The favicon is the only exception.
	if w := do(s, req{target: "/favicon.ico"}); w.Code != http.StatusOK {
		t.Errorf("favicon: %d", w.Code)
	}
	// Cookie and bearer both work.
	if w := do(s, req{target: "/api/v1/session", cookie: testToken}); w.Code != http.StatusOK {
		t.Errorf("cookie: %d", w.Code)
	}
	if w := do(s, req{target: "/api/v1/session", bearer: testToken}); w.Code != http.StatusOK {
		t.Errorf("bearer: %d", w.Code)
	}
	if w := do(s, req{target: "/api/v1/session", bearer: testToken[:63] + "0"}); w.Code != http.StatusUnauthorized {
		t.Errorf("bad bearer: %d", w.Code)
	}
}

// Covers: REQ-GEN-013
func TestHostHeader(t *testing.T) {
	s := newTestServer(t, nil)
	ok := []string{"127.0.0.1:43127", "localhost:8765", "LOCALHOST", "[::1]:9", "[::1]", "127.0.0.1"}
	for _, h := range ok {
		if w := do(s, req{target: "/api/v1/session", host: h, cookie: testToken}); w.Code != http.StatusOK {
			t.Errorf("host %q: %d", h, w.Code)
		}
	}
	bad := []string{"evil.example:43127", "127.0.0.2:43127", "attacker.localhost", "0.0.0.0:43127", "192.168.1.5"}
	for _, h := range bad {
		if w := do(s, req{target: "/api/v1/session", host: h, cookie: testToken}); w.Code != http.StatusForbidden {
			t.Errorf("host %q: %d, want 403", h, w.Code)
		}
	}
	// --allow-remote disables the check.
	r := newTestServer(t, func(c *Config) { c.AllowRemote = true })
	if w := do(r, req{target: "/api/v1/session", host: "cmp042:43127", cookie: testToken}); w.Code != http.StatusOK {
		t.Errorf("allow-remote: %d", w.Code)
	}
}

func TestOriginCheck(t *testing.T) {
	s := newTestServer(t, nil)
	post := func(origin, bearer, cookie string) int {
		return do(s, req{method: http.MethodPost, target: "/api/v1/nothing", origin: origin, bearer: bearer, cookie: cookie}).Code
	}
	if c := post("", "", testToken); c != http.StatusForbidden {
		t.Errorf("no origin: %d", c)
	}
	if c := post("http://evil.example", "", testToken); c != http.StatusForbidden {
		t.Errorf("foreign origin: %d", c)
	}
	if c := post("http://127.0.0.1:9999", "", testToken); c != http.StatusForbidden {
		t.Errorf("other port: %d", c)
	}
	if c := post("http://127.0.0.1:43127", "", testToken); c != http.StatusNotFound {
		t.Errorf("same origin: %d, want 404 from the API", c)
	}
	if c := post("", testToken, ""); c != http.StatusNotFound {
		t.Errorf("bearer without origin: %d", c)
	}
}

// Covers: REQ-GEN-004
func TestSecurityHeaders(t *testing.T) {
	s := newTestServer(t, nil)
	for _, q := range []req{{target: "/", cookie: testToken}, {target: "/api/v1/session", cookie: testToken}, {target: "/"}} {
		w := do(s, q)
		if got := w.Header().Get("Content-Security-Policy"); got != ContentSecurityPolicy {
			t.Errorf("%s: CSP %q", q.target, got)
		}
		for k := range w.Header() {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("%s: CORS header %s", q.target, k)
			}
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers %v", q.target, w.Header())
		}
	}
	want := "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data: blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	if ContentSecurityPolicy != want {
		t.Errorf("CSP differs from the spec:\n%s\n%s", ContentSecurityPolicy, want)
	}
}

// Covers: REQ-GEN-003
func TestStaticAssets(t *testing.T) {
	s := newTestServer(t, nil)
	cases := []struct {
		target string
		code   int
		ctype  string
		body   string
	}{
		{"/", 200, "text/html; charset=utf-8", "<title>nvn</title>"},
		{"/results/devices", 200, "text/html; charset=utf-8", "<title>nvn</title>"},
		{"/assets/index-abc.js", 200, "text/javascript; charset=utf-8", "console.log"},
		{"/fonts/inter-400.woff2", 200, "font/woff2", "wOF2"},
		{"/missing.js", 404, "", ""},
		{"/../../etc/passwd", 301, "", ""}, // cleaned by the mux, never read from disk
		{"/assets", 200, "text/html; charset=utf-8", "<title>nvn</title>"},
		// The embedded user guide (REQ-GEN-003).
		{"/docs", 200, "text/html; charset=utf-8", "nvn user guide"},
		{"/docs/batch", 200, "text/html; charset=utf-8", "Exit codes"},
		{"/docs/missing", 404, "", ""},
	}
	for _, c := range cases {
		w := do(s, req{target: c.target, cookie: testToken})
		if w.Code != c.code {
			t.Errorf("%s: %d, want %d", c.target, w.Code, c.code)
			continue
		}
		if c.ctype != "" && w.Header().Get("Content-Type") != c.ctype {
			t.Errorf("%s: content type %q", c.target, w.Header().Get("Content-Type"))
		}
		if !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s: body %q", c.target, w.Body)
		}
	}
	if cc := do(s, req{target: "/assets/index-abc.js", cookie: testToken}).Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("hashed asset cache: %q", cc)
	}
	if w := do(s, req{method: http.MethodPost, target: "/", cookie: testToken, origin: "http://127.0.0.1:43127"}); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /: %d", w.Code)
	}
}

func TestAPIErrors(t *testing.T) {
	s := newTestServer(t, nil)
	w := do(s, req{target: "/api/v1/nope", cookie: testToken})
	if w.Code != 404 || !strings.Contains(w.Body.String(), "API-E-NOT-FOUND") {
		t.Errorf("404: %d %s", w.Code, w.Body)
	}
	w = do(s, req{method: http.MethodDelete, target: "/api/v1/session", cookie: testToken, origin: "http://127.0.0.1:43127"})
	if w.Code != 405 || !strings.Contains(w.Body.String(), "API-E-METHOD") {
		t.Errorf("405: %d %s", w.Code, w.Body)
	}
}

func TestSession(t *testing.T) {
	s := newTestServer(t, nil)
	w := do(s, req{target: "/api/v1/session", cookie: testToken})
	var got api.Session
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Version != "1.2.3" {
		t.Fatalf("%v %s", err, w.Body)
	}
	if w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", w.Header().Get("Content-Type"))
	}
}

// Covers: REQ-CLI-005 (Quit in the UI)
func TestQuit(t *testing.T) {
	s := newTestServer(t, nil)
	w := do(s, req{method: http.MethodPost, target: "/api/v1/quit", cookie: testToken, origin: "http://127.0.0.1:43127"})
	if w.Code != 200 {
		t.Fatalf("quit: %d", w.Code)
	}
	select {
	case r := <-s.Stopped():
		if r != StopQuit {
			t.Fatalf("reason %q", r)
		}
	case <-time.After(time.Second):
		t.Fatal("no stop")
	}
}

// startReal serves s on a loopback listener.
func startReal(t *testing.T, s *Server) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Serve(l) }()
	return "http://" + l.Addr().String()
}

func openEvents(t *testing.T, base string) (*http.Response, *bufio.Reader) {
	t.Helper()
	r, _ := http.NewRequest(http.MethodGet, base+"/api/v1/events", nil)
	r.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return resp, bufio.NewReader(resp.Body)
}

func TestEventsHeartbeat(t *testing.T) {
	s := newTestServer(t, func(c *Config) { c.Heartbeat = 20 * time.Millisecond })
	base := startReal(t, s)
	resp, br := openEvents(t, base)
	defer resp.Body.Close()
	beats := 0
	for beats < 3 {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "event: heartbeat\n" {
			beats++
		}
	}
}

// Covers: REQ-CLI-005 (idle timeout)
func TestIdleTimeout(t *testing.T) {
	s := newTestServer(t, func(c *Config) { c.IdleTimeout = 150 * time.Millisecond })
	base := startReal(t, s)

	// A connected tab keeps the server alive.
	resp, _ := openEvents(t, base)
	select {
	case <-s.Stopped():
		t.Fatal("stopped while a tab is connected")
	case <-time.After(400 * time.Millisecond):
	}
	// Closing it starts the idle timer.
	resp.Body.Close()
	select {
	case r := <-s.Stopped():
		if r != StopIdle {
			t.Fatalf("reason %q", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("idle timeout did not fire")
	}
}

func TestIdleTimeoutWithoutAnyTab(t *testing.T) {
	s := newTestServer(t, func(c *Config) { c.IdleTimeout = 50 * time.Millisecond })
	select {
	case r := <-s.Stopped():
		if r != StopIdle {
			t.Fatalf("reason %q", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("idle timeout did not fire")
	}
}

func TestShutdownEndsStreams(t *testing.T) {
	s := newTestServer(t, nil)
	base := startReal(t, s)
	resp, br := openEvents(t, base)
	defer resp.Body.Close()
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestAssetNeverEscapes(t *testing.T) {
	s := newTestServer(t, nil)
	for _, name := range []string{"../etc/passwd", "/etc/passwd", "assets/../../x", ""} {
		if _, ok := s.asset(name); ok {
			t.Errorf("asset(%q) found", name)
		}
	}
}

// Covers: REQ-GEN-011
//
// The redirect that removes the token never leaves this origin, even for
// paths that browsers read as another host.
func TestTokenRedirectStaysLocal(t *testing.T) {
	s := newTestServer(t, nil)
	cases := map[string]string{
		"//evil.com/x":     "/evil.com/x",
		"///evil.com":      "/evil.com",
		"/\\evil.com/x":    "/evil.com/x",
		"/a/../../b":       "/b",
		"/results/devices": "/results/devices",
		"/":                "/",
	}
	for p, want := range cases {
		w := do(s, req{target: p + "?t=" + testToken})
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != want {
			t.Errorf("%q: %d Location %q, want %q", p, w.Code, w.Header().Get("Location"), want)
		}
	}
}

// Covers: REQ-GEN-011
//
// Reloading an old launch URL in a tab that holds this session's cookie
// removes the stale token instead of failing; without the cookie it fails.
func TestStaleTokenWithCookie(t *testing.T) {
	s := newTestServer(t, nil)
	stale := strings.Repeat("ab", 32)
	w := do(s, req{target: "/?t=" + stale, cookie: testToken})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || len(w.Result().Cookies()) != 0 {
		t.Fatalf("with cookie: %d %q cookies %v", w.Code, w.Header().Get("Location"), w.Result().Cookies())
	}
	if w := do(s, req{target: "/?t=" + stale}); w.Code != http.StatusUnauthorized {
		t.Fatalf("without cookie: %d", w.Code)
	}
	if w := do(s, req{target: "/?t=" + stale, cookie: "wrong"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("with a wrong cookie: %d", w.Code)
	}
}

// Covers: REQ-GEN-011
func TestDocsNeedTheToken(t *testing.T) {
	s := newTestServer(t, nil)
	if w := do(s, req{target: "/docs"}); w.Code == http.StatusOK {
		t.Fatalf("/docs without the session token: %d", w.Code)
	}
}
