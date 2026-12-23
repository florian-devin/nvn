package synth

import "os"

// Known lists the defects of nvn that the synthetic tests found and that
// are not fixed yet. Each has its smallest case, or cases, in
// testdata/known-defects, which TestKnownDefects runs. While a defect is
// listed, the generator avoids the constructs that trigger it, so that
// the random tests can find others. The change that fixes a defect
// removes its line: the generator then covers the construct, and its case
// moves to testdata/compare as a regression test.
//
// NVN_SYNTH_KNOWN=1 generates the constructs anyway, and
// NVN_SYNTH_KNOWN=<id> those of one defect.
var Known = map[string]string{
	"diode-perimeter": "the area and the perimeter of a diode, by position, are read as model and area",
}

// CaseOnly lists the known defects whose construct the generator never
// draws: their case is their only test, before and after they are fixed.
var CaseOnly = map[string]bool{}

// Avoid reports whether the generator must avoid the constructs of a
// known defect.
func Avoid(id string) bool {
	_, listed := Known[id]
	wanted := os.Getenv("NVN_SYNTH_KNOWN")
	return listed && wanted != "1" && wanted != id
}
