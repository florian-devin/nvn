// Package cli implements the nvn command line (specs/cli/nvn-command.md).
package cli

import (
	"fmt"
	"io"
)

// Exit codes (REQ-CLI-007).
const (
	ExitOK          = 0
	ExitDifferences = 1
	ExitUsage       = 2
	ExitInput       = 3
	ExitInternal    = 4
	ExitInterrupted = 130
)

// Env is everything the command needs from the process environment, so that
// tests can run it in isolation.
type Env struct {
	Args    []string
	Version string
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
}

// Main runs the command and returns the process exit code.
func Main(env Env) int {
	if len(env.Args) > 0 && env.Args[0] == "version" {
		fmt.Fprintf(env.Stdout, "nvn %s\n", env.Version)
		return ExitOK
	}
	fmt.Fprintln(env.Stderr, "nvn: not implemented yet")
	return ExitUsage
}
