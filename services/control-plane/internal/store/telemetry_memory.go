package store

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const sloDenominatorDefinition = "1 - (HTTP 5xx responses / total non-OPTIONS, non-/metrics HTTP requests) over rolling UTC 1-minute buckets persisted in PostgreSQL. Excludes /metrics scrapes, SSE log streams, and CORS preflight OPTIONS."

func windowLabel(hours int) string {
	switch hours {
	case 1:
		return "1h"
	case 24:
		return "24h"
	case 168:
		return "7d"
	case 720:
		return "30d"
	default:
		return fmt.Sprintf("%dh", hours)
	}
}

func roundTelemetry3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

func computeRollingSLOWindow(windowHours int, totalReq, err5xx int64, firstSample, lastSample *time.Time) domain.RollingSLOWindow {
	if windowHours <= 0 {
		windowHours = 24
	}
	targetPct := 99.9
	rep := domain.RollingSLOWindow{
		Window:                  windowLabel(windowHours),
		WindowHours:             windowHours,
		TotalRequests:           totalReq,
		Error5xxRequests:        err5xx,
		AvailabilityPct:         100.0,
		SLOTargetPct:            targetPct,
		DenominatorType:         "request_based",
		DenominatorDefinition:   sloDenominatorDefinition,
		FirstSampleAt:           firstSample,
		LastSampleAt:            lastSample,
		ErrorBudgetRemainingPct: 100.0,
		DataLossIndicator:       false,
	}
	if totalReq > 0 && firstSample != nil && lastSample != nil {
		obs := lastSample.Sub(*firstSample).Hours() + (1.0 / 60.0)
		if obs < 1.0/60.0 {
			obs = 1.0 / 60.0
		}
		if obs > float64(windowHours) {
			obs = float64(windowHours)
		}
		rep.ObservationHours = roundTelemetry3(obs)
		rep.WindowSufficient = obs >= float64(windowHours)*0.95
	}
	if totalReq == 0 {
		return rep
	}
	errRatePct := (float64(err5xx) / float64(totalReq)) * 100.0
	avail := 100.0 - errRatePct
	if avail < 0 {
		avail = 0
	}
	rep.AvailabilityPct = roundTelemetry3(avail)
	budgetPct := 100.0 - targetPct
	burn := errRatePct / budgetPct
	rep.BurnRate = roundTelemetry3(burn)
	rem := (1.0 - burn) * 100.0
	if rem < 0 {
		rem = 0
	}
	rep.ErrorBudgetRemainingPct = roundTelemetry3(rem)
	return rep
}

func telemetryBucketKey(bucketStart time.Time, route, region string) string {
	return bucketStart.UTC().Truncate(time.Minute).Format(time.RFC3339) + "|" + route + "|" + region
}

func (s *MemoryStore) UpsertTelemetryRouteBucket(_ context.Context, bucket domain.TelemetryRouteBucket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if bucket.Region == "" {
		bucket.Region = "eu-west"
	}
	if bucket.Route == "" {
		bucket.Route = "unmatched"
	}
	bucket.BucketStart = bucket.BucketStart.UTC().Truncate(time.Minute)
	now := time.Now().UTC()
	bucket.UpdatedAt = now
	key := telemetryBucketKey(bucket.BucketStart, bucket.Route, bucket.Region)
	if existing, ok := s.telemetryBuckets[key]; ok {
		prevTotal := existing.TotalRequests
		newTotal := prevTotal + bucket.TotalRequests
		existing.TotalRequests = newTotal
		existing.Status2xx += bucket.Status2xx
		existing.Status4xx += bucket.Status4xx
		existing.Status5xx += bucket.Status5xx
		existing.LatencySumMs += bucket.LatencySumMs
		if newTotal > 0 {
			existing.LatencyP50Ms = roundTelemetry3((existing.LatencyP50Ms*float64(prevTotal) + bucket.LatencyP50Ms*float64(bucket.TotalRequests)) / float64(newTotal))
			existing.LatencyP95Ms = roundTelemetry3(math.Max(existing.LatencyP95Ms, bucket.LatencyP95Ms))
			existing.LatencyP99Ms = roundTelemetry3(math.Max(existing.LatencyP99Ms, bucket.LatencyP99Ms))
		}
		existing.CacheHits += bucket.CacheHits
		existing.CacheMisses += bucket.CacheMisses
		existing.UpdatedAt = now
		s.telemetryBuckets[key] = existing
		return nil
	}
	s.telemetryBuckets[key] = bucket
	return nil
}

func (s *MemoryStore) QueryRollingSLOReport(_ context.Context, windowHours int) (domain.RollingSLOWindow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if windowHours <= 0 {
		windowHours = 24
	}
	cutoff := time.Now().UTC().Add(-time.Duration(windowHours) * time.Hour)
	var total, err5xx int64
	var firstAt, lastAt *time.Time
	for _, b := range s.telemetryBuckets {
		if b.BucketStart.Before(cutoff) {
			continue
		}
		total += b.TotalRequests
		err5xx += b.Status5xx
		t := b.BucketStart
		if firstAt == nil || t.Before(*firstAt) {
			cp := t
			firstAt = &cp
		}
		if lastAt == nil || t.After(*lastAt) {
			cp := t
			lastAt = &cp
		}
	}
	return computeRollingSLOWindow(windowHours, total, err5xx, firstAt, lastAt), nil
}

func (s *MemoryStore) UpsertTelemetryRouteBucketsBatch(ctx context.Context, buckets []domain.TelemetryRouteBucket) error {
	for _, b := range buckets {
		if err := s.UpsertTelemetryRouteBucket(ctx, b); err != nil {
			return err
		}
	}
	return nil
}

func (s *MemoryStore) QueryAllRollingSLOReports(ctx context.Context) ([]domain.RollingSLOWindow, error) {
	hours := []int{1, 24, 168, 720}
	out := make([]domain.RollingSLOWindow, 0, len(hours))
	for _, hrs := range hours {
		w, err := s.QueryRollingSLOReport(ctx, hrs)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func (s *MemoryStore) ListPerRouteTelemetry(_ context.Context, windowHours int, limit int) ([]domain.RouteLatencySummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if windowHours <= 0 {
		windowHours = 24
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	cutoff := time.Now().UTC().Add(-time.Duration(windowHours) * time.Hour)
	type agg struct {
		route      string
		region     string
		count      int64
		err5xx     int64
		p50Weight  float64
		p95Max     float64
		p99Max     float64
		cacheHits  int64
		cacheMiss  int64
	}
	byKey := map[string]*agg{}
	for _, b := range s.telemetryBuckets {
		if b.BucketStart.Before(cutoff) {
			continue
		}
		k := b.Route + "|" + b.Region
		a := byKey[k]
		if a == nil {
			a = &agg{route: b.Route, region: b.Region}
			byKey[k] = a
		}
		a.count += b.TotalRequests
		a.err5xx += b.Status5xx
		a.p50Weight += b.LatencyP50Ms * float64(b.TotalRequests)
		if b.LatencyP95Ms > a.p95Max {
			a.p95Max = b.LatencyP95Ms
		}
		if b.LatencyP99Ms > a.p99Max {
			a.p99Max = b.LatencyP99Ms
		}
		a.cacheHits += b.CacheHits
		a.cacheMiss += b.CacheMisses
	}
	out := make([]domain.RouteLatencySummary, 0, len(byKey))
	for _, a := range byKey {
		var p50, errRate, cacheRate float64
		if a.count > 0 {
			p50 = roundTelemetry3(a.p50Weight / float64(a.count))
			errRate = roundTelemetry3((float64(a.err5xx) / float64(a.count)) * 100.0)
		}
		if a.cacheHits+a.cacheMiss > 0 {
			cacheRate = roundTelemetry3((float64(a.cacheHits) / float64(a.cacheHits+a.cacheMiss)) * 100.0)
		}
		out = append(out, domain.RouteLatencySummary{
			Route:           a.route,
			Region:          a.region,
			SampleCount:     a.count,
			P50Ms:           p50,
			P95Ms:           roundTelemetry3(a.p95Max),
			P99Ms:           roundTelemetry3(a.p99Max),
			Error5xxCount:   a.err5xx,
			ErrorRatePct:    errRate,
			CacheHitRatePct: cacheRate,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SampleCount != out[j].SampleCount {
			return out[i].SampleCount > out[j].SampleCount
		}
		return out[i].Route < out[j].Route
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) RecordSyntheticJourneyProbe(_ context.Context, probe domain.SyntheticJourneyProbe) (domain.SyntheticJourneyProbe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if probe.ID == "" {
		probe.ID = NewID("prb")
	}
	if probe.Region == "" {
		probe.Region = "eu-west"
	}
	if probe.ProbedAt.IsZero() {
		probe.ProbedAt = time.Now().UTC()
	}
	s.syntheticJourneyProbes = append(s.syntheticJourneyProbes, probe)
	return probe, nil
}

func (s *MemoryStore) ListSyntheticJourneyProbes(_ context.Context, plane string, limit int) ([]domain.SyntheticJourneyProbe, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	plane = strings.TrimSpace(strings.ToLower(plane))
	out := make([]domain.SyntheticJourneyProbe, 0, len(s.syntheticJourneyProbes))
	for _, p := range s.syntheticJourneyProbes {
		if plane != "" && strings.ToLower(p.Plane) != plane {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ProbedAt.After(out[j].ProbedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
