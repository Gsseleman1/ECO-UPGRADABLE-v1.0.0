package integration

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestBatch5EnvVarsAndAuditPersistInPostgres verifies migration 009, encrypted-at-rest env vars,
// masking/reveal, and audit log persistence across a control-plane restart.
func TestBatch5EnvVarsAndAuditPersistInPostgres(t *testing.T) {
	requireIntegration(t)
	st, dsn := setupPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}, EncryptionKey: "batch5-integration-encryption-key"}
	newSrv := func(s store.Store) *httptest.Server {
		return httptest.NewServer(server.New(cfg, s, logger, server.Deps{}))
	}
	srv := newSrv(st)
	d := httpDoer{t, srv}
	_, login := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	owner, _ := login["token"].(string)
	_, vlogin := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "auditor@acmecloud.dev"})
	viewer, _ := vlogin["token"].(string)

	code, created := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars", owner,
		map[string]any{"key": "STRIPE_SECRET_KEY", "value": "sk_live_pg_plaintext_123", "environment": "production", "is_secret": true, "description": "payments"})
	if code != http.StatusCreated {
		t.Fatalf("create env var: %d %v", code, created)
	}
	id, _ := created["id"].(string)
	code, _ = d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars", owner,
		map[string]any{"key": "PUBLIC_SITE_NAME", "value": "Acme Edge", "environment": "preview", "is_secret": false})
	if code != http.StatusCreated {
		t.Fatalf("create non-secret: %d", code)
	}
	code, _ = d.do(http.MethodPatch, "/api/v1/projects/prj_pay_02", owner, map[string]any{"name": "KiliPay Ledger Core"})
	if code != http.StatusOK {
		t.Fatalf("update project: %d", code)
	}

	// Encrypted at rest: raw column must not contain plaintext and must carry the key version tag.
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	var enc, kv string
	if err := conn.QueryRow(context.Background(), "SELECT encrypted_value, key_version FROM project_env_vars WHERE id=$1", id).Scan(&enc, &kv); err != nil {
		t.Fatalf("read project_env_vars: %v", err)
	}
	if strings.Contains(enc, "sk_live_pg_plaintext_123") || !strings.HasPrefix(enc, "v1.env-v1.") || kv != "env-v1" {
		t.Fatalf("value not encrypted at rest: enc=%q key_version=%q", enc, kv)
	}
	var cols int
	_ = conn.QueryRow(context.Background(), "SELECT count(*) FROM information_schema.columns WHERE table_name='audit_logs' AND column_name IN ('project_id','actor_user_id','actor_email','summary','request_id')").Scan(&cols)
	if cols != 5 {
		t.Fatalf("expected 5 new audit_logs columns, got %d", cols)
	}
	conn.Close(context.Background())

	// Restart: close server + store, reopen Postgres store, new server.
	srv.Close()
	st.Close()
	st2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	srv2 := newSrv(st2)
	defer srv2.Close()
	d = httpDoer{t, srv2}

	code, list := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/env-vars?environment=all", viewer, nil)
	if code != http.StatusOK {
		t.Fatalf("list after restart: %d", code)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "sk_live_pg_plaintext_123") {
		t.Fatal("secret plaintext leaked after restart")
	}
	if !strings.Contains(string(raw), "Acme Edge") || len(list["env_vars"].([]any)) != 2 {
		t.Fatalf("env vars not persisted: %s", raw)
	}
	code, rev := d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/"+id+"/reveal", owner, nil)
	if code != http.StatusOK || rev["value"] != "sk_live_pg_plaintext_123" {
		t.Fatalf("reveal after restart: %d %v", code, rev)
	}
	code, _ = d.do(http.MethodPost, "/api/v1/projects/prj_edge_01/env-vars/"+id+"/reveal", viewer, nil)
	if code != http.StatusForbidden {
		t.Fatalf("viewer reveal should be 403, got %d", code)
	}

	code, audit := d.do(http.MethodGet, "/api/v1/projects/prj_edge_01/audit-logs?action=env_var.*", viewer, nil)
	if code != http.StatusOK {
		t.Fatalf("project audit: %d", code)
	}
	acts := map[string]bool{}
	for _, l := range audit["audit_logs"].([]any) {
		m := l.(map[string]any)
		acts[m["action"].(string)] = true
		if m["actor_email"] != "gidion@acmecloud.dev" && m["action"] != "env_var.reveal_denied" {
			t.Fatalf("audit actor_email: %v", m)
		}
		if rid, _ := m["request_id"].(string); rid == "" {
			t.Fatalf("audit request_id missing: %v", m)
		}
	}
	if !acts["env_var.created"] || !acts["env_var.revealed"] {
		t.Fatalf("expected env var audit actions persisted, got %v", acts)
	}

	code, orgAudit := d.do(http.MethodGet, "/api/v1/orgs/org_acme_01/audit-logs?action=project.updated", viewer, nil)
	if code != http.StatusOK || len(orgAudit["audit_logs"].([]any)) == 0 {
		t.Fatalf("org audit project.updated missing: %d %v", code, orgAudit)
	}
	first := orgAudit["audit_logs"].([]any)[0].(map[string]any)
	if first["project_id"] != "prj_pay_02" {
		t.Fatalf("project.updated should be attributed to prj_pay_02: %v", first)
	}
}
