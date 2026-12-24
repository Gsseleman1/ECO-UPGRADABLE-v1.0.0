package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSigV4PresignWithQuerySignsExtraParams(t *testing.T) {
	s := NewSigV4Signer("https://acct123.r2.cloudflarestorage.com", "AKIAEXAMPLE", "secret")
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	noQuery := s.Presign("GET", "media", "", 5*time.Minute, now)
	withQuery := s.PresignWithQuery("GET", "media", "", url.Values{"list-type": {"2"}, "prefix": {"assets/"}}, 5*time.Minute, now)

	u1, _ := url.Parse(noQuery.URL)
	u2, _ := url.Parse(withQuery.URL)
	if u1.Query().Get("X-Amz-Signature") == u2.Query().Get("X-Amz-Signature") {
		t.Fatalf("expected extra query parameters to change SigV4 signature")
	}
	if u2.Query().Get("list-type") != "2" || u2.Query().Get("prefix") != "assets/" {
		t.Fatalf("expected query params in signed URL: %s", withQuery.URL)
	}
	if !strings.Contains(withQuery.URL, "&X-Amz-Signature="+u2.Query().Get("X-Amz-Signature")) ||
		!strings.HasSuffix(withQuery.URL, u2.Query().Get("X-Amz-Signature")) {
		t.Fatalf("X-Amz-Signature must be at end of URL: %s", withQuery.URL)
	}
}

func TestCloudflareR2ClientLiveRESTAndS3(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/client/v4/accounts/acct_1/r2/buckets") {
			if r.Header.Get("Authorization") != "Bearer tok_1" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodPost:
				_, _ = w.Write([]byte(`{"success":true,"result":{"name":"uploads","location":"weur","storage_class":"Standard","creation_date":"2026-12-24T10:00:00Z"}}`))
			case http.MethodGet:
				_, _ = w.Write([]byte(`{"success":true,"result":{"buckets":[{"name":"uploads","location":"weur","storage_class":"Standard","creation_date":"2026-12-24T10:00:00Z"}]}}`))
			case http.MethodDelete:
				_, _ = w.Write([]byte(`{"success":true,"result":{}}`))
			}
			return
		}
		if r.URL.Query().Get("X-Amz-Signature") == "" {
			http.Error(w, "missing sigv4", http.StatusForbidden)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>hello.txt</Key><Size>5</Size><ETag>"abc"</ETag><LastModified>2026-12-24T10:00:00Z</LastModified></Contents></ListBucketResult>`))
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/hello.txt"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodHead && strings.HasSuffix(r.URL.Path, "/hello.txt"):
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", "5")
			w.Header().Set("ETag", "\"abc\"")
			w.WriteHeader(http.StatusOK)
		default:
			_, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := NewCloudflareR2Client("acct_1", "tok_1", "AKIA_TEST", "SECRET_TEST", srv.URL)
	c.APIBase = srv.URL + "/client/v4"

	ctx := context.Background()
	b, err := c.CreateBucket(ctx, BucketSpec{Name: "uploads", LocationHint: "weur"})
	if err != nil || b.Name != "uploads" {
		t.Fatalf("CreateBucket: %+v %v", b, err)
	}
	list, err := c.ListBuckets(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "uploads" {
		t.Fatalf("ListBuckets: %+v %v", list, err)
	}
	objs, err := c.ListObjectsV2(ctx, "uploads", ListObjectsInput{Prefix: "h"})
	if err != nil || len(objs.Contents) != 1 || objs.Contents[0].Key != "hello.txt" {
		t.Fatalf("ListObjects: %+v %v", objs, err)
	}
	head, err := c.HeadObject(ctx, "uploads", "hello.txt")
	if err != nil || head.Key != "hello.txt" {
		t.Fatalf("HeadObject: %+v %v", head, err)
	}
	putURL, err := c.PresignPutObject(ctx, "uploads", "hello.txt", "text/plain", 10*time.Minute)
	if err != nil || !strings.Contains(putURL.URL, "X-Amz-Signature=") {
		t.Fatalf("PresignPut: %+v %v", putURL, err)
	}
	getURL, err := c.PresignGetObject(ctx, "uploads", "hello.txt", 10*time.Minute)
	if err != nil || !strings.Contains(getURL.URL, "X-Amz-Signature=") {
		t.Fatalf("PresignGet: %+v %v", getURL, err)
	}
	if err := c.DeleteObject(ctx, "uploads", "hello.txt"); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	if err := c.DeleteBucket(ctx, "uploads"); err != nil {
		t.Fatalf("DeleteBucket: %v", err)
	}
}
