// Package parallel runs CPU-bound work on the workers allocated to nvn
// (specs/architecture/parallelism-and-resources.md#how-work-is-parallelised).
package parallel

import (
	"sync"
	"sync/atomic"
)

// Pool bounds the number of tasks running at the same time. One pool is
// shared by every stage, so nested or concurrent loops never use more than
// the allocated workers. With one worker, work runs in-line in the calling
// goroutine (REQ-GEN-039); callers then never run loops from several
// goroutines. Tasks must not start nested loops on the same pool.
type Pool struct {
	workers int
	sem     chan struct{}
}

// New returns a pool of n workers (at least 1).
func New(n int) *Pool {
	if n < 1 {
		n = 1
	}
	return &Pool{workers: n, sem: make(chan struct{}, n)}
}

// Workers returns the number of workers.
func (p *Pool) Workers() int { return p.workers }

// Sequential reports whether the pool runs everything in-line.
func (p *Pool) Sequential() bool { return p.workers == 1 }

// For calls fn(i) for every i in [0, n) and returns when all calls have
// returned. Calls run concurrently on the pool; fn must write its result to
// its own slot so that results do not depend on scheduling.
func (p *Pool) For(n int, fn func(i int)) {
	if n <= 0 {
		return
	}
	if p.workers == 1 || n == 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	g := min(n, p.workers)
	wg.Add(g)
	for range g {
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				p.sem <- struct{}{}
				fn(i)
				<-p.sem
			}
		}()
	}
	wg.Wait()
}

// Each calls fn for every item received from in, concurrently on the pool,
// until in is closed.
func (p *Pool) Each(in <-chan func()) {
	if p.workers == 1 {
		for f := range in {
			f()
		}
		return
	}
	var wg sync.WaitGroup
	for range p.workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range in {
				p.sem <- struct{}{}
				f()
				<-p.sem
			}
		}()
	}
	wg.Wait()
}

// Shards splits n items into contiguous shards of at most size items, so
// that the split does not depend on the number of workers (REQ-GEN-038).
func Shards(n, size int) [][2]int {
	var s [][2]int
	for lo := 0; lo < n; lo += size {
		s = append(s, [2]int{lo, min(n, lo+size)})
	}
	return s
}
