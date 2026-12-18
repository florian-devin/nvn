package cli

import (
	"os/exec"
	"syscall"
)

// killWithParent makes the kernel kill the child process of a tool when
// nvn mcp dies, so that a killed server leaves no comparison running.
func killWithParent(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
