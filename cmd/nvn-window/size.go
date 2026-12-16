package main

// WindowSize is the initial size of a window (specs/cli/embedded-window.md#window-behaviour):
// 1440 × 900 or 90 % of the work area, whichever is smaller, at least
// 1024 × 640.
func WindowSize(workW, workH int) (int, int) {
	fit := func(want, avail, min int) int {
		v := want
		if avail > 0 && avail*9/10 < v {
			v = avail * 9 / 10
		}
		if v < min {
			v = min
		}
		return v
	}
	return fit(1440, workW, 1024), fit(900, workH, 640)
}
