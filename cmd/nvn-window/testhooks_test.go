package main

import "testing"

// Covers: REQ-CLI-022
func TestTestOptions(t *testing.T) {
	o := parseTestOptions([]string{"--remote-debugging-port=9222", "--close-after-load"})
	if testBuild {
		if o.debugPort != 9222 || !o.closeAfterLoad {
			t.Errorf("window_test build: %+v", o)
		}
	} else if o != (testOptions{}) {
		t.Errorf("release build accepts test switches: %+v", o)
	}
}
