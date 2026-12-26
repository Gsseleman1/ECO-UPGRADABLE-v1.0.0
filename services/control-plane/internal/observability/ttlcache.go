package observability

import (
	"context"
	"sync"
	"time"
)

type cacheEntry[T any] struct {
	value     T
	expiresAt time.Time
}

type inflightCall[T any] struct {
	done  chan struct{}
	value T
	err   error
}

// TTLCache is a thread-safe, single-flight short-TTL cache with zero external dependencies.
// Concurrent cache misses for the same key coalesce into a single loader call so traffic spikes
// cannot stampede the backing Postgres database.
type TTLCache[T any] struct {
	ttl      time.Duration
	mu       sync.Mutex
	entries  map[string]cacheEntry[T]
	inflight map[string]*inflightCall[T]
}

// NewTTLCache creates a single-flight TTL cache with the given entry TTL.
func NewTTLCache[T any](ttl time.Duration) *TTLCache[T] {
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	return &TTLCache[T]{
		ttl:      ttl,
		entries:  make(map[string]cacheEntry[T]),
		inflight: make(map[string]*inflightCall[T]),
	}
}

// GetOrLoad returns a warm cached value (hit=true) or coalesces concurrent misses into one loader call.
func (c *TTLCache[T]) GetOrLoad(ctx context.Context, key string, loader func(context.Context) (T, error)) (T, bool, error) {
	now := time.Now()
	c.mu.Lock()
	if ent, ok := c.entries[key]; ok && now.Before(ent.expiresAt) {
		val := ent.value
		c.mu.Unlock()
		return val, true, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.value, false, call.err
		case <-ctx.Done():
			var zero T
			return zero, false, ctx.Err()
		}
	}
	call := &inflightCall[T]{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	// Run loader with a detached bounded context so one disconnecting client
	// cannot abort other coalesced waiters sharing this single-flight fill.
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	val, err := loader(loadCtx)
	cancel()

	c.mu.Lock()
	call.value = val
	call.err = err
	if err == nil {
		c.entries[key] = cacheEntry[T]{
			value:     val,
			expiresAt: time.Now().Add(c.ttl),
		}
	}
	delete(c.inflight, key)
	close(call.done)
	c.mu.Unlock()

	return val, false, err
}

// Invalidate removes a single key from the cache.
func (c *TTLCache[T]) Invalidate(key string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

// InvalidateAll clears all cached entries immediately (e.g., after an incident mutation or probe run).
func (c *TTLCache[T]) InvalidateAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.entries)
	c.mu.Unlock()
}
