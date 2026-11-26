package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Covers: REQ-GEN-007
func TestCheck(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"index.html":       `<!doctype html><script type="module" src="/assets/a.js"></script>`,
		"assets/a.js":      `const ns="http://www.w3.org/2000/svg";fetch("https://telemetry.example.com/x");`,
		"assets/b.css":     `@font-face{src:url(//fonts.example.net/inter.woff2)}.a{background:url(/img.png)}`,
		"assets/c.js":      `const re=/\/\//;const s="a//b";const r='//cdn.example.org/lib.js';`,
		"assets/d.js":      `const ok = "/api/v1/session";`,
		"NOTICES.md":       `https://github.com/rsms/inter`,
		"fonts/x/OFL.txt":  `http://scripts.sil.org/OFL`,
		"assets/ws.js":     `new WebSocket("wss://evil.example/")`,
		"assets/clean.svg": `<svg xmlns="http://www.w3.org/2000/svg"/>`,
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	got, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"assets/a.js":  true,
		"assets/b.css": true,
		"assets/c.js":  true,
		"assets/ws.js": true,
	}
	seen := map[string]bool{}
	for _, f := range got {
		seen[f.File] = true
		if !want[f.File] {
			t.Errorf("unexpected finding %+v", f)
		}
	}
	for f := range want {
		if !seen[f] {
			t.Errorf("missed remote URL in %s (findings %+v)", f, got)
		}
	}
}
