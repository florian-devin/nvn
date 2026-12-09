package classify

import (
	"fmt"
	"path"
	"strings"
)

// PinSwap declares permutable pins of a black-box cell (the pin_swap
// netlist option, specs/parsing/device-classification.md#pin-roles-and-permutability).
type PinSwap struct {
	// Cell is a glob on the cell name, lower case.
	Cell string
	// Roles are the roles (port names, or numbers when the ports are
	// unknown) of the pins that may be swapped, lower case.
	Roles []string
}

// ParsePinSwapItem parses "CELL:ROLE/ROLE[/ROLE…]", for example
// "PULLMOS:1/3" or "nch_mac:d/s".
func ParsePinSwapItem(s string) (PinSwap, error) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return PinSwap{}, fmt.Errorf("%q: expected CELL:ROLE/ROLE", s)
	}
	cell := strings.ToLower(strings.TrimSpace(s[:i]))
	if _, err := path.Match(cell, ""); err != nil || cell == "" {
		return PinSwap{}, fmt.Errorf("%q: invalid cell name or pattern", s)
	}
	var roles []string
	seen := map[string]bool{}
	for _, r := range strings.Split(s[i+1:], "/") {
		r = strings.ToLower(strings.TrimSpace(r))
		if r == "" || seen[r] {
			return PinSwap{}, fmt.Errorf("%q: expected at least two different roles separated by /", s)
		}
		seen[r] = true
		roles = append(roles, r)
	}
	if len(roles) < 2 {
		return PinSwap{}, fmt.Errorf("%q: expected at least two different roles separated by /", s)
	}
	return PinSwap{Cell: cell, Roles: roles}, nil
}

// ParsePinSwap parses the items of the pin_swap option.
func ParsePinSwap(items []string) ([]PinSwap, error) {
	out := make([]PinSwap, 0, len(items))
	for _, it := range items {
		p, err := ParsePinSwapItem(it)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Classes returns, for the pins of a cell (their roles in order), the
// matching class of each pin: "" for a pin that is not permutable, else
// a class shared by the pins that may be swapped. A role that several
// rules claim belongs to the first one.
func Classes(rules []PinSwap, cell string, roles []string) []string {
	var out []string
	cell = strings.ToLower(cell)
	for _, r := range rules {
		if ok, _ := path.Match(r.Cell, cell); !ok {
			continue
		}
		class := "~" + r.Roles[0]
		for i, role := range roles {
			role = strings.ToLower(role)
			for _, x := range r.Roles {
				if x != role {
					continue
				}
				if out == nil {
					out = make([]string, len(roles))
				}
				if out[i] == "" {
					out[i] = class
				}
			}
		}
	}
	return out
}
