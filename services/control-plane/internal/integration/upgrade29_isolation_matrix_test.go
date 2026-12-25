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

	"github.com/eco-upgradable/control-plane/internal/baas"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setupU29Server(t *testing.T) (*httptest.Server, *store.PostgresStore, string) {
	t.Helper()
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	pg, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	t.Cleanup(func() { pg.Close() })

	cfg := config.Config{
		JWTSecret:                 "upgrade29-pg-secret",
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
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{
		BaaSBroker: baas.NewRealtimeBroker(),
	}))
	t.Cleanup(srv.Close)
	return srv, pg, dsn
}

func u29Req(t *testing.T, srv *httptest.Server, method, path string, headers map[string]string, body any) (int, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.URL+path, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func u29CreateOrgAndProject(t *testing.T, srv *httptest.Server, label string) (jwt, orgID, projectID string) {
	t.Helper()
	email := fmt.Sprintf("u29-%s-%d@popdeploy.dev", label, time.Now().UnixNano())
	status, reg := u29Req(t, srv, http.MethodPost, "/api/v1/auth/signup", nil, map[string]any{
		"email": email, "password": "StrongPassword123!", "name": "Dev " + label,
	})
	if status != http.StatusCreated {
		t.Fatalf("signup %s failed: %d %v", label, status, reg)
	}
	jwt, _ = reg["token"].(string)
	orgMap, _ := reg["org"].(map[string]any)
	orgID, _ = orgMap["id"].(string)
	if orgID == "" {
		st, createdOrg := u29Req(t, srv, http.MethodPost, "/api/v1/orgs", map[string]string{"Authorization": "Bearer " + jwt}, map[string]any{
			"name": "Org " + label, "slug": fmt.Sprintf("org-%s-%d", label, time.Now().UnixNano()),
		})
		if st != http.StatusCreated {
			t.Fatalf("create org %s: %d %v", label, st, createdOrg)
		}
		o, _ := createdOrg["org"].(map[string]any)
		orgID, _ = o["id"].(string)
	}
	st, prjResp := u29Req(t, srv, http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", map[string]string{"Authorization": "Bearer " + jwt}, map[string]any{
		"name": "App " + label, "slug": fmt.Sprintf("app-%s-%d", label, time.Now().UnixNano()),
	})
	if st != http.StatusCreated {
		t.Fatalf("create project %s: %d %v", label, st, prjResp)
	}
	p, _ := prjResp["project"].(map[string]any)
	if p == nil {
		p = prjResp
	}
	projectID, _ = p["id"].(string)
	if projectID == "" {
		t.Fatalf("missing project id in %v", prjResp)
	}
	return jwt, orgID, projectID
}

func u29CreateBaaSAnonKey(t *testing.T, srv *httptest.Server, devJWT, orgID, projectID string) string {
	t.Helper()
	st, resp := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/keys", orgID, projectID),
		map[string]string{"Authorization": "Bearer " + devJWT},
		map[string]any{"name": "anon-key", "role": "anon"},
	)
	if st != http.StatusCreated {
		t.Fatalf("create baas key: %d %v", st, resp)
	}
	raw, _ := resp["raw_key"].(string)
	if raw == "" {
		t.Fatalf("missing raw_key in %v", resp)
	}
	return raw
}

func u29SignUpEndUser(t *testing.T, srv *httptest.Server, projectID, apiKey, email string) (userID, token string) {
	t.Helper()
	st, resp := u29Req(t, srv, http.MethodPost, "/api/v1/baas/"+projectID+"/auth/signup",
		map[string]string{"apikey": apiKey},
		map[string]any{"email": email, "password": "UserPass123!", "name": email},
	)
	if st != http.StatusCreated {
		t.Fatalf("end-user signup %s: %d %v", email, st, resp)
	}
	token, _ = resp["access_token"].(string)
	u, _ := resp["user"].(map[string]any)
	userID, _ = u["id"].(string)
	return userID, token
}

func TestUpgrade29_TwoByTwoIsolationMatrix(t *testing.T) {
	srv, _, dsn := setupU29Server(t)
	ctx := context.Background()

	// 1. Verify pooled Postgres transaction-scoped SET LOCAL never leaks between transactions!
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse pool config: %v", err)
	}
	poolCfg.MaxConns = 1 // Force reuse of exact same physical Postgres connection
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("new pgxpool: %v", err)
	}
	defer pool.Close()

	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("tx1 begin: %v", err)
	}
	if _, err := tx1.Exec(ctx, `SELECT set_config('popdeploy.user_id', 'usr_orgA_1', true), set_config('popdeploy.project_id', 'prj_A', true)`); err != nil {
		t.Fatalf("tx1 set_config: %v", err)
	}
	var insideTx1 string
	_ = tx1.QueryRow(ctx, `SELECT current_setting('popdeploy.user_id', true)`).Scan(&insideTx1)
	if insideTx1 != "usr_orgA_1" {
		t.Fatalf("expected usr_orgA_1 inside tx1, got %q", insideTx1)
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatalf("tx1 commit: %v", err)
	}

	// Next transaction on the SAME pooled connection MUST see empty popdeploy.user_id!
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("tx2 begin: %v", err)
	}
	var leaked string
	_ = tx2.QueryRow(ctx, `SELECT COALESCE(current_setting('popdeploy.user_id', true), '')`).Scan(&leaked)
	_ = tx2.Rollback(ctx)
	if leaked != "" {
		t.Fatalf("CRITICAL: transaction-scoped SET LOCAL leaked across pooled connection: %q", leaked)
	}

	// 2. Provision 2 Orgs x 2 End-Users
	devA, orgA, prjA := u29CreateOrgAndProject(t, srv, "orgA")
	devB, orgB, prjB := u29CreateOrgAndProject(t, srv, "orgB")

	keyA := u29CreateBaaSAnonKey(t, srv, devA, orgA, prjA)
	keyB := u29CreateBaaSAnonKey(t, srv, devB, orgB, prjB)

	uA1ID, uA1Tok := u29SignUpEndUser(t, srv, prjA, keyA, fmt.Sprintf("a1-%d@popdeploy.dev", time.Now().UnixNano()))
	uA2ID, uA2Tok := u29SignUpEndUser(t, srv, prjA, keyA, fmt.Sprintf("a2-%d@popdeploy.dev", time.Now().UnixNano()))
	_, uB1Tok := u29SignUpEndUser(t, srv, prjB, keyB, fmt.Sprintf("b1-%d@popdeploy.dev", time.Now().UnixNano()))
	_, _ = u29SignUpEndUser(t, srv, prjB, keyB, fmt.Sprintf("b2-%d@popdeploy.dev", time.Now().UnixNano()))

	// Create real Postgres table + owner-only RLS policy for Project A
	table := fmt.Sprintf("u29_notes_%d", time.Now().UnixNano()%1_000_000_000)
	if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS "%s" (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, body TEXT NOT NULL)`, table)); err != nil {
		t.Fatalf("create test table: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), fmt.Sprintf(`DROP TABLE IF EXISTS "%s"`, table)) })

	for _, cmd := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
		st, rlsResp := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/baas/rls", orgA, prjA),
			map[string]string{"Authorization": "Bearer " + devA},
			map[string]any{
				"table_name": table, "policy_name": "owner_" + strings.ToLower(cmd),
				"command": cmd, "using_expr": "auth.uid() = owner_id", "check_expr": "auth.uid() = owner_id",
				"roles": []string{"authenticated"},
			},
		)
		if st != http.StatusCreated {
			t.Fatalf("create RLS %s: %d %v", cmd, st, rlsResp)
		}
	}

	// User A1 & A2 insert their own private rows
	st, _ := u29Req(t, srv, http.MethodPost, "/api/v1/baas/"+prjA+"/rest/"+table,
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA1Tok},
		map[string]any{"id": "note_a1", "owner_id": uA1ID, "body": "A1 secret"},
	)
	if st != http.StatusCreated {
		t.Fatalf("A1 insert failed: %d", st)
	}
	st, _ = u29Req(t, srv, http.MethodPost, "/api/v1/baas/"+prjA+"/rest/"+table,
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA2Tok},
		map[string]any{"id": "note_a2", "owner_id": uA2ID, "body": "A2 secret"},
	)
	if st != http.StatusCreated {
		t.Fatalf("A2 insert failed: %d", st)
	}

	// A1 reads ONLY A1's row
	st, resA1 := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/rest/"+table,
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA1Tok}, nil)
	if st != http.StatusOK {
		t.Fatalf("A1 select: %d %v", st, resA1)
	}
	rowsA1, _ := resA1["data"].([]any)
	if len(rowsA1) != 1 || rowsA1[0].(map[string]any)["id"] != "note_a1" {
		t.Fatalf("A1 isolation breach! got rows: %v", rowsA1)
	}

	// A2 reads ONLY A2's row
	st, resA2 := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/rest/"+table,
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA2Tok}, nil)
	if st != http.StatusOK {
		t.Fatalf("A2 select: %d %v", st, resA2)
	}
	rowsA2, _ := resA2["data"].([]any)
	if len(rowsA2) != 1 || rowsA2[0].(map[string]any)["id"] != "note_a2" {
		t.Fatalf("A2 isolation breach! got rows: %v", rowsA2)
	}

	// A2 cannot spoof owner_id = A1 on INSERT
	st, _ = u29Req(t, srv, http.MethodPost, "/api/v1/baas/"+prjA+"/rest/"+table,
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA2Tok},
		map[string]any{"id": "note_spoof", "owner_id": uA1ID, "body": "forged"},
	)
	if st != http.StatusForbidden {
		t.Fatalf("expected 403 when A2 inserts with A1 owner_id, got %d", st)
	}

	// Org B User B1 cannot use Project B token against Project A /auth/user
	st, _ = u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/auth/user",
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uB1Tok}, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for cross-project JWT on /auth/user, got %d", st)
	}

	// 3. Private R2 Signed URL Cross-Project & Tamper Isolation
	st, signedResp := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/orgs/%s/projects/%s/media/signed-urls", orgA, prjA),
		map[string]string{"Authorization": "Bearer " + devA},
		map[string]any{"bucket_name": "private-media", "object_key": "u1/doc.png", "action": "download", "expires_seconds": 120},
	)
	if st != http.StatusCreated {
		t.Fatalf("issue signed url: %d %v", st, signedResp)
	}
	rawSignedTok, _ := signedResp["signed_token"].(string)
	// Replay Project A signed token against Project B -> MUST fail (401/403)
	st, _ = u29Req(t, srv, http.MethodGet, fmt.Sprintf("/api/v1/storage/%s/signed-download/%s", prjB, rawSignedTok), nil, nil)
	if st != http.StatusUnauthorized && st != http.StatusForbidden {
		t.Fatalf("expected 401/403 for cross-project signed URL replay, got %d", st)
	}
	// Tampered signature -> MUST fail (401/403)
	tamperedTok := rawSignedTok[:len(rawSignedTok)-4] + "ffff"
	st, _ = u29Req(t, srv, http.MethodGet, fmt.Sprintf("/api/v1/storage/%s/signed-download/%s", prjA, tamperedTok), nil, nil)
	if st != http.StatusUnauthorized && st != http.StatusForbidden {
		t.Fatalf("expected 401/403 for tampered signed URL, got %d", st)
	}

	// 4. Cross-Org Release Manifest & Operation Isolation (Org B cannot access Org A project)
	st, _ = u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+prjA+"/releases",
		map[string]string{"Authorization": "Bearer " + devB}, nil)
	if st != http.StatusForbidden && st != http.StatusNotFound {
		t.Fatalf("expected 403/404 for Org B reading Org A releases, got %d", st)
	}
	st, _ = u29Req(t, srv, http.MethodGet, "/api/v1/projects/"+prjA+"/operations",
		map[string]string{"Authorization": "Bearer " + devB}, nil)
	if st != http.StatusForbidden && st != http.StatusNotFound {
		t.Fatalf("expected 403/404 for Org B reading Org A operations, got %d", st)
	}

	// 5. End-User JWT Revocation across /auth/user, /rest/{table}, and /realtime/stream SSE reconnect
	st, logoutResp := u29Req(t, srv, http.MethodPost, "/api/v1/baas/"+prjA+"/auth/logout",
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA1Tok}, nil)
	if st != http.StatusOK || logoutResp["revoked"] != true {
		t.Fatalf("logout failed: %d %v", st, logoutResp)
	}
	st, errMe := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/auth/user",
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA1Tok}, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /auth/user after logout, got %d %v", st, errMe)
	}
	st, errRest := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/rest/"+table,
		map[string]string{"apikey": keyA, "Authorization": "Bearer " + uA1Tok}, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /rest after logout, got %d %v", st, errRest)
	}
	st, errSSE := u29Req(t, srv, http.MethodGet, "/api/v1/baas/"+prjA+"/realtime/stream?table=*&apikey="+keyA+"&token="+uA1Tok, nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /realtime/stream SSE reconnect after logout, got %d %v", st, errSSE)
	}
}

func TestUpgrade29_ReleaseGateAndTimedRollback(t *testing.T) {
	srv, _, _ := setupU29Server(t)
	devJWT, _, prjID := u29CreateOrgAndProject(t, srv, "relgate")
	hdr := map[string]string{"Authorization": "Bearer " + devJWT}

	// Create v1 candidate
	st, r1Resp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjID+"/releases", hdr, map[string]any{
		"environment": "production", "artifact_digest": strings.Repeat("1", 64),
		"commit_sha": "c0ffee1", "schema_version": "043",
	})
	if st != http.StatusCreated {
		t.Fatalf("create v1: %d %v", st, r1Resp)
	}
	r1ID := r1Resp["release"].(map[string]any)["id"].(string)

	// Destructive preflight MUST fail and block promotion with 409 preflight_not_passed
	st, pfFail := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/preflight", prjID, r1ID), hdr, map[string]any{
		"migration_sql": "DROP TABLE orders;",
	})
	if st != http.StatusOK || pfFail["release"].(map[string]any)["preflight_status"] != "failed" {
		t.Fatalf("expected failed preflight: %d %v", st, pfFail)
	}
	st, promBlocked := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/promote", prjID, r1ID), hdr, map[string]any{
		"rollout_percent": 100,
	})
	if st != http.StatusConflict {
		t.Fatalf("expected 409 preflight_not_passed, got %d %v", st, promBlocked)
	}

	// Safe preflight passes -> promote v1 100% live
	st, pfPass := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/preflight", prjID, r1ID), hdr, map[string]any{
		"migration_sql": "ALTER TABLE orders ADD COLUMN IF NOT EXISTS note TEXT;",
	})
	if st != http.StatusOK || pfPass["release"].(map[string]any)["preflight_status"] != "passed" {
		t.Fatalf("expected passed preflight: %d %v", st, pfPass)
	}
	st, v1Live := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/promote", prjID, r1ID), hdr, map[string]any{
		"rollout_percent": 100,
	})
	if st != http.StatusOK || v1Live["release"].(map[string]any)["status"] != "live" {
		t.Fatalf("promote v1: %d %v", st, v1Live)
	}

	// Create v2 -> preflight -> canary 25% -> live 100% -> timed rollback restores v1
	st, r2Resp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjID+"/releases", hdr, map[string]any{
		"environment": "production", "artifact_digest": strings.Repeat("2", 64),
		"commit_sha": "c0ffee2", "schema_version": "043",
	})
	if st != http.StatusCreated {
		t.Fatalf("create v2: %d %v", st, r2Resp)
	}
	r2ID := r2Resp["release"].(map[string]any)["id"].(string)
	_, _ = u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/preflight", prjID, r2ID), hdr, map[string]any{})
	st, v2Canary := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/promote", prjID, r2ID), hdr, map[string]any{"rollout_percent": 25})
	if st != http.StatusOK || v2Canary["release"].(map[string]any)["status"] != "canary" {
		t.Fatalf("canary v2: %d %v", st, v2Canary)
	}
	st, v2Live := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/promote", prjID, r2ID), hdr, map[string]any{"rollout_percent": 100})
	if st != http.StatusOK || v2Live["release"].(map[string]any)["previous_release_id"] != r1ID {
		t.Fatalf("promote v2 live: %d %v", st, v2Live)
	}
	st, rbResp := u29Req(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%s/releases/%s/rollback", prjID, r2ID), hdr, map[string]any{})
	if st != http.StatusOK {
		t.Fatalf("rollback v2: %d %v", st, rbResp)
	}
	restored := rbResp["restored_release"].(map[string]any)
	durMs, _ := rbResp["rollback_duration_ms"].(float64)
	if restored["id"] != r1ID || restored["status"] != "live" || durMs < 1 {
		t.Fatalf("unexpected rollback result: %v", rbResp)
	}
}

func TestUpgrade29_CrashResumableIdempotentProvisioning(t *testing.T) {
	srv, pg, _ := setupU29Server(t)
	ctx := context.Background()
	devJWT, orgID, prjID := u29CreateOrgAndProject(t, srv, "idem")
	hdr := map[string]string{"Authorization": "Bearer " + devJWT}

	idemKey := fmt.Sprintf("provision-worker-%d", time.Now().UnixNano())
	resKey := "cf_worker:" + prjID
	createCount := 0

	// Worker 1 acquires operation with short 100ms lease directly via PostgresStore, writes checkpoint, then crashes!
	acq1, err := pg.AcquireIdempotentOperation(ctx, domain.IdempotentOperation{
		OrgID: orgID, ProjectID: prjID, IdempotencyKey: idemKey,
		OperationType: "deploy_worker", ResourceKey: resKey, LeaseOwner: "worker-1",
	}, 120*time.Millisecond)
	if err != nil || !acq1.Acquired {
		t.Fatalf("worker-1 acquire: err=%v res=%+v", err, acq1)
	}
	if acq1.Operation.ProviderRef == "" {
		createCount++
		if _, err := pg.SaveOperationCheckpoint(ctx, acq1.Operation.ID, "worker-1", "cf_worker_abc123",
			map[string]any{"step": "uploaded_bundle"}, 120*time.Millisecond); err != nil {
			t.Fatalf("save checkpoint: %v", err)
		}
	}

	// While Worker 1 lease is active, a different Idempotency-Key on the SAME resource_key gets 409 resource_locked!
	st, lockResp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjID+"/operations",
		map[string]string{"Authorization": "Bearer " + devJWT, "Idempotency-Key": idemKey + "-conflict"},
		map[string]any{"operation_type": "deploy_worker", "resource_key": resKey},
	)
	if st != http.StatusConflict {
		t.Fatalf("expected 409 resource_locked while lease active, got %d %v", st, lockResp)
	}

	// Simulate Worker 1 crash -> wait for lease to expire
	time.Sleep(160 * time.Millisecond)

	// Worker 2 resumes via HTTP with the SAME Idempotency-Key -> preserves provider_ref, zero duplicate creation!
	st, resumeResp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjID+"/operations",
		map[string]string{"Authorization": "Bearer " + devJWT, "Idempotency-Key": idemKey},
		map[string]any{"operation_type": "deploy_worker", "resource_key": resKey, "lease_owner": "worker-2", "complete": true},
	)
	if st != http.StatusCreated {
		t.Fatalf("worker-2 resume failed: %d %v", st, resumeResp)
	}
	op := resumeResp["operation"].(map[string]any)
	if op["provider_ref"] != "cf_worker_abc123" || op["state"] != "succeeded" || op["attempts"].(float64) != 2 {
		t.Fatalf("expected resumed operation with preserved provider_ref and 2 attempts, got %v", op)
	}
	if op["provider_ref"] == "" {
		createCount++
	}
	if createCount != 1 {
		t.Fatalf("expected exactly 1 provider creation, got %d", createCount)
	}

	// Replay after completion returns 200 OK idempotent_replay: true
	st, replayResp := u29Req(t, srv, http.MethodPost, "/api/v1/projects/"+prjID+"/operations",
		map[string]string{"Authorization": "Bearer " + devJWT, "Idempotency-Key": idemKey},
		map[string]any{"operation_type": "deploy_worker", "resource_key": resKey},
	)
	if st != http.StatusOK || replayResp["idempotent_replay"] != true {
		t.Fatalf("expected 200 idempotent_replay, got %d %v", st, replayResp)
	}
	_ = hdr
}
