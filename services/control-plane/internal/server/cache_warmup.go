package server

import (
	"context"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/evidence"
	"github.com/eco-upgradable/control-plane/internal/platformstatus"
)

// DefaultWarmupTimeout bounds the Upgrade 39 startup SWR cache warm-up.
const DefaultWarmupTimeout = 10 * time.Second

// CacheWarmup pre-populates the public platform SWR caches (/platform/status,
// /platform/probes, /platform/evidence) in the background after handler construction.
type CacheWarmup struct {
	status   *platformstatus.Handler
	evidence *evidence.Handler

	mu   sync.Mutex
	done chan struct{}
}

func newCacheWarmup(status *platformstatus.Handler, ev *evidence.Handler) *CacheWarmup {
	return &CacheWarmup{status: status, evidence: ev, done: make(chan struct{})}
}

// Start launches the warm-up goroutine. It never blocks the caller, startup, or /healthz.
// The warm-up stops when parent is cancelled (shutdown) or after timeout (<=0 uses 10s).
func (c *CacheWarmup) Start(parent context.Context, timeout time.Duration, logger *slog.Logger) {
	if c == nil {
		return
	}
	if parent == nil {
		parent = context.Background()
	}
	if timeout <= 0 {
		timeout = DefaultWarmupTimeout
	}
	go func() {
		defer close(c.done)
		defer func() {
			if rec := recover(); rec != nil && logger != nil {
				logger.Error("platform_cache_warmup_panic", "panic", rec, "stack", string(debug.Stack()))
			}
		}()
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		start := time.Now()
		warmed, err := c.Run(ctx)
		if logger == nil {
			return
		}
		if err != nil {
			logger.Warn("platform_cache_warmup_incomplete", "warmed", warmed, "error", err.Error(), "duration_ms", time.Since(start).Milliseconds())
			return
		}
		logger.Info("platform_cache_warmup_complete", "warmed", warmed, "duration_ms", time.Since(start).Milliseconds())
	}()
}

// Run performs the warm-up synchronously and returns how many of the three entries are warm.
func (c *CacheWarmup) Run(ctx context.Context) (int, error) {
	if c == nil {
		return 0, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var firstErr error
	if c.status != nil {
		if err := c.status.WarmPublicCaches(ctx); err != nil {
			firstErr = err
		}
	}
	if c.evidence != nil && ctx.Err() == nil {
		if err := c.evidence.WarmPlatformEvidence(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if ctx.Err() != nil && firstErr == nil {
		firstErr = ctx.Err()
	}
	return c.warmCount(), firstErr
}

func (c *CacheWarmup) warmCount() int {
	n := 0
	if c.status != nil {
		s, p := c.status.PublicCachesWarm()
		if s {
			n++
		}
		if p {
			n++
		}
	}
	if c.evidence != nil && c.evidence.PlatformEvidenceCacheWarm() {
		n++
	}
	return n
}

// Done is closed when the background warm-up goroutine has finished.
func (c *CacheWarmup) Done() <-chan struct{} {
	if c == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return c.done
}

var (
	latestMu     sync.Mutex
	latestWarmup *CacheWarmup
)

func registerCacheWarmup(c *CacheWarmup) {
	latestMu.Lock()
	latestWarmup = c
	latestMu.Unlock()
}

// LatestCacheWarmup returns the warm-up handle for the most recently built server handler.
func LatestCacheWarmup() *CacheWarmup {
	latestMu.Lock()
	defer latestMu.Unlock()
	return latestWarmup
}

// StartPlatformCacheWarmup starts the non-blocking startup warm-up for the most recently
// constructed server (see New). parent should be the process shutdown context.
func StartPlatformCacheWarmup(parent context.Context, timeout time.Duration, logger *slog.Logger) *CacheWarmup {
	c := LatestCacheWarmup()
	c.Start(parent, timeout, logger)
	return c
}
