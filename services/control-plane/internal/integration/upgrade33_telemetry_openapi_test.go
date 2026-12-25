package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/openapi"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade33_DurableTelemetryAcrossRestartProbesAndOpenAPI(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()

	pg1, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore 1: %v", err)
	}
	defer pg1.Close()

	cfg := config.Config{
		JWTSecret:                 "upgrade33-pg-secret",
		EncryptionKey:             "0123456789abcdef0123456789abcdef",
		DatabaseURL:               dsn,
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
		APIRateWindow:             time.Minute,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Server Instance A: handle real HTTP traffic and flush telemetry buckets to Postgres 17.12
	obsA := observability.NewHub()
	srvA := httptest.NewServer(server.New(cfg, pg1, logger, server.Deps{
		Obs:        obsA,
		BaaSBroker: baas.NewRealtimeBroker(),
	}))
	devTok, _, _ := u29CreateOrgAndProject(t, srvA, "u33tel")
	authHdr := map[string]string{"Authorization": "Bearer " + devTok}

	for i := 0; i < 6; i++ {
		resp, err := http.Get(srvA.URL + "/api/v1/platform/compatibility")
		if err != nil {
			t.Fatalf("GET compatibility: %v", err)
		}
		resp.Body.Close()
	}
	if err := obsA.FlushTelemetry(ctx); err != nil {
		t.Fatalf("obsA.FlushTelemetry: %v", err)
	}

	// Run 5-journey synthetic probe sweep on Server A (authenticated)
	code, probeRunBody := u29Req(t, srvA, http.MethodPost, "/api/v1/platform/probes/run", authHdr, nil)
	if code != http.StatusOK {
		t.Fatalf("POST /platform/probes/run expected 200, got %d: %v", code, probeRunBody)
	}
	if int(probeRunBody["total"].(float64)) != 5 || int(probeRunBody["passed"].(float64)) != 5 {
		t.Fatalf("expected 5/5 synthetic probes passed, got %v", probeRunBody)
	}

	// Simulate process restart: shut down Server A completely and start fresh Server B with empty in-memory Metrics
	srvA.Close()

	pg2, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore 2: %v", err)
	}
	defer pg2.Close()

	obsB := observability.NewHub()
	srvB := httptest.NewServer(server.New(cfg, pg2, logger, server.Deps{
		Obs:        obsB,
		BaaSBroker: baas.NewRealtimeBroker(),
	}))
	defer srvB.Close()

	// 1. Server B reads durable rolling_windows & per_route_latency from Postgres without resetting to 0
	respB, err := http.Get(srvB.URL + "/api/v1/platform/status")
	if err != nil {
		t.Fatalf("GET /platform/status on Server B: %v", err)
	}
	defer respB.Body.Close()
	if respB.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on Server B /platform/status, got %d", respB.StatusCode)
	}
	var statusPayload struct {
		RollingWindows []struct {
			Window           string  `json:"window"`
			WindowHours      int     `json:"window_hours"`
			TotalRequests    int64   `json:"total_requests"`
			AvailabilityPct  float64 `json:"availability_pct"`
			ObservationHours float64 `json:"observation_hours"`
			WindowSufficient bool    `json:"window_sufficient"`
			DenominatorType  string  `json:"denominator_type"`
		} `json:"rolling_windows"`
		PerRouteLatency []struct {
			Route       string  `json:"route"`
			SampleCount int64   `json:"sample_count"`
			P50Ms       float64 `json:"p50_ms"`
			P95Ms       float64 `json:"p95_ms"`
			P99Ms       float64 `json:"p99_ms"`
		} `json:"per_route_latency"`
		JourneyProbes struct {
			Summary []struct {
				JourneyName  string `json:"journey_name"`
				Plane        string `json:"plane"`
				LatestStatus string `json:"latest_status"`
			} `json:"summary"`
		} `json:"journey_probes"`
	}
	if err := json.NewDecoder(respB.Body).Decode(&statusPayload); err != nil {
		t.Fatalf("decode Server B status: %v", err)
	}
	if len(statusPayload.RollingWindows) != 4 {
		t.Fatalf("expected 4 rolling windows (1h/24h/7d/30d), got %d", len(statusPayload.RollingWindows))
	}
	found30d := false
	for _, w := range statusPayload.RollingWindows {
		if w.TotalRequests < 6 {
			t.Fatalf("window %s lost persisted requests across restart: got %d", w.Window, w.TotalRequests)
		}
		if w.DenominatorType != "request_based" {
			t.Fatalf("expected request_based denominator, got %q", w.DenominatorType)
		}
		if w.Window == "30d" {
			found30d = true
			if w.WindowSufficient {
				t.Fatalf("30d window_sufficient must honestly be false with only fresh samples (obs=%.3fh)", w.ObservationHours)
			}
		}
	}
	if !found30d {
		t.Fatalf("missing 30d rolling window")
	}
	if len(statusPayload.PerRouteLatency) == 0 {
		t.Fatalf("expected persisted per_route_latency rows across restart")
	}
	foundCompatRoute := false
	for _, r := range statusPayload.PerRouteLatency {
		if strings.Contains(r.Route, "/api/v1/platform/compatibility") && r.SampleCount >= 6 {
			foundCompatRoute = true
		}
	}
	if !foundCompatRoute {
		t.Fatalf("expected /api/v1/platform/compatibility in per_route_latency with >=6 samples, got %+v", statusPayload.PerRouteLatency)
	}

	// 2. Public GET /api/v1/platform/probes returns persisted 5-journey probes across restart
	probesResp, err := http.Get(srvB.URL + "/api/v1/platform/probes")
	if err != nil {
		t.Fatalf("GET /platform/probes: %v", err)
	}
	defer probesResp.Body.Close()
	if probesResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /platform/probes, got %d", probesResp.StatusCode)
	}
	var probesPayload struct {
		ControlPlaneCount int `json:"control_plane_count"`
		DataPlaneCount    int `json:"data_plane_count"`
	}
	_ = json.NewDecoder(probesResp.Body).Decode(&probesPayload)
	if probesPayload.ControlPlaneCount < 1 || probesPayload.DataPlaneCount < 4 {
		t.Fatalf("expected control_plane>=1 and data_plane>=4 probes, got %+v", probesPayload)
	}

	// 3. Live GET /api/v1/openapi.json serves canonical https://api.popdeploy.dev with zero popdeploy.io
	oaResp, err := http.Get(srvB.URL + "/api/v1/openapi.json")
	if err != nil {
		t.Fatalf("GET /openapi.json: %v", err)
	}
	oaRaw, _ := io.ReadAll(oaResp.Body)
	oaResp.Body.Close()
	if oaResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /openapi.json, got %d", oaResp.StatusCode)
	}
	if strings.Contains(string(oaRaw), "popdeploy.io") {
		t.Fatalf("live /api/v1/openapi.json still references popdeploy.io")
	}
	if !strings.Contains(string(oaRaw), openapi.CanonicalAPIServerURL) {
		t.Fatalf("live /api/v1/openapi.json missing canonical server %s", openapi.CanonicalAPIServerURL)
	}
}
