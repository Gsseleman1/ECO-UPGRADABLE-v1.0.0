package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	u42AK = "AKIAIOSFODNN7EXAMPLE"
	u42SK = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
)

// AWS SigV4 documentation example: presigned GET, virtual-hosted-style.
func TestUpgrade42_SigV4PresignMatchesAWSTestVector(t *testing.T) {
	s := NewSigV4Signer("https://examplebucket.s3.amazonaws.com", u42AK, u42SK)
	s.Region = "us-east-1"
	p := s.Presign("GET", "", "test.txt", 24*time.Hour, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	want := "https://examplebucket.s3.amazonaws.com/test.txt?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request&X-Amz-Date=20130524T000000Z&X-Amz-Expires=86400&X-Amz-SignedHeaders=host&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if p.URL != want {
		t.Fatalf("AWS SigV4 vector mismatch:\n got %s\nwant %s", p.URL, want)
	}
}

func TestUpgrade42_SigV4R2PresignPutGetAndEncoding(t *testing.T) {
	s := NewSigV4Signer("https://acct.r2.cloudflarestorage.com", u42AK, u42SK)
	now := time.Date(2026, 12, 26, 22, 0, 0, 0, time.UTC)
	put := s.Presign("PUT", "e2e-bucket", "u41/live test.txt", 15*time.Minute, now)
	// Expected signature computed independently with a Python hmac/hashlib reference implementation.
	if !strings.HasSuffix(put.URL, "X-Amz-Signature=52f18f7720caecb7601a61b170970b667ba0243496e8943662ae27bd12179a7e") {
		t.Fatalf("R2 presigned PUT signature mismatch: %s", put.URL)
	}
	u, _ := url.Parse(put.URL)
	if u.EscapedPath() != "/e2e-bucket/u41/live%20test.txt" {
		t.Fatalf("nested key with space must be encoded as %%20 and slashes preserved: %s", u.EscapedPath())
	}
	if strings.Contains(u.RawQuery, "+") || !strings.Contains(u.RawQuery, "X-Amz-Credential="+u42AK+"%2F20261226%2Fauto%2Fs3%2Faws4_request") {
		t.Fatalf("credential scope must be encoded with %%2F and region auto: %s", u.RawQuery)
	}
	q := u.Query()
	if q.Get("X-Amz-SignedHeaders") != "host" || q.Get("X-Amz-Expires") != "900" || q.Get("X-Amz-Date") != "20261226T220000Z" {
		t.Fatalf("unexpected presign params: %s", u.RawQuery)
	}
	if put.SignedHeaders != "host" {
		t.Fatalf("signed headers: %s", put.SignedHeaders)
	}
	get := s.Presign("GET", "e2e-bucket", "u41/live test.txt", 15*time.Minute, now)
	if get.URL == put.URL || url.QueryEscape(get.URL) == "" {
		t.Fatal("GET and PUT presigns must differ because the method is signed")
	}
	// HEAD uses the same canonicalisation (server-side confirm verification).
	head := s.Presign("HEAD", "e2e-bucket", "u41/never-uploaded.txt", 5*time.Minute, now)
	hu, _ := url.Parse(head.URL)
	if hu.EscapedPath() != "/e2e-bucket/u41/never-uploaded.txt" || hu.Query().Get("X-Amz-Signature") == "" {
		t.Fatalf("bad HEAD presign: %s", head.URL)
	}
	pq := s.PresignWithQuery("GET", "e2e-bucket", "", url.Values{"prefix": {"a b"}, "list-type": {"2"}}, time.Minute, now)
	raw := pq.URL[strings.Index(pq.URL, "?")+1:]
	order := []string{"X-Amz-Algorithm=", "X-Amz-Credential=", "X-Amz-Date=", "X-Amz-Expires=", "X-Amz-SignedHeaders=", "list-type=2", "prefix=a%20b", "X-Amz-Signature="}
	last := -1
	for _, o := range order {
		i := strings.Index(raw, o)
		if i <= last {
			t.Fatalf("canonical query not sorted at %s: %s", o, raw)
		}
		last = i
	}
}

func TestUpgrade42_HeadObjectStatusMapping(t *testing.T) {
	for status, want := range map[int]error{
		200: nil, 404: ErrR2ObjectNotFound, 403: ErrR2AccessDenied, 401: ErrR2AccessDenied,
	} {
		err := headStatusError(status)
		if want == nil && err != nil || want != nil && !errors.Is(err, want) {
			t.Errorf("status %d: err=%v want %v", status, err, want)
		}
	}
	if err := headStatusError(500); err == nil || errors.Is(err, ErrR2ObjectNotFound) {
		t.Errorf("500 must be an upstream error, got %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("X-Amz-Signature") == "" || r.Method != http.MethodHead {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/denied.txt"):
			w.WriteHeader(http.StatusForbidden)
		case strings.HasSuffix(r.URL.Path, "/missing.txt"):
			w.WriteHeader(http.StatusNotFound)
		default:
			w.Header().Set("ETag", "abc123")
			w.Header().Set("Content-Length", "12")
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	c := NewCloudflareR2Client("acct", "tok", "AKIA_TEST", "SECRET_TEST", srv.URL)
	ctx := context.Background()
	if _, err := c.HeadObject(ctx, "e2e-bucket", "u41/denied.txt"); !errors.Is(err, ErrR2AccessDenied) {
		t.Fatalf("403 HEAD must return ErrR2AccessDenied, got %v", err)
	}
	if _, err := c.HeadObject(ctx, "e2e-bucket", "u41/missing.txt"); !errors.Is(err, ErrR2ObjectNotFound) {
		t.Fatalf("404 HEAD must return ErrR2ObjectNotFound, got %v", err)
	}
	head, err := c.HeadObject(ctx, "e2e-bucket", "u41/ok.txt")
	if err != nil || head.ContentLength != 12 || head.ETag != "abc123" {
		t.Fatalf("200 HEAD: %+v %v", head, err)
	}
}

// fakeLiveR2 behaves as live mode with scripted HeadObject results.
type fakeLiveR2 struct {
	*StubR2Client
	buckets []BucketInfo
}

func (f *fakeLiveR2) Mode() string { return "live" }
func (f *fakeLiveR2) ListBuckets(context.Context) ([]BucketInfo, error) { return f.buckets, nil }
func (f *fakeLiveR2) GetBucket(_ context.Context, name string) (BucketInfo, error) {
	for _, b := range f.buckets {
		if b.Name == name {
			return b, nil
		}
	}
	return BucketInfo{}, ErrR2BucketNotFound
}

func TestUpgrade42_BucketSyncIsProjectScoped(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()
	owner, err := st.CreateBucket(ctx, domain.R2Bucket{ProjectID: "prj_edge_01", Name: "e2e-bucket", Jurisdiction: "auto", PlacementReason: "created via console"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateBucket(ctx, domain.R2Bucket{ProjectID: "prj_edge_01", Name: "popdeploy-assets", Jurisdiction: "auto"}); err != nil {
		t.Fatal(err)
	}
	fake := &fakeLiveR2{StubR2Client: NewStubR2Client("", "", "", ""), buckets: []BucketInfo{
		{Name: "e2e-bucket"}, {Name: "popdeploy-assets"}, {Name: "dashboard-unclaimed"}, {Name: "prj_new_42-uploads"},
	}}
	h := &Handler{Store: st, Client: fake}

	got := h.syncLiveBuckets(ctx, "prj_new_42", nil)
	names := map[string]bool{}
	for _, b := range got {
		names[b.Name] = true
	}
	if names["e2e-bucket"] || names["popdeploy-assets"] || names["dashboard-unclaimed"] {
		t.Fatalf("cross-project leak: new project imported %v", names)
	}
	if !names["prj_new_42-uploads"] {
		t.Fatalf("project-namespaced bucket should be imported, got %v", names)
	}
	if _, err := h.resolveBucket(ctx, "prj_new_42", "e2e-bucket"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("resolving another project's bucket by name must 404, got %v", err)
	}

	owned, _ := st.ListBuckets(ctx, "prj_edge_01")
	owned = h.visibleProjectBuckets(ctx, owned)
	owned = h.syncLiveBuckets(ctx, "prj_edge_01", owned)
	on := map[string]bool{}
	for _, b := range owned {
		on[b.Name] = true
	}
	if !on["e2e-bucket"] || !on["popdeploy-assets"] {
		t.Fatalf("owner project should keep e2e-bucket and popdeploy-assets (and may adopt unclaimed dashboard buckets), got %+v", owned)
	}
	if b, err := h.resolveBucket(ctx, "prj_edge_01", owner.ID); err != nil || b.Name != "e2e-bucket" {
		t.Fatalf("owner lookup failed: %+v %v", b, err)
	}

	leaked, err := st.CreateBucket(ctx, domain.R2Bucket{ProjectID: "prj_leak_43", Name: "e2e-bucket", Jurisdiction: "auto", PlacementReason: syncedPlacementReason})
	if err != nil {
		t.Fatal(err)
	}
	lb, _ := st.ListBuckets(ctx, "prj_leak_43")
	if vis := h.visibleProjectBuckets(ctx, lb); len(vis) != 0 {
		t.Fatalf("leaked sync import should be hidden, got %+v", vis)
	}
	if _, err := h.resolveBucket(ctx, "prj_leak_43", leaked.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("leaked bucket id must not resolve, got %v", err)
	}
	if _, err := h.resolveBucket(ctx, "prj_edge_01", "e2e-bucket"); err != nil {
		t.Fatalf("owner must still resolve e2e-bucket: %v", err)
	}
}
