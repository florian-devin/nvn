package parallel

import (
	"math/rand"
	"sort"
	"testing"
)

// Covers: REQ-GEN-038
func TestSortStableMatchesSliceStable(t *testing.T) {
	for _, n := range []int{0, 1, 100, sortShard, sortShard + 1, 5*sortShard + 77} {
		r := rand.New(rand.NewSource(int64(n)))
		keys := make([]int, n)
		for i := range keys {
			keys[i] = r.Intn(50) // many ties: stability matters
		}
		want := make([]int32, n)
		for i := range want {
			want[i] = int32(i)
		}
		sort.SliceStable(want, func(i, j int) bool { return keys[want[i]] < keys[want[j]] })
		for _, w := range []int{1, 3, 8} {
			got := make([]int32, n)
			for i := range got {
				got[i] = int32(i)
			}
			SortStable(New(w), got, func(a, b int32) bool { return keys[a] < keys[b] })
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("n=%d workers=%d: differs at %d", n, w, i)
				}
			}
		}
	}
}
