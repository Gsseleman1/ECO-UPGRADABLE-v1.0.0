package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// TestPhase2Batch1BundlesAndCloudflarePersistAcrossRestart verifies migration 013:
// uploading a .tar.gz bundle containing eco.json creates a deployment + bundle record
// whose manifest_json and SHA-256 persist across a full control-plane server restart,
// and Cloudflare status/verify endpoints work cleanly in credential-safe stub mode.
func TestPhase2Batch1BundlesAndCloudflarePersistAcrossRestart(t *testing.T) {
	requireIntegration(t)
	st1, dsn := setupPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Load()
	cfg.APIRateLimit = 0
	cfg.BundleDir = t.TempDir()
	cfg.R2Mode = "stub"
	cfg.DeployMode = "stub"

	srv1 := httptest.NewServer(server.New(cfg, st1, logger, server.Deps{}))

	// Login as owner
	loginBody, _ := json.Marshal(map[string]string{"email": "gidion@acmecloud.dev"})
	resp, err := http.Post(srv1.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatal(err)
	}
	var loginOut struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginOut)
	resp.Body.Close()
	if loginOut.Token == "" {
		t.Fatal("empty login token")
	}

	// Verify Cloudflare status & verify endpoints
	cfReq, _ := http.NewRequest(http.MethodPost, srv1.URL+"/api/v1/system/cloudflare/verify", nil)
	cfReq.Header.Set("Authorization", "Bearer "+loginOut.Token)
	cfResp, err := http.DefaultClient.Do(cfReq)
	if err != nil {
		t.Fatal(err)
	}
	var cfOut struct {
		Status      string `json:"status"`
		Verified    bool   `json:"verified"`
		TokenStatus string `json:"token_status"`
	}
	_ = json.NewDecoder(cfResp.Body).Decode(&cfOut)
	cfResp.Body.Close()
	if cfResp.StatusCode != http.StatusOK || !cfOut.Verified || cfOut.Status != "stub_ready" {
		t.Fatalf("unexpected cloudflare verify: code=%d %+v", cfResp.StatusCode, cfOut)
	}

	// Build a .tar.gz with eco.json and src/index.ts
	var tgzBuf bytes.Buffer
	gw := gzip.NewWriter(&tgzBuf)
	tw := tar.NewWriter(gw)
	ecoJSON := `{"name":"hello-eco-worker","target":"workers","region":"global-edge","entry":"src/index.ts","env_required":["API_GREETING"]}`
	srcTS := "export default { fetch() { return new Response('hello'); } }"
	for name, content := range map[string]string{
		"hello-eco-worker/eco.json":     ecoJSON,
		"hello-eco-worker/src/index.ts": srcTS,
	} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))})
		_, _ = tw.Write([]byte(content))
	}
	_ = tw.Close()
	_ = gw.Close()

	// Upload bundle via multipart/form-data
	var mpBody bytes.Buffer
	mw := multipart.NewWriter(&mpBody)
	fw, _ := mw.CreateFormFile("bundle", "hello-eco-worker.tar.gz")
	_, _ = fw.Write(tgzBuf.Bytes())
	_ = mw.WriteField("environment", "production")
	_ = mw.WriteField("git_branch", "main")
	_ = mw.Close()

	upReq, _ := http.NewRequest(http.MethodPost, srv1.URL+"/api/v1/projects/prj_edge_01/deployments/bundle", &mpBody)
	upReq.Header.Set("Authorization", "Bearer "+loginOut.Token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upResp, err := http.DefaultClient.Do(upReq)
	if err != nil {
		t.Fatal(err)
	}
	upBytes, _ := io.ReadAll(upResp.Body)
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusCreated && upResp.StatusCode != http.StatusAccepted {
		t.Fatalf("bundle upload failed (%d): %s", upResp.StatusCode, string(upBytes))
	}
	var upOut struct {
		ID           string `json:"id"`
		BundleID     string `json:"bundle_id"`
		BundleSHA256 string `json:"bundle_sha256"`
	}
	_ = json.Unmarshal(upBytes, &upOut)
	if upOut.ID == "" || upOut.BundleID == "" || len(upOut.BundleSHA256) != 64 {
		t.Fatalf("unexpected bundle upload response: %+v", upOut)
	}

	// Simulate full control-plane restart with a fresh PostgresStore
	srv1.Close()
	st1.Close()

	st2, err := store.NewPostgresStore(context.Background(), dsn)
	if err != nil {
		t.Fatalf("reconnect postgres: %v", err)
	}
	defer st2.Close()
	srv2 := httptest.NewServer(server.New(cfg, st2, logger, server.Deps{}))
	defer srv2.Close()

	// Confirm GET .../deployments/{id}/bundle persists after restart
	getReq, _ := http.NewRequest(http.MethodGet, srv2.URL+"/api/v1/projects/prj_edge_01/deployments/"+upOut.ID+"/bundle", nil)
	getReq.Header.Set("Authorization", "Bearer "+loginOut.Token)
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	getBytes, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("get bundle after restart failed (%d): %s", getResp.StatusCode, string(getBytes))
	}
	var meta struct {
		ID             string         `json:"id"`
		SHA256Checksum string         `json:"sha256_checksum"`
		ManifestJSON   map[string]any `json:"manifest_json"`
	}
	_ = json.Unmarshal(getBytes, &meta)
	if meta.ID != upOut.BundleID || meta.SHA256Checksum != upOut.BundleSHA256 || meta.ManifestJSON["name"] != "hello-eco-worker" || meta.ManifestJSON["entry"] != "src/index.ts" {
		t.Fatalf("bundle metadata did not persist cleanly across restart: %+v", meta)
	}

	// Also confirm ListDeployments returns bundle_id, bundle_sha256, manifest_json
	listReq, _ := http.NewRequest(http.MethodGet, srv2.URL+"/api/v1/projects/prj_edge_01/deployments", nil)
	listReq.Header.Set("Authorization", "Bearer "+loginOut.Token)
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatal(err)
	}
	var listOut struct {
		Deployments []struct {
			ID           string         `json:"id"`
			BundleID     string         `json:"bundle_id"`
			BundleSHA256 string         `json:"bundle_sha256"`
			ManifestJSON map[string]any `json:"manifest_json"`
		} `json:"deployments"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listOut)
	listResp.Body.Close()
	found := false
	for _, d := range listOut.Deployments {
		if d.ID == upOut.ID {
			found = true
			if d.BundleID != upOut.BundleID || d.BundleSHA256 != upOut.BundleSHA256 || d.ManifestJSON["name"] != "hello-eco-worker" {
				t.Fatalf("deployment row missing persisted bundle fields: %+v", d)
			}
		}
	}
	if !found {
		t.Fatalf("deployment %s not found in list after restart", upOut.ID)
	}
}
