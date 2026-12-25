package analytics_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/analytics"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/sites"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestRateVitalAndExperienceScore(t *testing.T) {
	cases := []struct {
		metric string
		val    float64
		want   string
	}{
		{"LCP", 1800, "good"},
		{"LCP", 3200, "needs-improvement"},
		{"LCP", 4800, "poor"},
		{"INP", 120, "good"},
		{"INP", 350, "needs-improvement"},
		{"INP", 650, "poor"},
		{"CLS", 0.04, "good"},
		{"CLS", 0.18, "needs-improvement"},
		{"CLS", 0.35, "poor"},
		{"FCP", 900, "good"},
		{"TTFB", 320, "good"},
	}
	for _, tc := range cases {
		got, ok := analytics.RateVital(tc.metric, tc.val)
		if !ok || got != tc.want {
			t.Fatalf("RateVital(%s, %v) = (%q, %v), want (%q, true)", tc.metric, tc.val, got, ok, tc.want)
		}
	}

	now := time.Now().UTC()
	pvs := []domain.AnalyticsPageview{
		{ID: "1", ProjectID: "p1", Path: "/", ReferrerHost: "google.com", Country: "TZ", DeviceType: "mobile", SessionHash: "s1", CreatedAt: now},
		{ID: "2", ProjectID: "p1", Path: "/pricing", ReferrerHost: "", Country: "TZ", DeviceType: "mobile", SessionHash: "s1", CreatedAt: now},
		{ID: "3", ProjectID: "p1", Path: "/", ReferrerHost: "github.com", Country: "US", DeviceType: "desktop", SessionHash: "s2", CreatedAt: now},
	}
	vitals := []domain.AnalyticsVital{
		{MetricName: "LCP", MetricValue: 1400, Rating: "good", CreatedAt: now},
		{MetricName: "INP", MetricValue: 90, Rating: "good", CreatedAt: now},
		{MetricName: "CLS", MetricValue: 0.02, Rating: "good", CreatedAt: now},
		{MetricName: "FCP", MetricValue: 800, Rating: "good", CreatedAt: now},
		{MetricName: "TTFB", MetricValue: 220, Rating: "good", CreatedAt: now},
	}
	sum := analytics.ComputeSummary("p1", "7d", now, pvs, vitals)
	if sum.Pageviews != 3 || sum.UniqueVisitors != 2 {
		t.Fatalf("unexpected counts: pv=%d uv=%d", sum.Pageviews, sum.UniqueVisitors)
	}
	if sum.ExperienceScore < 90 || sum.ExperienceScore > 100 {
		t.Fatalf("expected high experience score (90-100), got %d", sum.ExperienceScore)
	}
	if sum.RatingDistribution.GoodPct != 100 {
		t.Fatalf("expected 100%% good vitals, got %.1f", sum.RatingDistribution.GoodPct)
	}
}

func TestDailySessionHashRotatesAndHidesIP(t *testing.T) {
	d1 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	h1 := analytics.DailySessionHash("salt", "proj_1", "203.0.113.10", "Mozilla/5.0", d1)
	h2 := analytics.DailySessionHash("salt", "proj_1", "203.0.113.10", "Mozilla/5.0", d2)
	if h1 == h2 {
		t.Fatalf("expected daily hash rotation, got identical %s", h1)
	}
	if strings.Contains(h1, "203.0.113") {
		t.Fatalf("session hash leaked raw IP: %s", h1)
	}
}

func TestRenderBeaconJSAndEdgeInjection(t *testing.T) {
	js := analytics.RenderBeaconJS("https://api.popdeploy.dev/api/v1/projects/p1/analytics/collect", 1.0, true)
	if len(js) >= 3072 {
		t.Fatalf("expected beacon.js < 3 KB, got %d bytes", len(js))
	}
	if !strings.Contains(js, "PerformanceObserver") || !strings.Contains(js, "sendBeacon") {
		t.Fatalf("beacon.js missing Web Vitals or sendBeacon support")
	}

	man := domain.SiteAssetManifest{
		ID:          "man_1",
		ProjectID:   "p1",
		Framework:   "vite",
		SPAFallback: true,
		FileCount:   1,
		Files: []domain.SiteAssetFile{
			{Path: "/index.html", ContentType: "text/html; charset=utf-8", CacheControl: "no-cache", SHA256: "abcdef0123456789"},
		},
	}
	worker := string(sites.GenerateEdgeRouterWorkerWithOptions(man, nil, map[string][]byte{
		"/index.html": []byte("<html><body><h1>Hi</h1></body></html>"),
	}, sites.EdgeRouterOptions{
		AnalyticsAutoInject:    true,
		AnalyticsCollectURL:    "https://api.popdeploy.dev/api/v1/projects/p1/analytics/collect",
		AnalyticsVitalsEnabled: true,
		AnalyticsSampleRate:    1.0,
	}))
	for _, needle := range []string{"/_popdeploy/beacon.js", "/_popdeploy/collect", "injectAnalyticsBeacon"} {
		if !strings.Contains(worker, needle) {
			t.Fatalf("expected Edge Router Worker to contain %q", needle)
		}
	}
}

func TestAnalyticsHTTPEndpoints(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Config{
		JWTSecret:             "analytics-unit-secret",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	defer srv.Close()

	// Seed org + project + user via signup
	signupBody, _ := json.Marshal(map[string]string{
		"email": "u20-unit@popdeploy.dev", "password": "StrongPassword!20", "name": "U20 Unit",
	})
	resp, err := http.Post(srv.URL+"/api/v1/auth/signup", "application/json", bytes.NewReader(signupBody))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	var reg struct {
		Token        string `json:"token"`
		Org struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&reg)
	resp.Body.Close()

	projBody, _ := json.Marshal(map[string]string{"name": "Web App", "slug": "web-app-u20"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/orgs/"+reg.Org.ID+"/projects", bytes.NewReader(projBody))
	req.Header.Set("Authorization", "Bearer "+reg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project failed: err=%v status=%d", err, resp.StatusCode)
	}
	var proj domain.Project
	_ = json.NewDecoder(resp.Body).Decode(&proj)
	resp.Body.Close()

	// 1. CORS Preflight OPTIONS /collect
	optReq, _ := http.NewRequest(http.MethodOptions, srv.URL+"/api/v1/projects/"+proj.ID+"/analytics/collect", nil)
	optReq.Header.Set("Origin", "https://customer-site.example.com")
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil || optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS collect failed: err=%v status=%d", err, optResp.StatusCode)
	}
	if optResp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected wildcard ACAO on OPTIONS, got %q", optResp.Header.Get("Access-Control-Allow-Origin"))
	}
	optResp.Body.Close()

	// 2. GET /beacon.js
	bResp, err := http.Get(srv.URL + "/api/v1/projects/" + proj.ID + "/analytics/beacon.js")
	if err != nil || bResp.StatusCode != http.StatusOK {
		t.Fatalf("GET beacon.js failed: err=%v status=%d", err, bResp.StatusCode)
	}
	bBytes, _ := io.ReadAll(bResp.Body)
	bResp.Body.Close()
	if !strings.Contains(bResp.Header.Get("Content-Type"), "javascript") || len(bBytes) >= 3072 {
		t.Fatalf("unexpected beacon.js content-type=%q len=%d", bResp.Header.Get("Content-Type"), len(bBytes))
	}

	// 3. POST /collect with pageview + vitals
	collectBody, _ := json.Marshal(map[string]any{
		"type":     "both",
		"path":     "/checkout?promo=123",
		"referrer": "https://www.google.com/search?q=popdeploy",
		"vitals": []map[string]any{
			{"name": "LCP", "value": 1620},
			{"name": "INP", "value": 110},
			{"name": "CLS", "value": 0.03},
		},
	})
	cReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects/"+proj.ID+"/analytics/collect", bytes.NewReader(collectBody))
	cReq.Header.Set("Content-Type", "application/json")
	cReq.Header.Set("CF-IPCountry", "TZ")
	cReq.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148 Safari/604.1")
	cResp, err := http.DefaultClient.Do(cReq)
	if err != nil || cResp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST collect failed: err=%v status=%d", err, cResp.StatusCode)
	}
	cResp.Body.Close()

	// 4. GET /summary
	sReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/projects/"+proj.ID+"/analytics/summary?range=24h", nil)
	sReq.Header.Set("Authorization", "Bearer "+reg.Token)
	sResp, err := http.DefaultClient.Do(sReq)
	if err != nil || sResp.StatusCode != http.StatusOK {
		t.Fatalf("GET summary failed: err=%v status=%d", err, sResp.StatusCode)
	}
	var sum domain.AnalyticsSummary
	_ = json.NewDecoder(sResp.Body).Decode(&sum)
	sResp.Body.Close()
	if sum.Pageviews != 1 || sum.UniqueVisitors != 1 || sum.TopPages[0].Key != "/checkout" {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// 5. PUT /settings
	uBody, _ := json.Marshal(map[string]any{
		"enabled": true, "vitals_enabled": true, "auto_inject_beacon": false, "sample_rate": 0.5,
	})
	uReq, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/v1/projects/"+proj.ID+"/analytics/settings", bytes.NewReader(uBody))
	uReq.Header.Set("Authorization", "Bearer "+reg.Token)
	uReq.Header.Set("Content-Type", "application/json")
	uResp, err := http.DefaultClient.Do(uReq)
	if err != nil || uResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT settings failed: err=%v status=%d", err, uResp.StatusCode)
	}
	var saved domain.AnalyticsSettings
	_ = json.NewDecoder(uResp.Body).Decode(&saved)
	uResp.Body.Close()
	if saved.AutoInjectBeacon || saved.SampleRate != 0.5 {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}
	_ = context.Background()
}
