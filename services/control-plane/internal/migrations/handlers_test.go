package migrations_test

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

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/migrations"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestParseDotEnvEdgeCasesAndRemapHints(t *testing.T) {
	raw := strings.Join([]string{
		"# Vercel env pull header",
		"",
		"export NEXT_PUBLIC_SUPABASE_URL=\"https://xyz.supabase.co\"",
		"SUPABASE_SERVICE_ROLE_KEY='eyJhbGciOiJIUzI1NiJ9.secret'",
		"DATABASE_URL=postgresql://postgres:pw@db.xyz.supabase.co:5432/postgres # inline comment",
		"VERCEL_URL=my-app.vercel.app",
		"MULTILINE_KEY=\"line1\\nline2\"",
		"DUPLICATE_KEY=first",
		"DUPLICATE_KEY=second",
		"123INVALID=bad",
		"NO_EQUALS_LINE",
		"UNTERMINATED=\"oops",
	}, "\n")

	res := migrations.ParseDotEnv(raw)
	if len(res.Items) != 6 {
		t.Fatalf("expected 6 parsed items, got %d (%+v)", len(res.Items), res.Items)
	}
	if len(res.Skipped) != 3 {
		t.Fatalf("expected 3 skipped lines, got %d (%+v)", len(res.Skipped), res.Skipped)
	}
	if len(res.Duplicates) != 1 || res.Duplicates[0] != "DUPLICATE_KEY" {
		t.Fatalf("expected DUPLICATE_KEY in duplicates, got %+v", res.Duplicates)
	}
	if len(res.RemapHints) != 4 {
		t.Fatalf("expected 4 remap hints (SUPABASE_URL, SERVICE_ROLE_KEY, DATABASE_URL, VERCEL_URL), got %d", len(res.RemapHints))
	}

	byKey := map[string]migrations.ParsedEnvItem{}
	for _, it := range res.Items {
		byKey[it.Key] = it
	}
	if byKey["DATABASE_URL"].Value != "postgresql://postgres:pw@db.xyz.supabase.co:5432/postgres" {
		t.Fatalf("inline comment not stripped: %q", byKey["DATABASE_URL"].Value)
	}
	if byKey["MULTILINE_KEY"].Value != "line1\nline2" {
		t.Fatalf("escape sequence not decoded: %q", byKey["MULTILINE_KEY"].Value)
	}
	if byKey["DUPLICATE_KEY"].Value != "second" {
		t.Fatalf("duplicate key should keep last value, got %q", byKey["DUPLICATE_KEY"].Value)
	}

	// Verify plaintext Value is NEVER serialized in JSON
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "eyJhbGciOiJIUzI1NiJ9.secret") || strings.Contains(string(b), "postgres:pw") {
		t.Fatalf("secret plaintext leaked into JSON response: %s", string(b))
	}
}

func TestComputeTableParityDiff(t *testing.T) {
	src := migrations.DBInspection{
		Tables: []migrations.TableStat{
			{Name: "orders", EstimatedRows: 120},
			{Name: "profiles", EstimatedRows: 50},
			{Name: "products", EstimatedRows: 30},
		},
	}
	tgt := migrations.DBInspection{
		Tables: []migrations.TableStat{
			{Name: "orders", EstimatedRows: 120},
			{Name: "profiles", EstimatedRows: 45},
			{Name: "audit_extra", EstimatedRows: 10},
		},
	}
	diff := migrations.ComputeTableParityDiff(src, tgt)
	if len(diff.MatchedTables) != 2 {
		t.Fatalf("expected 2 matched tables, got %d", len(diff.MatchedTables))
	}
	if len(diff.MissingInTarget) != 1 || diff.MissingInTarget[0] != "products" {
		t.Fatalf("expected missing products, got %+v", diff.MissingInTarget)
	}
	if len(diff.ExtraInTarget) != 1 || diff.ExtraInTarget[0] != "audit_extra" {
		t.Fatalf("expected extra audit_extra, got %+v", diff.ExtraInTarget)
	}
	if diff.ParityPercent != 66 {
		t.Fatalf("expected 66%% parity, got %d%%", diff.ParityPercent)
	}
}

func TestMigrationWizardHTTPFlow(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.JWTSecret = "test-migration-secret-0123456789"
	cfg.RateLimitEnabled = false
	cfg.AllowPrivateNetworkProbes = true
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ring, err := envvars.NewKeyRingFromEnv("", cfg.EncryptionKey)
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(cfg, st, logger, server.Deps{KeyRing: ring})

	signer := identity.NewTokenSigner(cfg.JWTSecret, time.Hour)
	ownerTok, err := signer.Sign("usr_owner_01", "gidion@acmecloud.dev", "Gidion Seleman")
	if err != nil {
		t.Fatal(err)
	}
	viewerTok, err := signer.Sign("usr_view_04", "auditor@acmecloud.dev", "Neema Hassan")
	if err != nil {
		t.Fatal(err)
	}

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	base := "/api/v1/orgs/org_acme_01/projects/prj_edge_01/migrations"

	// 1. GET state returns live snapshot & readiness
	rec := doReq(http.MethodGet, base+"/state", viewerTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET state expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var stateResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &stateResp)
	if stateResp["snapshot"] == nil || stateResp["readiness"] == nil {
		t.Fatalf("missing snapshot or readiness: %+v", stateResp)
	}

	// 2. RBAC: viewer cannot import env vars
	rec = doReq(http.MethodPost, base+"/env-import", viewerTok, map[string]any{
		"raw_env": "STRIPE_SECRET_KEY=sk_test_123",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer env-import, got %d", rec.Code)
	}

	// 3. Dry run preview
	rawEnv := "NEXT_PUBLIC_SUPABASE_URL=https://demo.supabase.co\nSUPABASE_SERVICE_ROLE_KEY=sb_secret_abc123\nAPP_NAME=PopShop\n"
	rec = doReq(http.MethodPost, base+"/env-import", ownerTok, map[string]any{
		"raw_env":     rawEnv,
		"environment": "production",
		"dry_run":     true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("dry_run env-import expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "sb_secret_abc123") {
		t.Fatalf("secret leaked in dry_run response")
	}

	// 4. Real import persists encrypted env vars & audit log
	rec = doReq(http.MethodPost, base+"/env-import", ownerTok, map[string]any{
		"raw_env":     rawEnv,
		"environment": "production",
		"dry_run":     false,
		"overwrite":   true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("live env-import expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	ev, err := st.FindEnvVar(context.Background(), "prj_edge_01", "production", "SUPABASE_SERVICE_ROLE_KEY")
	if err != nil {
		t.Fatalf("expected imported secret in store: %v", err)
	}
	plain, err := ring.DecryptWithVersion(ev.EncryptedValue, ev.KeyVersion)
	if err != nil || plain != "sb_secret_abc123" {
		t.Fatalf("decrypted secret mismatch: %q err=%v", plain, err)
	}

	// 5. Verify Postgres against existing seeded database (stub URI -> simulated mode)
	dbs, _ := st.ListDatabases(context.Background(), "prj_edge_01")
	if len(dbs) == 0 {
		t.Fatal("expected seeded database in memory store")
	}
	rec = doReq(http.MethodPost, base+"/verify-postgres", ownerTok, map[string]any{
		"target_database_id": dbs[0].ID,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("verify-postgres expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var pgResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &pgResp)
	if pgResp["commands"] == nil {
		t.Fatalf("expected pg_dump commands in verify-postgres response")
	}

	// 6. Verify Storage R2 bucket
	buckets, _ := st.ListBuckets(context.Background(), "prj_edge_01")
	if len(buckets) == 0 {
		t.Fatal("expected seeded bucket in memory store")
	}
	rec = doReq(http.MethodPost, base+"/verify-storage", ownerTok, map[string]any{
		"target_bucket_id":   buckets[0].ID,
		"source_bucket_name": "media",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("verify-storage expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Verify Cutover with a live local httptest probe target
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer probeSrv.Close()

	_, _ = st.CreateDeployment(context.Background(), domain.Deployment{
		ProjectID:   "prj_edge_01",
		Target:      "cloudflare-workers",
		Environment: "production",
		Branch:      "main",
		PreviewURL:  probeSrv.URL,
		Status:      "succeeded",
		CreatedBy:   "usr_owner_01",
		CreatedAt:   time.Now().UTC().Add(time.Second),
	})

	rec = doReq(http.MethodPost, base+"/verify-cutover", ownerTok, map[string]any{
		"run_probe": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("verify-cutover expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var cutResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cutResp)
	if ready, _ := cutResp["cutover_ready"].(bool); !ready {
		t.Fatalf("expected cutover_ready=true, got %+v", cutResp)
	}
	probe, _ := cutResp["probe"].(map[string]any)
	if healthy, _ := probe["healthy"].(bool); !healthy {
		t.Fatalf("expected healthy probe against httptest server, got %+v", probe)
	}

	// 8. Audit logs recorded for all migration actions
	logs, _ := st.ListAuditLogsByProject(context.Background(), "prj_edge_01", domain.AuditFilter{Limit: 50})
	actions := map[string]bool{}
	for _, l := range logs {
		actions[l.Action] = true
	}
	for _, want := range []string{
		"migration.env_imported",
		"migration.postgres_verified",
		"migration.storage_verified",
		"migration.cutover_verified",
	} {
		if !actions[want] {
			t.Fatalf("expected audit action %q to be recorded; got %+v", want, actions)
		}
	}
}
