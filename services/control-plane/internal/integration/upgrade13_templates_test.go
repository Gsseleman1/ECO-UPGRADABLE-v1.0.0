package integration

import (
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
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade13_PostgresStarterTemplateDeployEndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration tests")
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	st, err := store.NewPostgresStore(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer st.Close()

	cfg := config.Config{JWTSecret: "u13-templates-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}, AuthAllowDemoLogin: true}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(server.New(cfg, st, logger, server.Deps{}))
	defer ts.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	owner, _ := st.FindOrCreateUser(ctx, "u13-owner-"+suffix+"@popdeploy.dev", "U13 Owner")
	viewer, _ := st.FindOrCreateUser(ctx, "u13-viewer-"+suffix+"@popdeploy.dev", "U13 Viewer")
	org, err := st.CreateOrg(ctx, domain.Organization{Name: "U13 Templates " + suffix, Slug: "u13-tpl-" + suffix, Plan: "free"}, owner.ID)
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	defer func() { _ = st.DeleteOrg(context.Background(), org.ID) }()
	if _, err := st.UpsertOrgMember(ctx, org.ID, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatalf("add viewer: %v", err)
	}
	signer := identity.NewTokenSigner(cfg.JWTSecret, 2*time.Hour)
	ownerJWT, _ := signer.Sign(owner.ID, owner.Email, owner.Name)
	viewerJWT, _ := signer.Sign(viewer.ID, viewer.Email, viewer.Name)

	status, raw := u10JSONRequest(t, http.MethodGet, ts.URL+"/api/v1/templates", "", nil)
	if status != http.StatusOK || !strings.Contains(raw, "webhook-worker") {
		t.Fatalf("catalog: %d %s", status, raw)
	}

	deployURL := ts.URL + "/api/v1/orgs/" + org.ID + "/templates/deploy"
	status, raw = u10JSONRequest(t, http.MethodPost, deployURL, viewerJWT, map[string]any{"template_id": "saas-starter"})
	if status != http.StatusForbidden {
		t.Fatalf("viewer deploy should be 403, got %d %s", status, raw)
	}

	type launchResp struct {
		Project struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"project"`
		Deployment struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			PreviewURL string `json:"preview_url"`
		} `json:"deployment"`
		Database *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"database"`
		Bucket *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"bucket"`
		EnvVarsCreated []struct {
			Key string `json:"key"`
		} `json:"env_vars_created"`
		LiveURL string `json:"live_url"`
		Steps   []struct {
			Key    string `json:"key"`
			Status string `json:"status"`
		} `json:"steps"`
	}

	status, raw = u10JSONRequest(t, http.MethodPost, deployURL, ownerJWT, map[string]any{"template_id": "saas-starter", "project_name": "U13 SaaS " + suffix[len(suffix)-5:]})
	if status != http.StatusCreated {
		t.Fatalf("saas deploy: %d %s", status, raw)
	}
	var saas launchResp
	if err := json.Unmarshal([]byte(raw), &saas); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if saas.Database == nil || saas.Database.Name != "saas-db" || saas.Bucket == nil || !strings.HasSuffix(saas.Bucket.Name, "-saas-assets") {
		t.Fatalf("expected saas-db + *-saas-assets, got %s", raw)
	}
	if saas.Deployment.Status != "ready" || saas.LiveURL == "" || saas.Deployment.PreviewURL != saas.LiveURL {
		t.Fatalf("deployment not ready with live url: %s", raw)
	}

	// Persisted rows in Postgres
	p, err := st.GetProject(ctx, saas.Project.ID)
	if err != nil || p.OrgID != org.ID {
		t.Fatalf("project not persisted: %v", err)
	}
	dbs, _ := st.ListDatabases(ctx, p.ID)
	if len(dbs) != 1 || dbs[0].Status != "running" {
		t.Fatalf("expected 1 running database, got %+v", dbs)
	}
	bks, _ := st.ListBuckets(ctx, p.ID)
	if len(bks) != 1 || !bks[0].PublicAccess {
		t.Fatalf("expected 1 public bucket, got %+v", bks)
	}
	deps, _ := st.ListDeployments(ctx, p.ID)
	if len(deps) != 1 || deps[0].Status != "ready" || deps[0].PreviewURL != saas.LiveURL || deps[0].TriggerSource != "starter_template" {
		t.Fatalf("deployment row mismatch: %+v", deps)
	}
	vars, _ := st.ListEnvVars(ctx, p.ID, "production")
	keys := map[string]domain.EnvVar{}
	for _, v := range vars {
		keys[v.Key] = v
	}
	dbv, ok := keys["DATABASE_URL"]
	if !ok || !dbv.IsSecret || strings.Contains(dbv.EncryptedValue, "postgres://") {
		t.Fatalf("DATABASE_URL missing or not encrypted: %+v", keys)
	}
	ring, err := envvars.NewKeyRingFromEnv(cfg.EncryptionKeys, cfg.EncryptionKey)
	if err != nil {
		t.Fatalf("keyring: %v", err)
	}
	if plain, derr := ring.DecryptWithVersion(dbv.EncryptedValue, dbv.KeyVersion); derr != nil || !strings.HasPrefix(plain, "postgres://") {
		t.Fatalf("DATABASE_URL does not decrypt to a postgres URI: %v", derr)
	}

	// webhook-worker: generated 32-byte secret sealed with AES-256-GCM
	status, raw = u10JSONRequest(t, http.MethodPost, deployURL, ownerJWT, map[string]any{"template_id": "webhook-worker", "environment": "preview"})
	if status != http.StatusCreated {
		t.Fatalf("webhook deploy: %d %s", status, raw)
	}
	var hook launchResp
	_ = json.Unmarshal([]byte(raw), &hook)
	if hook.Database != nil || hook.Bucket != nil {
		t.Fatalf("webhook-worker should not create db/bucket")
	}
	ws, err := st.FindEnvVar(ctx, hook.Project.ID, "preview", "WEBHOOK_SECRET")
	if err != nil || !ws.IsSecret {
		t.Fatalf("WEBHOOK_SECRET not stored: %v", err)
	}
	plain, derr := ring.DecryptWithVersion(ws.EncryptedValue, ws.KeyVersion)
	if derr != nil || len(plain) != 64 {
		t.Fatalf("WEBHOOK_SECRET should decrypt to 64 hex chars (32 bytes): len=%d err=%v", len(plain), derr)
	}

	status, raw = u10JSONRequest(t, http.MethodGet, ts.URL+"/api/v1/orgs/"+org.ID+"/templates/launches", viewerJWT, nil)
	if status != http.StatusOK {
		t.Fatalf("launches: %d %s", status, raw)
	}
	var launches struct {
		Launches []struct {
			TemplateID  string `json:"template_id"`
			ProjectSlug string `json:"project_slug"`
			LiveURL     string `json:"live_url"`
			DatabaseID  string `json:"database_id"`
		} `json:"launches"`
	}
	_ = json.Unmarshal([]byte(raw), &launches)
	if len(launches.Launches) != 2 || launches.Launches[1].DatabaseID != saas.Database.ID || launches.Launches[0].LiveURL == "" {
		t.Fatalf("unexpected launches: %s", raw)
	}

	// Quota enforcement: free plan allows 3 projects; org now has 2.
	status, raw = u10JSONRequest(t, http.MethodPost, deployURL, ownerJWT, map[string]any{"template_id": "r2-media-uploader"})
	if status != http.StatusCreated {
		t.Fatalf("media deploy: %d %s", status, raw)
	}
	status, raw = u10JSONRequest(t, http.MethodPost, deployURL, ownerJWT, map[string]any{"template_id": "edge-api-postgres"})
	if status != http.StatusTooManyRequests || !strings.Contains(raw, "quota_exceeded") {
		t.Fatalf("expected 429 quota_exceeded, got %d %s", status, raw)
	}
	if projects, _ := st.ListProjectsByOrg(ctx, org.ID); len(projects) != 3 {
		t.Fatalf("quota rejection must not create projects, have %d", len(projects))
	}

	audits, _ := st.ListAuditLogsByOrg(ctx, org.ID, domain.AuditFilter{Action: "template.deployed", Limit: 50})
	if len(audits) != 3 {
		t.Fatalf("expected 3 template.deployed audit logs, got %d", len(audits))
	}
}
