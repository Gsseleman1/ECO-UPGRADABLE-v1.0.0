package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type u43LiveR2 struct {
	storage.R2Client
	mu      sync.Mutex
	objects map[string]storage.ObjectHead
	heads   map[string]int
	fail    bool
}

func (f *u43LiveR2) Mode() string { return "live" }
func (f *u43LiveR2) ListBuckets(context.Context) ([]storage.BucketInfo, error) {
	return []storage.BucketInfo{}, nil
}
func (f *u43LiveR2) HeadObject(_ context.Context, _ string, key string) (storage.ObjectHead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heads[key]++
	if f.fail {
		return storage.ObjectHead{}, storage.ErrR2AccessDenied
	}
	o, ok := f.objects[key]
	if !ok {
		return storage.ObjectHead{}, storage.ErrR2ObjectNotFound
	}
	return o, nil
}
func (f *u43LiveR2) ListObjectsV2(context.Context, string, storage.ListObjectsInput) (storage.ListObjectsOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := storage.ListObjectsOutput{Contents: []storage.ObjectSummary{}}
	for key, o := range f.objects {
		out.Contents = append(out.Contents, storage.ObjectSummary{Key: key, Size: o.ContentLength, ETag: o.ETag, LastModified: o.LastModified})
	}
	out.KeyCount = len(out.Contents)
	return out, nil
}

func (f *u43LiveR2) put(key, ct, etag string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = storage.ObjectHead{Key: key, ContentLength: 25, ContentType: ct, ETag: etag, LastModified: time.Now().UTC()}
}

func TestUpgrade43_ConfirmAndListPreserveContentType(t *testing.T) {
	t.Run("memory", func(t *testing.T) { runU43ContentType(t, store.NewMemoryStore()) })
	t.Run("postgres", func(t *testing.T) { runU43ContentType(t, setupRealAuthPostgres(t)) })
}

func runU43ContentType(t *testing.T, st store.Store) {
	ctx := context.Background()
	cfg := config.Config{JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"}}
	fake := &u43LiveR2{
		R2Client: storage.NewStubR2Client("", "", "", ""),
		objects:  map[string]storage.ObjectHead{},
		heads:    map[string]int{},
	}
	h := server.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{R2: fake})
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	const base = "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects"
	const bucketID = "bkt_assets_01"

	list := func() map[string]map[string]any {
		t.Helper()
		rec, body := doJSON(t, h, http.MethodGet, base, owner, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
		}
		out := map[string]map[string]any{}
		for _, raw := range body["objects"].([]any) {
			o := raw.(map[string]any)
			out[o["object_key"].(string)] = o
		}
		return out
	}
	expect := func(key, want string) {
		t.Helper()
		o, ok := list()[key]
		if !ok {
			t.Fatalf("%s missing from object list", key)
		}
		if o["content_type"] != want {
			t.Fatalf("%s content_type = %v, want %s", key, o["content_type"], want)
		}
	}
	confirm := func(body map[string]any, want string) {
		t.Helper()
		rec, res := doJSON(t, h, http.MethodPost, base+"/confirm", owner, body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("confirm %v: %d %s", body, rec.Code, rec.Body.String())
		}
		if got := res["object"].(map[string]any)["content_type"]; got != want {
			t.Fatalf("confirm content_type = %v, want %s", got, want)
		}
	}

	// Live R2 HEAD is authoritative, even when the confirm body omits or differs.
	for i, ct := range []string{"text/plain", "image/png", "application/json"} {
		key := "u43/head-" + string(rune('a'+i))
		fake.put(key, ct, "etag-a")
		body := map[string]any{"object_key": key}
		if i == 1 {
			body["content_type"] = "application/octet-stream"
		}
		confirm(body, ct)
		expect(key, ct)
		expect(key, ct)
	}

	// If HEAD omits Content-Type, use the confirm request, then the presigned upload.
	fake.put("u43/request.json", "", "etag-r")
	confirm(map[string]any{"object_key": "u43/request.json", "content_type": "application/json"}, "application/json")
	expect("u43/request.json", "application/json")

	rec, _ := doJSON(t, h, http.MethodPost, base+"/presign", owner, map[string]any{"object_key": "u43/pending.png", "content_type": "image/png", "size_bytes": 25})
	if rec.Code != http.StatusCreated {
		t.Fatalf("presign: %d %s", rec.Code, rec.Body.String())
	}
	fake.put("u43/pending.png", "", "etag-p")
	confirm(map[string]any{"object_key": "u43/pending.png"}, "image/png")
	expect("u43/pending.png", "image/png")

	fake.put("u43/unknown", "", "etag-u")
	confirm(map[string]any{"object_key": "u43/unknown"}, "application/octet-stream")
	expect("u43/unknown", "application/octet-stream")

	// Objects uploaded outside PopDeploy get their type from HeadObject.
	fake.put("u43/external.png", "image/png", "etag-e")
	expect("u43/external.png", "image/png")

	// Rows overwritten by the pre-Upgrade 43 sync are repaired on the next listing.
	fake.put("u43/legacy.txt", "text/plain", "etag-l")
	legacy, err := st.UpsertObject(ctx, domain.R2Object{
		BucketID: bucketID, ObjectKey: "u43/legacy.txt", ContentType: "application/octet-stream",
		SizeBytes: 25, ETag: "etag-l", UploadedBy: "usr_dev_03", UploadedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	expect("u43/legacy.txt", "text/plain")
	if got := list()["u43/legacy.txt"]["id"]; got != legacy.ID {
		t.Fatalf("legacy object id changed: %v -> %v", legacy.ID, got)
	}

	// Unchanged known objects and verified binary objects do not need another HEAD.
	fake.put("u43/binary.bin", "application/octet-stream", "etag-b")
	expect("u43/binary.bin", "application/octet-stream")
	fake.mu.Lock()
	beforeText, beforeBinary := fake.heads["u43/head-a"], fake.heads["u43/binary.bin"]
	fake.mu.Unlock()
	list()
	fake.mu.Lock()
	afterText, afterBinary := fake.heads["u43/head-a"], fake.heads["u43/binary.bin"]
	fake.mu.Unlock()
	if beforeText != afterText || beforeBinary != afterBinary {
		t.Fatalf("unchanged objects repeated HEAD: text %d->%d binary %d->%d", beforeText, afterText, beforeBinary, afterBinary)
	}

	// Replacing an object directly in R2 refreshes its content type.
	fake.put("u43/head-a", "image/png", "etag-changed")
	expect("u43/head-a", "image/png")

	// A transient HEAD failure must not erase a known type; the next sync retries.
	fake.put("u43/head-a", "application/json", "etag-third")
	fake.mu.Lock()
	fake.fail = true
	fake.mu.Unlock()
	expect("u43/head-a", "image/png")
	expect("u43/head-b", "image/png")
	fake.mu.Lock()
	fake.fail = false
	fake.mu.Unlock()
	expect("u43/head-a", "application/json")

	// A sync that started before a concurrent confirmation cannot overwrite it.
	syncer, ok := st.(interface {
		SyncLiveObject(context.Context, domain.R2Object, *domain.R2Object, bool) error
	})
	if !ok {
		t.Fatal("store does not implement SyncLiveObject")
	}
	objects, err := st.ListObjects(ctx, bucketID)
	if err != nil {
		t.Fatal(err)
	}
	var previous domain.R2Object
	for _, o := range objects {
		if o.ObjectKey == "u43/head-a" {
			previous = o
		}
	}
	fake.put("u43/head-a", "text/plain", "etag-final")
	confirm(map[string]any{"object_key": "u43/head-a"}, "text/plain")
	stale := previous
	stale.ContentType = "application/json"
	if err := syncer.SyncLiveObject(ctx, stale, &previous, true); err != nil {
		t.Fatal(err)
	}
	expect("u43/head-a", "text/plain")
}

func TestUpgrade43_StubConfirmContentType(t *testing.T) {
	cfg := config.Config{JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"}}
	h := server.New(cfg, store.NewMemoryStore(), slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{})
	owner := loginAs(t, h, "gidion@acmecloud.dev")
	const base = "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects"
	for key, ct := range map[string]string{"u43/stub.json": "application/json", "u43/stub.bin": ""} {
		rec, _ := doJSON(t, h, http.MethodPost, base+"/confirm", owner, map[string]any{"object_key": key, "content_type": ct, "size_bytes": 3})
		if rec.Code != http.StatusCreated {
			t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
		}
	}
	_, body := doJSON(t, h, http.MethodGet, base, owner, nil)
	want := map[string]string{"u43/stub.json": "application/json", "u43/stub.bin": "application/octet-stream"}
	for _, raw := range body["objects"].([]any) {
		o := raw.(map[string]any)
		if ct, ok := want[o["object_key"].(string)]; ok {
			if o["content_type"] != ct {
				t.Fatalf("%v: got %v want %s", o["object_key"], o["content_type"], ct)
			}
			delete(want, o["object_key"].(string))
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing objects: %v", want)
	}
}
