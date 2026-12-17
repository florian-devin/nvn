//go:build cef

package main

import _ "embed"

// The window's icons: the nvn logo (web/public/favicon.svg) rendered to PNG
// at 32 and 128 pixels, so that the window manager shows it instead of
// Chromium's logo (specs/cli/embedded-window.md#window-behaviour).
var (
	//go:embed icons/nvn-32.png
	iconSmall []byte
	//go:embed icons/nvn-128.png
	iconLarge []byte
)
