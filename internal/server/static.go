package server

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/guide"
)

var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".ico":   "image/x-icon",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
	".md":    "text/plain; charset=utf-8",
	".map":   "application/json; charset=utf-8",
}

// static serves the embedded front end only: there is no path-based access
// to the file system. Paths without an extension are client-side routes and
// get index.html.
func (s *Server) static() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		data, ok := s.asset(name)
		if !ok {
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
			name = "index.html"
			if data, ok = s.asset(name); !ok {
				data = []byte(notBuiltPage)
			}
		}
		ct, known := contentTypes[path.Ext(name)]
		if !known {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		if strings.HasPrefix(name, "assets/") {
			// Vite puts a content hash in these names.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})
}

// handleDocs serves the embedded user guide: /docs is its first page,
// /docs/NAME a page (REQ-GEN-003).
func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/docs"), "/")
	p, ok := guide.Get(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(p.HTML))
}

func (s *Server) asset(name string) ([]byte, bool) {
	if s.cfg.Assets == nil || !fs.ValidPath(name) {
		return nil, false
	}
	st, err := fs.Stat(s.cfg.Assets, name)
	if err != nil || st.IsDir() {
		return nil, false
	}
	data, err := fs.ReadFile(s.cfg.Assets, name)
	return data, err == nil
}

const notBuiltPage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>nvn</title></head>
<body style="background:#0E1014;color:#E6E8EC;font:15px/1.5 system-ui,sans-serif;padding:56px 32px">
<h1>nvn</h1><p>This binary was built without its user interface. Build it with <code>make build</code>.</p>
</body></html>
`
