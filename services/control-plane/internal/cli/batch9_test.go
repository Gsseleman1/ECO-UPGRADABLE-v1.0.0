package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runInitTest(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	code := Run(append([]string{"--config", cfgPath, "--no-color"}, args...), Env{
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Getenv: func(string) string { return "" },
	})
	return code, out.String(), errBuf.String()
}

func TestBatch9InitScaffoldsManifest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-cool-app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInitTest(t, "init", "--dir", dir)
	if code != 0 {
		t.Fatalf("init failed: code=%d out=%q err=%q", code, out, errOut)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "eco.json"))
	if err != nil {
		t.Fatalf("eco.json not created: %v", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("eco.json invalid: %v\n%s", err, raw)
	}
	if m.Name != "my-cool-app" || m.Target != "workers" || m.Region != "global-edge" || m.Entry != "src/index.ts" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if len(m.EnvRequired) != 1 || m.EnvRequired[0] != "API_GREETING" || len(m.StorageBuckets) != 1 || m.StorageBuckets[0] != "assets" || len(m.Databases) != 1 || m.Databases[0] != "primary" {
		t.Fatalf("unexpected manifest lists: %+v", m)
	}

	// Second run must refuse to overwrite without --force.
	code, _, errOut = runInitTest(t, "init", "--dir", dir)
	if code == 0 || !strings.Contains(errOut, "already exists") {
		t.Fatalf("expected refusal to overwrite, code=%d err=%q", code, errOut)
	}
	code, _, errOut = runInitTest(t, "init", "--dir", dir, "--name", "Renamed App", "--target", "pages", "--region", "eu-west", "--force")
	if code != 0 {
		t.Fatalf("init --force failed: %d %s", code, errOut)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, "eco.json"))
	_ = json.Unmarshal(raw, &m)
	if m.Name != "renamed-app" || m.Target != "pages" || m.Region != "eu-west" || m.Entry != "index.html" {
		t.Fatalf("unexpected overwritten manifest: %+v", m)
	}
}

func TestBatch9InitPrintAndErrors(t *testing.T) {
	dir := t.TempDir()
	code, out, errOut := runInitTest(t, "init", "--print", "--name", "Printed", "--dir", dir)
	if code != 0 || !strings.Contains(out, "\"name\": \"printed\"") {
		t.Fatalf("init --print failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "eco.json")); err == nil {
		t.Fatalf("--print must not write eco.json")
	}
	code, _, errOut = runInitTest(t, "init", "--dir", dir, "--target", "vm")
	if code == 0 || !strings.Contains(errOut, "--target") {
		t.Fatalf("expected target validation error, code=%d err=%q", code, errOut)
	}
	code, out, _ = runInitTest(t, "init", "--dir", dir, "--json")
	if code != 0 || !strings.Contains(out, "\"created\"") {
		t.Fatalf("init --json failed: code=%d out=%q", code, out)
	}
	code, out, _ = runInitTest(t, "--version")
	if code != 0 || strings.TrimSpace(out) != "PopDeploy CLI (popdeploy) v"+Version {
		t.Fatalf("expected version %s, got %q", Version, out)
	}
	code, out, _ = runInitTest(t, "--help")
	if code != 0 || !strings.Contains(out, "init ") {
		t.Fatalf("root help should mention init: %q", out)
	}
}
