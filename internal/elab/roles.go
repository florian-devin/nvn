package elab

import (
	"strconv"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/ir"
)

// Pin roles per device kind, in canonical order
// (specs/parsing/device-classification.md#pin-roles-and-permutability).
var kindRoles = map[ir.DeviceKind][]string{
	ir.KindNMOS:  {"d", "g", "s", "b", "e"},
	ir.KindPMOS:  {"d", "g", "s", "b", "e"},
	ir.KindMOS:   {"d", "g", "s", "b", "e"},
	ir.KindRes:   {"p", "n"},
	ir.KindCap:   {"p", "n"},
	ir.KindInd:   {"p", "n"},
	ir.KindDiode: {"a", "k"},
	ir.KindBJT:   {"c", "b", "e", "s"},
	ir.KindJFET:  {"d", "g", "s"},
	ir.KindVSrc:  {"p", "n"},
	ir.KindISrc:  {"p", "n"},
	ir.KindCtrl:  {"p", "n", "cp", "cn"},
}

// Roles returns the pin roles of a device of kind k with n nodes. Nodes
// beyond the kind's roles, and every node of kinds without roles, are
// numbered from 1. ports are the port names of a black-box cell (nil when
// unknown).
func Roles(k ir.DeviceKind, n int, ports []string) []string {
	out := make([]string, n)
	var base []string
	if k == ir.KindBlackBox || k == ir.KindInstance {
		base = ports
	} else {
		base = kindRoles[k]
	}
	for i := range out {
		if i < len(base) {
			out[i] = base[i]
		} else {
			out[i] = strconv.Itoa(i + 1)
		}
	}
	return out
}

// PinClass returns the class of a pin for matching: permutable pins share
// one class (MOS and JFET d/s → "sd", R/C/L p/n → "pn"), other pins keep
// their role (specs/comparison/matching.md#graph-model).
func PinClass(k ir.DeviceKind, role string) string {
	switch {
	case classify.IsMOS(k) || k == ir.KindJFET:
		if role == "d" || role == "s" {
			return "sd"
		}
	case k == ir.KindRes || k == ir.KindCap || k == ir.KindInd:
		if role == "p" || role == "n" {
			return "pn"
		}
	}
	return role
}
