package waf

import (
	"context"
	"math"
	"sync"
	"time"
)

// RateLimitResult reports the outcome of a sliding-window rate limit check.
type RateLimitResult struct {
	Allowed      bool `json:"allowed"`
	Remaining    int  `json:"remaining"`
	Limit        int  `json:"limit"`
	ResetSeconds int  `json:"reset_seconds"`
}

// RedisSlidingWindowBackend optionally backs SlidingWindowLimiter with Redis ZSET commands
// (ZREMRANGEBYSCORE / ZADD / ZCARD).
type RedisSlidingWindowBackend interface {
	SlidingWindowAllow(ctx context.Context, key string, limit int, window time.Duration, now time.Time) (RateLimitResult, error)
}

// SlidingWindowLimiter enforces per-key sliding-window rate limits with thread-safe in-memory
// timestamp buckets and optional Redis ZSET backing.
type SlidingWindowLimiter struct {
	mu      sync.Mutex
	buckets map[string][]int64
	redis   RedisSlidingWindowBackend
	nowFn   func() time.Time
}

// NewSlidingWindowLimiter constructs a new SlidingWindowLimiter.
func NewSlidingWindowLimiter(redisBackend RedisSlidingWindowBackend) *SlidingWindowLimiter {
	return &SlidingWindowLimiter{
		buckets: make(map[string][]int64),
		redis:   redisBackend,
		nowFn:   time.Now,
	}
}

// Allow checks and records a hit for key within the sliding window.
func (l *SlidingWindowLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) RateLimitResult {
	if limit <= 0 || window <= 0 {
		return RateLimitResult{Allowed: true, Remaining: limit, Limit: limit, ResetSeconds: 0}
	}
	now := l.nowFn().UTC()
	if l.redis != nil {
		if res, err := l.redis.SlidingWindowAllow(ctx, key, limit, window, now); err == nil {
			return res
		}
	}

	nowNs := now.UnixNano()
	cutoffNs := now.Add(-window).UnixNano()

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) > 10000 {
		// Opportunistically prune stale keys to bound memory usage.
		for k, ts := range l.buckets {
			if len(ts) == 0 || ts[len(ts)-1] <= cutoffNs {
				delete(l.buckets, k)
			}
		}
	}

	ts := l.buckets[key]
	// Drop timestamps older than the sliding window.
	keep := 0
	for keep < len(ts) && ts[keep] <= cutoffNs {
		keep++
	}
	if keep > 0 {
		ts = append([]int64(nil), ts[keep:]...)
	}

	if len(ts) >= limit {
		oldestNs := ts[0]
		resetDur := time.Duration(oldestNs+window.Nanoseconds()-nowNs) * time.Nanosecond
		resetSec := int(math.Ceil(resetDur.Seconds()))
		if resetSec < 1 {
			resetSec = 1
		}
		l.buckets[key] = ts
		return RateLimitResult{
			Allowed:      false,
			Remaining:    0,
			Limit:        limit,
			ResetSeconds: resetSec,
		}
	}

	ts = append(ts, nowNs)
	l.buckets[key] = ts
	remaining := limit - len(ts)
	if remaining < 0 {
		remaining = 0
	}
	resetSec := int(math.Ceil(window.Seconds()))
	if resetSec < 1 {
		resetSec = 1
	}
	return RateLimitResult{
		Allowed:      true,
		Remaining:    remaining,
		Limit:        limit,
		ResetSeconds: resetSec,
	}
}
