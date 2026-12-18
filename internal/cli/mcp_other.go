//go:build !linux

package cli

import "os/exec"

// killWithParent does nothing outside Linux.
func killWithParent(*exec.Cmd) {}
