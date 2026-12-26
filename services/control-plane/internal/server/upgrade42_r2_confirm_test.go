package server_test

import (
	"context"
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

// u42LiveR2 is a live-mode client whose HeadObject result is scripted.
type u42LiveR2 struct {
	storage.R2Client
	head func(key string) (storage.ObjectHead, error)
}

func (f *u42LiveR2) Mode() string { return "live" }
func (f *u42LiveR2) HeadObject(_ context.Context, _ string, key string) (storage.ObjectHead, error) {
	return f.head(key)
}
func (f *u42LiveR2) ListBuckets(context.Context) ([]storage.BucketInfo, error) {
	return []storage.BucketInfo{}, nil
}

func TestUpgrade42_ConfirmObjectUploadVerifiesHeadInLiveMode(t *testing.T) {
	cfg := config.Config{JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := &u42LiveR2{R2Client: storage.NewStubR2Client("", "", "", "")}
	h := server.New(cfg, store.NewMemoryStore(), logger, server.Deps{R2: fake})
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	const base = "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects"

	listed := func() []any {
		rec, body := doJSON(t, h, http.MethodGet, base, owner, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
		}
		return body["objects"].([]any)
	}
	has := func(key string) bool {
		for _, raw := range listed() {
			if raw.(map[string]any)["object_key"] == key {
				return true
			}
		}
		return false
	}

	// 404 from R2 -> 409 upload_not_complete, no row.
	fake.head = func(string) (storage.ObjectHead, error) { return storage.ObjectHead{}, storage.ErrR2ObjectNotFound }
	rec, body := doJSON(t, h, http.MethodPost, base+"/confirm", owner, map[string]any{"object_key": "u41/never-uploaded.txt", "size_bytes": 12})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "upload_not_complete") {
		t.Fatalf("missing object confirm: %d %s %v", rec.Code, rec.Body.String(), body)
	}
	if has("u41/never-uploaded.txt") {
		t.Fatal("confirm recorded a row for an object that does not exist in R2")
	}

	// 403 from R2 -> 502, no row, never 201.
	fake.head = func(string) (storage.ObjectHead, error) { return storage.ObjectHead{}, storage.ErrR2AccessDenied }
	rec, _ = doJSON(t, h, http.MethodPost, base+"/confirm", owner, map[string]any{"object_key": "u41/live-test.txt", "size_bytes": 12})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("403 HEAD confirm: want 502, got %d %s", rec.Code, rec.Body.String())
	}
	if has("u41/live-test.txt") {
		t.Fatal("confirm recorded a row after R2 rejected HEAD with 403")
	}

	// 200 from R2 -> 201 with the real ETag and Content-Length.
	fake.head = func(key string) (storage.ObjectHead, error) {
		return storage.ObjectHead{Key: key, ContentLength: 27, ContentType: "text/plain", ETag: "\"9f2c-real-r2-etag\""}, nil
	}
	rec, body = doJSON(t, h, http.MethodPost, base+"/confirm", owner, map[string]any{"object_key": "u41/uploaded.txt", "size_bytes": 12})
	if rec.Code != http.StatusCreated {
		t.Fatalf("uploaded confirm: %d %s", rec.Code, rec.Body.String())
	}
	obj := body["object"].(map[string]any)
	if obj["etag"] != "\"9f2c-real-r2-etag\"" || obj["size_bytes"].(float64) != 27 {
		t.Fatalf("confirm must store real R2 ETag and size, got %v", obj)
	}
	if body["r2_mode"] != "live" {
		t.Fatalf("r2_mode=%v", body["r2_mode"])
	}
}
