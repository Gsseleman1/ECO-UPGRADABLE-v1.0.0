package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade20_PostgresEdgeWebAnalyticsEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer pg.Close()

	cfg := config.Config{
		JWTSecret:             "upgrade20-pg-secret",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{}))
	defer srv.Close()

	email := fmt.Sprintf("u20-%d@popdeploy.dev", time.Now().UnixNano())
	token, orgID := doAuthSignup(t, srv.URL, email, "StrongPass!20", "U20 Tester")
	projectID := doCreateProject(t, srv.URL, token, orgID, "Analytics App", fmt.Sprintf("analytics-app-%d", time.Now().UnixNano()))

	// 1. Fetch public beacon.js
	bResp, err := http.Get(srv.URL + "/api/v1/projects/" + projectID + "/analytics/beacon.js")
	if err != nil || bResp.StatusCode != http.StatusOK {
		t.Fatalf("GET beacon.js: err=%v status=%d", err, bResp.StatusCode)
	}
	bBody, _ := io.ReadAll(bResp.Body)
	bResp.Body.Close()
	if !strings.Contains(string(bBody), "/analytics/collect") || len(bBody) >= 3072 {
		t.Fatalf("invalid beacon.js: len=%d", len(bBody))
	}

	// 2. Send 2 cookieless beacons with Core Web Vitals
	for i, path := range []string{"/", "/docs"} {
		payload, _ := json.Marshal(map[string]any{
			"type":     "both",
			"path":     path,
			"referrer": "https://news.ycombinator.com",
			"vitals": []map[string]any{
				{"name": "LCP", "value": 1500 + float64(i*200)},
				{"name": "INP", "value": 95},
				{"name": "CLS", "value": 0.02},
				{"name": "FCP", "value": 720},
				{"name": "TTFB", "value": 190},
			},
		})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects/"+projectID+"/analytics/collect", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("CF-IPCountry", "TZ")
		req.Header.Set("User-Agent", fmt.Sprintf("Mozilla/5.0 Chrome/130.0.%d", i))
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusAccepted {
			t.Fatalf("POST collect #%d: err=%v status=%d", i, err, resp.StatusCode)
		}
		resp.Body.Close()
	}

	// 3. Query summary from Postgres
	sReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/projects/"+projectID+"/analytics/summary?range=7d", nil)
	sReq.Header.Set("Authorization", "Bearer "+token)
	sResp, err := http.DefaultClient.Do(sReq)
	if err != nil || sResp.StatusCode != http.StatusOK {
		t.Fatalf("GET summary: err=%v status=%d", err, sResp.StatusCode)
	}
	var sum domain.AnalyticsSummary
	_ = json.NewDecoder(sResp.Body).Decode(&sum)
	sResp.Body.Close()
	if sum.Pageviews != 2 || sum.UniqueVisitors != 2 || sum.ExperienceScore < 90 {
		t.Fatalf("unexpected Postgres summary: pv=%d uv=%d score=%d", sum.Pageviews, sum.UniqueVisitors, sum.ExperienceScore)
	}
	if sum.RatingDistribution.TotalSamples != 10 {
		t.Fatalf("expected 10 vital samples, got %d", sum.RatingDistribution.TotalSamples)
	}

	// 4. Update & reload settings from Postgres
	uBody, _ := json.Marshal(map[string]any{
		"enabled": true, "vitals_enabled": true, "auto_inject_beacon": true, "sample_rate": 0.75,
	})
	uReq, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/v1/projects/"+projectID+"/analytics/settings", bytes.NewReader(uBody))
	uReq.Header.Set("Authorization", "Bearer "+token)
	uReq.Header.Set("Content-Type", "application/json")
	uResp, err := http.DefaultClient.Do(uReq)
	if err != nil || uResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT settings: err=%v status=%d", err, uResp.StatusCode)
	}
	uResp.Body.Close()

	gReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/projects/"+projectID+"/analytics/settings", nil)
	gReq.Header.Set("Authorization", "Bearer "+token)
	gResp, err := http.DefaultClient.Do(gReq)
	if err != nil || gResp.StatusCode != http.StatusOK {
		t.Fatalf("GET settings: err=%v status=%d", err, gResp.StatusCode)
	}
	var loaded domain.AnalyticsSettings
	_ = json.NewDecoder(gResp.Body).Decode(&loaded)
	gResp.Body.Close()
	if loaded.SampleRate != 0.75 || !loaded.AutoInjectBeacon {
		t.Fatalf("unexpected loaded settings: %+v", loaded)
	}
}
