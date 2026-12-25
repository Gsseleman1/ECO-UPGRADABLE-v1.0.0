package templates_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/templates"
)

func newServer(t *testing.T) (http.Handler, store.Store) {
	t.Helper()
	cfg := config.Config{Port: "8080", Env: "test", JWTSecret: "templates-test-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}}
	st := store.NewMemoryStore()
	return server.NewHandler(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil))), st
}

func call(t *testing.T, h http.Handler, method, path, token string, body any) (int, map[string]any, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func signup(t *testing.T, h http.Handler, tag string) (string, string) {
	t.Helper()
	email := fmt.Sprintf("tpl.%s.%d@example.com", tag, time.Now().UnixNano())
	code, body, raw := call(t, h, http.MethodPost, "/api/v1/auth/signup", "", map[string]string{"email": email, "name": "Tpl " + tag, "password": "password123"})
	if code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, raw)
	}
	tok, _ := body["token"].(string)
	org, _ := body["org"].(map[string]any)
	orgID, _ := org["id"].(string)
	return tok, orgID
}

func TestCatalogHasFourProductionTemplates(t *testing.T) {
	h, _ := newServer(t)
	code, body, raw := call(t, h, http.MethodGet, "/api/v1/templates", "", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /templates: %d %s", code, raw)
	}
	list, _ := body["templates"].([]any)
	if len(list) != 4 {
		t.Fatalf("expected 4 templates, got %d", len(list))
	}
	want := map[string]bool{"edge-api-postgres": false, "saas-starter": false, "r2-media-uploader": false, "webhook-worker": false}
	for _, item := range list {
		m := item.(map[string]any)
		id := m["id"].(string)
		if _, ok := want[id]; !ok {
			t.Fatalf("unexpected template %s", id)
		}
		want[id] = true
		preview, _ := m["worker_script_preview"].(string)
		if !strings.Contains(preview, "export default") {
			t.Fatalf("template %s preview is not an ES module", id)
		}
		for _, k := range []string{"name", "tagline", "description", "category", "stack", "env_var_keys", "estimated_seconds"} {
			if _, ok := m[k]; !ok {
				t.Fatalf("template %s missing %s", id, k)
			}
		}
	}
	for id, seen := range want {
		if !seen {
			t.Fatalf("missing template %s", id)
		}
	}
	if len(templates.Catalog()) != 4 {
		t.Fatalf("catalog size mismatch")
	}
}

func TestDeployStarterTemplatesEndToEnd(t *testing.T) {
	h, st := newServer(t)
	tok, orgID := signup(t, h, "e2e")

	// saas-starter provisions project + database + bucket + env vars + deployment.
	code, body, raw := call(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/templates/deploy", tok, map[string]any{"template_id": "saas-starter", "project_name": "My SaaS"})
	if code != http.StatusCreated {
		t.Fatalf("deploy saas-starter: %d %s", code, raw)
	}
	project := body["project"].(map[string]any)
	if project["slug"] != "my-saas" || project["org_id"] != orgID {
		t.Fatalf("unexpected project: %v", project)
	}
	db, _ := body["database"].(map[string]any)
	if db == nil || db["name"] != "saas-db" {
		t.Fatalf("expected saas-db database, got %v", body["database"])
	}
	bk, _ := body["bucket"].(map[string]any)
	if bk == nil || bk["name"] != "my-saas-saas-assets" || bk["public_access"] != true {
		t.Fatalf("expected public my-saas-saas-assets bucket, got %v", body["bucket"])
	}
	dep := body["deployment"].(map[string]any)
	if dep["status"] != "ready" {
		t.Fatalf("expected ready deployment, got %v", dep["status"])
	}
	if live, _ := body["live_url"].(string); live == "" || !strings.Contains(live, "my-saas") {
		t.Fatalf("unexpected live_url %v", body["live_url"])
	}
	envs := body["env_vars_created"].([]any)
	got := map[string]bool{}
	for _, e := range envs {
		got[e.(map[string]any)["key"].(string)] = true
	}
	for _, k := range []string{"APP_NAME", "SAAS_PLAN", "DATABASE_URL", "R2_BUCKET"} {
		if !got[k] {
			t.Fatalf("missing env var %s in %v", k, got)
		}
	}
	if strings.Contains(raw, "ecopg_") || strings.Contains(raw, "eco_app:e") {
		t.Fatalf("response leaked a plaintext DATABASE_URL: %s", raw)
	}
	steps := body["steps"].([]any)
	if len(steps) != 5 {
		t.Fatalf("expected 5 steps, got %d", len(steps))
	}

	// Resources really exist in the store.
	pid := project["id"].(string)
	if dbs, _ := st.ListDatabases(t.Context(), pid); len(dbs) != 1 {
		t.Fatalf("expected 1 stored database, got %d", len(dbs))
	}
	if bks, _ := st.ListBuckets(t.Context(), pid); len(bks) != 1 {
		t.Fatalf("expected 1 stored bucket, got %d", len(bks))
	}
	stored, _ := st.ListEnvVars(t.Context(), pid, "production")
	for _, v := range stored {
		if v.Key == "DATABASE_URL" && (!v.IsSecret || strings.Contains(v.EncryptedValue, "postgres://")) {
			t.Fatalf("DATABASE_URL must be stored encrypted as a secret")
		}
	}

	// webhook-worker generates an encrypted WEBHOOK_SECRET.
	code, body, raw = call(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/templates/deploy", tok, map[string]any{"template_id": "webhook-worker", "project_slug": "my-saas"})
	if code != http.StatusCreated {
		t.Fatalf("deploy webhook-worker: %d %s", code, raw)
	}
	if body["database"] != nil || body["bucket"] != nil {
		t.Fatalf("webhook-worker should not provision db/bucket")
	}
	wpid := body["project"].(map[string]any)["id"].(string)
	secret, err := st.FindEnvVar(t.Context(), wpid, "production", "WEBHOOK_SECRET")
	if err != nil || !secret.IsSecret || secret.EncryptedValue == "" {
		t.Fatalf("WEBHOOK_SECRET not stored encrypted: %v", err)
	}

	// Same template again gets a unique slug suffix.
	if slug := body["project"].(map[string]any)["slug"]; slug != "my-saas-2" {
		t.Fatalf("expected unique slug my-saas-2, got %v", slug)
	}

	code, body, raw = call(t, h, http.MethodGet, "/api/v1/orgs/"+orgID+"/templates/launches", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("launches: %d %s", code, raw)
	}
	if n := len(body["launches"].([]any)); n != 2 {
		t.Fatalf("expected 2 launches, got %d", n)
	}

	logs, _ := st.ListAuditLogsByOrg(t.Context(), orgID, domain.AuditFilter{Limit: 200})
	found := false
	for _, l := range logs {
		if l.Action == "template.deployed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected template.deployed audit log")
	}
}

func TestDeployValidationAndQuotas(t *testing.T) {
	h, _ := newServer(t)
	tok, orgID := signup(t, h, "quota")

	code, _, _ := call(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/templates/deploy", "", map[string]any{"template_id": "webhook-worker"})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", code)
	}
	code, body, raw := call(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/templates/deploy", tok, map[string]any{"template_id": "nope"})
	if code != http.StatusBadRequest || !strings.Contains(raw, "unknown_template") {
		t.Fatalf("expected 400 unknown_template, got %d %v", code, body)
	}
	code, _, raw = call(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/templates/deploy", tok, map[string]any{"template_id": "webhook-worker", "environment": "staging"})
	if code != http.StatusBadRequest || !strings.Contains(raw, "invalid_environment") {
		t.Fatalf("expected 400 invalid_environment, got %d %s", code, raw)
	}

	// Fill the free plan project quota (signup project + 2 templates = 3).
	for i := 0; i < 2; i++ {
		code, _, raw = call(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/templates/deploy", tok, map[string]any{"template_id": "webhook-worker", "project_name": fmt.Sprintf("Hooks %d", i)})
		if code != http.StatusCreated {
			t.Fatalf("deploy %d: %d %s", i, code, raw)
		}
	}
	code, body, raw = call(t, h, http.MethodPost, "/api/v1/orgs/"+orgID+"/templates/deploy", tok, map[string]any{"template_id": "edge-api-postgres"})
	if code != http.StatusTooManyRequests || !strings.Contains(raw, "quota_exceeded") {
		t.Fatalf("expected quota_exceeded over project limit, got %d %s", code, raw)
	}
	_ = body
	projects, _ := st(t, h, tok, orgID)
	if projects != 3 {
		t.Fatalf("quota failure must not create a project; have %d", projects)
	}
}

func st(t *testing.T, h http.Handler, tok, orgID string) (int, error) {
	code, body, _ := call(t, h, http.MethodGet, "/api/v1/orgs/"+orgID+"/projects", tok, nil)
	if code != http.StatusOK {
		return -1, nil
	}
	return len(body["projects"].([]any)), nil
}
