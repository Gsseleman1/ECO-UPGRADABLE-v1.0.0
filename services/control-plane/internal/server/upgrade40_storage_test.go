package server_test

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade40_LiveModeFallsBackToStubWithoutRealCredentials(t *testing.T) {
	cases := []struct {
		name, account, access, secret string
	}{
		{"missing", "", "", ""},
		{"demo account", "demo-cf-account-001", "AKIAREAL", "secret-real"},
		{"dev key", "acct_real_123", "r2_dev_key", "secret-real"},
		{"missing secret", "acct_real_123", "AKIAREAL", ""},
	}
	for _, tc := range cases {
		c := storage.NewConfiguredR2Client("live", "", tc.account, "token", tc.access, tc.secret)
		if c.Mode() != "stub" {
			t.Errorf("%s: Mode()=%s, want stub", tc.name, c.Mode())
		}
	}
	live := storage.NewConfiguredR2Client("live", "", "acct_real_123", "token", "AKIAREAL", "secret-real")
	if live.Mode() != "live" {
		t.Fatalf("real credentials should stay live, got %s", live.Mode())
	}
	if storage.NewR2Client("live", "", "", "", "", "").Mode() != "live" {
		t.Fatal("NewR2Client contract changed")
	}
}

func TestUpgrade40_PresignPutDoesNotCreatePhantomObject(t *testing.T) {
	cfg := config.Config{
		JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"},
		R2Mode: "live", CFAccountID: "demo-cf-account-001", R2AccessKeyID: "r2_dev_key",
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(cfg, store.NewMemoryStore(), logger, server.Deps{})
	owner := loginAs(t, h, "gidion@acmecloud.dev")

	rec, usage := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/usage", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body.String())
	}
	if usage["r2_mode"] != "stub" {
		t.Fatalf("placeholder live config reported r2_mode=%v", usage["r2_mode"])
	}

	rec, before := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list before: %d %s", rec.Code, rec.Body.String())
	}
	beforeN := len(before["objects"].([]any))

	rec, put := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects/presign", owner, map[string]any{
		"object_key": "ghost/never-uploaded.bin", "content_type": "application/octet-stream", "size_bytes": 46,
	})
	if rec.Code != http.StatusCreated || put["upload_url"] == "" {
		t.Fatalf("presign: %d %s", rec.Code, rec.Body.String())
	}
	if put["recorded"] != false {
		t.Fatalf("presign should not record object: %s", rec.Body.String())
	}
	if strings.Contains(put["upload_url"].(string), "r2_dev_key") && usage["r2_mode"] == "live" {
		t.Fatal("live mode signed with r2_dev_key")
	}

	rec, after := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list after: %d %s", rec.Code, rec.Body.String())
	}
	objects := after["objects"].([]any)
	if len(objects) != beforeN {
		t.Fatalf("presign created phantom object: before=%d after=%d", beforeN, len(objects))
	}
	for _, raw := range objects {
		o := raw.(map[string]any)
		if o["object_key"] == "ghost/never-uploaded.bin" {
			t.Fatal("phantom object listed before upload completed")
		}
	}

	rec, confirmed := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects/confirm", owner, map[string]any{
		"object_key": "ghost/never-uploaded.bin",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	if confirmed["recorded"] != true {
		t.Fatalf("confirm should record: %s", rec.Body.String())
	}
	rec, listed := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects", owner, nil)
	if rec.Code != http.StatusOK || len(listed["objects"].([]any)) != beforeN+1 {
		t.Fatalf("confirmed object missing: %d %s", rec.Code, rec.Body.String())
	}
}
