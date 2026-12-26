package platformstatus

import (
	"context"
	"fmt"
)

// Default cache keys served by GET /api/v1/platform/status (default 24h window)
// and GET /api/v1/platform/probes (no plane filter, limit 50).
const (
	DefaultStatusCacheKey = "status:24h"
	DefaultProbesCacheKey = "probes::50"
)

// WarmPublicCaches pre-populates the default status and probes SWR cache entries
// (Upgrade 39 startup warm-up) so the first request on a cold replica is a cache hit.
// It uses the same single-flight loaders as the HTTP handlers, so a concurrent first
// request coalesces with the warm-up instead of duplicating the database work.
func (h *Handler) WarmPublicCaches(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.ensureCaches()
	var firstErr error
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, _, err := h.statusCache.GetOrLoad(ctx, DefaultStatusCacheKey, func(ctx context.Context) (cachedJSONPayload, error) {
		return h.buildStatusPayload(ctx, 24)
	}); err != nil {
		firstErr = fmt.Errorf("warm status cache: %w", err)
	}
	if err := ctx.Err(); err != nil {
		if firstErr == nil {
			firstErr = err
		}
		return firstErr
	}
	if _, _, err := h.probesCache.GetOrLoad(ctx, DefaultProbesCacheKey, func(ctx context.Context) (cachedJSONPayload, error) {
		return h.loadProbesPayload(ctx, "", 50)
	}); err != nil && firstErr == nil {
		firstErr = fmt.Errorf("warm probes cache: %w", err)
	}
	return firstErr
}

// PublicCachesWarm reports whether the default status and probes entries are cached.
func (h *Handler) PublicCachesWarm() (status bool, probes bool) {
	if h == nil {
		return false, false
	}
	h.ensureCaches()
	return h.statusCache.Contains(DefaultStatusCacheKey), h.probesCache.Contains(DefaultProbesCacheKey)
}
