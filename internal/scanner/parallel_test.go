package scanner

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestParallelKeepsOrderAndTheLimit(t *testing.T) {
	items := make([]int, 50)
	for i := range items {
		items[i] = i
	}
	var running, peak atomic.Int32
	got := Parallel(4, items, func(i int) int {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(time.Duration(50-i) * 100 * time.Microsecond) // later items finish first
		running.Add(-1)
		return i * i
	})
	want := make([]int, len(items))
	for i := range want {
		want[i] = i * i
	}
	if !slices.Equal(got, want) {
		t.Errorf("results out of order: %v", got)
	}
	if p := peak.Load(); p > 4 || p < 2 {
		t.Errorf("peak concurrency %d, want 2..4", p)
	}
}

func TestParallelWithNothingToDo(t *testing.T) {
	if got := Parallel(3, nil, func(int) int { t.Error("fn called"); return 0 }); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}
