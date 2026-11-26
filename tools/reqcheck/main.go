// Command reqcheck traces requirement IDs (specs/quality/testing.md):
// it lists the REQ-… IDs defined in specs/ and the tests that mention them,
// fails when a test mentions an ID the specs do not define, and reports
// requirements without a test.
//
//	go run ./tools/reqcheck [-v]
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var reqID = regexp.MustCompile(`\bREQ-[A-Z]+-\d{3}\b`)

func isTest(path string) bool {
	base := filepath.Base(path)
	return strings.HasSuffix(base, "_test.go") ||
		regexp.MustCompile(`\.(test|spec)\.tsx?$`).MatchString(base)
}

// scan returns, for every ID found in matching files under root, the files
// that mention it.
func scan(root string, match func(string) bool) (map[string][]string, error) {
	ids := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "vendor", "dist", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !match(path) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, id := range reqID.FindAllString(string(data), -1) {
			if !seen[id] {
				seen[id] = true
				ids[id] = append(ids[id], filepath.ToSlash(path))
			}
		}
		return nil
	})
	return ids, err
}

func main() {
	verbose := flag.Bool("v", false, "list every requirement with its tests")
	flag.Parse()

	defined, err := scan("specs", func(p string) bool { return strings.HasSuffix(p, ".md") })
	if err != nil {
		fail(err)
	}
	tested := map[string][]string{}
	for _, root := range []string{"cmd", "internal", "tools", "web/src", "web/e2e"} {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		ids, err := scan(root, isTest)
		if err != nil {
			fail(err)
		}
		for id, files := range ids {
			tested[id] = append(tested[id], files...)
		}
	}

	var unknown, uncovered, all []string
	for id := range tested {
		if _, ok := defined[id]; !ok {
			unknown = append(unknown, id)
		}
	}
	for id := range defined {
		all = append(all, id)
		if _, ok := tested[id]; !ok {
			uncovered = append(uncovered, id)
		}
	}
	sort.Strings(unknown)
	sort.Strings(uncovered)
	sort.Strings(all)

	if *verbose {
		for _, id := range all {
			fmt.Printf("%s\t%s\n", id, strings.Join(tested[id], ", "))
		}
	}
	fmt.Printf("reqcheck: %d requirements, %d covered by tests, %d without a test\n",
		len(all), len(all)-len(uncovered), len(uncovered))
	if len(unknown) > 0 {
		for _, id := range unknown {
			fmt.Fprintf(os.Stderr, "reqcheck: %s is referenced by %s but not defined in specs/\n",
				id, strings.Join(tested[id], ", "))
		}
		os.Exit(1)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "reqcheck:", err)
	os.Exit(2)
}
