package server_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// fakeCloudflareR2 emulates the subset of the Cloudflare R2 REST + S3 APIs the
// storage handlers use, including the failure modes seen in production:
//   - per-bucket /usage answering 404 even when the bucket exists
//   - S3 ?cors answering 404 NoSuchCORSConfiguration when no policy is set
type fakeCloudflareR2 struct {
	mu           sync.Mutex
	buckets      map[string]bool
	usageMissing bool // /usage returns 404 for existing buckets
	corsRules    map[string]string
	objects      map[string][]string // bucket -> XML contents
}

func newFakeCloudflareR2() *fakeCloudflareR2 {
	return &fakeCloudflareR2{buckets: map[string]bool{}, corsRules: map[string]string{}, objects: map[string][]string{}}
}

func (f *fakeCloudflareR2) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const prefix = "/client/v4/accounts/acct_1/r2/buckets"
	if strings.HasPrefix(r.URL.Path, prefix) {
		rest := strings.TrimPrefix(r.URL.Path, prefix)
		w.Header().Set("Content-Type", "application/json")
		if rest == "" || rest == "/" {
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"success":true,"result":{"name":"created"}}`))
				return
			}
			parts := []string{}
			for name := range f.buckets {
				parts = append(parts, `{"name":"`+name+`","location":"weur","storage_class":"Standard","creation_date":"2026-12-24T10:00:00Z"}`)
			}
			_, _ = w.Write([]byte(`{"success":true,"result":{"buckets":[` + strings.Join(parts, ",") + `]}}`))
			return
		}
		segs := strings.Split(strings.TrimPrefix(rest, "/"), "/")
		name := segs[0]
		if !f.buckets[name] {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10006,"message":"The specified bucket does not exist."}]}`))
			return
		}
		if len(segs) == 1 {
			if r.Method == http.MethodDelete {
				delete(f.buckets, name)
			}
			_, _ = w.Write([]byte(`{"success":true,"result":{"name":"` + name + `","location":"weur","storage_class":"Standard"}}`))
			return
		}
		switch segs[1] {
		case "usage":
			if f.usageMissing {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":7003,"message":"Could not route to endpoint"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"result":{"payloadSize":"0","metadataSize":"0","objectCount":"0"}}`))
		case "cors":
			w.WriteHeader(http.StatusNotFound)
		case "domains":
			_, _ = w.Write([]byte(`{"success":true,"result":{"enabled":false,"domains":[]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		return
	}
	// S3-compatible endpoint: /{bucket}[/{key}]
	segs := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	bucket := segs[0]
	if !f.buckets[bucket] {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<Error><Code>NoSuchBucket</Code></Error>`))
		return
	}
	if _, ok := r.URL.Query()["cors"]; ok {
		if rules, ok := f.corsRules[bucket]; ok {
			_, _ = w.Write([]byte(rules))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<Error><Code>NoSuchCORSConfiguration</Code></Error>`))
		return
	}
	if r.URL.Query().Get("list-type") == "2" {
		_, _ = w.Write([]byte(`<ListBucketResult><IsTruncated>false</IsTruncated>` + strings.Join(f.objects[bucket], "") + `</ListBucketResult>`))
		return
	}
	_, _ = io.ReadAll(r.Body)
	w.WriteHeader(http.StatusOK)
}

func newLiveStorageServer(t *testing.T, fake *fakeCloudflareR2, s3Keys bool) http.Handler {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	ak, sk := "", ""
	if s3Keys {
		ak, sk = "AKIA_TEST", "SECRET_TEST"
	}
	client := storage.NewCloudflareR2Client("acct_1", "tok_1", ak, sk, srv.URL)
	client.APIBase = srv.URL + "/client/v4"
	cfg := config.Config{JWTSecret: "test-secret-key", CORSAllowedOrigins: []string{"http://localhost:3000"}, R2Endpoint: srv.URL, R2Mode: "live"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return server.New(cfg, store.NewMemoryStore(), logger, server.Deps{R2: client})
}

func bucketIDByName(t *testing.T, h http.Handler, tok, name string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list buckets: %d %s", rec.Code, rec.Body.String())
	}
	for _, raw := range body["buckets"].([]any) {
		b := raw.(map[string]any)
		if b["name"] == name {
			return b["id"].(string)
		}
	}
	return ""
}

func assertInsightsOK(t *testing.T, h http.Handler, tok, idOrName string) (map[string]any, map[string]any) {
	t.Helper()
	base := "/api/v1/projects/prj_edge_01/storage/buckets/" + idOrName
	rec, usage := doJSON(t, h, http.MethodGet, base+"/usage", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage %s: %d %s", idOrName, rec.Code, rec.Body.String())
	}
	rec, cors := doJSON(t, h, http.MethodGet, base+"/cors", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("cors %s: %d %s", idOrName, rec.Code, rec.Body.String())
	}
	if _, ok := cors["rules"].([]any); !ok {
		t.Fatalf("cors rules must be an array, got %s", rec.Body.String())
	}
	return usage, cors
}

// Seeded Postgres buckets (storefront-assets) that do not exist in Cloudflare R2
// must still load usage/CORS instead of "R2 bucket not found".
func TestLiveR2SeededBucketMissingRemotelyLoadsInsights(t *testing.T) {
	fake := newFakeCloudflareR2()
	fake.buckets["popdeploy-assets"] = true
	h := newLiveStorageServer(t, fake, true)
	viewer := loginAs(t, h, "auditor@acmecloud.dev")

	usage, _ := assertInsightsOK(t, h, viewer, "bkt_assets_01")
	if usage["remote_missing"] != true {
		t.Fatalf("expected remote_missing=true for seeded bucket absent from R2: %v", usage)
	}
	u := usage["usage"].(map[string]any)
	if u["object_count"].(float64) != 2 {
		t.Fatalf("expected stored object count 2, got %v", u)
	}
	rec, objs := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/bkt_assets_01/objects", viewer, nil)
	if rec.Code != http.StatusOK || len(objs["objects"].([]any)) != 2 {
		t.Fatalf("seeded objects: %d %s", rec.Code, rec.Body.String())
	}
}

// A bucket created in the Cloudflare Dashboard is imported by ListBuckets and
// its usage/CORS load even when /usage 404s and the bucket has no CORS policy.
func TestLiveR2DashboardBucketSyncedAndInsightsLoad(t *testing.T) {
	for _, s3 := range []bool{true, false} {
		fake := newFakeCloudflareR2()
		fake.buckets["popdeploy-assets"] = true
		fake.usageMissing = true
		fake.objects["popdeploy-assets"] = []string{`<Contents><Key>logo.png</Key><Size>1234</Size><ETag>"e1"</ETag><LastModified>2026-12-24T10:00:00Z</LastModified></Contents>`}
		h := newLiveStorageServer(t, fake, s3)
		viewer := loginAs(t, h, "auditor@acmecloud.dev")

		id := bucketIDByName(t, h, viewer, "popdeploy-assets")
		if id == "" {
			t.Fatalf("s3=%v: dashboard bucket was not synced into the project", s3)
		}
		if again := bucketIDByName(t, h, viewer, "popdeploy-assets"); again != id {
			t.Fatalf("sync must be idempotent: %s vs %s", id, again)
		}
		usage, cors := assertInsightsOK(t, h, viewer, id)
		if usage["bucket_id"] != id || cors["bucket_id"] != id {
			t.Fatalf("bucket ids must match the listed id: %v %v", usage, cors)
		}
		if s3 {
			rec, objs := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/"+id+"/objects", viewer, nil)
			if rec.Code != http.StatusOK || len(objs["objects"].([]any)) != 1 {
				t.Fatalf("expected live object to be mirrored: %d %s", rec.Code, rec.Body.String())
			}
			if got := usage["usage"].(map[string]any)["object_count"].(float64); got != 1 {
				t.Fatalf("expected live object count 1, got %v", got)
			}
		}
		// Addressing by bucket name resolves to the same bucket.
		u2, _ := assertInsightsOK(t, h, viewer, "popdeploy-assets")
		if u2["bucket_id"] != id {
			t.Fatalf("name lookup resolved to %v, want %s", u2["bucket_id"], id)
		}
		// Unknown bucket still 404s.
		rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/projects/prj_edge_01/storage/buckets/does-not-exist/usage", viewer, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unknown bucket should 404, got %d", rec.Code)
		}
	}
}

// A bucket created through the PopDeploy console with no CORS policy yet.
func TestLiveR2ConsoleCreatedBucketWithoutCORS(t *testing.T) {
	fake := newFakeCloudflareR2()
	fake.usageMissing = true
	h := newLiveStorageServer(t, fake, true)
	admin := loginAs(t, h, "amara@acmecloud.dev")
	fake.mu.Lock()
	fake.buckets["new-uploads"] = true // Cloudflare accepted the create
	fake.mu.Unlock()

	rec, created := doJSON(t, h, http.MethodPost, "/api/v1/projects/prj_edge_01/storage/buckets", admin, map[string]any{"name": "new-uploads", "jurisdiction": "auto"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := created["id"].(string)
	_, cors := assertInsightsOK(t, h, admin, id)
	if len(cors["rules"].([]any)) != 0 || cors["source"] != "cloudflare" {
		t.Fatalf("expected empty live CORS rules: %v", cors)
	}
}

// Deleting a synced bucket removes it from Cloudflare so it is not re-imported.
func TestLiveR2DeleteSyncedBucketDoesNotReappear(t *testing.T) {
	fake := newFakeCloudflareR2()
	fake.buckets["popdeploy-assets"] = true
	h := newLiveStorageServer(t, fake, true)
	admin := loginAs(t, h, "amara@acmecloud.dev")
	id := bucketIDByName(t, h, admin, "popdeploy-assets")
	if id == "" {
		t.Fatal("bucket not synced")
	}
	rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/projects/prj_edge_01/storage/buckets/"+id, admin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if again := bucketIDByName(t, h, admin, "popdeploy-assets"); again != "" {
		t.Fatalf("deleted bucket was re-imported as %s", again)
	}
}
