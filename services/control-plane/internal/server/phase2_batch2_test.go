package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestPhase2Batch2PlacementAndBackupVerify(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.APIRateLimit = 0
	cfg.DBProvisionMode = "stub"
	h := New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), Deps{})

	do := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	// Login as owner
	w := do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	if w.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", w.Code, w.Body.String())
	}
	var loginRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &loginRes)
	tok := loginRes.Token

	// 1. Placement recommendation endpoint
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/placement/recommend", tok, map[string]string{
		"workload_type":    "postgres",
		"preferred_region": "us-east",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("placement recommend failed: %d %s", w.Code, w.Body.String())
	}
	var dec domain.PlacementDecision
	_ = json.Unmarshal(w.Body.Bytes(), &dec)
	if dec.SelectedRegion != "us-east" || dec.FailoverRegion == "" || dec.Score < 80 || len(dec.Candidates) < 4 {
		t.Fatalf("unexpected placement decision: %+v", dec)
	}

	// 2. Create database -> automatically receives placement score, failover_region, reason, stub provision_mode
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/databases", tok, map[string]any{
		"name": "placed-pg-01",
		"tier": "small",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create db failed: %d %s", w.Code, w.Body.String())
	}
	var db domain.DatabaseInstance
	_ = json.Unmarshal(w.Body.Bytes(), &db)
	if db.ProvisionMode != "stub" || db.FailoverRegion == "" || db.PlacementScore <= 0 || db.PlacementReason == "" {
		t.Fatalf("expected placement metadata on created db: %+v", db)
	}

	// 3. Create WAL-style backup
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+db.ID+"/backups", tok, map[string]string{
		"label":       "wal-snap-1",
		"backup_type": "manual",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create backup failed: %d %s", w.Code, w.Body.String())
	}
	var bkpOut struct {
		Backup domain.DatabaseBackup `json:"backup"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &bkpOut)
	bkp := bkpOut.Backup
	if bkp.WALStartLSN == "" || bkp.WALEndLSN == "" || bkp.ArchiveURI == "" || len(bkp.ChecksumSHA256) != 64 || bkp.StorageMode != "stub" {
		t.Fatalf("expected WAL backup metadata: %+v", bkp)
	}

	// 4. Verify backup integrity
	w = do(http.MethodPost, "/api/v1/projects/prj_edge_01/databases/"+db.ID+"/backups/"+bkp.ID+"/verify", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("verify backup failed: %d %s", w.Code, w.Body.String())
	}
	var verOut struct {
		Verified      bool                  `json:"verified"`
		ChecksumMatch bool                  `json:"checksum_match"`
		Backup        domain.DatabaseBackup `json:"backup"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &verOut)
	if !verOut.Verified || !verOut.ChecksumMatch || verOut.Backup.VerifiedAt == nil {
		t.Fatalf("expected verified backup response: %+v", verOut)
	}

	// 5. Confirm db.backup_verified audit log was written
	w = do(http.MethodGet, "/api/v1/projects/prj_edge_01/audit-logs?action=db.backup_verified", tok, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "db.backup_verified") {
		t.Fatalf("expected db.backup_verified audit event, got %d %s", w.Code, w.Body.String())
	}
}
