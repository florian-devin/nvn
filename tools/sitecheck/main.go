// Command sitecheck checks the public website (site/): every file it uses is
// in the folder, the page loads nothing from another host, and every nvn
// version it names is the same.
//
//	go run ./tools/sitecheck [DIR]     (default site)
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	// What the browser loads by itself, as opposed to links the visitor
	// follows (<a href>).
	loaded = regexp.MustCompile(`(?i)(?:\b(?:src|poster)\s*=\s*["']([^"']*)["'])|(?:<link\b[^>]*\bhref\s*=\s*["']([^"']*)["'])|(?:url\(\s*["']?([^"')]+))`)
	clip   = regexp.MustCompile(`data-clip="([^"]*)"`)
	remote = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9+.-]*:)?//`)
	// Script calls and style rules that could reach another host.
	remoteCode = regexp.MustCompile(`(?i)\b(?:fetch|XMLHttpRequest|sendBeacon|WebSocket|EventSource|importScripts)\b|@import`)
	version    = regexp.MustCompile(`\b(?:nvn[ -](?:cli-)?|download/v)(\d+\.\d+\.\d+)`)
)

// Check returns the problems found in dir/index.html.
func Check(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		return nil, err
	}
	page := string(data)
	var problems []string
	need := map[string]bool{}
	for _, m := range loaded.FindAllStringSubmatch(page, -1) {
		ref := m[1] + m[2] + m[3]
		switch {
		case remote.MatchString(ref):
			problems = append(problems, "loads a remote file: "+ref)
		case ref == "" || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "#"):
		case strings.Contains(ref, "${"): // built by the script, see data-clip
		default:
			need[ref] = true
		}
	}
	for _, m := range clip.FindAllStringSubmatch(page, -1) {
		for _, ext := range []string{".webm", ".mp4", ".jpg"} {
			need["media/"+m[1]+ext] = true
		}
	}
	for ref := range need {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(ref))); err != nil {
			problems = append(problems, "missing file: "+ref)
		}
	}
	media, err := filepath.Glob(filepath.Join(dir, "media", "*"))
	if err != nil {
		return nil, err
	}
	for _, f := range media {
		if ref := "media/" + filepath.Base(f); !need[ref] {
			problems = append(problems, "unused file: "+ref)
		}
	}
	for _, m := range remoteCode.FindAllString(page, -1) {
		problems = append(problems, "network call: "+m)
	}
	seen := map[string]bool{}
	for _, m := range version.FindAllStringSubmatch(page, -1) {
		seen[m[1]] = true
	}
	if len(seen) != 1 {
		versions := make([]string, 0, len(seen))
		for v := range seen {
			versions = append(versions, v)
		}
		sort.Strings(versions)
		problems = append(problems, fmt.Sprintf("expected one nvn version, found %d: %s", len(seen), strings.Join(versions, ", ")))
	}
	sort.Strings(problems)
	return problems, nil
}

func main() {
	dir := "site"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	problems, err := Check(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sitecheck:", err)
		os.Exit(2)
	}
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "sitecheck: %s: %s\n", dir, p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
	fmt.Printf("sitecheck: %s: OK\n", dir)
}
