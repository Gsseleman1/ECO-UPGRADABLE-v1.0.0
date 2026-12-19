package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestBatch6ExtendedStubSurface(t *testing.T) {
	c := NewStubR2Client("", "acct", "ak", "sk")
	ctx := context.Background()
	if _, err := c.CreateBucket(ctx, BucketSpec{Name: "media"}); err != nil {
		t.Fatal(err)
	}
	rules, err := c.PutBucketLifecycle(ctx, "media", []LifecycleRule{{ID: "expire-tmp", Enabled: true, Prefix: "tmp/", ExpireDays: 7}, {Enabled: true, AbortMultipartDays: 3}})
	if err != nil || len(rules) != 2 || rules[1].ID == "" {
		t.Fatalf("put lifecycle: %+v %v", rules, err)
	}
	got, _ := c.GetBucketLifecycle(ctx, "media")
	if len(got) != 2 || got[0].ExpireDays != 7 {
		t.Fatalf("get lifecycle: %+v", got)
	}
	if _, err := c.PutBucketLifecycle(ctx, "media", []LifecycleRule{{ID: "noop"}}); err == nil {
		t.Fatal("rule without action should fail")
	}

	d, err := c.AttachCustomDomain(ctx, "media", CustomDomain{Domain: "CDN.Example.com", ZoneID: "zone1"})
	if err != nil || d.Domain != "cdn.example.com" || d.Status != "active" {
		t.Fatalf("attach domain: %+v %v", d, err)
	}
	list, _ := c.ListCustomDomains(ctx, "media")
	if len(list) != 1 {
		t.Fatalf("list domains: %+v", list)
	}
	if err := c.RemoveCustomDomain(ctx, "media", "cdn.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveCustomDomain(ctx, "media", "cdn.example.com"); err == nil {
		t.Fatal("removing missing domain should fail")
	}

	head, err := c.PutObject(ctx, "media", PutObjectInput{Key: "img/a.png", Body: []byte("hello"), ContentType: "image/png", Metadata: map[string]string{"Owner": "eco"}})
	if err != nil || head.ContentLength != 5 || head.ContentType != "image/png" || head.ETag == "" || head.Metadata["owner"] != "eco" {
		t.Fatalf("put object: %+v %v", head, err)
	}
	obj, err := c.GetObject(ctx, "media", "img/a.png")
	if err != nil || string(obj.Body) != "hello" || obj.Head.ETag != head.ETag {
		t.Fatalf("get object: %+v %v", obj, err)
	}
	if _, err := c.GetObject(ctx, "media", "missing"); !errors.Is(err, ErrR2ObjectNotFound) {
		t.Fatalf("missing object: %v", err)
	}
	up, err := c.CreateMultipartUpload(ctx, "media", "big.bin", "application/octet-stream")
	if err != nil {
		t.Fatal(err)
	}
	p1, err := c.UploadPart(ctx, UploadPartInput{Bucket: "media", Key: "big.bin", UploadID: up.UploadID, PartNumber: 1, Body: []byte("part-one")})
	if err != nil || p1.ETag == "" || p1.Size != 8 {
		t.Fatalf("upload part: %+v %v", p1, err)
	}
	if _, err := c.UploadPart(ctx, UploadPartInput{Bucket: "media", Key: "big.bin", UploadID: "nope", PartNumber: 1}); err == nil {
		t.Fatal("unknown upload id should fail")
	}
	m, err := c.GetBucketMetrics(ctx, "media")
	if err != nil || m.Storage.StandardObjects != 1 || m.Operations.ClassA["PutObject"] != 1 || m.IncompleteMultipartUploads != 1 {
		t.Fatalf("metrics: %+v %v", m, err)
	}
}

func TestBatch6LiveClientBuildsRequestsAndFailsWithoutCreds(t *testing.T) {
	live := NewR2Client("live", "", "", "", "", "")
	if live.Mode() != "live" {
		t.Fatal("expected live")
	}
	ext, ok := live.(R2ExtendedClient)
	if !ok {
		t.Fatal("live client must implement R2ExtendedClient")
	}
	ctx := context.Background()
	if _, err := ext.GetBucketLifecycle(ctx, "b"); !errors.Is(err, ErrR2CredentialsMissing) {
		t.Fatalf("lifecycle creds error: %v", err)
	}
	if _, err := ext.PutObject(ctx, "b", PutObjectInput{Key: "k"}); !errors.Is(err, ErrR2CredentialsMissing) {
		t.Fatalf("put creds error: %v", err)
	}
	if _, err := ext.AttachCustomDomain(ctx, "b", CustomDomain{Domain: "x.example.com"}); !errors.Is(err, ErrR2CredentialsMissing) {
		t.Fatalf("domain creds error: %v", err)
	}
	body, _ := BuildLifecycleBody([]LifecycleRule{{ID: "r1", Enabled: true, Prefix: "tmp/", ExpireDays: 7, AbortMultipartDays: 2}})
	for _, want := range []string{"<LifecycleConfiguration", "<Days>7</Days>", "<DaysAfterInitiation>2</DaysAfterInitiation>", "<Status>Enabled</Status>"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("lifecycle xml missing %s: %s", want, body)
		}
	}
}
