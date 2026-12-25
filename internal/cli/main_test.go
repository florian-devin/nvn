package cli

import (
	"os"
	"syscall"
	"testing"
)

// TestMain lets the test binary run as nvn when NVN_CLI_TEST_MAIN=1:
// nvn mcp starts nvn commands as child processes, and its tests start
// this binary instead.
func TestMain(m *testing.M) {
	if os.Getenv("NVN_CLI_TEST_MAIN") == "1" {
		if os.Getenv("NVN_CLI_TEST_SIGKILL") == "1" {
			// A command killed by the kernel (out of memory).
			p, _ := os.FindProcess(os.Getpid())
			_ = p.Signal(syscall.SIGKILL)
			select {}
		}
		os.Exit(Main(Env{Args: os.Args[1:], Version: "1.0.0", Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv, NoApply: true}))
	}
	os.Exit(m.Run())
}
