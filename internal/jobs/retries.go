package jobs

import "sync"

// retries counts failures per item so a passing error (network, CD2 not ready,
// disk busy) is retried a few times, with the runner's backoff in between,
// before the item is marked failed for good. Kept in memory: a restart tries again.
type retries struct {
	mu sync.Mutex
	n  map[string]int
}

const maxTries = 3

// fail records a failure; true once the item has failed maxTries times.
func (r *retries) fail(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.n == nil {
		r.n = map[string]int{}
	}
	r.n[key]++
	if r.n[key] >= maxTries {
		delete(r.n, key)
		return true
	}
	return false
}

func (r *retries) ok(key string) {
	r.mu.Lock()
	delete(r.n, key)
	r.mu.Unlock()
}
