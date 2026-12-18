// Command nvn compares two SPICE netlists. See specs/cli/nvn-command.md.
package main

import (
	"os"

	"github.com/florian-devin/nvn/internal/cli"
)

// version is injected at build time with -ldflags "-X main.version=<semver>".
var version = "0.0.0-dev"

func main() {
	os.Exit(cli.Main(cli.Env{
		Args:    os.Args[1:],
		Version: version,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Stdin:   os.Stdin,
		Getenv:  os.Getenv,
	}))
}
