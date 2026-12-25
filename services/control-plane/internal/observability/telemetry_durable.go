package observability

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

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

// FlushTelemetry persists all buffered 1-minute route telemetry buckets to the attached durable store.
func (h *Hub) FlushTelemetry(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.persistMu.RLock()
	st := h.persistStore
	h.persistMu.RUnlock()
	if st == nil {
		return nil
	}

	h.telemetryMu.Lock()
	if len(h.telemetryPending) == 0 {
		h.telemetryMu.Unlock()
		return nil
	}
	batch := h.telemetryPending
	h.telemetryPending = make(map[string]*pendingRouteBucket)
	h.telemetryMu.Unlock()

	var firstErr error
	for _, b := range batch {
		sort.Float64s(b.latencies)
		rec := domain.TelemetryRouteBucket{
			BucketStart:   b.bucketStart,
			Route:         b.route,
			Region:        b.region,
			TotalRequests: b.total,
			Status2xx:     b.s2xx,
			Status4xx:     b.s4xx,
			Status5xx:     b.s5xx,
			LatencySumMs:  round3(b.latSum),
			LatencyP50Ms:  round3(percentile(b.latencies, 0.50)),
			LatencyP95Ms:  round3(percentile(b.latencies, 0.95)),
			LatencyP99Ms:  round3(percentile(b.latencies, 0.99)),
			CacheHits:     b.cacheHits,
			CacheMisses:   b.cacheMisses,
		}
		if err := st.UpsertTelemetryRouteBucket(ctx, rec); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// QueryAllRollingWindows returns the canonical 1h, 24h, 7d, and 30d durable SLO windows.
func QueryAllRollingWindows(ctx context.Context, st store.Store) []domain.RollingSLOWindow {
	windows := []int{1, 24, 168, 720}
	out := make([]domain.RollingSLOWindow, 0, len(windows))
	if st == nil {
		return out
	}
	for _, hrs := range windows {
		w, err := st.QueryRollingSLOReport(ctx, hrs)
		if err == nil {
			out = append(out, w)
		}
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
