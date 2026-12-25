package previewbranches_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/previewbranches"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func testConfig() config.Config {
	cfg := config.Load()
	cfg.JWTSecret = "test-jwt-secret-upgrade21"
	cfg.EncryptionKey = "0123456789abcdef0123456789abcdef"
	cfg.RateLimitEnabled = false
	return cfg
}

func doJSON(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func loginDemo(t *testing.T, h http.Handler) (string, string) {
	t.Helper()
	email := fmt.Sprintf("u21-%s@popdeploy.dev", store.NewID("usr"))
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"email":    email,
		"name":     "U21 Tester",
		"password": "StrongPassword123!",
	})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("register failed: %d %s", rec.Code, rec.Body.String())
	}
	var reg struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reg); err != nil || reg.Token == "" {
		t.Fatalf("decode register: %s", rec.Body.String())
	}
	orgRec := doJSON(t, h, http.MethodPost, "/api/v1/orgs", reg.Token, map[string]any{
		"name": "U21 Org " + store.NewID("o")[:6],
	})
	if orgRec.Code != http.StatusCreated && orgRec.Code != http.StatusOK {
		t.Fatalf("create org failed: %d %s", orgRec.Code, orgRec.Body.String())
	}
	var orgOut struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(orgRec.Body.Bytes(), &orgOut)
	projRec := doJSON(t, h, http.MethodPost, "/api/v1/orgs/"+orgOut.ID+"/projects", reg.Token, map[string]any{
		"name": "Preview Branch App",
		"slug": "preview-app-" + store.NewID("p")[:6],
	})
	if projRec.Code != http.StatusCreated && projRec.Code != http.StatusOK {
		t.Fatalf("create project failed: %d %s", projRec.Code, projRec.Body.String())
	}
	var proj struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(projRec.Body.Bytes(), &proj)
	return reg.Token, proj.ID
}

func TestPreviewBranches_APILifecycleAndGitHubPRCloseTeardown(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := testConfig()
	h := server.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{})
	token, projectID := loginDemo(t, h)
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+projectID+"/preview-branches", token, map[string]any{
		"pr_number":            42,
		"git_branch":           "feat/checkout-v2",
		"parent_branch":        "main",
		"auto_delete_on_close": true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var createOut struct {
		Branch domain.PreviewDBBranch `json:"branch"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createOut); err != nil {
		t.Fatalf("unmarshal create: %v", err)
	}
	if createOut.Branch.ID == "" || createOut.Branch.Status != "ready" || !strings.Contains(createOut.Branch.ConnectionURIMasked, "***") {
		t.Fatalf("unexpected branch: %+v", createOut.Branch)
	}
	listRec := doJSON(t, h, http.MethodGet, "/api/v1/projects/"+projectID+"/preview-branches", token, nil)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), createOut.Branch.ID) {
		t.Fatalf("list failed: %d %s", listRec.Code, listRec.Body.String())
	}
	diffRec := doJSON(t, h, http.MethodGet, "/api/v1/projects/"+projectID+"/preview-branches/"+createOut.Branch.ID+"/diff", token, nil)
	if diffRec.Code != http.StatusOK || !strings.Contains(diffRec.Body.String(), "promotion_sql") {
		t.Fatalf("diff failed: %d %s", diffRec.Code, diffRec.Body.String())
	}
	reseedRec := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+projectID+"/preview-branches/"+createOut.Branch.ID+"/reseed", token, nil)
	if reseedRec.Code != http.StatusOK {
		t.Fatalf("reseed failed: %d %s", reseedRec.Code, reseedRec.Body.String())
	}
	evRec := doJSON(t, h, http.MethodGet, "/api/v1/projects/"+projectID+"/preview-branches/"+createOut.Branch.ID+"/events", token, nil)
	if evRec.Code != http.StatusOK {
		t.Fatalf("events failed: %d %s", evRec.Code, evRec.Body.String())
	}
	for _, evType := range []string{"created", "env_injected", "schema_diffed", "reseeded"} {
		if !strings.Contains(evRec.Body.String(), evType) {
			t.Fatalf("expected event %q in %s", evType, evRec.Body.String())
		}
	}
	gitRec := doJSON(t, h, http.MethodPut, "/api/v1/projects/"+projectID+"/git", token, map[string]any{
		"repo_owner":              "popdeploy-demo",
		"repo_name":               "storefront",
		"default_branch":          "main",
		"auto_deploy_enabled":     true,
		"preview_deploys_enabled": true,
	})
	if gitRec.Code != http.StatusOK {
		t.Fatalf("git config upsert failed: %d %s", gitRec.Code, gitRec.Body.String())
	}
	var gitOut struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	_ = json.Unmarshal(gitRec.Body.Bytes(), &gitOut)
	prCloseBody, _ := json.Marshal(map[string]any{
		"action": "closed",
		"number": 42,
		"pull_request": map[string]any{
			"number": 42,
			"title":  "Checkout v2",
			"merged": true,
			"head":   map[string]any{"ref": "feat/checkout-v2", "sha": "abc1234"},
		},
		"sender": map[string]any{"login": "gidion"},
	})
	mac := hmac.New(sha256.New, []byte(gitOut.WebhookSecret))
	mac.Write(prCloseBody)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	whReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/"+projectID, bytes.NewReader(prCloseBody))
	whReq.Header.Set("Content-Type", "application/json")
	whReq.Header.Set("X-GitHub-Event", "pull_request")
	whReq.Header.Set("X-GitHub-Delivery", "deliv-pr42-close")
	whReq.Header.Set("X-Hub-Signature-256", sig)
	whRec := httptest.NewRecorder()
	h.ServeHTTP(whRec, whReq)
	if whRec.Code != http.StatusOK {
		t.Fatalf("github PR close webhook failed: %d %s", whRec.Code, whRec.Body.String())
	}
	if !strings.Contains(whRec.Body.String(), `"destroyed_db_branches":1`) {
		t.Fatalf("expected destroyed_db_branches:1, got %s", whRec.Body.String())
	}
	got, err := st.GetPreviewDBBranch(context.Background(), projectID, createOut.Branch.ID)
	if err != nil || got.Status != "destroyed" || got.DestroyedAt == nil {
		t.Fatalf("expected branch destroyed after PR close, got %+v err=%v", got, err)
	}
}

func TestPreviewBranches_NeonLiveAdapter(t *testing.T) {
	var createdCalled, deletedCalled bool
	mockNeon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer neon-secret-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/projects/neon-proj-123/branches" {
			createdCalled = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"branch":{"id":"br-live-999"},"connection_uris":[{"connection_uri":"postgres://neondb_owner:supersecret@ep-br-live-999.neon.tech/neondb?sslmode=require"}]}`))
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/projects/neon-proj-123/branches/br-live-999" {
			deletedCalled = true
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer mockNeon.Close()
	adapter := &previewbranches.Adapter{
		NeonMode:       "live",
		NeonAPIKey:     "neon-secret-key",
		NeonAPIBaseURL: mockNeon.URL,
		HTTPClient:     mockNeon.Client(),
	}
	db := &domain.DatabaseInstance{
		ID:                "db_1",
		Provider:          "neon",
		ExternalProjectID: "neon-proj-123",
	}
	res, err := adapter.CreateBranch(context.Background(), db, 77, "pr-77-feat")
	if err != nil {
		t.Fatalf("neon create failed: %v", err)
	}
	if !createdCalled || res.Provider != "neon_live" || res.ProviderBranchID != "br-live-999" {
		t.Fatalf("unexpected neon result: %+v", res)
	}
	if strings.Contains(res.ConnectionURIMasked, "supersecret") || !strings.Contains(res.ConnectionURIMasked, "***") {
		t.Fatalf("expected masked password, got %s", res.ConnectionURIMasked)
	}
	if err := adapter.DestroyBranch(context.Background(), db, domain.PreviewDBBranch{
		Provider:         "neon_live",
		ProviderBranchID: "br-live-999",
	}); err != nil || !deletedCalled {
		t.Fatalf("neon destroy failed: err=%v deletedCalled=%v", err, deletedCalled)
	}
}

func TestUpgrade21_PostgresPreviewDBBranchesEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres 17.12 integration tests")
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	pgStore, err := store.NewPostgresStore(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pgStore.Close()
	cfg := testConfig()
	h := server.New(cfg, pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{})
	token, projectID := loginDemo(t, h)
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+projectID+"/preview-branches", token, map[string]any{
		"pr_number":            2121,
		"git_branch":           "feat/pg17-branch-diff",
		"auto_delete_on_close": true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("pg create failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var createOut struct {
		Branch domain.PreviewDBBranch `json:"branch"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createOut)
	schema := createOut.Branch.SchemaName
	if !strings.HasPrefix(schema, "pr_2121_") {
		t.Fatalf("expected pr_2121_* schema, got %q", schema)
	}
	var schemaCount int
	if err := pgStore.Pool().QueryRow(ctx, "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = $1", schema).Scan(&schemaCount); err != nil || schemaCount != 1 {
		t.Fatalf("expected schema %s in postgres, count=%d err=%v", schema, schemaCount, err)
	}
	if _, err := pgStore.Pool().Exec(ctx, fmt.Sprintf("CREATE TABLE %s.pr_checkout_notes (id integer, title text, total_cents bigint)", schema)); err != nil {
		t.Fatalf("create table in preview schema: %v", err)
	}
	diffRec := doJSON(t, h, http.MethodGet, "/api/v1/projects/"+projectID+"/preview-branches/"+createOut.Branch.ID+"/diff", token, nil)
	if diffRec.Code != http.StatusOK {
		t.Fatalf("pg diff failed: %d %s", diffRec.Code, diffRec.Body.String())
	}
	var diffOut struct {
		Diff domain.PreviewBranchSchemaDiff `json:"diff"`
	}
	_ = json.Unmarshal(diffRec.Body.Bytes(), &diffOut)
	if !diffOut.Diff.HasChanges || len(diffOut.Diff.AddedTables) != 1 || diffOut.Diff.AddedTables[0] != "pr_checkout_notes" {
		t.Fatalf("expected added table pr_checkout_notes, got %+v", diffOut.Diff)
	}
	if !strings.Contains(diffOut.Diff.PromotionSQL, "CREATE TABLE IF NOT EXISTS public.pr_checkout_notes") {
		t.Fatalf("expected promotion SQL for pr_checkout_notes, got: %s", diffOut.Diff.PromotionSQL)
	}
	reseedRec := doJSON(t, h, http.MethodPost, "/api/v1/projects/"+projectID+"/preview-branches/"+createOut.Branch.ID+"/reseed", token, nil)
	if reseedRec.Code != http.StatusOK {
		t.Fatalf("pg reseed failed: %d %s", reseedRec.Code, reseedRec.Body.String())
	}
	diffAfterReseed := doJSON(t, h, http.MethodGet, "/api/v1/projects/"+projectID+"/preview-branches/"+createOut.Branch.ID+"/diff", token, nil)
	if strings.Contains(diffAfterReseed.Body.String(), "pr_checkout_notes") {
		t.Fatalf("expected pr_checkout_notes cleared after reseed, got: %s", diffAfterReseed.Body.String())
	}
	delRec := doJSON(t, h, http.MethodDelete, "/api/v1/projects/"+projectID+"/preview-branches/"+createOut.Branch.ID, token, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("pg destroy failed: %d %s", delRec.Code, delRec.Body.String())
	}
	if err := pgStore.Pool().QueryRow(ctx, "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = $1", schema).Scan(&schemaCount); err != nil || schemaCount != 0 {
		t.Fatalf("expected schema %s dropped from postgres, count=%d err=%v", schema, schemaCount, err)
	}
}
