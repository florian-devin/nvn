// Command gennetlist writes a synthetic extracted netlist for benchmarks
// and scaling tests (specs/quality/testing.md#scaling-tests). The output
// is streamed and never larger than 2 GB (REQ-GEN-029).
//
//	go run ./tools/gennetlist -format dspf -cells 1000 -size 100MB -o chain.dspf
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/gen"
)

// maxSize is the largest netlist any test may use (REQ-GEN-029).
const maxSize = 2 << 30

func main() {
	format := flag.String("format", gen.DSPF, "dspf, spice or schematic")
	cells := flag.Int("cells", 1000, "number of inverters (2 MOS each)")
	subnodes := flag.Int("subnodes", 0, "parasitic sub-nodes per net (instead of -size)")
	size := flag.String("size", "", "target size, e.g. 50MB or 1GB (at most 2GB)")
	out := flag.String("o", "", "output file (default: standard output)")
	flag.Parse()
	s := gen.Spec{Format: *format, Cells: *cells, SubNodes: *subnodes}
	if *size != "" {
		n, err := parseSize(*size)
		if err != nil {
			fail(err)
		}
		s = gen.ForSize(*format, *cells, n)
	}
	if s.SubNodes < 1 && *format != gen.Schematic {
		fail(fmt.Errorf("give -size or -subnodes"))
	}
	if n := gen.Size(s); n > maxSize {
		fail(fmt.Errorf("the netlist would be %d bytes; tests never use more than 2 GB (REQ-GEN-029)", n))
	}
	w := os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			fail(err)
		}
		defer f.Close()
		w = f
	}
	if err := gen.Write(w, s); err != nil {
		fail(err)
	}
}

func parseSize(s string) (int64, error) {
	u := strings.ToUpper(strings.TrimSpace(s))
	mult := int64(1)
	for _, x := range []struct {
		suf string
		m   int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(u, x.suf) {
			u, mult = strings.TrimSuffix(u, x.suf), x.m
			break
		}
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(u), 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	return int64(n * float64(mult)), nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gennetlist:", err)
	os.Exit(2)
}
