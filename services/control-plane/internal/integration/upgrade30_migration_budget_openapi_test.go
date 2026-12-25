package integration_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func setupU30Server(t *testing.T, usePostgres bool) *httptest.Server {
	t.Helper()
	var st store.Store
	dsn := ""
	if usePostgres {
		if os.Getenv("ECO_INTEGRATION") != "1" {
			t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
		}
		dsn = os.Getenv("DATABASE_URL")
		if dsn == "" {
			dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
		}
		pg, err := store.NewPostgresStore(context.Background(), dsn)
		if err != nil {
			t.Fatalf("NewPostgresStore: %v", err)
		}
		t.Cleanup(func() { pg.Close() })
		st = pg
	} else {
		st = store.NewMemoryStore()
	}

	cfg := config.Config{
		JWTSecret:                 "upgrade30-test-secret",
		EncryptionKey:             "0123456789abcdef0123456789abcdef",
		DatabaseURL:               dsn,
		APIPublicURL:              "https://api.popdeploy.io",
		RateLimitEnabled:          false,
		RateLimitEnabledSet:       true,
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
		AuthAllowDemoLoginSet:     true,
		APIRateWindow:             time.Minute,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, st, logger, server.Deps{
		BaaSBroker: baas.NewRealtimeBroker(),
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runUpgrade30Suite(t *testing.T, usePostgres bool) {
	srv := setupU30Server(t, usePostgres)

	jwtA, _, projA := u29CreateOrgAndProject(t, srv, fmt.Sprintf("u30a-%t", usePostgres))
	jwtB, _, _ := u29CreateOrgAndProject(t, srv, fmt.Sprintf("u30b-%t", usePostgres))
	hdrA := map[string]string{"Authorization": "Bearer " + jwtA}
	hdrB := map[string]string{"Authorization": "Bearer " + jwtB}

	// 1. 6-Step Migration Safety Lifecycle + Cross-Org Isolation
	st, run := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations", hdrA, map[string]any{
		"source_mode":           "popdeploy_hosting_existing_supabase",
		"existing_supabase_url": "https://demo-ref.supabase.co",
		"source_tables": []map[string]any{
			{"name": "users", "row_count": 250, "has_rls": true},
			{"name": "orders", "row_count": 1024, "has_rls": true},
		},
		"source_policies": []string{"users_rls_owner", "orders_rls_org"},
		"source_buckets":  []string{"avatars", "invoices"},
		"source_env_keys": []string{"NEXT_PUBLIC_SUPABASE_URL", "NEXT_PUBLIC_SUPABASE_ANON_KEY"},
	})
	if st != http.StatusCreated {
		t.Fatalf("start migration: want 201 got %d %v", st, run)
	}
	runID, _ := run["id"].(string)
	if runID == "" || run["stage"] != "discover" {
		t.Fatalf("unexpected discover run: %v", run)
	}

	// Cross-org isolation: Org B cannot list or inspect Org A's migration runs
	st, _ = u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+projA+"/migrations", hdrB, nil)
	if st != http.StatusForbidden && st != http.StatusNotFound {
		t.Fatalf("cross-org list migrations: want 403/404 got %d", st)
	}

	// Stage 2: Plan
	st, planned := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/plan", hdrA, nil)
	if st != http.StatusOK || planned["stage"] != "plan" {
		t.Fatalf("plan failed: %d %v", st, planned)
	}

	// Stage 3a: Rehearse with mismatch -> must set parity_passed=false and block approve-cutover with 409 parity_not_passed
	st, badReh := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/rehearse", hdrA, map[string]any{
		"simulate_mismatch": true,
	})
	if st != http.StatusOK || badReh["parity_passed"] != false {
		t.Fatalf("expected failed parity rehearsal: %d %v", st, badReh)
	}
	st, errResp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/approve-cutover", hdrA, nil)
	if st != http.StatusConflict {
		t.Fatalf("approve-cutover should return 409 on parity failure, got %d %v", st, errResp)
	}
	if errObj, _ := errResp["error"].(map[string]any); errObj["code"] != "parity_not_passed" {
		t.Fatalf("expected code parity_not_passed, got %v", errResp)
	}

	// Also verify cutover without approval returns 409 cutover_not_approved
	st, errCut := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/cutover", hdrA, nil)
	if st != http.StatusConflict {
		t.Fatalf("cutover without approval should return 409, got %d %v", st, errCut)
	}

	// Stage 3b: Rehearse with matching parity -> passes
	st, okReh := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/rehearse", hdrA, map[string]any{})
	if st != http.StatusOK || okReh["parity_passed"] != true {
		t.Fatalf("expected passing parity rehearsal: %d %v", st, okReh)
	}

	// Stage 4: Approve cutover
	st, approved := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/approve-cutover", hdrA, nil)
	if st != http.StatusOK || approved["stage"] != "cutover_approved" {
		t.Fatalf("approve-cutover failed: %d %v", st, approved)
	}

	// Stage 5: Cutover + Rollback
	st, live := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/cutover", hdrA, nil)
	if st != http.StatusOK || live["stage"] != "cutover_live" {
		t.Fatalf("cutover failed: %d %v", st, live)
	}
	st, rb := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/migrations/"+runID+"/rollback", hdrA, map[string]any{
		"reason": "e2e rollback verification",
	})
	if st != http.StatusOK || rb["stage"] != "rolled_back" {
		t.Fatalf("rollback failed: %d %v", st, rb)
	}

	// Stage 6: Portable Exit Bundle
	st, exp := u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+projA+"/migrations/"+runID+"/export", hdrA, nil)
	if st != http.StatusOK || exp["lock_in_free"] != true || exp["checksum_sha256"] == "" || exp["schema_sql"] == "" {
		t.Fatalf("export bundle invalid: %d %v", st, exp)
	}

	// 2. Per-Project Budget Guardrails: alerts at 50%/80%/100%, hard cap 402 on AI Gateway, and reset
	st, bdg := u29Req(t, srv, http.MethodPut, "/api/v1/projects/"+projA+"/budget", hdrA, map[string]any{
		"monthly_limit_cents": 1000,
		"alert_thresholds":    []int{50, 80, 100},
		"enforcement_mode":    "block_paid_overages",
	})
	if st != http.StatusOK || bdg["configured"] != true {
		t.Fatalf("upsert budget failed: %d %v", st, bdg)
	}

	// Cross-org budget isolation
	st, _ = u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+projA+"/budget", hdrB, nil)
	if st != http.StatusForbidden && st != http.StatusNotFound {
		t.Fatalf("cross-org budget get: want 403/404 got %d", st)
	}

	// Record 500 cents -> 50% alert
	st, _ = u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/budget/record-spend", hdrA, map[string]any{
		"delta_cents": 500, "source": "ai_gateway", "note": "batch 1",
	})
	if st != http.StatusOK {
		t.Fatalf("record-spend 500 failed: %d", st)
	}
	// Record 300 cents -> 80% alert (must not duplicate 50%)
	st, _ = u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/budget/record-spend", hdrA, map[string]any{
		"delta_cents": 300, "source": "ai_gateway", "note": "batch 2",
	})
	if st != http.StatusOK {
		t.Fatalf("record-spend 300 failed: %d", st)
	}
	// Record 250 cents -> 105% -> 100% alert + hard_cap_triggered
	st, capped := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/budget/record-spend", hdrA, map[string]any{
		"delta_cents": 250, "source": "ai_gateway", "note": "batch 3",
	})
	if st != http.StatusOK || capped["status"] != "hard_cap_triggered" {
		t.Fatalf("expected hard_cap_triggered, got %d %v", st, capped)
	}
	events, _ := capped["events"].([]any)
	alertCount := 0
	for _, rawEv := range events {
		if m, ok := rawEv.(map[string]any); ok && m["event_type"] == "threshold_alert" {
			alertCount++
		}
	}
	if alertCount != 3 {
		t.Fatalf("expected exactly 3 non-duplicating threshold_alert events (50,80,100), got %d", alertCount)
	}

	// Verify AI Gateway returns 402 budget_hard_cap_exceeded while capped
	st, aiBlocked := u29Req(t, srv, http.MethodPost, "/api/v1/ai/"+projA+"/v1/chat/completions", hdrA, map[string]any{
		"model":    "gpt-4o-mini",
		"messages": []map[string]string{{"role": "user", "content": "ping"}},
	})
	if st != http.StatusPaymentRequired {
		t.Fatalf("expected 402 from AI Gateway when hard cap active, got %d %v", st, aiBlocked)
	}
	if errObj, _ := aiBlocked["error"].(map[string]any); errObj["code"] != "budget_hard_cap_exceeded" {
		t.Fatalf("expected budget_hard_cap_exceeded, got %v", aiBlocked)
	}

	// Reset budget -> clears hard cap
	st, resetRes := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+projA+"/budget/reset", hdrA, nil)
	if st != http.StatusOK || resetRes["status"] != "healthy" {
		t.Fatalf("budget reset failed: %d %v", st, resetRes)
	}

	// 3. OpenAPI 3.1 Spec + ETag / 304 Not Modified
	resp1, err := http.Get(srv.URL + "/api/v1/openapi.json")
	if err != nil {
		t.Fatalf("GET openapi.json: %v", err)
	}
	defer resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("openapi.json status: %d", resp1.StatusCode)
	}
	etag := resp1.Header.Get("ETag")
	if etag == "" {
		t.Fatalf("openapi.json missing ETag header")
	}
	st, spec := u29Req(t, srv, http.MethodGet, "/api/v1/openapi.json", nil, nil)
	if st != http.StatusOK || spec["openapi"] != "3.1.0" {
		t.Fatalf("openapi spec invalid: %d %v", st, spec["openapi"])
	}
	if paths, _ := spec["paths"].(map[string]any); len(paths) < 20 {
		t.Fatalf("expected rich openapi paths, got %d", len(paths))
	}
	req304, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/openapi.json", nil)
	req304.Header.Set("If-None-Match", etag)
	resp304, err := http.DefaultClient.Do(req304)
	if err != nil {
		t.Fatalf("GET openapi 304: %v", err)
	}
	resp304.Body.Close()
	if resp304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified for matching ETag, got %d", resp304.StatusCode)
	}

	// 4. Honest GA / Beta / Experimental Compatibility Matrix
	st, compat := u29Req(t, srv, http.MethodGet, "/api/v1/platform/compatibility", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("compatibility matrix status: %d", st)
	}
	cats, _ := compat["categories"].([]any)
	if len(cats) < 6 {
		t.Fatalf("expected at least 6 compatibility categories, got %d", len(cats))
	}
}

func TestUpgrade30_MemoryStore(t *testing.T) {
	runUpgrade30Suite(t, false)
}

func TestUpgrade30_Postgres17(t *testing.T) {
	runUpgrade30Suite(t, true)
}
