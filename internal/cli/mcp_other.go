//go:build !linux

package cli

import (
	"io/fs"
	"os/exec"
)

// killWithParent does nothing outside Linux.
func killWithParent(*exec.Cmd) {}

// changeTime is only known on Linux.
func changeTime(fs.FileInfo) int64 { return 0 }
