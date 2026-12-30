package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSite(t *testing.T) {
	problems, err := Check(filepath.Join("..", "..", "site"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestProblems(t *testing.T) {
	const version = `nvn 1.2.3 <a href="https://example.com/download/v1.2.3/x">x</a>`
	for _, c := range []struct{ name, page, want string }{
		{"clean", version, ""},
		{"remote script", version + `<script src="https://cdn.example.com/a.js"></script>`, "loads a remote file"},
		{"remote style", version + `<link rel="stylesheet" href="//cdn.example.com/a.css">`, "loads a remote file"},
		{"remote font", version + `<style>@font-face{src:url(https://fonts.example.com/a.woff2)}</style>`, "loads a remote file"},
		{"fetch", version + `<script>fetch('/x')</script>`, "network call: fetch"},
		{"missing poster", version + `<video poster="media/a.jpg"></video>`, "missing file: media/a.jpg"},
		{"missing clip", version + `<button data-clip="a"></button>`, "missing file: media/a.mp4"},
		{"two versions", version + ` nvn-cli-1.2.4-linux`, "found 2: 1.2.3, 1.2.4"},
		{"no version", `nvn`, "found 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(c.page), 0o600); err != nil {
				t.Fatal(err)
			}
			problems, err := Check(dir)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(problems, "\n")
			if c.want == "" && got != "" || !strings.Contains(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
