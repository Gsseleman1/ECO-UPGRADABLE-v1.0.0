-- Upgrade 33: Durable Rolling-Window Telemetry, Per-Route Latency & Synthetic Customer-Journey Probes
-- Idempotent migration (safe to run multiple times).

CREATE TABLE IF NOT EXISTS telemetry_route_buckets (
    bucket_start TIMESTAMPTZ NOT NULL,
    route TEXT NOT NULL,
    region TEXT NOT NULL DEFAULT 'eu-west',
    total_requests BIGINT NOT NULL DEFAULT 0,
    status_2xx BIGINT NOT NULL DEFAULT 0,
    status_4xx BIGINT NOT NULL DEFAULT 0,
    status_5xx BIGINT NOT NULL DEFAULT 0,
    latency_sum_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    latency_p50_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    latency_p95_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    latency_p99_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    cache_hits BIGINT NOT NULL DEFAULT 0,
    cache_misses BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bucket_start, route, region)
);

CREATE INDEX IF NOT EXISTS idx_telemetry_route_buckets_start
    ON telemetry_route_buckets (bucket_start DESC);

CREATE TABLE IF NOT EXISTS synthetic_journey_probes (
    id TEXT PRIMARY KEY,
    journey_name TEXT NOT NULL,
    plane TEXT NOT NULL,
    region TEXT NOT NULL DEFAULT 'eu-west',
    status TEXT NOT NULL,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    http_status INTEGER NOT NULL DEFAULT 200,
    error_detail TEXT NOT NULL DEFAULT '',
    probed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_synthetic_journey_probes_probed
    ON synthetic_journey_probes (probed_at DESC);

CREATE INDEX IF NOT EXISTS idx_synthetic_journey_probes_journey
    ON synthetic_journey_probes (journey_name, probed_at DESC);
