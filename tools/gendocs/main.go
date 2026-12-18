// Command gendocs writes the man page and the completion scripts of nvn,
// generated from its option definitions, for the release archive
// (specs/architecture/offline-and-packaging.md#deliverables):
//
//	go run ./tools/gendocs -version 1.0.0 -o DIR
//
// writes DIR/share/man/man1/nvn.1 and DIR/share/completions/{nvn.bash,
// _nvn,nvn.tcsh} and the skill for AI agents in DIR/share/nvn/agents/.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/florian-devin/nvn/internal/cli"
)

func main() {
	version := flag.String("version", "0.0.0-dev", "version shown in the man page")
	date := flag.String("date", "2026-12-01", "date shown in the man page (YYYY-MM-DD)")
	out := flag.String("o", ".", "output directory")
	flag.Parse()
	write := func(rel, content string) {
		p := filepath.Join(*out, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			fail(err)
		}
	}
	write("share/man/man1/nvn.1", cli.ManPage(*version, *date))
	for shell, name := range map[string]string{"bash": "nvn.bash", "zsh": "_nvn", "tcsh": "nvn.tcsh"} {
		s, err := cli.Completion(shell)
		if err != nil {
			fail(err)
		}
		write(filepath.Join("share/completions", name), s)
	}
	for rel, content := range cli.AgentFiles() {
		write(filepath.Join("share/nvn/agents", rel), content)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gendocs:", err)
	os.Exit(1)
}
