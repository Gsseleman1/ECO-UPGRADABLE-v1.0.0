package envvars

import (
	"sync"
	"time"
)

// DefaultRevealLimit is the default number of secret reveals allowed per (user, project) per window.
const DefaultRevealLimit = 5

// RevealLimiter is an in-memory sliding-window rate limiter keyed by (user, project).
type RevealLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string][]time.Time
	now    func() time.Time
}

func NewRevealLimiter(limit int, window time.Duration) *RevealLimiter {
	if limit <= 0 {
		limit = DefaultRevealLimit
	}
	if window <= 0 {
		window = time.Minute
	}
	return &RevealLimiter{limit: limit, window: window, hits: map[string][]time.Time{}, now: time.Now}
}

// Limit returns the configured number of reveals per window.
func (l *RevealLimiter) Limit() int { return l.limit }

// Allow records an attempt and reports whether it is permitted. When denied it returns
// the duration until the oldest hit leaves the window (for Retry-After).
func (l *RevealLimiter) Allow(userID, projectID string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key := userID + "|" + projectID
	now := l.now()
	cutoff := now.Add(-l.window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.hits[key] = kept
		retry := kept[0].Add(l.window).Sub(now)
		if retry < time.Second {
			retry = time.Second
		}
		return false, retry
	}
	l.hits[key] = append(kept, now)
	return true, 0
}
