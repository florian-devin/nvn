package classify

import (
	"fmt"
	"path"
	"strconv"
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
// "MYCELL:1/3" or "nch_mac:d/s".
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
// a class shared by the pins that may be swapped. Each rule has a class
// of its own, and a role that several rules claim belongs to the first
// one. unused lists the rules that name the cell but give their class to
// fewer than two pins (indexes in rules), because the roles are not pins
// of the cell or an earlier rule claimed them: they do nothing.
func Classes(rules []PinSwap, cell string, roles []string) (classes []string, unused []int) {
	cell = strings.ToLower(cell)
	for ri, r := range rules {
		if ok, _ := path.Match(r.Cell, cell); !ok {
			continue
		}
		class := "~" + strconv.Itoa(ri) + ":" + r.Roles[0]
		given := 0
		for i, role := range roles {
			role = strings.ToLower(role)
			for _, x := range r.Roles {
				if x != role {
					continue
				}
				if classes == nil {
					classes = make([]string, len(roles))
				}
				if classes[i] == "" {
					classes[i] = class
					given++
				}
			}
		}
		if given < 2 {
			unused = append(unused, ri)
		}
	}
	return classes, unused
}

// Union joins pin_swap item lists without repeating an item, in order.
// Both sides of a comparison use the union of their items, so that a
// cell's pins get the same classes on both sides.
func Union(lists ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, it := range l {
			k := ItemKey(it)
			if !seen[k] {
				seen[k] = true
				out = append(out, it)
			}
		}
	}
	return out
}

// ItemKey identifies a pin_swap item regardless of case and spaces.
func ItemKey(item string) string {
	return strings.ToLower(strings.Join(strings.Fields(item), ""))
}
