package integration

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
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPhase2Batch2LocalPostgresAndPlacementPersistAcrossRestart verifies migration 014:
//  1. ECO_DB_PROVISION_MODE=local_postgres provisions a real isolated tenant schema in Postgres 17
//     and returns a working connection_uri with search_path=eco_tenant_<short_id>.
//  2. Taking a WAL-style backup writes a real .tar.gz archive to ECO_BACKUP_DIR with real
//     pg_current_wal_lsn() start/end LSNs and real SHA-256 checksum, and /verify confirms checksum_match=true.
//  3. Regional placement fields (failover_region, placement_score, placement_reason) and verified backup
//     metadata persist across a full control-plane server restart.
func TestPhase2Batch2LocalPostgresAndPlacementPersistAcrossRestart(t *testing.T) {
	requireIntegration(t)
	st1, dsn := setupPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	backupDir := t.TempDir()
	cfg := config.Load()
	cfg.APIRateLimit = 0
	cfg.DBProvisionMode = "local_postgres"
	cfg.TenantDatabaseURL = dsn
	cfg.BackupDir = backupDir

	srv1 := httptest.NewServer(server.New(cfg, st1, logger, server.Deps{}))

	doJSON := func(baseURL, method, path, tok string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, baseURL+path, r)
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw
	}

	// Login as owner
	code, raw := doJSON(srv1.URL, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	if code != http.StatusOK {
		t.Fatalf("login failed (%d): %s", code, string(raw))
	}
	var loginOut struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &loginOut)
	tok := loginOut.Token

	// 1. Provision a real local_postgres tenant DB
	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/databases", tok, map[string]any{
		"name": "it-local-pg",
		"tier": "small",
	})
	if code != http.StatusCreated {
		t.Fatalf("create local_postgres db failed (%d): %s", code, string(raw))
	}
	var db domain.DatabaseInstance
	_ = json.Unmarshal(raw, &db)
	if db.ProvisionMode != "local_postgres" || !strings.HasPrefix(db.TenantSchema, "eco_tenant_") {
		t.Fatalf("expected local_postgres + eco_tenant_* schema, got %+v", db)
	}
	if !strings.Contains(db.ConnectionURI, "search_path="+db.TenantSchema) {
		t.Fatalf("expected search_path in connection_uri, got %s", db.ConnectionURI)
	}
	if db.FailoverRegion == "" || db.PlacementScore <= 0 || db.PlacementReason == "" {
		t.Fatalf("expected regional placement metadata, got %+v", db)
	}

	// Clean up tenant schema when test ends
	t.Cleanup(func() {
		if pool, err := pgxpool.New(context.Background(), dsn); err == nil {
			_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+db.TenantSchema+" CASCADE")
			pool.Close()
		}
	})

	// Connect directly using the returned tenant connection_uri and verify _eco_tenant_meta exists
	tPool, err := pgxpool.New(context.Background(), db.ConnectionURI)
	if err != nil {
		t.Fatalf("connect using tenant connection_uri: %v", err)
	}
	var metaDBName string
	if err := tPool.QueryRow(context.Background(), "SELECT value FROM _eco_tenant_meta WHERE key='database_name'").Scan(&metaDBName); err != nil {
		tPool.Close()
		t.Fatalf("query tenant schema _eco_tenant_meta failed: %v", err)
	}
	tPool.Close()
	if metaDBName != "it-local-pg" {
		t.Fatalf("expected database_name=it-local-pg in tenant schema, got %q", metaDBName)
	}

	// 2. Take a WAL-style local_fs backup and verify it
	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+db.ID+"/backups", tok, map[string]string{
		"label":       "it-wal-snap",
		"backup_type": "manual",
	})
	if code != http.StatusCreated {
		t.Fatalf("create backup failed (%d): %s", code, string(raw))
	}
	var bkpRes struct {
		Backup domain.DatabaseBackup `json:"backup"`
	}
	_ = json.Unmarshal(raw, &bkpRes)
	bkp := bkpRes.Backup
	if bkp.StorageMode != "local_fs" || !strings.HasPrefix(bkp.ArchiveURI, "file://") || len(bkp.ChecksumSHA256) != 64 || bkp.WALStartLSN == "" || bkp.WALEndLSN == "" {
		t.Fatalf("unexpected local_fs backup metadata: %+v", bkp)
	}
	localFile := strings.TrimPrefix(bkp.ArchiveURI, "file://")
	if stFile, err := os.Stat(localFile); err != nil || stFile.Size() == 0 {
		t.Fatalf("expected non-empty archive at %s: %v", localFile, err)
	}

	code, raw = doJSON(srv1.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+db.ID+"/backups/"+bkp.ID+"/verify", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("verify backup failed (%d): %s", code, string(raw))
	}
	var verRes struct {
		Verified      bool                  `json:"verified"`
		ChecksumMatch bool                  `json:"checksum_match"`
		Backup        domain.DatabaseBackup `json:"backup"`
	}
	_ = json.Unmarshal(raw, &verRes)
	if !verRes.Verified || !verRes.ChecksumMatch || verRes.Backup.VerifiedAt == nil {
		t.Fatalf("expected verified local_fs backup, got %+v", verRes)
	}

	// 3. Restart control-plane server and verify persistence
	srv1.Close()
	st1.Close()

	st2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reopen postgres store: %v", err)
	}
	defer st2.Close()
	srv2 := httptest.NewServer(server.New(cfg, st2, logger, server.Deps{}))
	defer srv2.Close()

	code, raw = doJSON(srv2.URL, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+db.ID, tok, nil)
	if code != http.StatusOK {
		t.Fatalf("get db after restart failed (%d): %s", code, string(raw))
	}
	var dbAfter domain.DatabaseInstance
	_ = json.Unmarshal(raw, &dbAfter)
	if dbAfter.ProvisionMode != "local_postgres" || dbAfter.TenantSchema != db.TenantSchema || dbAfter.FailoverRegion != db.FailoverRegion || dbAfter.PlacementScore != db.PlacementScore {
		t.Fatalf("db placement/provisioning did not persist across restart: %+v", dbAfter)
	}

	code, raw = doJSON(srv2.URL, http.MethodGet, "/api/v1/projects/prj_edge_01/databases/"+db.ID+"/backups", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("list backups after restart failed (%d): %s", code, string(raw))
	}
	var listAfter struct {
		Backups []domain.DatabaseBackup `json:"backups"`
	}
	_ = json.Unmarshal(raw, &listAfter)
	if len(listAfter.Backups) != 1 || listAfter.Backups[0].VerifiedAt == nil || listAfter.Backups[0].ChecksumSHA256 != bkp.ChecksumSHA256 || listAfter.Backups[0].StorageMode != "local_fs" {
		t.Fatalf("backup metadata did not persist across restart: %+v", listAfter.Backups)
	}

	// Placement advisor still works after restart
	code, raw = doJSON(srv2.URL, http.MethodPost, "/api/v1/projects/prj_edge_01/placement/recommend", tok, map[string]string{
		"workload_type": "postgres",
	})
	if code != http.StatusOK {
		t.Fatalf("placement recommend after restart failed (%d): %s", code, string(raw))
	}
	var decAfter domain.PlacementDecision
	_ = json.Unmarshal(raw, &decAfter)
	if decAfter.SelectedRegion == "" || decAfter.FailoverRegion == "" {
		t.Fatalf("unexpected placement decision after restart: %+v", decAfter)
	}
}
