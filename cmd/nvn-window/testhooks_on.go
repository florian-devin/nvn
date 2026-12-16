//go:build window_test

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// testOptions are the test switches of REQ-CLI-022, accepted only by a
// build with the window_test tag, which is never shipped:
//
//	--remote-debugging-port=N  CEF's debugging port on the loopback interface
//	--close-after-load         close the window after the first page load
//
// testBuild reports a build with the window_test tag.
const testBuild = true

type testOptions struct {
	debugPort      int
	closeAfterLoad bool
}

func parseTestOptions(args []string) testOptions {
	var o testOptions
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "--remote-debugging-port="):
			n, err := strconv.Atoi(strings.TrimPrefix(a, "--remote-debugging-port="))
			if err == nil && n > 1024 && n < 65536 {
				o.debugPort = n
			}
		case a == "--close-after-load":
			o.closeAfterLoad = true
		default:
			fmt.Fprintln(os.Stderr, "nvn-window: unknown test switch", a)
		}
	}
	return o
}
