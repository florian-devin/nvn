// Package web embeds the compiled front end (web/dist, built by Vite) into
// the nvn binary (REQ-GEN-003).
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built front end. It holds only a placeholder when the
// front end was not built before the Go build (see the Makefile).
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
