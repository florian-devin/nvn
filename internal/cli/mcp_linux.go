package cli

import (
	"io/fs"
	"os/exec"
	"syscall"
)

// killWithParent makes the kernel kill the child process of a tool when
// nvn mcp dies, so that a killed server leaves no comparison running.
func killWithParent(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

// changeTime is the inode change time of a file, in nanoseconds: it moves
// even when a tool restores the modification time.
func changeTime(st fs.FileInfo) int64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return s.Ctim.Nano()
	}
	return 0
}
