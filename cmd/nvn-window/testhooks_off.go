//go:build !window_test

package main

// testOptions are the test switches of REQ-CLI-022. A release build (no
// window_test build tag) accepts none: arguments after the private
// temporary directory are ignored, and CEF reads no switch from the
// command line.
// testBuild reports a build with the window_test tag.
const testBuild = false

type testOptions struct {
	debugPort      int
	closeAfterLoad bool
}

func parseTestOptions([]string) testOptions { return testOptions{} }
