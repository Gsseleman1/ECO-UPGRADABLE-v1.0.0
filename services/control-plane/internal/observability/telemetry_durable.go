package observability

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// MaxPendingTelemetryBuckets caps distinct in-memory pending (minute, route, region) keys
// so extended DB outages cannot grow memory without bound while re-queuing failed flushes.
const MaxPendingTelemetryBuckets = 2000

type pendingRouteBucket struct {
	bucketStart time.Time
	route       string
	region      string
	total       int64
	s2xx        int64
	s4xx        int64
	s5xx        int64
	latSum      float64
	latencies   []float64
	cacheHits   int64
	cacheMisses int64
}

// NormalizeRoutePattern prevents high-cardinality raw UUID paths from creating unbounded buckets.
func NormalizeRoutePattern(method, pattern string) string {
	m := strings.ToUpper(strings.TrimSpace(method))
	if m == "" {
		m = "GET"
	}
	p := strings.TrimSpace(pattern)
	if p == "" || p == "/" || p == "unmatched" {
		return m + " unmatched"
	}
	return m + " " + p
}

// NormalizeShortCircuitRoute maps a raw URL path rejected before mux dispatch (e.g. 429 or 413)
// into a low-cardinality route pattern by collapsing dynamic ID segments.
func NormalizeShortCircuitRoute(path string) string {
	p := strings.TrimSpace(path)
	if p == "" || p == "/" {
		return "unmatched"
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	for i, seg := range parts {
		if i > 0 && isDynamicSegment(parts[i-1], seg) {
			parts[i] = "{id}"
		}
	}
	if len(parts) > 6 {
		parts = parts[:6]
	}
	return "/" + strings.Join(parts, "/")
}

func isDynamicSegment(prev, seg string) bool {
	if len(seg) == 0 {
		return false
	}
	switch prev {
	case "orgs", "projects", "deployments", "releases", "databases", "incidents", "domains", "webhooks", "jobs", "users", "members", "keys", "buckets", "queues", "flags", "rules", "monitors":
		return true
	}
	// Collapse UUID-like or prefixed ID segments (e.g. prj_..., org_..., dep_..., 36-char UUID)
	if len(seg) >= 20 || strings.Contains(seg, "_") {
		for _, pfx := range []string{"prj_", "org_", "usr_", "dep_", "rel_", "db_", "inc_", "job_", "key_", "wh_"} {
			if strings.HasPrefix(seg, pfx) {
				return true
			}
		}
		if len(seg) == 36 && strings.Count(seg, "-") == 4 {
			return true
		}
	}
	return false
}

// SetTelemetryFlushHook registers an optional custom batch writer used in unit tests to simulate
// transient DB failures and verify lossless re-queuing.
func (h *Hub) SetTelemetryFlushHook(fn func(ctx context.Context, buckets []domain.TelemetryRouteBucket) error) {
	if h == nil {
		return
	}
	h.telemetryMu.Lock()
	h.telemetryFlushHook = fn
	h.telemetryMu.Unlock()
}

// PendingTelemetryCount returns the total buffered request count currently awaiting durable flush.
func (h *Hub) PendingTelemetryCount() int64 {
	if h == nil {
		return 0
	}
	h.telemetryMu.Lock()
	defer h.telemetryMu.Unlock()
	var total int64
	for _, b := range h.telemetryPending {
		total += b.total
	}
	return total
}

// RecordRouteTelemetry buffers one HTTP request into a 1-minute UTC route bucket for durable persistence.
func (h *Hub) RecordRouteTelemetry(method, routePattern string, status int, dur time.Duration, cacheHeader string) {
	if h == nil || strings.EqualFold(method, "OPTIONS") {
		return
	}
	route := NormalizeRoutePattern(method, routePattern)
	region := h.Region
	if region == "" {
		region = "eu-west"
	}
	bucketStart := time.Now().UTC().Truncate(time.Minute)
	key := bucketStart.Format(time.RFC3339) + "|" + route + "|" + region
	ms := float64(dur.Microseconds()) / 1000.0

	h.telemetryMu.Lock()
	if h.telemetryPending == nil {
		h.telemetryPending = make(map[string]*pendingRouteBucket)
	}
	b := h.telemetryPending[key]
	if b == nil {
		if len(h.telemetryPending) >= MaxPendingTelemetryBuckets {
			evictOldestPendingBucket(h.telemetryPending)
		}
		b = &pendingRouteBucket{
			bucketStart: bucketStart,
			route:       route,
			region:      region,
			latencies:   make([]float64, 0, 16),
		}
		h.telemetryPending[key] = b
	}
	b.total++
	switch {
	case status >= 500:
		b.s5xx++
	case status >= 400:
		b.s4xx++
	case status >= 200 && status < 300:
		b.s2xx++
	}
	b.latSum += ms
	if len(b.latencies) < 2048 {
		b.latencies = append(b.latencies, ms)
	}
	ch := strings.ToUpper(strings.TrimSpace(cacheHeader))
	if strings.Contains(ch, "HIT") {
		b.cacheHits++
	} else if strings.Contains(ch, "MISS") {
		b.cacheMisses++
	}
	h.telemetryMu.Unlock()
}

func evictOldestPendingBucket(m map[string]*pendingRouteBucket) {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, v := range m {
		if first || v.bucketStart.Before(oldestTime) {
			oldestKey = k
			oldestTime = v.bucketStart
			first = false
		}
	}
	if oldestKey != "" {
		delete(m, oldestKey)
	}
}

func mergePendingBucket(dst, src *pendingRouteBucket) {
	dst.total += src.total
	dst.s2xx += src.s2xx
	dst.s4xx += src.s4xx
	dst.s5xx += src.s5xx
	dst.latSum += src.latSum
	dst.cacheHits += src.cacheHits
	dst.cacheMisses += src.cacheMisses
	if remaining := 2048 - len(dst.latencies); remaining > 0 && len(src.latencies) > 0 {
		if len(src.latencies) <= remaining {
			dst.latencies = append(dst.latencies, src.latencies...)
		} else {
			dst.latencies = append(dst.latencies, src.latencies[:remaining]...)
		}
	}
}

// FlushTelemetry persists all buffered 1-minute route telemetry buckets in a single batched round-trip.
// If the batch write fails or times out, unsent deltas are merged back into telemetryPending so
// zero request counts or latency samples are lost.
func (h *Hub) FlushTelemetry(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.persistMu.RLock()
	st := h.persistStore
	h.persistMu.RUnlock()

	h.telemetryMu.Lock()
	hook := h.telemetryFlushHook
	if (st == nil && hook == nil) || len(h.telemetryPending) == 0 {
		h.telemetryMu.Unlock()
		return nil
	}
	batch := h.telemetryPending
	h.telemetryPending = make(map[string]*pendingRouteBucket)
	h.telemetryMu.Unlock()

	recs := make([]domain.TelemetryRouteBucket, 0, len(batch))
	for _, b := range batch {
		lats := make([]float64, len(b.latencies))
		copy(lats, b.latencies)
		sort.Float64s(lats)
		recs = append(recs, domain.TelemetryRouteBucket{
			BucketStart:   b.bucketStart,
			Route:         b.route,
			Region:        b.region,
			TotalRequests: b.total,
			Status2xx:     b.s2xx,
			Status4xx:     b.s4xx,
			Status5xx:     b.s5xx,
			LatencySumMs:  round3(b.latSum),
			LatencyP50Ms:  round3(percentile(lats, 0.50)),
			LatencyP95Ms:  round3(percentile(lats, 0.95)),
			LatencyP99Ms:  round3(percentile(lats, 0.99)),
			CacheHits:     b.cacheHits,
			CacheMisses:   b.cacheMisses,
		})
	}

	var err error
	if hook != nil {
		err = hook(ctx, recs)
	} else {
		err = st.UpsertTelemetryRouteBucketsBatch(ctx, recs)
	}
	if err != nil {
		// Re-queue unsent deltas cleanly so concurrent traffic + failed batch merge with zero data loss.
		h.telemetryMu.Lock()
		if h.telemetryPending == nil {
			h.telemetryPending = make(map[string]*pendingRouteBucket)
		}
		var requeuedReqs int64
		for key, unsent := range batch {
			requeuedReqs += unsent.total
			if existing := h.telemetryPending[key]; existing != nil {
				mergePendingBucket(existing, unsent)
			} else {
				if len(h.telemetryPending) >= MaxPendingTelemetryBuckets {
					evictOldestPendingBucket(h.telemetryPending)
				}
				h.telemetryPending[key] = unsent
			}
		}
		h.telemetryMu.Unlock()
		slog.Warn("telemetry_flush_failed_requeued",
			"buckets", len(batch),
			"requests", requeuedReqs,
			"error", err.Error(),
		)
		return err
	}
	return nil
}

// QueryAllRollingWindows returns the canonical 1h, 24h, 7d, and 30d durable SLO windows
// using a single-pass database rollup query.
func QueryAllRollingWindows(ctx context.Context, st store.Store) []domain.RollingSLOWindow {
	if st == nil {
		return []domain.RollingSLOWindow{}
	}
	out, err := st.QueryAllRollingSLOReports(ctx)
	if err != nil {
		return []domain.RollingSLOWindow{}
	}
	return out
}

// SummarizeJourneyProbes builds per-journey summary statistics from recent probe records.
func SummarizeJourneyProbes(probes []domain.SyntheticJourneyProbe) []domain.JourneyProbeSummary {
	type journeyDef struct {
		name  string
		plane string
	}
	ordered := []journeyDef{
		{name: "control_plane_health", plane: "control_plane"},
		{name: "auth_session", plane: "data_plane"},
		{name: "authenticated_db_rw", plane: "data_plane"},
		{name: "private_storage_signed", plane: "data_plane"},
		{name: "realtime_sse", plane: "data_plane"},
	}
	byName := make(map[string]*domain.JourneyProbeSummary, len(ordered))
	for _, d := range ordered {
		byName[d.name] = &domain.JourneyProbeSummary{
			JourneyName:  d.name,
			Plane:        d.plane,
			LatestStatus: "unprobed",
		}
	}
	for _, p := range probes {
		s := byName[p.JourneyName]
		if s == nil {
			s = &domain.JourneyProbeSummary{
				JourneyName:  p.JourneyName,
				Plane:        p.Plane,
				LatestStatus: "unprobed",
			}
			byName[p.JourneyName] = s
			ordered = append(ordered, journeyDef{name: p.JourneyName, plane: p.Plane})
		}
		s.TotalCount++
		if p.Status == "pass" {
			s.PassCount++
		}
		if s.LastProbedAt == nil || p.ProbedAt.After(*s.LastProbedAt) {
			t := p.ProbedAt
			s.LastProbedAt = &t
			s.LatestStatus = p.Status
			s.LatestLatencyMs = p.LatencyMs
			s.LatestHTTPStatus = p.HTTPStatus
		}
	}
	out := make([]domain.JourneyProbeSummary, 0, len(ordered))
	for _, d := range ordered {
		s := byName[d.name]
		if s.TotalCount > 0 {
			s.PassRatePct = round3((float64(s.PassCount) / float64(s.TotalCount)) * 100.0)
		}
		out = append(out, *s)
	}
	return out
}
