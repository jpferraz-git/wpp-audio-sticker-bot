package worker

import (
	"sync"
	"time"
)

// RateLimiter enforces a sliding-window request cap per sender.
// All map reads and writes are guarded by mu because Go maps panic on concurrent access.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	now     func() time.Time
	buckets map[string][]time.Time
}

// NewRateLimiter creates a per-sender sliding-window rate limiter.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return newRateLimiterWithClock(limit, window, time.Now)
}

func newRateLimiterWithClock(limit int, window time.Duration, clock func() time.Time) *RateLimiter {
	return &RateLimiter{
		limit:   limit,
		window:  window,
		now:     clock,
		buckets: make(map[string][]time.Time),
	}
}

// Allow reports whether sender may start a new job now and records the attempt if allowed.
func (r *RateLimiter) Allow(sender string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now()
	cutoff := now.Add(-r.window)

	// Filter timestamps still inside the active window.
	prev := r.buckets[sender]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}

	if len(kept) >= r.limit {
		r.buckets[sender] = kept
		return false
	}

	r.buckets[sender] = append(kept, now)
	return true
}
