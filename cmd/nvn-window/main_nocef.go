//go:build !cef

package main

import (
	"fmt"
	"os"

	"github.com/florian-devin/nvn/internal/window"
)

// Without the cef build tag the helper cannot open a window: it says so
// like a helper whose runtime check failed, so that go build ./... works on
// a machine without CEF.
func main() {
	msg := window.Message{Event: window.EventUnavailable, Reason: "nvn-window was built without CEF"}
	if f := os.NewFile(3, "events"); f != nil {
		_ = msg.Write(f)
	}
	fmt.Fprintln(os.Stderr, "nvn-window: built without CEF (build tag cef)")
	os.Exit(window.ExitUnavailable)
}
