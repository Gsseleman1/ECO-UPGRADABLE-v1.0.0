package flags_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/flags"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/sites"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestDeterministicBucketingAndTargetingAndKillSwitch(t *testing.T) {
	flag := domain.FeatureFlag{
		ID:             "flg_1",
		ProjectID:      "prj_1",
		Key:            "checkout_v2",
		Name:           "Checkout V2",
		FlagType:       "experiment",
		Enabled:        true,
		KillSwitched:   false,
		RolloutPercent: 100,
		DefaultVariant: "control",
		Variants: []domain.FeatureFlagVariant{
			{Name: "control", Weight: 50, Payload: map[string]any{"cta": "Pay Now"}},
			{Name: "variant_b", Weight: 50, Payload: map[string]any{"cta": "Instant Checkout"}},
		},
		TargetingRules: []domain.FeatureFlagTargetingRule{
			{Attribute: "country", Operator: "in", Values: []string{"TZ", "KE"}, Variant: "variant_b"},
			{Attribute: "email_domain", Operator: "equals", Values: []string{"popdeploy.dev"}, Variant: "variant_b"},
		},
		Version: 1,
	}

	// Sticky bucketing: same user always gets identical bucket and variant
	sub := flags.EvalSubject{SubjectID: "user_42", Country: "US", Device: "desktop"}
	ev1 := flags.EvaluateFlag(flag, sub)
	ev2 := flags.EvaluateFlag(flag, sub)
	if ev1.Bucket != ev2.Bucket || ev1.Variant != ev2.Variant {
		t.Fatalf("expected deterministic evaluation, got %+v vs %+v", ev1, ev2)
	}

	// Targeting rule overrides rollout
	tzEv := flags.EvaluateFlag(flag, flags.EvalSubject{SubjectID: "user_99", Country: "TZ", Device: "mobile"})
	if tzEv.Variant != "variant_b" || tzEv.Reason != "targeting_rule" {
		t.Fatalf("expected TZ targeting rule to return variant_b, got %+v", tzEv)
	}
	emailEv := flags.EvaluateFlag(flag, flags.EvalSubject{SubjectID: "u_staff", Country: "GB", Email: "gidion@popdeploy.dev"})
	if emailEv.Variant != "variant_b" || emailEv.Reason != "targeting_rule" {
		t.Fatalf("expected email_domain rule to return variant_b, got %+v", emailEv)
	}

	// Instant Kill Switch overrides targeting rules and rollout immediately
	flag.KillSwitched = true
	ksEv := flags.EvaluateFlag(flag, flags.EvalSubject{SubjectID: "user_99", Country: "TZ", Email: "gidion@popdeploy.dev"})
	if ksEv.Variant != "control" || ksEv.Reason != "kill_switch" || ksEv.Enabled {
		t.Fatalf("expected kill_switch to force default variant control & enabled=false, got %+v", ksEv)
	}
}

func TestComputeABExperimentResultsAndLCP(t *testing.T) {
	flag := domain.FeatureFlag{
		ID:             "flg_ab",
		ProjectID:      "prj_1",
		Key:            "pricing_hero",
		Name:           "Pricing Hero Test",
		FlagType:       "experiment",
		DefaultVariant: "control",
		Variants: []domain.FeatureFlagVariant{
			{Name: "control", Weight: 50},
			{Name: "variant_b", Weight: 50},
		},
	}
	lcpCtrl := 2200.0
	lcpVar := 1450.0
	val := 49.0
	events := make([]domain.FeatureFlagEvent, 0, 120)
	for i := 0; i < 50; i++ {
		events = append(events, domain.FeatureFlagEvent{FlagKey: "pricing_hero", Variant: "control", EventType: "exposure", LCPMs: &lcpCtrl})
	}
	for i := 0; i < 5; i++ {
		events = append(events, domain.FeatureFlagEvent{FlagKey: "pricing_hero", Variant: "control", EventType: "conversion", ConversionValue: &val})
	}
	for i := 0; i < 50; i++ {
		events = append(events, domain.FeatureFlagEvent{FlagKey: "pricing_hero", Variant: "variant_b", EventType: "exposure", LCPMs: &lcpVar})
	}
	for i := 0; i < 15; i++ {
		events = append(events, domain.FeatureFlagEvent{FlagKey: "pricing_hero", Variant: "variant_b", EventType: "conversion", ConversionValue: &val})
	}
	res := flags.ComputeResults(flag, events, "7d")
	if res.ControlVariant != "control" || res.TotalExposures != 100 || res.TotalConversions != 20 {
		t.Fatalf("unexpected totals: %+v", res)
	}
	if len(res.Variants) != 2 {
		t.Fatalf("expected 2 variants, got %d", len(res.Variants))
	}
	if res.Variants[1].LiftPct != 200 || res.Variants[1].Confidence != "high" || res.Variants[1].AvgLCPMs != 1450 {
		t.Fatalf("expected variant_b lift 200%%, high confidence, avg LCP 1450ms; got %+v", res.Variants[1])
	}
}

func TestEdgeRouterWorkerExposesFlagsRoute(t *testing.T) {
	man := domain.SiteAssetManifest{
		ID:          "man_flags",
		ProjectID:   "prj_flags",
		Framework:   "vite",
		SPAFallback: true,
		FileCount:   1,
		Files:       []domain.SiteAssetFile{{Path: "/index.html", ContentType: "text/html", SHA256: "1234567890abcdef"}},
	}
	worker := string(sites.GenerateEdgeRouterWorkerWithOptions(man, nil, map[string][]byte{
		"/index.html": []byte("<html><body>PopDeploy</body></html>"),
	}, sites.EdgeRouterOptions{
		FlagsAPIBaseURL: "https://api.popdeploy.dev",
	}))
	for _, needle := range []string{"/_popdeploy/flags", "FLAGS_API_BASE", "/api/v1/flags/"} {
		if !strings.Contains(worker, needle) {
			t.Fatalf("expected Edge Router Worker to contain %q", needle)
		}
	}
}

func TestFlagsHTTPEndpointsAndKillSwitch(t *testing.T) {
	st := store.NewMemoryStore()
	runFlagsEndToEnd(t, st)
}

func TestUpgrade23_PostgresEdgeFeatureFlagsEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Fatal("DATABASE_URL required for integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pgStore, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pgStore.Close()
	runFlagsEndToEnd(t, pgStore)
}

func runFlagsEndToEnd(t *testing.T, st store.Store) {
	t.Helper()
	cfg := config.Config{
		JWTSecret:             "flags-test-secret",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	defer srv.Close()

	email := "u23-" + store.NewID("usr") + "@popdeploy.dev"
	signupBody, _ := json.Marshal(map[string]string{
		"email": email, "password": "StrongPassword!23", "name": "U23 Tester",
	})
	resp, err := http.Post(srv.URL+"/api/v1/auth/signup", "application/json", bytes.NewReader(signupBody))
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("signup status %d: %s", resp.StatusCode, string(b))
	}
	var authRes struct {
		Token string `json:"token"`
		Org         struct{ ID string `json:"id"` } `json:"org"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	token := authRes.Token
	orgID := authRes.Org.ID

	// Create project
	projReqBody, _ := json.Marshal(map[string]string{"name": "Flags Demo", "slug": "flags-" + store.NewID("p")})
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/orgs/"+orgID+"/projects", bytes.NewReader(projReqBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	pResp, err := http.DefaultClient.Do(req)
	if err != nil || pResp.StatusCode != http.StatusCreated {
		t.Fatalf("create project failed: err=%v status=%v", err, pResp)
	}
	var proj struct{ ID string `json:"id"` }
	_ = json.NewDecoder(pResp.Body).Decode(&proj)
	pResp.Body.Close()

	// Create A/B experiment flag
	flagKey := "hero_exp_" + store.NewID("k")
	createBody, _ := json.Marshal(map[string]any{
		"key":             flagKey,
		"name":            "Hero CTA Experiment",
		"flag_type":       "experiment",
		"rollout_percent": 100,
		"default_variant": "control",
		"variants": []map[string]any{
			{"name": "control", "weight": 50},
			{"name": "variant_b", "weight": 50},
		},
		"targeting_rules": []map[string]any{
			{"attribute": "country", "operator": "in", "values": []string{"TZ"}, "variant": "variant_b"},
		},
	})
	req, _ = http.NewRequest("POST", srv.URL+"/api/v1/projects/"+proj.ID+"/flags", bytes.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	cResp, err := http.DefaultClient.Do(req)
	if err != nil || cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create flag failed: err=%v", err)
	}
	var created domain.FeatureFlag
	_ = json.NewDecoder(cResp.Body).Decode(&created)
	cResp.Body.Close()

	// Public manifest.json with ETag
	mResp, err := http.Get(srv.URL + "/api/v1/flags/" + proj.ID + "/manifest.json")
	if err != nil || mResp.StatusCode != http.StatusOK || mResp.Header.Get("ETag") == "" {
		t.Fatalf("manifest.json failed: err=%v status=%v", err, mResp)
	}
	mResp.Body.Close()

	// Evaluate for TZ user -> variant_b + exposure with LCP
	lcp := 1320.0
	evalBody, _ := json.Marshal(map[string]any{
		"subject_id": "u_tz_1", "country": "TZ", "device": "mobile", "lcp_ms": lcp,
	})
	eResp, err := http.Post(srv.URL+"/api/v1/flags/"+proj.ID+"/evaluate", "application/json", bytes.NewReader(evalBody))
	if err != nil || eResp.StatusCode != http.StatusOK {
		t.Fatalf("evaluate failed: %v", err)
	}
	var evalOut struct {
		Flags map[string]domain.FeatureFlagEvaluation `json:"flags"`
	}
	_ = json.NewDecoder(eResp.Body).Decode(&evalOut)
	eResp.Body.Close()
	if evalOut.Flags[flagKey].Variant != "variant_b" {
		t.Fatalf("expected variant_b for TZ, got %+v", evalOut.Flags[flagKey])
	}

	// Track conversion
	convBody, _ := json.Marshal(map[string]any{
		"flag_key": flagKey, "variant": "variant_b", "subject_id": "u_tz_1", "lcp_ms": 1300.0, "conversion_value": 29.0,
	})
	cvResp, err := http.Post(srv.URL+"/api/v1/flags/"+proj.ID+"/convert", "application/json", bytes.NewReader(convBody))
	if err != nil || cvResp.StatusCode != http.StatusAccepted {
		t.Fatalf("convert failed: %v", err)
	}
	cvResp.Body.Close()

	// Fetch A/B results
	req, _ = http.NewRequest("GET", srv.URL+"/api/v1/projects/"+proj.ID+"/flags/"+created.ID+"/results?range=7d", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rResp, err := http.DefaultClient.Do(req)
	if err != nil || rResp.StatusCode != http.StatusOK {
		t.Fatalf("results failed: %v", err)
	}
	var results domain.FeatureFlagResults
	_ = json.NewDecoder(rResp.Body).Decode(&results)
	rResp.Body.Close()
	if results.TotalExposures < 1 || results.TotalConversions < 1 {
		t.Fatalf("expected >=1 exposure & conversion, got %+v", results)
	}

	// Trigger Instant Kill Switch
	ksBody, _ := json.Marshal(map[string]any{"kill_switched": true, "reason": "regression detected"})
	req, _ = http.NewRequest("POST", srv.URL+"/api/v1/projects/"+proj.ID+"/flags/"+created.ID+"/kill-switch", bytes.NewReader(ksBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	ksResp, err := http.DefaultClient.Do(req)
	if err != nil || ksResp.StatusCode != http.StatusOK {
		t.Fatalf("kill-switch failed: %v", err)
	}
	var ksFlag domain.FeatureFlag
	_ = json.NewDecoder(ksResp.Body).Decode(&ksFlag)
	ksResp.Body.Close()
	if !ksFlag.KillSwitched || ksFlag.Version <= created.Version {
		t.Fatalf("expected kill_switched=true and version bumped, got %+v", ksFlag)
	}

	// Re-evaluate TZ user -> must now receive control with reason kill_switch
	eResp2, _ := http.Post(srv.URL+"/api/v1/flags/"+proj.ID+"/evaluate", "application/json", bytes.NewReader(evalBody))
	var evalOut2 struct {
		Flags map[string]domain.FeatureFlagEvaluation `json:"flags"`
	}
	_ = json.NewDecoder(eResp2.Body).Decode(&evalOut2)
	eResp2.Body.Close()
	if evalOut2.Flags[flagKey].Variant != "control" || evalOut2.Flags[flagKey].Reason != "kill_switch" {
		t.Fatalf("expected kill_switch override to control, got %+v", evalOut2.Flags[flagKey])
	}
}

// TestUpgrade27_FlagsManifestCacheMissHit304AndInvalidation verifies the 15s write-invalidated manifest cache.
func TestUpgrade27_FlagsManifestCacheMissHit304AndInvalidation(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	const projectID = "prj_u27_flags"
	h := &flags.Handler{Store: st, Salt: "u27"} // zero-value cache must lazy-initialize
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/flags/{projectId}/manifest.json", h.ManifestJSON)
	mux.HandleFunc("POST /api/v1/projects/{projectId}/flags", h.Create)
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/flags/{flagId}", h.Update)
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/flags/{flagId}", h.Delete)
	mux.HandleFunc("POST /api/v1/projects/{projectId}/flags/{flagId}/kill-switch", h.ToggleKillSwitch)

	get := func(inm string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/flags/"+projectID+"/manifest.json", nil)
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	mutate := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	expect := func(step string, rec *httptest.ResponseRecorder, status int, cache string) {
		t.Helper()
		if rec.Code != status || rec.Header().Get("X-PopDeploy-Manifest-Cache") != cache {
			t.Fatalf("%s: status=%d cache=%q, want status=%d cache=%q body=%s", step, rec.Code, rec.Header().Get("X-PopDeploy-Manifest-Cache"), status, cache, rec.Body.String())
		}
		if rec.Header().Get("ETag") == "" || rec.Header().Get("Cache-Control") != "public, max-age=15" {
			t.Fatalf("%s: missing ETag or Cache-Control: %v", step, rec.Header())
		}
	}

	miss := get("")
	expect("first", miss, http.StatusOK, "MISS")
	etag := miss.Header().Get("ETag")
	hit := get("")
	expect("second", hit, http.StatusOK, "HIT")
	if hit.Body.String() != miss.Body.String() || hit.Header().Get("ETag") != etag {
		t.Fatalf("HIT must serve the identical cached body and ETag")
	}
	nm := get(etag)
	expect("conditional", nm, http.StatusNotModified, "HIT")
	if nm.Body.Len() != 0 {
		t.Fatalf("304 must have empty body")
	}

	// Concurrent readers exercise the RWMutex under -race.
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := get(""); rec.Header().Get("X-PopDeploy-Manifest-Cache") != "HIT" {
				t.Errorf("concurrent read expected HIT")
			}
		}()
	}
	wg.Wait()

	created := mutate(http.MethodPost, "/api/v1/projects/"+projectID+"/flags", `{"key":"checkout-v2","name":"Checkout"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create flag status=%d body=%s", created.Code, created.Body.String())
	}
	var flag domain.FeatureFlag
	_ = json.Unmarshal(created.Body.Bytes(), &flag)
	afterCreate := get("")
	expect("after create", afterCreate, http.StatusOK, "MISS")
	if !strings.Contains(afterCreate.Body.String(), "checkout-v2") {
		t.Fatalf("manifest after create missing new flag: %s", afterCreate.Body.String())
	}
	expect("after create hit", get(""), http.StatusOK, "HIT")

	if rec := mutate(http.MethodPatch, "/api/v1/projects/"+projectID+"/flags/"+flag.ID, `{"rollout_percent":25}`); rec.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", rec.Code, rec.Body.String())
	}
	expect("after update", get(""), http.StatusOK, "MISS")
	expect("after update hit", get(""), http.StatusOK, "HIT")

	if rec := mutate(http.MethodPost, "/api/v1/projects/"+projectID+"/flags/"+flag.ID+"/kill-switch", `{"kill_switched":true}`); rec.Code != http.StatusOK {
		t.Fatalf("kill switch status=%d body=%s", rec.Code, rec.Body.String())
	}
	afterKill := get("")
	expect("after kill switch", afterKill, http.StatusOK, "MISS")
	if !strings.Contains(afterKill.Body.String(), `"kill_switched":true`) {
		t.Fatalf("manifest after kill switch is stale: %s", afterKill.Body.String())
	}
	expect("after kill hit", get(""), http.StatusOK, "HIT")

	if rec := mutate(http.MethodDelete, "/api/v1/projects/"+projectID+"/flags/"+flag.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", rec.Code, rec.Body.String())
	}
	afterDelete := get("")
	expect("after delete", afterDelete, http.StatusOK, "MISS")
	if strings.Contains(afterDelete.Body.String(), "checkout-v2") {
		t.Fatalf("manifest after delete still contains flag: %s", afterDelete.Body.String())
	}
	_ = ctx
}
