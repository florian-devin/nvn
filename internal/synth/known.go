package synth

import "os"

// Known lists the defects of nvn that the synthetic tests found and that
// are not fixed yet. While a defect is listed, the generator avoids the
// constructs that trigger it, so that the random tests can find others,
// and TestKnownDefects checks that its case in testdata/known-defects
// still fails. The change that fixes a defect removes its line: the
// generator then covers the construct, and TestKnownDefects asks for the
// case to be kept as a regression test.
//
// NVN_SYNTH_KNOWN=1 generates the constructs anyway.
var Known = map[string]string{
	"flat-net-n-suffix":     "flat nets x1.n1 and x1.n2 are read as sub-nodes of one net x1",
	"cap-mult-merge":        "a capacitor with m is not equal to the same capacitance in two",
	"tie-break":             "ties of devices and of their nets are broken independently in symmetric circuits",
	"cdl-model-after-param": "CDL: $[model] after name=value is read as part of the value",
	"cdl-detection":         "CDL files whose only marks are $W=, $L= or $[model] are read as SPICE or HSPICE",
	"parasitic-cap-args":    "a parasitic capacitor with a model or an m of its cell is ignored",
}

// Avoid reports whether the generator must avoid the constructs of a
// known defect.
func Avoid(id string) bool {
	_, listed := Known[id]
	return listed && os.Getenv("NVN_SYNTH_KNOWN") == ""
}
