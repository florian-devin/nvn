package parallel

import (
	"sync/atomic"
	"testing"
)

func TestForBoundsConcurrency(t *testing.T) {
	for _, w := range []int{2, 8} {
		p := New(w)
		var running, peak atomic.Int64
		outs := [2][]int{make([]int, 500), make([]int, 500)}
		// Two concurrent loops share the pool.
		done := make(chan struct{})
		run := func(out []int) {
			p.For(500, func(i int) {
				r := running.Add(1)
				for {
					pk := peak.Load()
					if r <= pk || peak.CompareAndSwap(pk, r) {
						break
					}
				}
				out[i] = i
				running.Add(-1)
			})
			done <- struct{}{}
		}
		go run(outs[0])
		go run(outs[1])
		<-done
		<-done
		if peak.Load() > int64(w) {
			t.Errorf("workers=%d: %d tasks ran at once", w, peak.Load())
		}
		for _, out := range outs {
			for i := 0; i < 500; i++ {
				if out[i] != i {
					t.Fatalf("workers=%d: slot %d = %d", w, i, out[i])
				}
			}
		}
	}
}

// Covers: REQ-GEN-039
func TestOneWorkerRunsInline(t *testing.T) {
	p := New(1)
	order := []int{}
	p.For(5, func(i int) { order = append(order, i) }) // no data race: in-line
	for i, v := range order {
		if v != i {
			t.Fatalf("order = %v", order)
		}
	}
}

func TestEach(t *testing.T) {
	p := New(4)
	in := make(chan func())
	var sum atomic.Int64
	go func() {
		for i := 1; i <= 100; i++ {
			in <- func() { sum.Add(int64(i)) }
		}
		close(in)
	}()
	p.Each(in)
	if sum.Load() != 5050 {
		t.Errorf("sum = %d", sum.Load())
	}
}

func TestShards(t *testing.T) {
	s := Shards(10, 4)
	if len(s) != 3 || s[0] != [2]int{0, 4} || s[2] != [2]int{8, 10} {
		t.Errorf("Shards = %v", s)
	}
	if len(Shards(0, 4)) != 0 {
		t.Error("empty")
	}
}
