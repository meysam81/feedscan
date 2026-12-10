package scanner

import "sync"

// Parallel calls fn on every item, at most limit at a time, and returns the
// results in the order of items. It knows nothing about cancellation: an fn
// that should stop early checks its own context and returns at once.
func Parallel[T, R any](limit int, items []T, fn func(T) R) []R {
	sem := make(chan struct{}, limit)
	results := make([]R, len(items))
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = fn(item) // each goroutine owns its slot
		}()
	}
	wg.Wait()
	return results
}
