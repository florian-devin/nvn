package server

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/florian-devin/nvn/internal/server/api"
)

// ContentSecurityPolicy blocks every non-local origin (REQ-GEN-004).
const ContentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"font-src 'self'; img-src 'self' data: blob:; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// CookieName is the name of the session cookie. It includes the session ID
// because cookies are not isolated by port: several nvn processes on one host
// must not overwrite each other's cookie.
func (s *Server) CookieName() string { return "nvn_session_" + s.cfg.SessionID }

// clientCookieName is the cookie that marks the embedded window's profile.
func (s *Server) clientCookieName() string { return "nvn_client_" + s.cfg.SessionID }

// client tells what shows the page that sent r.
func (s *Server) client(r *http.Request) api.Client {
	if c, err := r.Cookie(s.clientCookieName()); err == nil && c.Value == string(api.ClientWindow) {
		return api.ClientWindow
	}
	return api.ClientBrowser
}

// secure wraps h with the checks of specs/architecture/security.md:
// security headers, Host header validation, authentication and the Origin
// check of state-changing requests.
func (s *Server) secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("Content-Security-Policy", ContentSecurityPolicy)
		hdr.Set("X-Content-Type-Options", "nosniff")
		hdr.Set("Referrer-Policy", "no-referrer")
		hdr.Set("X-Frame-Options", "DENY")
		hdr.Set("Cross-Origin-Opener-Policy", "same-origin")
		hdr.Set("Cross-Origin-Resource-Policy", "same-origin")

		// REQ-GEN-013: DNS-rebinding protection.
		if !s.cfg.AllowRemote && !loopbackHost(r.Host) {
			deny(w, r, http.StatusForbidden, "API-E-HOST",
				"Requests must address 127.0.0.1, localhost or [::1].")
			return
		}

		if r.URL.Path == "/favicon.ico" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			h.ServeHTTP(w, r)
			return
		}

		cookieOK := false
		if c, err := r.Cookie(s.CookieName()); err == nil && s.validToken(c.Value) {
			cookieOK = true
		}

		// REQ-GEN-011: the launch URL carries the token once; it is moved to a
		// cookie and removed from the address bar. A stale link (old token)
		// opened in a tab that already holds this session's cookie is simply
		// cleaned up.
		if q := r.URL.Query(); q.Has("t") && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			valid := s.validToken(q.Get("t"))
			if !valid && !cookieOK {
				deny(w, r, http.StatusUnauthorized, "API-E-UNAUTHORIZED", "The session token is not valid.")
				return
			}
			if valid {
				http.SetCookie(w, &http.Cookie{
					Name: s.CookieName(), Value: s.cfg.Token, Path: "/",
					HttpOnly: true, SameSite: http.SameSiteStrictMode,
				})
				// The embedded window opens the launch URL with
				// client=window: its own (in-memory) profile keeps the
				// mark, a browser tab of the same session does not
				// (REQ-UI-023).
				if q.Get("client") == string(api.ClientWindow) {
					http.SetCookie(w, &http.Cookie{
						Name: s.clientCookieName(), Value: string(api.ClientWindow), Path: "/",
						HttpOnly: true, SameSite: http.SameSiteStrictMode,
					})
				}
			}
			q.Del("t")
			q.Del("client")
			target := url.URL{Path: localPath(r.URL.Path), RawQuery: q.Encode()}
			hdr.Set("Cache-Control", "no-store")
			http.Redirect(w, r, target.String(), http.StatusSeeOther)
			return
		}

		// REQ-GEN-012: every other request is authenticated.
		byCookie := cookieOK
		byBearer := false
		if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") && s.validToken(strings.TrimPrefix(a, "Bearer ")) {
			byBearer = true
		}
		if !byCookie && !byBearer {
			deny(w, r, http.StatusUnauthorized, "API-E-UNAUTHORIZED",
				"This page needs the session link printed by nvn in the terminal.")
			return
		}

		// Cross-site request forgery: a state-changing request authenticated
		// by the cookie must come from a page of this server. Requests with
		// the bearer token cannot be forged by another site.
		if stateChanging(r.Method) && !byBearer && !sameOrigin(r) {
			deny(w, r, http.StatusForbidden, "API-E-ORIGIN",
				"State-changing requests must come from the nvn page.")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// localPath turns a request path into a redirect target on this server.
// Browsers read "//host/x" (and "/\\host/x") as another origin, so the path
// is cleaned and always starts with exactly one slash.
func localPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	return "/" + strings.TrimLeft(path.Clean("/"+p), "/")
}

func (s *Server) validToken(t string) bool {
	return len(t) == len(s.cfg.Token) && subtle.ConstantTimeCompare([]byte(t), []byte(s.cfg.Token)) == 1
}

func stateChanging(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// sameOrigin reports whether the Origin header names the same host and port
// as the Host header.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" || o == "null" {
		return false
	}
	u, err := url.Parse(o)
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// loopbackHost reports whether a Host header names the loopback interface.
// The port is not checked so that SSH port forwarding keeps working.
func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	} else if strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]") {
		host = hostport[1 : len(hostport)-1]
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// deny answers an API request with a JSON error and a page request with a
// short HTML explanation.
func deny(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	w.Header().Set("Cache-Control", "no-store")
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, status, code, msg)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(denyPage(status, msg)))
}

func denyPage(status int, msg string) string {
	title := http.StatusText(status)
	return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>nvn · ` + title + `</title>
<style>body{background:#0E1014;color:#E6E8EC;font:15px/1.5 system-ui,sans-serif;margin:0;padding:56px 32px}
main{max-width:640px;margin:0 auto}h1{font-size:22px}code{color:#C5CBD6;font-family:monospace}</style></head>
<body><main><h1>` + title + `</h1><p>` + msg + `</p>
<p>Open the address that <code>nvn</code> printed in the terminal when it started
(it ends with <code>/?t=…</code>). Each nvn process has its own address and secret token.</p>
</main></body></html>
`
}
