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
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade12_PostgresSQLStudioEndToEnd(t *testing.T) {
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

	cfg := config.Config{
		JWTSecret:                 "u12-sql-studio-secret",
		CORSAllowedOrigins:        []string{"http://localhost:3000"},
		AllowPrivateNetworkProbes: true,
		AuthAllowDemoLogin:        true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := server.New(cfg, st, logger, server.Deps{})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// Create unique org, owner, viewer, project, and live database pointing at local Postgres 17
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	owner, err := st.FindOrCreateUser(ctx, "u12-owner-"+suffix+"@popdeploy.dev", "U12 Owner")
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	viewer, err := st.FindOrCreateUser(ctx, "u12-viewer-"+suffix+"@popdeploy.dev", "U12 Viewer")
	if err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	org, err := st.CreateOrg(ctx, domain.Organization{
		Name: "U12 SQL Studio Org " + suffix,
		Slug: "u12-sql-" + suffix,
	}, owner.ID)
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	if _, err := st.UpsertOrgMember(ctx, org.ID, viewer.ID, domain.RoleViewer); err != nil {
		t.Fatalf("add viewer: %v", err)
	}
	proj, err := st.CreateProject(ctx, domain.Project{
		OrgID:           org.ID,
		Name:            "U12 Studio Project",
		Slug:            "u12-proj-" + suffix,
		Region:          "iad-us-east",
		PlatformVersion: "1.0.0",
		Status:          "active",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	liveDB, err := st.CreateDatabase(ctx, domain.DatabaseInstance{
		ProjectID:      proj.ID,
		Name:           "u12-live-pg-" + suffix[len(suffix)-6:],
		Engine:         "postgres",
		Version:        "17.12",
		Tier:           "micro",
		Region:         "iad-us-east",
		Status:         "running",
		PoolingEnabled: true,
		StorageGB:      10,
		ConnectionURI:  dbURL,
		MaskedURI:      store.MaskURI(dbURL),
	})
	if err != nil {
		t.Fatalf("create db: %v", err)
	}
	defer func() {
		_ = st.DeleteOrg(context.Background(), org.ID)
	}()

	signer := identity.NewTokenSigner(cfg.JWTSecret, 2*time.Hour)
	ownerJWT, err := signer.Sign(owner.ID, owner.Email, owner.Name)
	if err != nil {
		t.Fatalf("sign owner jwt: %v", err)
	}
	viewerJWT, err := signer.Sign(viewer.ID, viewer.Email, viewer.Name)
	if err != nil {
		t.Fatalf("sign viewer jwt: %v", err)
	}

	base := fmt.Sprintf("%s/api/v1/projects/%s/databases/%s/sql", ts.URL, proj.ID, liveDB.ID)

	// 1. Schema introspection on real Postgres (029_sql_studio.sql tables must be visible)
	status, raw := u10JSONRequest(t, http.MethodGet, base+"/schema", viewerJWT, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /sql/schema status=%d body=%s", status, raw)
	}
	var schemaResp struct {
		Mode    string   `json:"mode"`
		Schemas []string `json:"schemas"`
		Tables  []struct {
			Schema string `json:"schema"`
			Name   string `json:"name"`
		} `json:"tables"`
	}
	if err := json.Unmarshal([]byte(raw), &schemaResp); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	if schemaResp.Mode != "live" {
		t.Fatalf("expected live mode, got %q", schemaResp.Mode)
	}
	foundSaved, foundHist := false, false
	for _, tb := range schemaResp.Tables {
		if tb.Schema == "public" && tb.Name == "sql_saved_queries" {
			foundSaved = true
		}
		if tb.Schema == "public" && tb.Name == "sql_query_history" {
			foundHist = true
		}
	}
	if !foundSaved || !foundHist {
		t.Fatalf("expected sql_saved_queries & sql_query_history in live schema, foundSaved=%v foundHist=%v", foundSaved, foundHist)
	}

	// 2. Safe table row browsing + rejection of injected order_by column
	status, raw = u10JSONRequest(t, http.MethodGet, base+"/tables/public/projects/rows?limit=5&offset=0&order_by=created_at&order_dir=desc", viewerJWT, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /sql/tables/public/projects/rows status=%d body=%s", status, raw)
	}
	if !strings.Contains(raw, proj.ID) {
		t.Fatalf("expected project row %s in table browser output, got %s", proj.ID, raw)
	}

	status, raw = u10JSONRequest(t, http.MethodGet, base+"/tables/public/projects/rows?order_by=id%3BDROP%20TABLE%20projects%3B--", viewerJWT, nil)
	if status != http.StatusBadRequest || !strings.Contains(raw, "invalid_order_by") {
		t.Fatalf("expected 400 invalid_order_by for injected column, got status=%d body=%s", status, raw)
	}

	// 3. Real POST /sql/query in read_only: true (SELECT succeeds; CREATE TABLE fails with 422 + 25006)
	status, raw = u10JSONRequest(t, http.MethodPost, base+"/query", viewerJWT, map[string]any{
		"sql":       "SELECT current_database() AS db_name, 42 AS answer",
		"read_only": true,
	})
	if status != http.StatusOK || !strings.Contains(raw, "eco_upgradable") {
		t.Fatalf("expected read_only SELECT to succeed, status=%d body=%s", status, raw)
	}

	tmpTable := "u12_sql_studio_tmp_" + suffix[len(suffix)-8:]
	status, raw = u10JSONRequest(t, http.MethodPost, base+"/query", ownerJWT, map[string]any{
		"sql":       "CREATE TABLE " + tmpTable + " (id INT PRIMARY KEY, label TEXT)",
		"read_only": true,
	})
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "25006") {
		t.Fatalf("expected 422 read-only error (25006), got status=%d body=%s", status, raw)
	}

	// 4. Real POST /sql/query in read_only: false (viewer gets 403; owner succeeds)
	status, raw = u10JSONRequest(t, http.MethodPost, base+"/query", viewerJWT, map[string]any{
		"sql":       "CREATE TABLE " + tmpTable + " (id INT PRIMARY KEY, label TEXT)",
		"read_only": false,
	})
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer in write mode, got status=%d body=%s", status, raw)
	}

	status, raw = u10JSONRequest(t, http.MethodPost, base+"/query", ownerJWT, map[string]any{
		"sql":       "CREATE TABLE " + tmpTable + " (id INT PRIMARY KEY, label TEXT)",
		"read_only": false,
	})
	if status != http.StatusOK {
		t.Fatalf("expected owner CREATE TABLE to succeed, status=%d body=%s", status, raw)
	}
	defer func() {
		_, _ = u10JSONRequest(t, http.MethodPost, base+"/query", ownerJWT, map[string]any{
			"sql":       "DROP TABLE IF EXISTS " + tmpTable,
			"read_only": false,
		})
	}()

	status, raw = u10JSONRequest(t, http.MethodPost, base+"/query", ownerJWT, map[string]any{
		"sql":       "INSERT INTO " + tmpTable + " (id, label) VALUES (1, 'popdeploy') RETURNING id, label",
		"read_only": false,
	})
	if status != http.StatusOK || !strings.Contains(raw, "popdeploy") {
		t.Fatalf("expected owner INSERT RETURNING to succeed, status=%d body=%s", status, raw)
	}

	// 5. Saved queries CRUD + query history persistence
	status, raw = u10JSONRequest(t, http.MethodPost, base+"/saved", ownerJWT, map[string]any{
		"name":      "Check DB Version",
		"query_sql": "SELECT version();",
	})
	if status != http.StatusCreated {
		t.Fatalf("POST /sql/saved status=%d body=%s", status, raw)
	}
	var savedResp struct {
		Query struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"query"`
	}
	if err := json.Unmarshal([]byte(raw), &savedResp); err != nil || savedResp.Query.ID == "" {
		t.Fatalf("unmarshal saved query: err=%v body=%s", err, raw)
	}

	status, raw = u10JSONRequest(t, http.MethodGet, base+"/saved", viewerJWT, nil)
	if status != http.StatusOK || !strings.Contains(raw, "Check DB Version") {
		t.Fatalf("GET /sql/saved status=%d body=%s", status, raw)
	}

	status, raw = u10JSONRequest(t, http.MethodDelete, base+"/saved/"+savedResp.Query.ID, ownerJWT, nil)
	if status != http.StatusOK {
		t.Fatalf("DELETE /sql/saved status=%d body=%s", status, raw)
	}

	status, raw = u10JSONRequest(t, http.MethodGet, base+"/history", viewerJWT, nil)
	if status != http.StatusOK || !strings.Contains(raw, "eco_upgradable") && !strings.Contains(raw, "current_database") {
		t.Fatalf("GET /sql/history status=%d body=%s", status, raw)
	}

	// 6. SSRF guard blocks loopback Postgres URI when AllowPrivateNetworkProbes=false
	cfgStrict := cfg
	cfgStrict.AllowPrivateNetworkProbes = false
	tsStrict := httptest.NewServer(server.New(cfgStrict, st, logger, server.Deps{}))
	defer tsStrict.Close()
	strictBase := fmt.Sprintf("%s/api/v1/projects/%s/databases/%s/sql", tsStrict.URL, proj.ID, liveDB.ID)
	status, raw = u10JSONRequest(t, http.MethodGet, strictBase+"/schema", ownerJWT, nil)
	if status != http.StatusBadRequest || !strings.Contains(raw, "ssrf_blocked") {
		t.Fatalf("expected 400 ssrf_blocked when AllowPrivateNetworkProbes=false, got status=%d body=%s", status, raw)
	}
}
