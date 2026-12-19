package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/cli"
	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestCLIPhase2Batch2PlacementAndBackupVerify(t *testing.T) {
	st := store.NewMemoryStore()
	cfg := config.Load()
	cfg.APIRateLimit = 0
	ts := httptest.NewServer(server.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), server.Deps{}))
	defer ts.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := cli.Run(append([]string{"--config", cfgPath, "--no-color"}, args...), cli.Env{Stdout: &out, Stderr: &errBuf})
		return code, out.String(), errBuf.String()
	}

	// Login
	if code, _, errStr := run("login", "--api", ts.URL, "--email", "gidion@acmecloud.dev"); code != 0 {
		t.Fatalf("login failed (%d): %s", code, errStr)
	}

	// 1. placement recommend --json
	code, out, errStr := run("placement", "recommend", "--project", "prj_edge_01", "--workload", "postgres", "--region", "us-east", "--json")
	if code != 0 {
		t.Fatalf("placement recommend failed (%d): %s", code, errStr)
	}
	var dec map[string]any
	if err := json.Unmarshal([]byte(out), &dec); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if dec["selected_region"] != "us-east" {
		t.Fatalf("expected us-east, got %v", dec)
	}

	// 2. Create a backup via HTTP, then verify via CLI + list via db backups
	loginReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/login", strings.NewReader(`{"email":"gidion@acmecloud.dev"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	lResp, _ := http.DefaultClient.Do(loginReq)
	var lOut struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(lResp.Body).Decode(&lOut)
	lResp.Body.Close()

	bReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/projects/prj_edge_01/databases/db_primary_01/backups", strings.NewReader(`{"label":"cli-verify-snap"}`))
	bReq.Header.Set("Authorization", "Bearer "+lOut.Token)
	bReq.Header.Set("Content-Type", "application/json")
	bResp, err := http.DefaultClient.Do(bReq)
	if err != nil {
		t.Fatal(err)
	}
	var bOut struct {
		Backup struct {
			ID string `json:"id"`
		} `json:"backup"`
	}
	_ = json.NewDecoder(bResp.Body).Decode(&bOut)
	bResp.Body.Close()

	code, out, errStr = run("db", "backup-verify", "--project", "prj_edge_01", "--db", "db_primary_01", "--backup", bOut.Backup.ID, "--json")
	if code != 0 {
		t.Fatalf("db backup-verify failed (%d): %s", code, errStr)
	}
	var ver map[string]any
	_ = json.Unmarshal([]byte(out), &ver)
	if ver["verified"] != true || ver["checksum_match"] != true {
		t.Fatalf("expected verified=true, got %v", ver)
	}

	code, out, errStr = run("db", "backups", "--project", "prj_edge_01", "--db", "db_primary_01")
	if code != 0 || !strings.Contains(out, "WAL_RANGE") || !strings.Contains(out, "yes") {
		t.Fatalf("unexpected db backups output (%d): %s / %s", code, out, errStr)
	}
}
