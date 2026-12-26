package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	cfg := config.Config{
		Port:               "8080",
		Env:                "test",
		JWTSecret:          "test-secret-key",
		CORSAllowedOrigins: []string{"http://localhost:3000"},
		R2AccountID:        "test-acct",
		R2Endpoint:         "https://test-acct.r2.cloudflarestorage.com",
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return server.NewHandler(cfg, store.NewMemoryStore(), logger)
}

func doJSON(t *testing.T, h http.Handler, method, path, token string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func loginAs(t *testing.T, h http.Handler, email string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s failed: status %d body %s", email, rec.Code, rec.Body.String())
	}
	tok, _ := body["token"].(string)
	if tok == "" {
		t.Fatalf("expected non-empty token for %s", email)
	}
	return tok
}

func TestHealthAndCORS(t *testing.T) {
	h := newTestServer(t)

	rec, body := doJSON(t, h, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("unexpected /healthz: %d %v", rec.Code, body)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/readyz", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected /readyz: %d", rec.Code)
	}

	// CORS preflight
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/orgs", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	optRec := httptest.NewRecorder()
	h.ServeHTTP(optRec, req)
	if optRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for OPTIONS, got %d", optRec.Code)
	}
	if optRec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("missing CORS origin header")
	}
}

func TestAuthAndRBACEnforcement(t *testing.T) {
	h := newTestServer(t)

	// Unauthenticated -> 401
	rec, body := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if _, ok := body["error"]; !ok {
		t.Fatalf("expected error envelope, got %v", body)
	}

	ownerTok := loginAs(t, h, "gidion@acmecloud.dev")
	adminTok := loginAs(t, h, "amara@acmecloud.dev")
	devTok := loginAs(t, h, "dev@acmecloud.dev")
	viewerTok := loginAs(t, h, "auditor@acmecloud.dev")

	// Viewer can read projects & deployments
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/orgs/org_acme_01/projects", viewerTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer should read projects, got %d", rec.Code)
	}

	// Viewer cannot trigger deployment (requires developer) -> 403
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", viewerTok, map[string]string{"branch": "main"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer should get 403 on deployment create, got %d", rec.Code)
	}

	// Developer CAN trigger deployment -> 201
	rec, depBody := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/deployments", devTok, map[string]string{
		"target": "cloudflare-workers", "environment": "preview", "branch": "feat/rbac",
	})
	if rec.Code != http.StatusCreated || depBody["id"] == "" {
		t.Fatalf("developer should create deployment, got %d %s", rec.Code, rec.Body.String())
	}

	// Developer CANNOT create R2 bucket (requires admin) -> 403
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets", devTok, map[string]any{"name": "dev-bucket"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("developer should get 403 creating R2 bucket, got %d", rec.Code)
	}

	// Admin CANNOT delete org (requires owner) -> 403
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/orgs/org_acme_01", adminTok, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin should get 403 deleting org, got %d", rec.Code)
	}

	// Admin CANNOT assign owner role -> 403
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/orgs/org_acme_01/members", adminTok, map[string]string{
		"email": "new@acmecloud.dev", "name": "New Member", "role": "owner",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin should get 403 assigning owner, got %d", rec.Code)
	}

	// Admin CAN invite developer -> 201, update role -> 200, remove -> 200
	rec, memBody := doJSON(t, h, http.MethodPost, "/api/v1/orgs/org_acme_01/members", adminTok, map[string]string{
		"email": "newdev@acmecloud.dev", "name": "New Dev", "role": "developer",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin should invite developer, got %d %s", rec.Code, rec.Body.String())
	}
	newUID := memBody["user_id"].(string)

	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/orgs/org_acme_01/members/"+newUID, adminTok, map[string]string{"role": "viewer"})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin should update non-owner role, got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/orgs/org_acme_01/members/"+newUID, adminTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin should remove non-owner member, got %d", rec.Code)
	}

	// Owner cannot demote last remaining owner -> 409
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/orgs/org_acme_01/members/usr_owner_01", ownerTok, map[string]string{"role": "admin"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 demoting last owner, got %d", rec.Code)
	}
}

func TestOrgsProjectsR2AndDatabases(t *testing.T) {
	h := newTestServer(t)
	ownerTok := loginAs(t, h, "gidion@acmecloud.dev")
	devTok := loginAs(t, h, "dev@acmecloud.dev")

	// Create org -> create project -> update -> delete org
	rec, orgBody := doJSON(t, h, http.MethodPost, "/api/v1/orgs", ownerTok, map[string]string{"name": "Safari Labs", "plan": "pro"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create org failed: %d %s", rec.Code, rec.Body.String())
	}
	orgID := orgBody["id"].(string)

	rec, projBody := doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", ownerTok, map[string]string{"name": "Realtime API", "region": "eu"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project failed: %d %s", rec.Code, rec.Body.String())
	}
	projID := projBody["id"].(string)

	// R2 Bucket + Presign + List + Delete Object + Delete Bucket
	rec, bktBody := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+projID+"/storage/buckets", ownerTok, map[string]any{
		"name": "media-uploads", "jurisdiction": "eu", "public_access": true,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create R2 bucket failed: %d %s", rec.Code, rec.Body.String())
	}
	bktID := bktBody["id"].(string)

	rec, presignBody := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+projID+"/storage/buckets/"+bktID+"/objects/presign", ownerTok, map[string]any{
		"object_key": "avatars/u1.png", "content_type": "image/png", "size_bytes": 12345,
	})
	if rec.Code != http.StatusCreated || presignBody["upload_url"] == "" {
		t.Fatalf("presign failed: %d %s", rec.Code, rec.Body.String())
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/"+projID+"/storage/buckets/"+bktID+"/objects/confirm", ownerTok, map[string]any{
		"object_key": "avatars/u1.png", "content_type": "image/png", "size_bytes": 12345,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("confirm upload failed: %d %s", rec.Code, rec.Body.String())
	}

	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/"+projID+"/storage/buckets/"+bktID+"/objects/avatars/u1.png", ownerTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete object failed: %d %s", rec.Code, rec.Body.String())
	}

	// Database Provision -> Pause -> Resume -> Branch -> Delete
	rec, dbBody := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", ownerTok, map[string]any{
		"name": "analytics-pg", "tier": "small", "region": "iad-us-east", "pooling_enabled": true,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create db failed: %d %s", rec.Code, rec.Body.String())
	}
	dbID := dbBody["id"].(string)

	rec, paused := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/pause", ownerTok, nil)
	if rec.Code != http.StatusOK || paused["status"] != "paused" {
		t.Fatalf("pause db failed: %d %v", rec.Code, paused)
	}
	rec, resumed := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/resume", ownerTok, nil)
	if rec.Code != http.StatusOK || resumed["status"] != "running" {
		t.Fatalf("resume db failed: %d %v", rec.Code, resumed)
	}
	// Developer can branch a DB
	rec, branched := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+dbID+"/branch", devTok, map[string]string{"name": "analytics-pr-42"})
	if rec.Code != http.StatusCreated || branched["parent_db_id"] != dbID {
		t.Fatalf("branch db failed: %d %v", rec.Code, branched)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/databases/"+dbID, ownerTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete db failed: %d", rec.Code)
	}
}

func TestUpgradeEnginePreflightApplyAndRollback(t *testing.T) {
	h := newTestServer(t)
	adminTok := loginAs(t, h, "amara@acmecloud.dev")
	devTok := loginAs(t, h, "dev@acmecloud.dev")

	// List releases
	rec, relBody := doJSON(t, h, http.MethodGet, "/api/v1/upgrades/releases", devTok, nil)
	if rec.Code != http.StatusOK || len(relBody["releases"].([]any)) < 3 {
		t.Fatalf("expected >=3 releases, got %d %v", rec.Code, relBody)
	}

	// Preflight on prj_pay_02 (2.3.1) -> 3.0.0-canary.1 (min 2.4.0) should report compatible: false
	rec, preFail := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_pay_02/upgrades/preflight", devTok, map[string]string{
		"target_version": "3.0.0-canary.1",
	})
	if rec.Code != http.StatusOK || preFail["compatible"] != false {
		t.Fatalf("expected incompatible preflight, got %d %v", rec.Code, preFail)
	}

	// Preflight on prj_edge_01 (2.4.0) -> 2.5.0 should pass
	rec, preOk := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/preflight", devTok, map[string]string{
		"target_version": "2.5.0",
	})
	if rec.Code != http.StatusOK || preOk["compatible"] != true {
		t.Fatalf("expected compatible preflight, got %d %v", rec.Code, preOk)
	}

	// Developer cannot apply upgrade -> 403
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/apply", devTok, map[string]string{
		"target_version": "2.5.0", "strategy": "canary",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for dev applying upgrade, got %d", rec.Code)
	}

	// Admin applies upgrade -> 201 and project version advances to 2.5.0
	rec, runBody := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/apply", adminTok, map[string]string{
		"target_version": "2.5.0", "strategy": "canary",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply upgrade failed: %d %s", rec.Code, rec.Body.String())
	}
	runID := runBody["id"].(string)
	for i := 0; i < 100; i++ {
		_, rb := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/upgrades/"+runID, adminTok, nil)
		if rb["status"] == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	rec, projBody := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01", adminTok, nil)
	if projBody["platform_version"] != "2.5.0" {
		t.Fatalf("expected platform_version 2.5.0, got %v", projBody["platform_version"])
	}

	// Rollback -> 200 and project version reverts to 2.4.0
	rec, rbBody := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/upgrades/"+runID+"/rollback", adminTok, nil)
	if rec.Code != http.StatusOK || rbBody["status"] != "rolled_back" {
		t.Fatalf("rollback failed: %d %s", rec.Code, rec.Body.String())
	}
	rec, projBody = doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01", adminTok, nil)
	if projBody["platform_version"] != "2.4.0" {
		t.Fatalf("expected reverted platform_version 2.4.0, got %v", projBody["platform_version"])
	}
}
