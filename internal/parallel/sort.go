package parallel

import "sort"

// sortShard is the number of elements sorted per task, fixed so that the
// work split does not depend on the number of workers.
const sortShard = 8192

// SortStable sorts xs stably by less: shards are sorted in parallel, then
// merged pairwise, each round's merges in parallel. The result is the one
// of sort.SliceStable whatever the number of workers.
func SortStable(p *Pool, xs []int32, less func(a, b int32) bool) {
	n := len(xs)
	if n <= sortShard {
		sort.SliceStable(xs, func(i, j int) bool { return less(xs[i], xs[j]) })
		return
	}
	shards := Shards(n, sortShard)
	p.For(len(shards), func(i int) {
		s := xs[shards[i][0]:shards[i][1]]
		sort.SliceStable(s, func(a, b int) bool { return less(s[a], s[b]) })
	})
	src, dst := xs, make([]int32, n)
	for width := sortShard; width < n; width *= 2 {
		runs := (n + 2*width - 1) / (2 * width)
		p.For(runs, func(r int) {
			lo := r * 2 * width
			mid, hi := min(lo+width, n), min(lo+2*width, n)
			i, j, k := lo, mid, lo
			for i < mid && j < hi {
				// Stable: the left run wins ties.
				if less(src[j], src[i]) {
					dst[k] = src[j]
					j++
				} else {
					dst[k] = src[i]
					i++
				}
				k++
			}
			k += copy(dst[k:], src[i:mid])
			copy(dst[k:], src[j:hi])
		})
		src, dst = dst, src
	}
	if &src[0] != &xs[0] {
		copy(xs, src)
	}
}
