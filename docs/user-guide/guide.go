// Package userguide embeds the user guide, served by nvn at /docs
// (specs/architecture/repository-layout.md, REQ-GEN-003).
package userguide

import "embed"

// Pages are the Markdown pages of the guide; index.md is the first page.
//
//go:embed *.md
var Pages embed.FS
