// Package classify decides device kinds from element prefixes, model types
// and naming rules (specs/parsing/device-classification.md).
package classify

import (
	"path"
	"regexp"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
)

// Rule maps model or subcircuit names to a device kind (device_type_rules).
// A rule matches by regular expression or, for the rules the user writes
// (nmos_cells, pmos_cells, not_mos_cells), by case-insensitive glob. A rule
// of kind KindNone excludes the names it matches from every later rule;
// a Soft one only makes them ambiguous (see Lookup).
type Rule struct {
	Match *regexp.Regexp
	Glob  string
	Kind  ir.DeviceKind
	// Soft marks an exclusion that the context may overrule: a name it
	// matches that a later rule gives a MOS kind is ambiguous.
	Soft bool
}

func (r Rule) matches(name string) bool {
	if r.Match != nil && r.Match.MatchString(name) {
		return true
	}
	if r.Glob != "" {
		ok, _ := path.Match(strings.ToLower(r.Glob), strings.ToLower(name))
		return ok
	}
	return false
}

// mosToken matches one separator-delimited word of a name that is a
// transistor: a polarity letter, up to three flavour letters (u, l, h, s,
// e, i, m, g, x: "ull" is ultra-low-leakage), a keyword (mos, fet, ch or a
// threshold flavour lvt, svt, hvt, rvt) and a short suffix (digits, or one
// or two letters such as pg, pd, pu). It matches nmos, nch_svt, nlvt,
// NUHVT, NLLMOS4, PULLMOS, cmos090a_puhvt, NULLMOSPG, PULLMOSPU but not
// nand2, nor2, ndio, pwell_tap, pad or pvt.
const mosToken = `[ulhseimgx]{0,3}(?:mosfet|mos|fet|ch|lvt|svt|hvt|rvt)(?:[0-9][a-z0-9]*|[a-z]{1,2}[0-9]*)?`

// gateWord matches a word that names a logic gate or a sequential cell
// (inv, nand2, nor3x1, xor2, buf, mux4, aoi21, dffr…), optionally
// followed by a drive, size or variant: a number with up to two letters
// before it (2, x4, d2, 2b), or one or two variant letters among r, s, n,
// b, x, z (dffr, dffrs, invx). ao and oa are only words with a number
// (ao21, oa22). A name that has such a word and also looks like a
// transistor (inv_nlvt_buf, nch_nand2, dff_nlvt) is ambiguous.
const gateWord = `(?:(?:inv|buf|nand|nor|and|or|xor|xnor|mux|aoi|oai|tgate|dff)(?:[a-z]{0,2}[0-9][a-z0-9]*|[rsnbxz]{1,2})?|(?:ao|oa)[a-z]{0,2}[0-9][a-z0-9]*)`

// DefaultRules are the default device_type_rules (REQ-PAR-032). The first
// rule makes names with a logic-gate word ambiguous; then the
// first alternative of each MOS rule matches PDK device names
// (sky130_fd_pr__nfet_01v8, sg13_lv_nmos, cmos090a_puhvt) as one word and
// the second matches the short names n and p, with an optional number (n,
// p18). The rules the user writes (UserRules) come before these.
var DefaultRules = []Rule{
	{Match: regexp.MustCompile(`(?i)(?:^|[_.])` + gateWord + `(?:[_.]|$)`), Kind: ir.KindNone, Soft: true},
	{Match: regexp.MustCompile(`(?i)(?:^|[_.])n` + mosToken + `(?:[_.]|$)|^n(?:[_.0-9]|$)`), Kind: ir.KindNMOS},
	{Match: regexp.MustCompile(`(?i)(?:^|[_.])p` + mosToken + `(?:[_.]|$)|^p(?:[_.0-9]|$)`), Kind: ir.KindPMOS},
}

// UserRules builds the rules written by the user, to put before the
// built-in ones: names to exclude (never a MOS), then names to treat as
// NMOS, then as PMOS. Every item is a glob on the whole name, without
// regard to case.
func UserRules(notMOS, nmos, pmos []string) []Rule {
	var out []Rule
	for _, g := range notMOS {
		out = append(out, Rule{Glob: g, Kind: ir.KindNone})
	}
	for _, g := range nmos {
		out = append(out, Rule{Glob: g, Kind: ir.KindNMOS})
	}
	for _, g := range pmos {
		out = append(out, Rule{Glob: g, Kind: ir.KindPMOS})
	}
	return out
}

// ValidGlob reports whether g is a usable pattern.
func ValidGlob(g string) bool {
	_, err := path.Match(g, "")
	return err == nil && strings.TrimSpace(g) != ""
}

// NameResult is what the rules say about a name.
type NameResult struct {
	// Kind is the kind the rules give, or the kind the name would have if
	// it were not ambiguous.
	Kind ir.DeviceKind
	// OK is set when the rules give Kind without doubt.
	OK bool
	// Ambiguous is set when a soft exclusion (a logic-gate word) and a
	// later rule both match: the name may be a transistor of kind Kind or
	// a cell, and the context decides.
	Ambiguous bool
}

// Lookup applies rules in order; the first match wins. A match of an
// exclusion rule (kind KindNone) stops the search: not a MOS. A match of a
// soft exclusion goes on: a later match makes the name ambiguous.
func Lookup(rules []Rule, name string) NameResult {
	soft := false
	for _, r := range rules {
		if !r.matches(name) {
			continue
		}
		if r.Kind == ir.KindNone {
			if r.Soft {
				soft = true
				continue
			}
			return NameResult{}
		}
		return NameResult{Kind: r.Kind, OK: !soft, Ambiguous: soft}
	}
	return NameResult{}
}

// KindFromName applies rules in order; the first match wins. An exclusion
// rule (kind KindNone) stops the search, and an ambiguous name (Lookup) is
// not a MOS here: callers that know the context use Lookup.
func KindFromName(rules []Rule, name string) (ir.DeviceKind, bool) {
	r := Lookup(rules, name)
	if !r.OK {
		return ir.KindNone, false
	}
	return r.Kind, true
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
