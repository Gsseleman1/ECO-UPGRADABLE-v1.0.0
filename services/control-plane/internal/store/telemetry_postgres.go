package store

import (
	"context"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

const telemetryRouteBucketUpsertSQL = `
		INSERT INTO telemetry_route_buckets (
			bucket_start, route, region, total_requests, status_2xx, status_4xx, status_5xx,
			latency_sum_ms, latency_p50_ms, latency_p95_ms, latency_p99_ms,
			cache_hits, cache_misses, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (bucket_start, route, region) DO UPDATE SET
			total_requests = telemetry_route_buckets.total_requests + EXCLUDED.total_requests,
			status_2xx = telemetry_route_buckets.status_2xx + EXCLUDED.status_2xx,
			status_4xx = telemetry_route_buckets.status_4xx + EXCLUDED.status_4xx,
			status_5xx = telemetry_route_buckets.status_5xx + EXCLUDED.status_5xx,
			latency_sum_ms = telemetry_route_buckets.latency_sum_ms + EXCLUDED.latency_sum_ms,
			latency_p50_ms = CASE WHEN (telemetry_route_buckets.total_requests + EXCLUDED.total_requests) > 0
				THEN ((telemetry_route_buckets.latency_p50_ms * telemetry_route_buckets.total_requests) + (EXCLUDED.latency_p50_ms * EXCLUDED.total_requests)) / (telemetry_route_buckets.total_requests + EXCLUDED.total_requests)
				ELSE EXCLUDED.latency_p50_ms END,
			latency_p95_ms = GREATEST(telemetry_route_buckets.latency_p95_ms, EXCLUDED.latency_p95_ms),
			latency_p99_ms = GREATEST(telemetry_route_buckets.latency_p99_ms, EXCLUDED.latency_p99_ms),
			cache_hits = telemetry_route_buckets.cache_hits + EXCLUDED.cache_hits,
			cache_misses = telemetry_route_buckets.cache_misses + EXCLUDED.cache_misses,
			updated_at = EXCLUDED.updated_at`

func normalizeTelemetryBucket(bucket domain.TelemetryRouteBucket) domain.TelemetryRouteBucket {
	if bucket.Region == "" {
		bucket.Region = "eu-west"
	}
	if bucket.Route == "" {
		bucket.Route = "unmatched"
	}
	bucket.BucketStart = bucket.BucketStart.UTC().Truncate(time.Minute)
	return bucket
}

func (s *PostgresStore) UpsertTelemetryRouteBucket(ctx context.Context, bucket domain.TelemetryRouteBucket) error {
	bucket = normalizeTelemetryBucket(bucket)
	now := time.Now().UTC()
	_, err := s.pool.Exec(ctx, telemetryRouteBucketUpsertSQL,
		bucket.BucketStart, bucket.Route, bucket.Region, bucket.TotalRequests,
		bucket.Status2xx, bucket.Status4xx, bucket.Status5xx,
		bucket.LatencySumMs, bucket.LatencyP50Ms, bucket.LatencyP95Ms, bucket.LatencyP99Ms,
		bucket.CacheHits, bucket.CacheMisses, now,
	)
	return mapPGError(err)
}

// UpsertTelemetryRouteBucketsBatch writes all pending route telemetry buckets in a single pgx.Batch round-trip.
func (s *PostgresStore) UpsertTelemetryRouteBucketsBatch(ctx context.Context, buckets []domain.TelemetryRouteBucket) error {
	if len(buckets) == 0 {
		return nil
	}
	now := time.Now().UTC()
	var batch pgx.Batch
	for _, raw := range buckets {
		b := normalizeTelemetryBucket(raw)
		batch.Queue(telemetryRouteBucketUpsertSQL,
			b.BucketStart, b.Route, b.Region, b.TotalRequests,
			b.Status2xx, b.Status4xx, b.Status5xx,
			b.LatencySumMs, b.LatencyP50Ms, b.LatencyP95Ms, b.LatencyP99Ms,
			b.CacheHits, b.CacheMisses, now,
		)
	}
	br := s.pool.SendBatch(ctx, &batch)
	defer br.Close()
	for range buckets {
		if _, err := br.Exec(); err != nil {
			return mapPGError(err)
		}
	}
	return mapPGError(br.Close())
}

func (s *PostgresStore) QueryRollingSLOReport(ctx context.Context, windowHours int) (domain.RollingSLOWindow, error) {
	if windowHours <= 0 {
		windowHours = 24
	}
	cutoff := time.Now().UTC().Add(-time.Duration(windowHours) * time.Hour)
	var totalReq, err5xx int64
	var firstAt, lastAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(total_requests), 0), COALESCE(SUM(status_5xx), 0), MIN(bucket_start), MAX(bucket_start)
		FROM telemetry_route_buckets
		WHERE bucket_start >= $1`, cutoff).Scan(&totalReq, &err5xx, &firstAt, &lastAt)
	if err != nil {
		return domain.RollingSLOWindow{}, mapPGError(err)
	}
	return computeRollingSLOWindow(windowHours, totalReq, err5xx, firstAt, lastAt), nil
}

// QueryAllRollingSLOReports computes the canonical 1h, 24h, 7d, and 30d rolling SLO windows
// in a single PostgreSQL pass using conditional FILTER aggregation (1 round-trip instead of 4).
func (s *PostgresStore) QueryAllRollingSLOReports(ctx context.Context) ([]domain.RollingSLOWindow, error) {
	now := time.Now().UTC()
	c1 := now.Add(-1 * time.Hour)
	c24 := now.Add(-24 * time.Hour)
	c168 := now.Add(-168 * time.Hour)
	c720 := now.Add(-720 * time.Hour)

	var (
		t1, e1, t24, e24, t168, e168, t720, e720         int64
		f1, l1, f24, l24, f168, l168, f720, l720         *time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(total_requests) FILTER (WHERE bucket_start >= $1), 0),
			COALESCE(SUM(status_5xx)     FILTER (WHERE bucket_start >= $1), 0),
			MIN(bucket_start)            FILTER (WHERE bucket_start >= $1),
			MAX(bucket_start)            FILTER (WHERE bucket_start >= $1),

			COALESCE(SUM(total_requests) FILTER (WHERE bucket_start >= $2), 0),
			COALESCE(SUM(status_5xx)     FILTER (WHERE bucket_start >= $2), 0),
			MIN(bucket_start)            FILTER (WHERE bucket_start >= $2),
			MAX(bucket_start)            FILTER (WHERE bucket_start >= $2),

			COALESCE(SUM(total_requests) FILTER (WHERE bucket_start >= $3), 0),
			COALESCE(SUM(status_5xx)     FILTER (WHERE bucket_start >= $3), 0),
			MIN(bucket_start)            FILTER (WHERE bucket_start >= $3),
			MAX(bucket_start)            FILTER (WHERE bucket_start >= $3),

			COALESCE(SUM(total_requests), 0),
			COALESCE(SUM(status_5xx), 0),
			MIN(bucket_start),
			MAX(bucket_start)
		FROM telemetry_route_buckets
		WHERE bucket_start >= $4`, c1, c24, c168, c720).Scan(
		&t1, &e1, &f1, &l1,
		&t24, &e24, &f24, &l24,
		&t168, &e168, &f168, &l168,
		&t720, &e720, &f720, &l720,
	)
	if err != nil {
		return nil, mapPGError(err)
	}
	return []domain.RollingSLOWindow{
		computeRollingSLOWindow(1, t1, e1, f1, l1),
		computeRollingSLOWindow(24, t24, e24, f24, l24),
		computeRollingSLOWindow(168, t168, e168, f168, l168),
		computeRollingSLOWindow(720, t720, e720, f720, l720),
	}, nil
}

func (s *PostgresStore) ListPerRouteTelemetry(ctx context.Context, windowHours int, limit int) ([]domain.RouteLatencySummary, error) {
	if windowHours <= 0 {
		windowHours = 24
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	cutoff := time.Now().UTC().Add(-time.Duration(windowHours) * time.Hour)
	rows, err := s.pool.Query(ctx, `
		SELECT route, region,
			COALESCE(SUM(total_requests), 0) AS sample_count,
			CASE WHEN COALESCE(SUM(total_requests), 0) > 0
				THEN SUM(latency_p50_ms * total_requests) / SUM(total_requests)
				ELSE 0 END AS p50_ms,
			COALESCE(MAX(latency_p95_ms), 0) AS p95_ms,
			COALESCE(MAX(latency_p99_ms), 0) AS p99_ms,
			COALESCE(SUM(status_5xx), 0) AS err_5xx,
			COALESCE(SUM(cache_hits), 0) AS cache_hits,
			COALESCE(SUM(cache_misses), 0) AS cache_misses
		FROM telemetry_route_buckets
		WHERE bucket_start >= $1
		GROUP BY route, region
		ORDER BY sample_count DESC, route ASC
		LIMIT $2`, cutoff, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.RouteLatencySummary, 0)
	for rows.Next() {
		var item domain.RouteLatencySummary
		var cacheHits, cacheMisses int64
		if err := rows.Scan(
			&item.Route, &item.Region, &item.SampleCount,
			&item.P50Ms, &item.P95Ms, &item.P99Ms,
			&item.Error5xxCount, &cacheHits, &cacheMisses,
		); err != nil {
			return nil, mapPGError(err)
		}
		item.P50Ms = roundTelemetry3(item.P50Ms)
		item.P95Ms = roundTelemetry3(item.P95Ms)
		item.P99Ms = roundTelemetry3(item.P99Ms)
		if item.SampleCount > 0 {
			item.ErrorRatePct = roundTelemetry3((float64(item.Error5xxCount) / float64(item.SampleCount)) * 100.0)
		}
		if cacheHits+cacheMisses > 0 {
			item.CacheHitRatePct = roundTelemetry3((float64(cacheHits) / float64(cacheHits+cacheMisses)) * 100.0)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *PostgresStore) RecordSyntheticJourneyProbe(ctx context.Context, probe domain.SyntheticJourneyProbe) (domain.SyntheticJourneyProbe, error) {
	if probe.ID == "" {
		probe.ID = NewID("prb")
	}
	if probe.Region == "" {
		probe.Region = "eu-west"
	}
	if probe.ProbedAt.IsZero() {
		probe.ProbedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO synthetic_journey_probes (id, journey_name, plane, region, status, latency_ms, http_status, error_detail, probed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		probe.ID, probe.JourneyName, probe.Plane, probe.Region, probe.Status,
		probe.LatencyMs, probe.HTTPStatus, probe.ErrorDetail, probe.ProbedAt,
	)
	return probe, mapPGError(err)
}

func (s *PostgresStore) ListSyntheticJourneyProbes(ctx context.Context, plane string, limit int) ([]domain.SyntheticJourneyProbe, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	plane = strings.TrimSpace(strings.ToLower(plane))
	var q string
	var args []any
	if plane != "" {
		q = `SELECT id, journey_name, plane, region, status, latency_ms, http_status, error_detail, probed_at FROM synthetic_journey_probes WHERE LOWER(plane) = $1 ORDER BY probed_at DESC LIMIT $2`
		args = []any{plane, limit}
	} else {
		q = `SELECT id, journey_name, plane, region, status, latency_ms, http_status, error_detail, probed_at FROM synthetic_journey_probes ORDER BY probed_at DESC LIMIT $1`
		args = []any{limit}
	}
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.SyntheticJourneyProbe, 0)
	for rows.Next() {
		var p domain.SyntheticJourneyProbe
		if err := rows.Scan(&p.ID, &p.JourneyName, &p.Plane, &p.Region, &p.Status, &p.LatencyMs, &p.HTTPStatus, &p.ErrorDetail, &p.ProbedAt); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
