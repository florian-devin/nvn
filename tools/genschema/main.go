// Command genschema writes the JSON Schema of the result document,
// docs/schema/nvn.result-1.json, from the Go types
// (specs/reports/exports.md#json).
//
//	go run ./tools/genschema            write the file
//	go run ./tools/genschema -check     fail if the file is out of date
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	"github.com/florian-devin/nvn/internal/export"
)

func main() {
	check := flag.Bool("check", false, "fail if "+export.SchemaFile+" is out of date")
	flag.Parse()
	out := export.JSONSchema()
	if *check {
		cur, err := os.ReadFile(export.SchemaFile)
		if err != nil || !bytes.Equal(cur, out) {
			fmt.Fprintf(os.Stderr, "genschema: %s is out of date: run go run ./tools/genschema\n", export.SchemaFile)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(export.SchemaFile, out, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "genschema:", err)
		os.Exit(1)
	}
}
