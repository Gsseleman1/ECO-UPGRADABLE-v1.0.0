package server_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/cloudflare"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func buildTestTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}

func TestPhase2Batch1_CloudflareStatusVerifyAndRBAC(t *testing.T) {
	cfg := config.Load()
	cfg.R2Mode = "stub"
	cfg.DeployMode = "stub"
	st := store.NewMemoryStore()
	h := server.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{})

	// Login as owner (admin+) and viewer
	ownerTok := loginForTest(t, h, "gidion@acmecloud.dev")
	viewerTok := loginForTest(t, h, "auditor@acmecloud.dev")

	// Viewer can GET status
	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/cloudflare/status", nil)
	req.Header.Set("Authorization", "Bearer "+viewerTok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer status expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var statusResp cloudflare.StatusReport
	_ = json.Unmarshal(rec.Body.Bytes(), &statusResp)
	if statusResp.Status != "stub_ready" || statusResp.R2Mode != "stub" || statusResp.DeployMode != "stub" {
		t.Fatalf("unexpected status: %+v", statusResp)
	}

	// Viewer is forbidden from POST verify (admin+)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/system/cloudflare/verify", nil)
	req.Header.Set("Authorization", "Bearer "+viewerTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer verify expected 403, got %d: %s", rec.Code, rec.Body.String())
	}

	// Owner can POST verify
	req = httptest.NewRequest(http.MethodPost, "/api/v1/system/cloudflare/verify", nil)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner verify expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var verifyResp cloudflare.VerifyResult
	_ = json.Unmarshal(rec.Body.Bytes(), &verifyResp)
	if !verifyResp.Verified || verifyResp.TokenStatus != "stub_skipped" {
		t.Fatalf("unexpected verify result: %+v", verifyResp)
	}
}

func TestPhase2Batch1_BundleUploadMultipartAndGetBundle(t *testing.T) {
	cfg := config.Load()
	cfg.BundleDir = t.TempDir()
	st := store.NewMemoryStore()
	h := server.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{})

	ownerTok := loginForTest(t, h, "gidion@acmecloud.dev")
	tgz := buildTestTarGz(t, map[string]string{
		"hello-eco-worker/eco.json":     `{"name":"hello-eco-worker","target":"workers","region":"global-edge","entry":"src/index.ts","env_required":["API_GREETING","MISSING_KEY_XYZ"]}`,
		"hello-eco-worker/src/index.ts": "export default { fetch() { return new Response('ok'); } }",
	})

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("bundle", "hello-eco-worker.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(tgz)
	_ = mw.WriteField("environment", "production")
	_ = mw.WriteField("git_branch", "main")
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/prj_edge_01/deployments/bundle", &body)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("bundle upload expected 201/202, got %d: %s", rec.Code, rec.Body.String())
	}

	var uploadResp struct {
		ID           string         `json:"id"`
		Target       string         `json:"target"`
		BundleID     string         `json:"bundle_id"`
		BundleSHA256 string         `json:"bundle_sha256"`
		Warnings     []string       `json:"warnings"`
		ManifestJSON map[string]any `json:"manifest_json"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &uploadResp); err != nil {
		t.Fatal(err)
	}
	if uploadResp.Target != "cloudflare-workers" || uploadResp.BundleID == "" || len(uploadResp.BundleSHA256) != 64 {
		t.Fatalf("unexpected upload response: %+v", uploadResp)
	}
	if len(uploadResp.Warnings) == 0 || !strings.Contains(strings.Join(uploadResp.Warnings, ","), "MISSING_KEY_XYZ") {
		t.Fatalf("expected non-blocking missing env var warning, got %v", uploadResp.Warnings)
	}

	// Fetch bundle metadata via GET .../deployments/{deploymentId}/bundle
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects/prj_edge_01/deployments/"+uploadResp.ID+"/bundle", nil)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get bundle expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var meta struct {
		ID             string         `json:"id"`
		Filename       string         `json:"filename"`
		SizeBytes      int64          `json:"size_bytes"`
		SHA256Checksum string         `json:"sha256_checksum"`
		ManifestJSON   map[string]any `json:"manifest_json"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &meta)
	if meta.ID != uploadResp.BundleID || meta.SHA256Checksum != uploadResp.BundleSHA256 || meta.SizeBytes <= 0 {
		t.Fatalf("unexpected bundle metadata: %+v", meta)
	}
}

func loginForTest(t *testing.T, h http.Handler, email string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"email": email})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s failed: %d %s", email, rec.Code, rec.Body.String())
	}
	var out struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Token
}
