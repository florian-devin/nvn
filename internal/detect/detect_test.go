package detect

import (
	"testing"

	"github.com/florian-devin/nvn/internal/ir"
)

// Covers: REQ-IN-010, REQ-IN-012
func TestDetect(t *testing.T) {
	cases := []struct {
		name, path, head string
		want             ir.Dialect
		conf             ir.Confidence
	}{
		{"dspf marker", "x.sp", "* header\n*|DSPF 1.3\n*|DESIGN \"a\"\n.SUBCKT a b\n", ir.DSPF, ir.Detected},
		{"dspf after comments", "x", "* a\n* b\n\n*|DSPF 1.5\n", ir.DSPF, ir.Detected},
		{"rspf", "x.spf", "*|RSPF 1.0\n", ir.DSPF, ir.Detected},
		{"spef", "x.sp", "// written by a tool\n\n*SPEF \"IEEE 1481-1998\"\n*DESIGN \"a\"\n", ir.SPEF, ir.Detected},
		{"spef lower case", "x", "*spef \"ieee 1481-1999\"\n", ir.SPEF, ir.Detected},
		{"not spef", "x.sp", "* SPEF output follows\n.subckt a b\n.ends\n", ir.Spice, ir.Assumed},
		{"spef extension only", "x.spef.gz", "*D_NET a 1\n", ir.Spice, ir.Assumed},
		{"spectre lang first", "x.sp", "// c\nsimulator lang=spectre\nM1 (d g s b) nch\n", ir.Spectre, ir.Detected},
		{"spice lang first", "x.scs", "simulator lang=spice\n.subckt a b\nM1 d g s b nch\n.ends\nsimulator lang=spectre\nsubckt c (d)\nends c\nparameters a=1\n", ir.Spice, ir.Detected},
		{"spectre markers", "x", "subckt inv (a y vdd vss)\n  MP (y a vdd vdd) pch\nends inv\n", ir.Spectre, ir.Detected},
		{"cdl", "x", "*.PININFO a:I y:O\n.SUBCKT inv a y\nMM1 y a vdd vdd pch W=1u L=1u\n.ENDS\n", ir.CDL, ir.Detected},
		{"eldo", "x.cir", ".subckt inv a y param: w=1\n.connect a b\n.ends\n", ir.Eldo, ir.Detected},
		{"hspice", "x", ".option post probe\n.alter\nM1 d g s b nch w='w*2'\n", ir.HSpice, ir.Detected},
		{"spice braces", "x", ".param w=1\nM1 d g s b nch w={w*2}\n.control\n.endc\n", ir.Spice, ir.Detected},
		{"assumed", "models.inc", "M1 d g s b nch\n", ir.Spice, ir.Assumed},
		{"extension only", "x.scs", "M1 d g s b nch\n", ir.Spice, ir.Assumed},
	}
	for _, c := range cases {
		r := Detect([]byte(c.head), c.path)
		if r.Dialect != c.want || r.Confidence != c.conf {
			t.Errorf("%s: got %s %s (%v), want %s %s", c.name, r.Dialect, r.Confidence, r.Scores, c.want, c.conf)
		}
	}
}

func TestExtensionAndSniff(t *testing.T) {
	for p, want := range map[string]bool{"a.scs": true, "a.SP.gz": true, "cell.pex.netlist": true,
		"cell.pex.netlist.CELL.pxi": true, "netlist": false, "a.txt": false, "a.dspf": true, "a.spef.gz": true, "a.v": false} {
		if got := Extension(p); got != want {
			t.Errorf("Extension(%q) = %v", p, got)
		}
	}
	if !Sniff([]byte("// x\nsimulator lang=spectre\n")) || !Sniff([]byte(".subckt a b\nM1 d g s b nch\n.ends\n.end\n")) {
		t.Error("netlists not sniffed")
	}
	if Sniff([]byte("hello world\nthis is a readme\n")) {
		t.Error("text sniffed as a netlist")
	}
	if !ExtractionBanner([]byte("* NGSPICE file created from x.ext - technology: sky130A\n.subckt x\n")) ||
		!ExtractionBanner([]byte("// Quantus extraction\nsubckt x (a)\n")) ||
		ExtractionBanner([]byte(".subckt calibre_cell a\n* Calibre\n")) {
		t.Error("extraction banners")
	}
}
