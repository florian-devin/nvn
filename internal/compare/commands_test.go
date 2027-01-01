package compare

import (
	"strconv"
	"testing"
)

// Covers: REQ-CMP-104
//
// Lists too long for the table still give increasing pairs of equal
// commands.
func TestCommonSubsequenceLong(t *testing.T) {
	var a, b []string
	for i := range 3000 {
		a = append(a, "a"+strconv.Itoa(i), "x"+strconv.Itoa(i))
		b = append(b, "b"+strconv.Itoa(i), "x"+strconv.Itoa(i))
	}
	a, b = append(a, "enda"), append(b, "endb")
	got := commonSubsequence(a, b)
	if len(got) != 3000 {
		t.Fatalf("%d pairs", len(got))
	}
	for k, p := range got {
		if a[p[0]] != b[p[1]] || k > 0 && (p[0] <= got[k-1][0] || p[1] <= got[k-1][1]) {
			t.Fatalf("pair %d: %v", k, p)
		}
	}
}
