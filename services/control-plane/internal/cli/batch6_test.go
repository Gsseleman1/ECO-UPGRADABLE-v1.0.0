package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/cli"
)

func TestBatch6DefaultConfigPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	none := func(string) string { return "" }
	want := filepath.Join(home, ".eco", "config.json")
	if got := cli.ResolveConfigPath("", none); got != want {
		t.Fatalf("default config path = %s, want %s", got, want)
	}
	if got := cli.DefaultConfigPath(); got != want {
		t.Fatalf("DefaultConfigPath = %s", got)
	}
	if got := cli.ResolveConfigPath("", func(k string) string {
		if k == "ECO_CONFIG_PATH" {
			return "/tmp/custom.json"
		}
		return ""
	}); got != "/tmp/custom.json" {
		t.Fatalf("ECO_CONFIG_PATH override = %s", got)
	}
	if got := cli.ResolveConfigPath("/flag.json", none); got != "/flag.json" {
		t.Fatalf("--config override = %s", got)
	}

	// login without ECO_CONFIG_PATH writes ~/.eco/config.json with 0700 dir / 0600 file.
	srv := startServer(t)
	var out, errb strings.Builder
	env := cli.Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Getenv: none}
	if code := cli.Run([]string{"login", "--email", "gidion@acmecloud.dev", "--api", srv.URL}, env); code != 0 {
		t.Fatalf("login: %d %s", code, errb.String())
	}
	fi, err := os.Stat(want)
	if err != nil {
		t.Fatalf("config not written to ~/.eco/config.json: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("config perms = %o, want 600", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(want))
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("config dir perms = %o, want 700", di.Mode().Perm())
	}
	var cfg map[string]any
	b, _ := os.ReadFile(want)
	_ = json.Unmarshal(b, &cfg)
	for _, k := range []string{"api_url", "token", "user_email", "user_id"} {
		if v, _ := cfg[k].(string); v == "" {
			t.Fatalf("config missing %s: %s", k, b)
		}
	}
	out.Reset()
	if code := cli.Run([]string{"whoami"}, env); code != 0 || !strings.Contains(out.String(), "gidion@acmecloud.dev") {
		t.Fatalf("whoami via ~/.eco/config.json: %d %s %s", code, out.String(), errb.String())
	}
}

func TestBatch6LogsWebhooksJobsCommands(t *testing.T) {
	srv := startServer(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	if code, _, errb := runIn(t, cfg, "", "login", "--email", "gidion@acmecloud.dev", "--api", srv.URL); code != 0 {
		t.Fatalf("login: %s", errb)
	}
	if code, _, errb := runIn(t, cfg, "", "deploy", "--project", "prj_edge_01", "--wait"); code != 0 {
		t.Fatalf("deploy: %s", errb)
	}

	code, out, errb := runIn(t, cfg, "", "logs", "--project", "prj_edge_01", "--limit", "20")
	if code != 0 || !strings.Contains(out, "COMPONENT") || !strings.Contains(out, "deployment") {
		t.Fatalf("logs: %d\n%s\n%s", code, out, errb)
	}
	code, out, _ = runIn(t, cfg, "", "logs", "--project", "prj_edge_01", "--component", "jobs", "--level", "info", "--q", "job", "--json")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("logs --json: %d %s", code, out)
	}
	code, _, errb = runIn(t, cfg, "", "logs")
	if code == 0 || !strings.Contains(errb, "--project") {
		t.Fatalf("logs without project should fail: %d %s", code, errb)
	}

	code, out, errb = runIn(t, cfg, "", "jobs", "list", "--project", "prj_edge_01")
	if code != 0 || !strings.Contains(out, "ATTEMPTS") || !strings.Contains(out, "deployment.build") {
		t.Fatalf("jobs list: %d\n%s\n%s", code, out, errb)
	}
	code, out, _ = runIn(t, cfg, "", "jobs", "list", "--project", "prj_edge_01", "--status", "completed", "--json")
	var jobs []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &jobs) != nil || len(jobs) == 0 {
		t.Fatalf("jobs list --json: %d %s", code, out)
	}
	for _, j := range jobs {
		if j["status"] != "completed" {
			t.Fatalf("status filter leaked %v", j["status"])
		}
	}
	code, out, _ = runIn(t, cfg, "", "jobs", "list", "--project", "prj_edge_01", "--status", "dead_letter")
	if code != 0 || !strings.Contains(out, "(no results)") {
		t.Fatalf("jobs dead_letter filter: %d %s", code, out)
	}

	code, out, errb = runIn(t, cfg, "", "webhooks", "list", "--project", "prj_edge_01")
	if code != 0 || !strings.Contains(out, "EVENTS") {
		t.Fatalf("webhooks list: %d\n%s\n%s", code, out, errb)
	}
	code, out, _ = runIn(t, cfg, "", "webhooks", "list", "--project", "prj_edge_01", "--json")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("webhooks --json: %d %s", code, out)
	}

	code, out, _ = runIn(t, cfg, "", "--help")
	for _, want := range []string{"  logs --project", "webhooks list", "jobs list", "~/.eco/config.json", cli.Version} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("help missing %q", want)
		}
	}
	code, out, _ = runIn(t, cfg, "logs prj_edge_01\nwebhooks list prj_edge_01\njobs list prj_edge_01 completed\nexit\n", "interactive")
	if code != 0 || !strings.Contains(out, "COMPONENT") || !strings.Contains(out, "EVENTS") || !strings.Contains(out, "ATTEMPTS") {
		t.Fatalf("interactive new commands:\n%s", out)
	}
}
