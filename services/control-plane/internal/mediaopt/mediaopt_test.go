package mediaopt_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/mediaopt"
	"github.com/eco-upgradable/control-plane/internal/sites"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestTransformImageResizingAndFormats(t *testing.T) {
	pngBytes, err := mediaopt.GenerateSamplePNG(1200, 800)
	if err != nil {
		t.Fatalf("GenerateSamplePNG: %v", err)
	}

	// 1. Scale-down to width 320, JPEG quality 75
	res, err := mediaopt.TransformImage(pngBytes, mediaopt.TransformOptions{
		Width:   320,
		Quality: 75,
		Format:  "auto",
		Fit:     "scale-down",
	})
	if err != nil {
		t.Fatalf("TransformImage: %v", err)
	}
	if res.Width != 320 || res.Height != 213 {
		t.Fatalf("expected 320x213, got %dx%d", res.Width, res.Height)
	}
	if res.ContentType != "image/jpeg" || res.OutputFormat != "jpeg" {
		t.Fatalf("expected jpeg output, got %s (%s)", res.ContentType, res.OutputFormat)
	}
	if res.TransformedBytes >= res.OriginalBytes {
		t.Fatalf("expected bandwidth savings: orig=%d transformed=%d", res.OriginalBytes, res.TransformedBytes)
	}
	decCfg, _, err := image.DecodeConfig(bytes.NewReader(res.Bytes))
	if err != nil || decCfg.Width != 320 || decCfg.Height != 213 {
		t.Fatalf("decoded output mismatch: err=%v dims=%dx%d", err, decCfg.Width, decCfg.Height)
	}

	// 2. Cover fit exact square 200x200 PNG
	cov, err := mediaopt.TransformImage(pngBytes, mediaopt.TransformOptions{
		Width:   200,
		Height:  200,
		Quality: 85,
		Format:  "png",
		Fit:     "cover",
	})
	if err != nil {
		t.Fatalf("TransformImage cover: %v", err)
	}
	if cov.Width != 200 || cov.Height != 200 || cov.ContentType != "image/png" {
		t.Fatalf("expected 200x200 png, got %dx%d %s", cov.Width, cov.Height, cov.ContentType)
	}
}

func TestSignedTokensAndEdgeImageCacheLifecycle(t *testing.T) {
	st := store.NewMemoryStore()
	ctx := context.Background()

	orgID := "org_acme_01"
	projID := "prj_edge_01"

	signedSvc := &mediaopt.SignedService{Store: st, Secret: "test-hmac-secret-u25"}
	blobs := mediaopt.NewBlobStore(nil)
	cache := mediaopt.NewTransformCache(64)
	signer := identity.NewTokenSigner("test-hmac-secret-u25", time.Hour)
	h := &mediaopt.Handler{
		Store:  st,
		Signed: signedSvc,
		Blobs:  blobs,
		Cache:  cache,
		Tokens: signer,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/storage/{projectId}/signed-upload/{token}", h.SignedUpload)
	mux.HandleFunc("GET /api/v1/storage/{projectId}/signed-download/{token}", h.SignedDownload)
	mux.HandleFunc("GET /api/v1/img/{projectId}/{bucket}/{key...}", h.ServeOptimizedImage)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 1. Issue signed upload token with small max_bytes to test enforcement
	smallTok, err := signedSvc.Issue(ctx, mediaopt.IssueSignedURLInput{
		OrgID:          orgID,
		ProjectID:      projID,
		BucketName:     "media-assets",
		ObjectKey:      "hero/banner.png",
		Action:         "upload",
		ContentType:    "image/png",
		MaxBytes:       128,
		ExpiresSeconds: 300,
		CreatedBy:      "test@popdeploy.dev",
	})
	if err != nil {
		t.Fatalf("Issue smallTok: %v", err)
	}
	pngBytes, _ := mediaopt.GenerateSamplePNG(800, 600)

	// Exceeding max_bytes must return 413
	reqTooBig, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/v1/storage/"+projID+"/signed-upload/"+smallTok.RawTok, bytes.NewReader(pngBytes))
	reqTooBig.Header.Set("Content-Type", "image/png")
	respTooBig, err := http.DefaultClient.Do(reqTooBig)
	if err != nil {
		t.Fatalf("Do tooBig: %v", err)
	}
	respTooBig.Body.Close()
	if respTooBig.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized upload, got %d", respTooBig.StatusCode)
	}

	// Tampered token must return 401
	reqTampered, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/v1/storage/"+projID+"/signed-upload/"+smallTok.RawTok+"deadbeef", bytes.NewReader(pngBytes))
	reqTampered.Header.Set("Content-Type", "image/png")
	respTampered, _ := http.DefaultClient.Do(reqTampered)
	respTampered.Body.Close()
	if respTampered.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered token, got %d", respTampered.StatusCode)
	}

	// 2. Valid signed upload token
	upTok, err := signedSvc.Issue(ctx, mediaopt.IssueSignedURLInput{
		OrgID:          orgID,
		ProjectID:      projID,
		BucketName:     "media-assets",
		ObjectKey:      "hero/banner.png",
		Action:         "upload",
		ContentType:    "image/png",
		MaxBytes:       5 << 20,
		ExpiresSeconds: 300,
		CreatedBy:      "test@popdeploy.dev",
	})
	if err != nil {
		t.Fatalf("Issue upTok: %v", err)
	}
	reqUp, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/v1/storage/"+projID+"/signed-upload/"+upTok.RawTok, bytes.NewReader(pngBytes))
	reqUp.Header.Set("Content-Type", "image/png")
	respUp, err := http.DefaultClient.Do(reqUp)
	if err != nil || respUp.StatusCode != http.StatusOK {
		t.Fatalf("valid upload failed: err=%v status=%d", err, respUp.StatusCode)
	}
	var upJSON map[string]any
	_ = json.NewDecoder(respUp.Body).Decode(&upJSON)
	respUp.Body.Close()

	// Single-use upload token replay must return 409
	reqReplay, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/v1/storage/"+projID+"/signed-upload/"+upTok.RawTok, bytes.NewReader(pngBytes))
	reqReplay.Header.Set("Content-Type", "image/png")
	respReplay, _ := http.DefaultClient.Do(reqReplay)
	respReplay.Body.Close()
	if respReplay.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on upload token replay, got %d", respReplay.StatusCode)
	}

	// 3. Valid signed download token
	dlTok, err := signedSvc.Issue(ctx, mediaopt.IssueSignedURLInput{
		OrgID:          orgID,
		ProjectID:      projID,
		BucketName:     "media-assets",
		ObjectKey:      "hero/banner.png",
		Action:         "download",
		ExpiresSeconds: 300,
		CreatedBy:      "test@popdeploy.dev",
	})
	if err != nil {
		t.Fatalf("Issue dlTok: %v", err)
	}
	respDL, err := http.Get(srv.URL + "/api/v1/storage/" + projID + "/signed-download/" + dlTok.RawTok)
	if err != nil || respDL.StatusCode != http.StatusOK {
		t.Fatalf("signed download failed: err=%v status=%d", err, respDL.StatusCode)
	}
	gotDL, _ := io.ReadAll(respDL.Body)
	respDL.Body.Close()
	if !bytes.Equal(gotDL, pngBytes) {
		t.Fatalf("downloaded bytes mismatch: got %d want %d", len(gotDL), len(pngBytes))
	}

	// Upgrade 36: unsigned image delivery requires an explicitly public bucket.
	if _, err := st.CreateBucket(ctx, domain.R2Bucket{ProjectID: projID, Name: "media-assets", PublicAccess: true}); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	// 4. On-the-fly image optimization: first request MISS, second request HIT
	imgURL := srv.URL + "/api/v1/img/" + projID + "/media-assets/hero/banner.png?w=320&q=75&fmt=auto"
	r1, err := http.Get(imgURL)
	if err != nil || r1.StatusCode != http.StatusOK {
		t.Fatalf("img MISS request failed: err=%v status=%d", err, r1.StatusCode)
	}
	b1, _ := io.ReadAll(r1.Body)
	r1.Body.Close()
	if r1.Header.Get("X-PopDeploy-Image-Cache") != "MISS" {
		t.Fatalf("expected MISS on first request, got %q", r1.Header.Get("X-PopDeploy-Image-Cache"))
	}
	if len(b1) >= len(pngBytes) {
		t.Fatalf("expected optimized bytes < original: got %d vs %d", len(b1), len(pngBytes))
	}

	r2, err := http.Get(imgURL)
	if err != nil || r2.StatusCode != http.StatusOK {
		t.Fatalf("img HIT request failed: err=%v status=%d", err, r2.StatusCode)
	}
	r2.Body.Close()
	if r2.Header.Get("X-PopDeploy-Image-Cache") != "HIT" {
		t.Fatalf("expected HIT on second request, got %q", r2.Header.Get("X-PopDeploy-Image-Cache"))
	}

	// Summary persisted
	sum, err := st.GetImageTransformSummary(ctx, projID)
	if err != nil || sum.TotalTransforms != 2 || sum.CacheHits != 1 || sum.CacheMisses != 1 {
		t.Fatalf("unexpected summary: err=%v sum=%+v", err, sum)
	}

	// 5. Edge Router Worker includes /_popdeploy/img/ reverse proxy
	worker := string(sites.GenerateEdgeRouterWorkerWithOptions(domain.SiteAssetManifest{
		ID:        "man_test",
		ProjectID: projID,
	}, nil, nil, sites.EdgeRouterOptions{
		FlagsAPIBaseURL: "https://api.popdeploy.dev",
	}))
	if !strings.Contains(worker, "/_popdeploy/img/") || !strings.Contains(worker, "/api/v1/img/") {
		t.Fatal("expected generated edge router worker to proxy /_popdeploy/img/ to /api/v1/img/")
	}
}

func TestSignedURLCrossProjectTamperAndExpiryRejected(t *testing.T) {
	st := store.NewMemoryStore()
	svc := &mediaopt.SignedService{Store: st, Secret: "test-secret-upgrade29"}
	ctx := context.Background()

	issued, err := svc.Issue(ctx, mediaopt.IssueSignedURLInput{
		OrgID: "org_acme_01", ProjectID: "prj_edge_01",
		BucketName: "private-media", ObjectKey: "users/u1/avatar.png",
		Action: "download", ExpiresSeconds: 60, CreatedBy: "usr_owner_01",
	})
	if err != nil {
		t.Fatalf("issue signed url: %v", err)
	}
	// Valid project succeeds
	if _, err := svc.Verify(ctx, "prj_edge_01", "download", issued.RawTok); err != nil {
		t.Fatalf("expected valid verification: %v", err)
	}
	// Cross-project replay MUST fail
	if _, err := svc.Verify(ctx, "prj_other_99", "download", issued.RawTok); err == nil {
		t.Fatal("expected cross-project token replay to be rejected")
	}
	// Wrong HTTP action (upload vs download) MUST fail
	if _, err := svc.Verify(ctx, "prj_edge_01", "upload", issued.RawTok); err == nil {
		t.Fatal("expected wrong action to be rejected")
	}
	// Tampered signature MUST fail
	tampered := issued.RawTok[:len(issued.RawTok)-4] + "0000"
	if _, err := svc.Verify(ctx, "prj_edge_01", "download", tampered); err == nil {
		t.Fatal("expected tampered signature to be rejected")
	}
}
