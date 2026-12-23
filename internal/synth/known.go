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
	// Differences that nvn does not report.
	"cap-one-sided-net":       "capacitance to a net that the other side does not have is never a difference",
	"flat-net-n-suffix":       "flat nets x1.n1 and x1.n2 are read as sub-nodes of one net x1",
	"shorted-instance":        "cell by cell, an instance whose pins are on one net is dropped, whatever its cell holds",
	"passive-on-sub-node":     "designed R and C on DSPF pin nodes or sub-nodes are read as parasitic, and their value is lost",
	"parasitic-cap-args":      "a parasitic capacitor with a model or an m of its cell is ignored",
	"instance-mult-parasitic": "the m of an instance does not multiply the parasitic capacitors of its cell",
	"mutual-inductor":         "the inductors that a mutual inductance couples are not compared",
	"other-model":             "the model of a switch, a line or another device of kind other is not compared",
	"cdl-sub-pin":             "CDL: the net of $SUB= is not compared",
	"cdl-detection":           "CDL files whose only marks are $W= or $L= are read as SPICE, and so is an included part with $[model]",
	"cdl-dollar-spaces":       "CDL: $W = 1u, with spaces, is ignored",
	"min-cap-per-element":     "min_cap drops capacitors one by one, before the sum of the net pair",
	"ground-renamed":          "ground without a counterpart is paired with any net that has the same devices",
	// Differences that nvn reports between equal circuits.
	"tie-break":             "ties of devices and of their nets are broken independently in symmetric circuits",
	"default-in-tie":        "a default written on one device (m=1) outweighs w, l or the value when parallel devices are paired",
	"cap-mult-merge":        "a capacitor or resistor with m is not equal to the same value in two",
	"blackbox-port-case":    "black boxes whose port names differ in case do not match",
	"cdl-model-after-param": "CDL: $[model] after name=value is read as part of the value",
	"comment-detection":     "an Eldo file whose only marks are ! remarks is read as SPICE",
	"eldo-lib-section":      "in a file read as Eldo, .lib name … .endl includes a file instead of defining a section",
	"diode-perimeter":       "the area and the perimeter of a diode, by position, are read as model and area",
}

// CaseOnly lists the known defects whose construct the generator never
// draws: their case is their only test, before and after they are fixed.
var CaseOnly = map[string]bool{
	"mutual-inductor": true,
	"other-model":     true,
	"cdl-sub-pin":     true,
	"ground-renamed":  true,
}

// Avoid reports whether the generator must avoid the constructs of a
// known defect.
func Avoid(id string) bool {
	_, listed := Known[id]
	wanted := os.Getenv("NVN_SYNTH_KNOWN")
	return listed && wanted != "1" && wanted != id
}
