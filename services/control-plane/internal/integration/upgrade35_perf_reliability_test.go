package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/platformstatus"
	"github.com/eco-upgradable/control-plane/internal/server"
)

func TestUpgrade35_StatusCachingAndLosslessTelemetry(t *testing.T) {
	requireIntegration(t)
	pg, dsn := setupPostgres(t)
	defer pg.Close()

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	obs := observability.NewHub()
	obs.Region = "eu-west"
	obs.AttachStore(pg, 0)
	defer obs.Close(ctx)

	statusH := &platformstatus.Handler{Store: pg, Metrics: obs.Metrics, Hub: obs, Region: "eu-west"}

	probeCtx, cancelProbes := context.WithCancel(ctx)
	defer cancelProbes()
	initialSweepDone := statusH.StartBackgroundProbes(probeCtx, 10*time.Millisecond, time.Hour, logger)

	// Persisted probe rows become visible before the sweep invalidates the caches.
	// Wait for the entire sweep so that invalidation cannot overlap the measured bursts.
	select {
	case <-initialSweepDone:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for initial background probe sweep and cache invalidation")
	}
	initialProbes, err := pg.ListSyntheticJourneyProbes(ctx, "", 10)
	if err != nil || len(initialProbes) < 5 {
		t.Fatalf("expected automatic background probe sweep to persist >=5 probes on startup, got %d (err=%v)", len(initialProbes), err)
	}

	cfg := config.Config{
		JWTSecret:                 "upgrade35-pg-secret",
		EncryptionKey:             "0123456789abcdef0123456789abcdef",
		DatabaseURL:               dsn,
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
		APIRateWindow:             time.Minute,
	}
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{
		Obs:           obs,
		BaaSBroker:    baas.NewRealtimeBroker(),
		StatusHandler: statusH,
	}))
	defer srv.Close()

	client := &http.Client{Timeout: 10 * time.Second}

	runBurst := func(path string, total int, concurrency int) (p50, p95, p99 float64, hits int64) {
		t.Helper()
		latencies := make([]float64, total)
		var hitCount atomic.Int64
		sem := make(chan struct{}, concurrency)
		var wg sync.WaitGroup
		for i := 0; i < total; i++ {
			wg.Add(1)
			sem <- struct{}{}
			go func(idx int) {
				defer wg.Done()
				defer func() { <-sem }()
				start := time.Now()
				resp, err := client.Get(srv.URL + path)
				if err != nil {
					t.Errorf("GET %s failed: %v", path, err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Errorf("GET %s expected 200, got %d", path, resp.StatusCode)
				}
				if resp.Header.Get("X-Cache") == "HIT" {
					hitCount.Add(1)
				}
				latencies[idx] = float64(time.Since(start).Microseconds()) / 1000.0
			}(i)
		}
		wg.Wait()
		sort.Float64s(latencies)
		pct := func(q float64) float64 {
			idx := int(q * float64(len(latencies)-1))
			return latencies[idx]
		}
		return pct(0.50), pct(0.95), pct(0.99), hitCount.Load()
	}

	const burstN = 100
	// The first concurrent wave (25 requests) coalesces on a cold cache and reports MISS.
	// Keep these cold bursts to verify single-flight behavior, then measure fully warm caches.
	type burstResult struct {
		p50, p95, p99 float64
		hits          int64
	}
	runColdAndWarm := func(path string) (burstResult, burstResult) {
		t.Helper()
		var cold, warm burstResult
		cold.p50, cold.p95, cold.p99, cold.hits = runBurst(path, burstN, 25)
		warm.p50, warm.p95, warm.p99, warm.hits = runBurst(path, burstN, 25)
		t.Logf("UPGRADE35_WARM %s(n=%d,hits=%d): p50=%.2fms p95=%.2fms p99=%.2fms", path, burstN, warm.hits, warm.p50, warm.p95, warm.p99)
		if warm.hits != burstN {
			t.Errorf("expected all %d warmed requests to %s to return X-Cache: HIT, got %d", burstN, path, warm.hits)
		}
		return cold, warm
	}
	statusCold, statusWarm := runColdAndWarm("/api/v1/platform/status?window=1h")
	evidenceCold, _ := runColdAndWarm("/api/v1/platform/evidence")
	probesCold, _ := runColdAndWarm("/api/v1/platform/probes")
	s50, s95, s99, sHits := statusCold.p50, statusCold.p95, statusCold.p99, statusCold.hits
	e50, e95, e99, eHits := evidenceCold.p50, evidenceCold.p95, evidenceCold.p99, evidenceCold.hits
	p50, p95, p99, pHits := probesCold.p50, probesCold.p95, probesCold.p99, probesCold.hits
	h50, h95, h99, _ := runBurst("/healthz", burstN, 25)

	t.Logf("UPGRADE35_BENCH status(n=%d,hits=%d): p50=%.2fms p95=%.2fms p99=%.2fms", burstN, sHits, s50, s95, s99)
	t.Logf("UPGRADE35_BENCH evidence(n=%d,hits=%d): p50=%.2fms p95=%.2fms p99=%.2fms", burstN, eHits, e50, e95, e99)
	t.Logf("UPGRADE35_BENCH probes(n=%d,hits=%d): p50=%.2fms p95=%.2fms p99=%.2fms", burstN, pHits, p50, p95, p99)
	t.Logf("UPGRADE35_BENCH healthz(n=%d): p50=%.2fms p95=%.2fms p99=%.2fms", burstN, h50, h95, h99)

	if sHits < 70 || eHits < 70 || pHits < 70 {
		t.Fatalf("expected >=70%% single-flight cache hits on concurrent burst, got status=%d evidence=%d probes=%d", sHits, eHits, pHits)
	}
	// Race instrumentation and shared CI runners slow every request, including /healthz.
	// Keep a bounded latency budget and adapt to the independent health-check baseline.
	statusP50Budget := 15.0
	if upgrade35RaceEnabled {
		statusP50Budget *= 4
	}
	if ci := os.Getenv("CI"); ci == "true" || ci == "1" {
		statusP50Budget *= 2
	}
	if relative := 4 * h50; relative > statusP50Budget {
		statusP50Budget = relative
	}
	if statusP50Budget > 250 {
		statusP50Budget = 250
	}
	t.Logf("UPGRADE35_BUDGET cached status p50 <= %.2fms (race=%t, healthz p50=%.2fms)", statusP50Budget, upgrade35RaceEnabled, h50)
	if statusWarm.p50 > statusP50Budget {
		t.Fatalf("expected cached /api/v1/platform/status p50 <= %.2fms, got %.2fms", statusP50Budget, statusWarm.p50)
	}

	// Explicit invalidation must still force a fresh load, followed by cached responses.
	statusH.InvalidateStatusCache()
	for _, want := range []string{"MISS", "HIT"} {
		resp, err := client.Get(srv.URL + "/api/v1/platform/status?window=1h")
		if err != nil {
			t.Fatalf("GET status after invalidation: %v", err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Cache") != want {
			t.Fatalf("status after invalidation: got HTTP %d X-Cache=%q, want HTTP 200 X-Cache=%s", resp.StatusCode, resp.Header.Get("X-Cache"), want)
		}
	}

	// Send 3 oversized 2.1 MiB bodies -> fast 413 recorded in durable telemetry
	bigBody := bytes.Repeat([]byte("a"), 2*1024*1024+4096)
	for i := 0; i < 3; i++ {
		resp, err := client.Post(srv.URL+"/api/v1/orgs", "application/json", bytes.NewReader(bigBody))
		if err != nil {
			t.Fatalf("POST oversized body failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected 413 for 2.1 MiB body, got %d", resp.StatusCode)
		}
	}

	// Flush all buffered telemetry in a single pgx.Batch round-trip and verify 100% exact count parity!
	if err := obs.FlushTelemetry(ctx); err != nil {
		t.Fatalf("obs.FlushTelemetry failed: %v", err)
	}

	routes, err := pg.ListPerRouteTelemetry(ctx, 1, 50)
	if err != nil {
		t.Fatalf("ListPerRouteTelemetry: %v", err)
	}
	byRoute := map[string]int64{}
	for _, r := range routes {
		byRoute[r.Route] = r.SampleCount
	}
	for _, check := range []struct {
		route string
		want  int64
	}{
		{"GET /api/v1/platform/status", 2*burstN + 2},
		{"GET /api/v1/platform/evidence", 2 * burstN},
		{"GET /api/v1/platform/probes", 2 * burstN},
		{"GET /healthz", burstN},
		{"POST /api/v1/orgs", 3},
	} {
		if got := byRoute[check.route]; got != check.want {
			t.Fatalf("durable telemetry parity mismatch for %s: got %d, want exact %d (0 dropped)", check.route, got, check.want)
		}
	}

	windows, err := pg.QueryAllRollingSLOReports(ctx)
	if err != nil {
		t.Fatalf("QueryAllRollingSLOReports: %v", err)
	}
	if len(windows) != 4 {
		t.Fatalf("expected 4 rolling windows, got %d", len(windows))
	}
	if windows[0].TotalRequests != 705 || windows[0].Error5xxRequests != 0 || windows[0].AvailabilityPct != 100.0 {
		t.Fatalf("unexpected 1h rolling window: %+v", windows[0])
	}

	// Verify /api/v1/platform/probes JSON contains the 5 automatically-probed journeys with pass status
	probesResp, err := client.Get(srv.URL + "/api/v1/platform/probes")
	if err != nil {
		t.Fatalf("GET /api/v1/platform/probes: %v", err)
	}
	defer probesResp.Body.Close()
	var probesBody struct {
		Summary []struct {
			JourneyName  string `json:"journey_name"`
			LatestStatus string `json:"latest_status"`
		} `json:"summary"`
	}
	if err := json.NewDecoder(probesResp.Body).Decode(&probesBody); err != nil {
		t.Fatalf("decode probes: %v", err)
	}
	passedJourneys := 0
	for _, j := range probesBody.Summary {
		if j.LatestStatus == "pass" {
			passedJourneys++
		}
	}
	if passedJourneys != 5 {
		t.Fatalf("expected 5/5 passing journeys from automatic background probe sweep, got %d: %+v", passedJourneys, probesBody.Summary)
	}
}
