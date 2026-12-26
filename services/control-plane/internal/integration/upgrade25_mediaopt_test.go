package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/mediaopt"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestUpgrade25_PostgresEdgeImageOptAndSignedR2EndToEnd(t *testing.T) {
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres integration test")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://eco:eco_dev_password@127.0.0.1:5432/eco_upgradable?sslmode=disable"
	}
	ctx := context.Background()
	pg, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer pg.Close()

	cfg := config.Config{
		JWTSecret:             "upgrade25-pg-secret",
		EncryptionKey:         "0123456789abcdef0123456789abcdef",
		RateLimitEnabled:      false,
		RateLimitEnabledSet:   true,
		AuthAllowDemoLogin:    true,
		AuthAllowDemoLoginSet: true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(server.New(cfg, pg, logger, server.Deps{}))
	defer srv.Close()

	suffix := time.Now().UnixNano()
	regBody, _ := json.Marshal(map[string]string{
		"email":    fmt.Sprintf("u25-%d@popdeploy.dev", suffix),
		"password": "Password123!",
		"name":     "U25 Tester",
	})
	regResp, err := http.Post(srv.URL+"/api/v1/auth/register", "application/json", bytes.NewReader(regBody))
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register failed: err=%v status=%d", err, regResp.StatusCode)
	}
	var regParsed struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regParsed)
	regResp.Body.Close()
	jwt := regParsed.Token

	doJSON := func(method, path string, body any) (int, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	code, orgRes := doJSON(http.MethodPost, "/api/v1/orgs", map[string]any{
		"name": fmt.Sprintf("U25 Org %d", suffix),
		"slug": fmt.Sprintf("u25-org-%d", suffix),
	})
	if code != http.StatusCreated {
		t.Fatalf("create org: %d %v", code, orgRes)
	}
	orgID, _ := orgRes["id"].(string)
	if orgID == "" {
		if o, ok := orgRes["org"].(map[string]any); ok {
			orgID, _ = o["id"].(string)
		}
	}
	code, projRes := doJSON(http.MethodPost, "/api/v1/orgs/"+orgID+"/projects", map[string]any{
		"name":   "U25 Media App",
		"slug":   fmt.Sprintf("u25-app-%d", suffix),
		"region": "us-east",
	})
	if code != http.StatusCreated {
		t.Fatalf("create project: %d %v", code, projRes)
	}
	projID, _ := projRes["id"].(string)
	if projID == "" {
		if p, ok := projRes["project"].(map[string]any); ok {
			projID, _ = p["id"].(string)
		}
	}

	// 1. Update image optimization settings in Postgres
	mediaBase := fmt.Sprintf("/api/v1/orgs/%s/projects/%s/media", orgID, projID)
	code, setRes := doJSON(http.MethodPut, mediaBase+"/image-settings", map[string]any{
		"enabled":           true,
		"allowed_widths":    []int{320, 640, 1024},
		"default_quality":   78,
		"auto_webp":         true,
		"auto_avif":         true,
		"max_file_size_mb":  20,
		"cache_ttl_seconds": 43200,
	})
	if code != http.StatusOK {
		t.Fatalf("update image-settings: %d %v", code, setRes)
	}

	// 2. Issue signed upload URL via Console RBAC endpoint
	code, upRes := doJSON(http.MethodPost, mediaBase+"/signed-urls", map[string]any{
		"bucket_name":     "avatars",
		"object_key":      "team/founder.png",
		"action":          "upload",
		"content_type":    "image/png",
		"max_bytes":       5 * 1024 * 1024,
		"expires_seconds": 600,
	})
	if code != http.StatusCreated {
		t.Fatalf("create signed upload url: %d %v", code, upRes)
	}
	signedUploadURL, _ := upRes["signed_url"].(string)

	// 3. Upload real PNG via signed URL
	pngBytes, err := mediaopt.GenerateSamplePNG(960, 640)
	if err != nil {
		t.Fatalf("GenerateSamplePNG: %v", err)
	}
	putReq, _ := http.NewRequest(http.MethodPut, signedUploadURL, bytes.NewReader(pngBytes))
	putReq.Header.Set("Content-Type", "image/png")
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("signed upload failed: err=%v status=%d", err, putResp.StatusCode)
	}
	putResp.Body.Close()

	// Upgrade 36: unsigned image delivery requires an explicitly public bucket.
	code, bktRes := doJSON(http.MethodPost, "/api/v1/projects/"+projID+"/storage/buckets", map[string]any{
		"name": "avatars", "public_access": true,
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create public bucket: %d %v", code, bktRes)
	}

	// 4. Request optimized image (MISS then HIT)
	imgURL := fmt.Sprintf("%s/api/v1/img/%s/avatars/team/founder.png?w=320&q=78&fmt=auto", srv.URL, projID)
	r1, err := http.Get(imgURL)
	if err != nil || r1.StatusCode != http.StatusOK {
		t.Fatalf("img MISS failed: err=%v status=%d", err, r1.StatusCode)
	}
	imgBytes, _ := io.ReadAll(r1.Body)
	r1.Body.Close()
	if r1.Header.Get("X-PopDeploy-Image-Cache") != "MISS" {
		t.Fatalf("expected MISS, got %q", r1.Header.Get("X-PopDeploy-Image-Cache"))
	}
	dec, _, err := image.DecodeConfig(bytes.NewReader(imgBytes))
	if err != nil || dec.Width != 320 {
		t.Fatalf("expected decoded width 320, err=%v got=%dx%d", err, dec.Width, dec.Height)
	}

	r2, err := http.Get(imgURL)
	if err != nil || r2.StatusCode != http.StatusOK {
		t.Fatalf("img HIT failed: err=%v status=%d", err, r2.StatusCode)
	}
	r2.Body.Close()
	if r2.Header.Get("X-PopDeploy-Image-Cache") != "HIT" {
		t.Fatalf("expected HIT, got %q", r2.Header.Get("X-PopDeploy-Image-Cache"))
	}

	// 5. Verify Postgres persisted summary, events, and tokens
	code, sumRes := doJSON(http.MethodGet, mediaBase+"/image-transforms/summary", nil)
	if code != http.StatusOK {
		t.Fatalf("summary failed: %d %v", code, sumRes)
	}
	sumObj, _ := sumRes["summary"].(map[string]any)
	if sumObj["total_transforms"].(float64) < 2 || sumObj["cache_hits"].(float64) < 1 {
		t.Fatalf("unexpected postgres summary: %v", sumObj)
	}

	code, tokRes := doJSON(http.MethodGet, mediaBase+"/signed-tokens", nil)
	if code != http.StatusOK {
		t.Fatalf("list tokens failed: %d %v", code, tokRes)
	}
	toks, _ := tokRes["tokens"].([]any)
	if len(toks) < 1 {
		t.Fatalf("expected persisted signed tokens in postgres")
	}
}
