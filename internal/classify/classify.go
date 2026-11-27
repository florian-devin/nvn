// Package classify decides device kinds from element prefixes, model types
// and naming rules (specs/parsing/device-classification.md).
package classify

import (
	"regexp"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
)

// Rule maps model or subcircuit names to a device kind (device_type_rules).
type Rule struct {
	Match *regexp.Regexp
	Kind  ir.DeviceKind
}

// DefaultRules are the default device_type_rules (REQ-PAR-032). The first
// alternative matches PDK device names (sky130_fd_pr__nfet_01v8,
// sg13_lv_nmos); the second matches short model names (nch, nch_svt, n,
// nlvt) but not cell names that merely start with the letter (nand2).
var DefaultRules = []Rule{
	{regexp.MustCompile(`(?i)(^|[_.])(nfet|nmos|nch)([_.]|$)|^(n|nch|nmos|nfet|nlvt|nsvt|nhvt)([_.0-9]|$)`), ir.KindNMOS},
	{regexp.MustCompile(`(?i)(^|[_.])(pfet|pmos|pch)([_.]|$)|^(p|pch|pmos|pfet|plvt|psvt|phvt)([_.0-9]|$)`), ir.KindPMOS},
}

// KindFromName applies rules in order; the first match wins.
func KindFromName(rules []Rule, name string) (ir.DeviceKind, bool) {
	for _, r := range rules {
		if r.Match.MatchString(name) {
			return r.Kind, true
		}
	}
	return ir.KindNone, false
}

// spectreMOS are Spectre MOS model families whose polarity comes from
// their type parameter.
var spectreMOS = map[string]bool{
	"bsim3v3": true, "bsim3": true, "bsim4": true, "bsimsoi": true, "bsimcmg": true,
	"bsimbulk": true, "psp103": true, "psp102": true, "hisim2": true, "hisimhv": true,
	"mos1": true, "mos2": true, "mos3": true, "mos9": true, "mos11": true, "ekv": true,
	"bsim6": true, "mos902": true, "mos903": true,
}

// ModelKind returns the device kind of a model type (any dialect).
// typeParam is the model's "type" parameter for Spectre MOS families
// ("n" or "p"), "" when absent.
func ModelKind(typ, typeParam string) ir.DeviceKind {
	t := strings.ToLower(typ)
	switch t {
	case "nmos":
		return ir.KindNMOS
	case "pmos":
		return ir.KindPMOS
	case "r", "res", "resistor":
		return ir.KindRes
	case "c", "cap", "capacitor":
		return ir.KindCap
	case "l", "ind", "inductor":
		return ir.KindInd
	case "d", "diode":
		return ir.KindDiode
	case "npn", "pnp", "bjt", "vbic", "hicum", "hbt":
		return ir.KindBJT
	case "njf", "pjf", "jfet":
		return ir.KindJFET
	}
	if spectreMOS[t] {
		switch strings.ToLower(typeParam) {
		case "n":
			return ir.KindNMOS
		case "p":
			return ir.KindPMOS
		}
		return ir.KindMOS
	}
	return ir.KindOther
}

// PrefixKind returns the kind of a SPICE element from its prefix letter,
// for elements whose kind does not depend on a master. M and X depend on
// their master and return KindNone.
func PrefixKind(prefix byte) ir.DeviceKind {
	switch prefix | 0x20 {
	case 'r':
		return ir.KindRes
	case 'c':
		return ir.KindCap
	case 'l':
		return ir.KindInd
	case 'k':
		return ir.KindMutual
	case 'd':
		return ir.KindDiode
	case 'q':
		return ir.KindBJT
	case 'j':
		return ir.KindJFET
	case 'v':
		return ir.KindVSrc
	case 'i':
		return ir.KindISrc
	case 'e', 'f', 'g', 'h':
		return ir.KindCtrl
	case 'm', 'x':
		return ir.KindNone
	}
	return ir.KindOther
}

// IsMOS reports whether a kind is a MOS transistor.
func IsMOS(k ir.DeviceKind) bool {
	return k == ir.KindNMOS || k == ir.KindPMOS || k == ir.KindMOS
}
