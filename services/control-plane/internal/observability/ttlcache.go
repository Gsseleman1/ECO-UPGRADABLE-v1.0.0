package observability

import (
	"context"
	"sync"
	"time"
)

type cacheEntry[T any] struct {
	value      T
	expiresAt  time.Time // end of fresh TTL
	staleUntil time.Time // end of stale-while-revalidate grace window (== expiresAt when SWR disabled)
}

type inflightCall[T any] struct {
	done  chan struct{}
	value T
	err   error
}

// TTLCache is a thread-safe, single-flight short-TTL cache with zero external dependencies.
// Concurrent cache misses for the same key coalesce into a single loader call so traffic spikes
// cannot stampede the backing Postgres database.
//
// Upgrade 37: optional stale-while-revalidate (SWR). When a stale grace window is configured,
// a request arriving after the fresh TTL but inside the grace window receives the stale value
// immediately while exactly one background goroutine refreshes the entry (bounded timeout and
// panic recovery). Invalidate/InvalidateAll bump a generation so an in-flight refresh that
// started before the invalidation can never resurrect stale data.
type TTLCache[T any] struct {
	ttl        time.Duration
	staleGrace time.Duration
	mu         sync.Mutex
	entries    map[string]cacheEntry[T]
	inflight   map[string]*inflightCall[T]
	refreshing map[string]bool
	gen        map[string]uint64
	allGen     uint64

	refreshTimeout time.Duration
}

// NewTTLCache creates a single-flight TTL cache with the given entry TTL (no stale window).
func NewTTLCache[T any](ttl time.Duration) *TTLCache[T] {
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	return &TTLCache[T]{
		ttl:            ttl,
		entries:        make(map[string]cacheEntry[T]),
		inflight:       make(map[string]*inflightCall[T]),
		refreshing:     make(map[string]bool),
		gen:            make(map[string]uint64),
		refreshTimeout: 15 * time.Second,
	}
}

// NewSWRCache creates a single-flight TTL cache with stale-while-revalidate: entries stay
// servable (stale) for staleGrace after the fresh TTL while one background refresh runs.
func NewSWRCache[T any](ttl, staleGrace time.Duration) *TTLCache[T] {
	c := NewTTLCache[T](ttl)
	if staleGrace > 0 {
		c.staleGrace = staleGrace
	}
	return c
}

func (c *TTLCache[T]) generationLocked(key string) uint64 {
	return c.allGen + c.gen[key]
}

func (c *TTLCache[T]) storeLocked(key string, val T) {
	now := time.Now()
	c.entries[key] = cacheEntry[T]{
		value:      val,
		expiresAt:  now.Add(c.ttl),
		staleUntil: now.Add(c.ttl + c.staleGrace),
	}
}

// GetOrLoad returns a warm cached value (hit=true) or coalesces concurrent misses into one loader call.
// With SWR enabled, a stale-but-servable value is returned immediately (hit=true) while a single
// background refresh updates the entry.
func (c *TTLCache[T]) GetOrLoad(ctx context.Context, key string, loader func(context.Context) (T, error)) (T, bool, error) {
	now := time.Now()
	c.mu.Lock()
	if ent, ok := c.entries[key]; ok {
		if now.Before(ent.expiresAt) {
			val := ent.value
			c.mu.Unlock()
			return val, true, nil
		}
		if c.staleGrace > 0 && now.Before(ent.staleUntil) {
			val := ent.value
			if !c.refreshing[key] {
				c.refreshing[key] = true
				gen := c.generationLocked(key)
				go c.refresh(key, gen, loader)
			}
			c.mu.Unlock()
			return val, true, nil
		}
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
	gen := c.generationLocked(key)
	c.mu.Unlock()

	// Run loader with a detached bounded context so one disconnecting client
	// cannot abort other coalesced waiters sharing this single-flight fill.
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.refreshTimeout)
	val, err := loader(loadCtx)
	cancel()

	c.mu.Lock()
	call.value = val
	call.err = err
	if err == nil && c.generationLocked(key) == gen {
		c.storeLocked(key, val)
	}
	delete(c.inflight, key)
	close(call.done)
	c.mu.Unlock()

	return val, false, err
}

// refresh performs one background SWR reload.
func (c *TTLCache[T]) refresh(key string, gen uint64, loader func(context.Context) (T, error)) {
	defer func() {
		if rec := recover(); rec != nil {
			c.mu.Lock()
			delete(c.refreshing, key)
			c.mu.Unlock()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), c.refreshTimeout)
	val, err := loader(ctx)
	cancel()

	c.mu.Lock()
	delete(c.refreshing, key)
	if err == nil && c.generationLocked(key) == gen {
		c.storeLocked(key, val)
	}
	c.mu.Unlock()
}

// Invalidate removes a single key from the cache (fresh and stale copies).
func (c *TTLCache[T]) Invalidate(key string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.entries, key)
	c.gen[key]++
	c.mu.Unlock()
}

// InvalidateAll clears all cached entries immediately (e.g., after an incident mutation or probe run).
func (c *TTLCache[T]) InvalidateAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.entries)
	c.allGen++
	clear(c.gen)
	c.mu.Unlock()
}

// Contains reports whether key currently holds a fresh or stale-servable entry.
func (c *TTLCache[T]) Contains(key string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.entries[key]
	if !ok {
		return false
	}
	until := ent.staleUntil
	if until.IsZero() || until.Before(ent.expiresAt) {
		until = ent.expiresAt
	}
	return time.Now().Before(until)
}
