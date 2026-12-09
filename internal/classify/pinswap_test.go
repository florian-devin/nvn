package classify

import (
	"reflect"
	"testing"
)

// Covers: REQ-PAR-037
func TestParsePinSwapItem(t *testing.T) {
	p, err := ParsePinSwapItem(" MYCELL : 1 / 3 ")
	if err != nil || p.Cell != "mycell" || !reflect.DeepEqual(p.Roles, []string{"1", "3"}) {
		t.Fatalf("got %+v, %v", p, err)
	}
	for _, bad := range []string{"MYCELL", "MYCELL:1", "MYCELL:1/1", ":1/3", "x:1//3", "[:1/2"} {
		if _, err := ParsePinSwapItem(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

// Covers: REQ-PAR-037
func TestClasses(t *testing.T) {
	rules, err := ParsePinSwap([]string{"nch_*:d/s", "nand2:a/b/c", "nch_mac:g/b"})
	if err != nil {
		t.Fatal(err)
	}
	got, unused := Classes(rules, "NCH_MAC", []string{"d", "g", "s", "b"})
	// d/s from the first rule; g/b from the third.
	want := []string{"~0:d", "~2:g", "~0:d", "~2:g"}
	if !reflect.DeepEqual(got, want) || unused != nil {
		t.Errorf("got %v %v, want %v", got, unused, want)
	}
	if got, _ := Classes(rules, "inv", []string{"a", "y"}); got != nil {
		t.Errorf("unrelated cell: %v", got)
	}
}

// Covers: REQ-PAR-037
// Two rules that share a role do not merge: the role belongs to the
// first rule, and the other pins of the second rule are not swappable
// with the pins of the first.
func TestClassesDoNotMerge(t *testing.T) {
	rules, err := ParsePinSwap([]string{"CELL:a/b", "CELL:a/c"})
	if err != nil {
		t.Fatal(err)
	}
	got, unused := Classes(rules, "cell", []string{"a", "b", "c"})
	if got[0] != got[1] || got[2] == got[0] {
		t.Errorf("classes %v: c must not join a/b", got)
	}
	// The second rule only gives its class to c, which swaps with
	// nothing: it does nothing and says so.
	if len(unused) != 1 || unused[0] != 1 {
		t.Errorf("unused %v, want [1]", unused)
	}
	rules, _ = ParsePinSwap([]string{"nch_*:d/s", "nch_mac:d/b"})
	got, _ = Classes(rules, "nch_mac", []string{"d", "g", "s", "b"})
	if got[3] == got[0] {
		t.Errorf("classes %v: b must not join d/s", got)
	}
}

// Covers: REQ-PAR-037
func TestClassesUnused(t *testing.T) {
	rules, _ := ParsePinSwap([]string{"MYCELL:1/3", "mycell:d/s", "other:1/2"})
	_, unused := Classes(rules, "MYCELL", []string{"d", "g", "s", "b"})
	if !reflect.DeepEqual(unused, []int{0}) {
		t.Errorf("unused %v, want [0]", unused)
	}
}

func TestUnion(t *testing.T) {
	got := Union([]string{"A:1/3", "b:x/y"}, []string{"a : 1/3", "c:1/2"})
	if !reflect.DeepEqual(got, []string{"A:1/3", "b:x/y", "c:1/2"}) {
		t.Errorf("got %v", got)
	}
}
