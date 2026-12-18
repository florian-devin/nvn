package ir

import "testing"

// Every hint is for a code of the catalogue.
// Covers: REQ-CLI-027
func TestHintsAreForKnownCodes(t *testing.T) {
	known := map[string]bool{}
	for _, c := range Catalogue {
		known[c.Code] = true
	}
	for code := range Hints {
		if !known[code] {
			t.Errorf("hint for %s, which is not in the catalogue", code)
		}
	}
}
