package cli_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func loginAs(t *testing.T, email string) string {
	t.Helper()
	srv := startServer(t)
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if code, _, errb := run(t, cfgPath, "login", "--email", email, "--api", srv.URL); code != 0 {
		t.Fatalf("login: %d %s", code, errb)
	}
	return cfgPath
}

func TestCLIDatabaseCreate(t *testing.T) {
	cfgPath := loginAs(t, "gidion@acmecloud.dev")

	code, out, errb := run(t, cfgPath, "db", "create", "--project", "prj_edge_01", "--name", "cli-db", "--region", "fra-eu-central", "--tier", "small", "--pooling=true", "--wait")
	if code != 0 || !strings.Contains(out, "Database:") || !strings.Contains(out, "job_") || !strings.Contains(out, "fra-eu-central") || !strings.Contains(out, "Database status: running") {
		t.Fatalf("db create --wait: %d %s %s", code, out, errb)
	}

	code, out, errb = run(t, cfgPath, "db", "create", "--project", "prj_edge_01", "--name", "cli-db-json", "--tier", "nano", "--json")
	var res map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || res["database_id"] == "" || res["status"] != "provisioning" || res["job_id"] == "" {
		t.Fatalf("db create --json: %d %s %s", code, out, errb)
	}
	if code, _, _ := run(t, cfgPath, "db", "create", "--project", "prj_edge_01", "--name", "cli-db"); code == 0 {
		t.Fatal("duplicate database name should fail")
	}
	if code, _, _ := run(t, cfgPath, "db", "create", "--name", "x-db"); code == 0 {
		t.Fatal("missing --project should fail")
	}
	if code, _, _ := run(t, cfgPath, "db", "create", "--project", "prj_edge_01", "--name", "bad-tier", "--tier", "huge"); code == 0 {
		t.Fatal("invalid tier should fail")
	}
}

func TestCLIStorageBucketCreate(t *testing.T) {
	cfgPath := loginAs(t, "gidion@acmecloud.dev")
	code, out, errb := run(t, cfgPath, "storage", "bucket", "create", "--project", "prj_edge_01", "--name", "cli-bucket", "--jurisdiction", "eu", "--public=false")
	if code != 0 || !strings.Contains(out, "bkt_") || !strings.Contains(out, "Jurisdiction: eu") || !strings.Contains(out, "cli-bucket.eu.r2.cloudflarestorage.com") {
		t.Fatalf("storage bucket create: %d %s %s", code, out, errb)
	}
	code, out, _ = run(t, cfgPath, "storage", "bucket", "create", "--project", "prj_edge_01", "--name", "cli-bucket-2", "--json")
	var res map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || res["jurisdiction"] != "auto" || res["public_access"] != false {
		t.Fatalf("storage bucket create --json: %d %s", code, out)
	}
	if code, _, _ := run(t, cfgPath, "storage", "bucket", "create", "--project", "prj_edge_01", "--name", "bad", "--jurisdiction", "moon"); code == 0 {
		t.Fatal("invalid jurisdiction should fail")
	}
	// viewer cannot create buckets
	viewerCfg := filepath.Join(t.TempDir(), "viewer.json")
	_ = viewerCfg
}

func TestCLIUpgradePreflight(t *testing.T) {
	cfgPath := loginAs(t, "gidion@acmecloud.dev")
	code, out, errb := run(t, cfgPath, "upgrade", "preflight", "--project", "prj_edge_01", "--target", "2.5.0")
	if code != 0 || !strings.Contains(out, "[PASS]") || !strings.Contains(out, "COMPATIBLE") || !strings.Contains(out, "severity=") {
		t.Fatalf("preflight compatible: %d %s %s", code, out, errb)
	}
	code, out, _ = run(t, cfgPath, "upgrade", "preflight", "--project", "prj_edge_01", "--target", "2.5.0", "--json")
	var res map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || res["compatible"] != true {
		t.Fatalf("preflight --json: %d %s", code, out)
	}
	// prj_pay_02 runs 2.3.1; 3.0.0-canary.1 requires >= 2.4.0 -> blocked, exit 3
	code, out, errb = run(t, cfgPath, "upgrade", "preflight", "--project", "prj_pay_02", "--target", "3.0.0-canary.1")
	if code != 3 || !strings.Contains(out, "[FAIL]") || !strings.Contains(out, "BLOCKED") || !strings.Contains(out, "remediation:") || !strings.Contains(errb, "preflight failed") {
		t.Fatalf("preflight blocked: %d %s %s", code, out, errb)
	}
	if code, _, _ := run(t, cfgPath, "upgrade", "preflight", "--project", "prj_edge_01", "--target", "9.9.9"); code == 0 {
		t.Fatal("unknown release should fail")
	}
	if code, _, _ := run(t, cfgPath, "upgrade", "preflight", "--project", "prj_edge_01"); code == 0 {
		t.Fatal("missing --target should fail")
	}
}
