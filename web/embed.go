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

// report holds what the HTML report inlines: the design tokens and the
// Latin subsets of the fonts it uses (specs/reports/exports.md).
//
//go:embed src/styles/tokens.css public/fonts/inter/inter-latin-400-normal.woff2 public/fonts/inter/inter-latin-600-normal.woff2 public/fonts/jetbrains-mono/jetbrains-mono-latin-400-normal.woff2
var report embed.FS

// ReportTokens returns the design tokens stylesheet.
func ReportTokens() string {
	b, err := report.ReadFile("src/styles/tokens.css")
	if err != nil {
		panic(err)
	}
	return string(b)
}

// ReportFont is a font inlined in the HTML report.
type ReportFont struct {
	Family string
	Weight int
	WOFF2  []byte
}

// ReportFonts returns the fonts inlined in the HTML report.
func ReportFonts() []ReportFont {
	read := func(p string) []byte {
		b, err := report.ReadFile(p)
		if err != nil {
			panic(err)
		}
		return b
	}
	return []ReportFont{
		{"Inter", 400, read("public/fonts/inter/inter-latin-400-normal.woff2")},
		{"Inter", 600, read("public/fonts/inter/inter-latin-600-normal.woff2")},
		{"JetBrains Mono", 400, read("public/fonts/jetbrains-mono/jetbrains-mono-latin-400-normal.woff2")},
	}
}
