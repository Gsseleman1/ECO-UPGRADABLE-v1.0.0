package evidence

import "context"

const platformEvidenceCacheKey = "platform_evidence"

// WarmPlatformEvidence pre-populates the public /api/v1/platform/evidence SWR entry
// (Upgrade 39 startup warm-up) using the same single-flight loader as the HTTP handler.
func (h *Handler) WarmPlatformEvidence(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.ensureCache()
	if err := ctx.Err(); err != nil {
		return err
	}
	_, _, err := h.cache.GetOrLoad(ctx, platformEvidenceCacheKey, func(ctx context.Context) (cachedEvidencePayload, error) {
		return h.loadPlatformEvidence(ctx)
	})
	return err
}

// PlatformEvidenceCacheWarm reports whether the public evidence entry is cached.
func (h *Handler) PlatformEvidenceCacheWarm() bool {
	if h == nil {
		return false
	}
	h.ensureCache()
	return h.cache.Contains(platformEvidenceCacheKey)
}
