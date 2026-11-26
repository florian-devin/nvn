// Command offlinecheck fails when the built front end references a remote
// URL (REQ-GEN-007): any http:, https: or protocol-relative (//host) URL in a
// script, style sheet, HTML or SVG file, except inert XML namespaces.
//
//	go run ./tools/offlinecheck [DIR]     (default web/dist)
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// allowed are namespace identifiers that look like URLs but are never
// fetched.
var allowed = map[string]bool{
	"http://www.w3.org/2000/svg":           true,
	"http://www.w3.org/1999/xlink":         true,
	"http://www.w3.org/1999/xhtml":         true,
	"http://www.w3.org/1998/Math/MathML":   true,
	"http://www.w3.org/XML/1998/namespace": true,
	"http://www.w3.org/2000/xmlns/":        true,
}

// checked are the file types the browser interprets. Licence texts and
// notices are documents, not code, and may cite their sources.
var checked = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".html": true, ".svg": true, ".json": true, ".map": true,
}

var (
	// Absolute URLs with a network scheme.
	schemeURL = regexp.MustCompile(`(?i)\b(?:https?|wss?|ftp)://[^\s"'<>()\\]*`)
	// Protocol-relative URLs at the start of a string or url(...).
	relativeURL = regexp.MustCompile(`(?:["'(=]|url\()\s*//[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+[^\s"'<>()\\]*`)
)

// Finding is one remote reference.
type Finding struct {
	File string
	Line int
	URL  string
}

// Check scans dir and returns the remote references it contains.
func Check(dir string) ([]Finding, error) {
	var out []Finding
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !checked[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		for i, line := range strings.Split(string(data), "\n") {
			for _, m := range schemeURL.FindAllString(line, -1) {
				if !allowed[strings.TrimRight(m, ".,;")] {
					out = append(out, Finding{rel, i + 1, m})
				}
			}
			for _, m := range relativeURL.FindAllString(line, -1) {
				out = append(out, Finding{rel, i + 1, m})
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, err
}

func main() {
	dir := "web/dist"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		fmt.Fprintf(os.Stderr, "offlinecheck: %s has no index.html: build the front end first\n", dir)
		os.Exit(2)
	}
	found, err := Check(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "offlinecheck:", err)
		os.Exit(2)
	}
	for _, f := range found {
		u := f.URL
		if len(u) > 120 {
			u = u[:120] + "…"
		}
		fmt.Printf("%s:%d: remote URL %s\n", f.File, f.Line, u)
	}
	if len(found) > 0 {
		fmt.Fprintf(os.Stderr, "offlinecheck: %d remote URL(s) in %s (REQ-GEN-007)\n", len(found), dir)
		os.Exit(1)
	}
	fmt.Printf("offlinecheck: no remote URL in %s\n", dir)
}
