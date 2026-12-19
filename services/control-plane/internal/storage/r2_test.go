package storage

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSigV4PresignFormatAndDeterminism(t *testing.T) {
	s := NewSigV4Signer("https://acct123.r2.cloudflarestorage.com", "AKIAEXAMPLE", "secret")
	now := time.Date(2026, 12, 18, 1, 2, 3, 0, time.UTC)
	a := s.Presign("PUT", "storefront-assets", "hero/banner 2026.webp", 15*time.Minute, now)
	b := s.Presign("PUT", "storefront-assets", "hero/banner 2026.webp", 15*time.Minute, now)
	if a.URL != b.URL {
		t.Fatalf("presign not deterministic")
	}
	u, err := url.Parse(a.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for _, k := range []string{"X-Amz-Algorithm", "X-Amz-Credential", "X-Amz-Date", "X-Amz-Expires", "X-Amz-SignedHeaders", "X-Amz-Signature"} {
		if q.Get(k) == "" {
			t.Errorf("missing %s in %s", k, a.URL)
		}
	}
	if q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || q.Get("X-Amz-SignedHeaders") != "host" || q.Get("X-Amz-Expires") != "900" {
		t.Errorf("unexpected sigv4 params: %v", q)
	}
	if q.Get("X-Amz-Credential") != "AKIAEXAMPLE/20261218/auto/s3/aws4_request" || q.Get("X-Amz-Date") != "20261218T010203Z" {
		t.Errorf("unexpected credential/date: %v", q)
	}
	if !regexp.MustCompile("^[0-9a-f]{64}$").MatchString(q.Get("X-Amz-Signature")) {
		t.Errorf("signature is not 64 hex chars: %s", q.Get("X-Amz-Signature"))
	}
	if u.EscapedPath() != "/storefront-assets/hero/banner%202026.webp" {
		t.Errorf("unexpected path %s", u.EscapedPath())
	}
	g := s.Presign("GET", "storefront-assets", "hero/banner 2026.webp", 15*time.Minute, now)
	if g.URL == a.URL || g.Method != "GET" {
		t.Errorf("GET presign should differ from PUT presign")
	}
	other := NewSigV4Signer("https://acct123.r2.cloudflarestorage.com", "AKIAEXAMPLE", "different").Presign("PUT", "storefront-assets", "hero/banner 2026.webp", 15*time.Minute, now)
	if other.URL == a.URL {
		t.Errorf("different secret should produce different signature")
	}
}

func TestStubR2ClientSurface(t *testing.T) {
	ctx := context.Background()
	c := NewStubR2Client("", "", "", "")
	if c.Mode() != "stub" {
		t.Fatalf("expected stub mode")
	}
	info, err := c.CreateBucket(ctx, BucketSpec{Name: "media", LocationHint: "weur", StorageClass: "InfrequentAccess", Jurisdiction: "eu"})
	if err != nil || info.Jurisdiction != "eu" || info.StorageClass != "InfrequentAccess" || info.Location != "WEUR" {
		t.Fatalf("create bucket: %+v %v", info, err)
	}
	rules := []CORSRule{{AllowedOrigins: []string{"https://app.example.com"}, AllowedMethods: []string{"GET", "PUT"}, MaxAgeSeconds: 3600}}
	if _, err := c.UpdateBucketCORS(ctx, "media", rules); err != nil {
		t.Fatal(err)
	}
	got, _ := c.GetBucketCORS(ctx, "media")
	if len(got) != 1 || got[0].MaxAgeSeconds != 3600 {
		t.Fatalf("cors roundtrip failed: %+v", got)
	}
	pub, err := c.UpdateBucketPublicAccess(ctx, "media", PublicAccessConfig{R2DevEnabled: true, CustomDomains: []string{"cdn.example.com"}})
	if err != nil || !strings.HasSuffix(pub.R2DevDomain, ".r2.dev") || len(pub.CustomDomains) != 1 {
		t.Fatalf("public access: %+v %v", pub, err)
	}

	c.SeedObject("media", "img/a.png", "image/png", etagFor("a"), 100, time.Now())
	c.SeedObject("media", "img/b.png", "image/png", etagFor("b"), 200, time.Now())
	c.SeedObject("media", "docs/readme.md", "text/markdown", etagFor("c"), 50, time.Now())
	c.SeedObject("media", "root.txt", "text/plain", etagFor("d"), 10, time.Now())

	page1, _ := c.ListObjectsV2(ctx, "media", ListObjectsInput{MaxKeys: 2})
	if len(page1.Contents) != 2 || !page1.IsTruncated || page1.NextContinuationToken == "" {
		t.Fatalf("pagination page1 unexpected: %+v", page1)
	}
	page2, _ := c.ListObjectsV2(ctx, "media", ListObjectsInput{MaxKeys: 2, ContinuationToken: page1.NextContinuationToken})
	if len(page2.Contents) != 2 || page2.IsTruncated {
		t.Fatalf("pagination page2 unexpected: %+v", page2)
	}
	delim, _ := c.ListObjectsV2(ctx, "media", ListObjectsInput{Delimiter: "/"})
	if len(delim.CommonPrefixes) != 2 || len(delim.Contents) != 1 {
		t.Fatalf("delimiter listing unexpected: %+v", delim)
	}
	pref, _ := c.ListObjectsV2(ctx, "media", ListObjectsInput{Prefix: "img/"})
	if len(pref.Contents) != 2 {
		t.Fatalf("prefix listing unexpected: %+v", pref)
	}

	head, err := c.HeadObject(ctx, "media", "img/a.png")
	if err != nil || head.ContentLength != 100 {
		t.Fatalf("head: %+v %v", head, err)
	}
	usage, _ := c.GetBucketUsage(ctx, "media")
	if usage.ObjectCount != 4 || usage.PayloadBytes != 360 || usage.MetadataBytes == 0 {
		t.Fatalf("usage unexpected: %+v", usage)
	}
	deleted, failed, _ := c.DeleteObjects(ctx, "media", []string{"img/a.png", "root.txt"})
	if len(deleted) != 2 || len(failed) != 0 {
		t.Fatalf("batch delete unexpected")
	}
	if _, err := c.HeadObject(ctx, "media", "img/a.png"); !errors.Is(err, ErrR2ObjectNotFound) {
		t.Fatalf("expected object not found, got %v", err)
	}

	up, err := c.CreateMultipartUpload(ctx, "media", "big.bin", "application/octet-stream")
	if err != nil || up.UploadID == "" {
		t.Fatalf("multipart create: %v", err)
	}
	if _, err := c.CompleteMultipartUpload(ctx, "media", "big.bin", up.UploadID, []CompletedPart{{1, "x"}, {2, "y"}}); err != nil {
		t.Fatalf("multipart complete: %v", err)
	}
	up2, _ := c.CreateMultipartUpload(ctx, "media", "aborted.bin", "")
	if err := c.AbortMultipartUpload(ctx, "media", "aborted.bin", up2.UploadID); err != nil {
		t.Fatal(err)
	}
	put, _ := c.PresignPutObject(ctx, "media", "new.png", "image/png", time.Minute)
	if !strings.Contains(put.URL, "X-Amz-Signature=") || put.Headers["Content-Type"] != "image/png" {
		t.Fatalf("presign put: %+v", put)
	}
}

func TestLiveClientFailsGracefullyWithoutCredentials(t *testing.T) {
	ctx := context.Background()
	c := NewR2Client("live", "", "", "", "", "")
	if c.Mode() != "live" {
		t.Fatalf("expected live client")
	}
	if _, err := c.ListBuckets(ctx); !errors.Is(err, ErrR2CredentialsMissing) {
		t.Fatalf("expected ErrR2CredentialsMissing, got %v", err)
	}
	if _, err := c.PresignGetObject(ctx, "b", "k", time.Minute); !errors.Is(err, ErrR2CredentialsMissing) {
		t.Fatalf("expected ErrR2CredentialsMissing, got %v", err)
	}
	if NewR2Client("stub", "", "", "", "", "").Mode() != "stub" {
		t.Fatalf("default should be stub")
	}
}
