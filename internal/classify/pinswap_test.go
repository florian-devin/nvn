package classify

import (
	"reflect"
	"testing"
)

// Covers: REQ-PAR-037
func TestParsePinSwapItem(t *testing.T) {
	p, err := ParsePinSwapItem(" PULLMOS : 1 / 3 ")
	if err != nil || p.Cell != "pullmos" || !reflect.DeepEqual(p.Roles, []string{"1", "3"}) {
		t.Fatalf("got %+v, %v", p, err)
	}
	for _, bad := range []string{"PULLMOS", "PULLMOS:1", "PULLMOS:1/1", ":1/3", "x:1//3", "[:1/2"} {
		if _, err := ParsePinSwapItem(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestClasses(t *testing.T) {
	rules, err := ParsePinSwap([]string{"nch_*:d/s", "nand2:a/b/c", "nch_mac:g/b"})
	if err != nil {
		t.Fatal(err)
	}
	got := Classes(rules, "NCH_MAC", []string{"d", "g", "s", "b"})
	// d/s from the first rule; g/b from the third.
	want := []string{"~d", "~g", "~d", "~g"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := Classes(rules, "inv", []string{"a", "y"}); got != nil {
		t.Errorf("unrelated cell: %v", got)
	}
}
