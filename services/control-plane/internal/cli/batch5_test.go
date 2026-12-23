package cli_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eco-upgradable/control-plane/internal/cli"
)

func runIn(t *testing.T, cfgPath, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	env := cli.Env{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb, Getenv: func(k string) string {
		if k == "ECO_CONFIG_PATH" {
			return cfgPath
		}
		return ""
	}}
	return cli.Run(args, env), out.String(), errb.String()
}

func TestBatch5HelpAndVersion(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.json")
	code, out, _ := runIn(t, cfg, "", "--version")
	if code != 0 || strings.TrimSpace(out) != "PopDeploy CLI (popdeploy) v"+cli.Version {
		t.Fatalf("--version: code=%d out=%q", code, out)
	}
	code, out, _ = runIn(t, cfg, "", "--help")
	for _, want := range []string{"USAGE", "ENVIRONMENT VARIABLES", "INTERACTIVE", "ECO_API_URL", "ECO_CONFIG_PATH", "EXAMPLES", "audit"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("--help missing %q:\n%s", want, out)
		}
	}
	code, out, _ = runIn(t, cfg, "", "env", "--help")
	if code != 0 || !strings.Contains(out, "popdeploy env set") {
		t.Fatalf("env --help: %s", out)
	}
	code, out, _ = runIn(t, cfg, "", "help", "interactive")
	if code != 0 || !strings.Contains(out, "upgrade preflight <projectId> <version>") {
		t.Fatalf("help interactive: %s", out)
	}
}

func TestBatch5EnvAuditAndInteractive(t *testing.T) {
	srv := startServer(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	if code, _, errb := runIn(t, cfg, "", "login", "--email", "gidion@acmecloud.dev", "--api", srv.URL); code != 0 {
		t.Fatalf("login: %s", errb)
	}

	code, out, errb := runIn(t, cfg, "", "env", "set", "--project", "prj_edge_01", "--key", "API_TOKEN", "--value", "cli-secret", "--secret")
	if code != 0 || !strings.Contains(out, "Saved") || strings.Contains(out, "cli-secret") {
		t.Fatalf("env set: code=%d out=%s err=%s", code, out, errb)
	}
	code, out, _ = runIn(t, cfg, "", "env", "set", "--project", "prj_edge_01", "--key", "LOG_LEVEL", "--value", "debug", "--secret=false", "--env", "preview")
	if code != 0 {
		t.Fatalf("env set plain: %d", code)
	}
	code, out, _ = runIn(t, cfg, "", "env", "list", "--project", "prj_edge_01")
	if code != 0 || !strings.Contains(out, "API_TOKEN") || !strings.Contains(out, "debug") || strings.Contains(out, "cli-secret") {
		t.Fatalf("env list table:\n%s", out)
	}
	if !strings.Contains(out, "KEY VERSION") || strings.Contains(out, "[") {
		t.Fatalf("expected plain aligned header without ANSI when not a TTY:\n%q", out)
	}
	code, out, _ = runIn(t, cfg, "", "env", "list", "--project", "prj_edge_01", "--json")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "[") || strings.Contains(out, "[") {
		t.Fatalf("--json must be pure JSON: %q", out)
	}

	code, out, _ = runIn(t, cfg, "", "db", "list", "--project", "prj_edge_01")
	if code != 0 || !strings.Contains(out, "STATUS") {
		t.Fatalf("db list: %s", out)
	}
	code, out, _ = runIn(t, cfg, "", "upgrade", "releases")
	if code != 0 || !strings.Contains(out, "candidate") {
		t.Fatalf("upgrade releases: %s", out)
	}
	code, out, _ = runIn(t, cfg, "", "audit", "--project", "prj_edge_01", "--action", "env_var.*")
	if code != 0 || !strings.Contains(out, "env_var.created") || !strings.Contains(out, "gidion@acmecloud.dev") {
		t.Fatalf("audit: %s", out)
	}

	script := strings.Join([]string{
		"help",
		"whoami",
		"orgs",
		"projects org_acme_01",
		"db list prj_edge_01",
		`env set prj_edge_01 GREETING "hello world" preview`,
		"env list prj_edge_01 preview",
		"upgrade releases",
		"audit org_acme_01",
		"audit project prj_edge_01 --limit 5",
		"bogus",
		"projects",
		"exit",
		"whoami",
	}, "\n") + "\n"
	code, out, _ = runIn(t, cfg, script, "interactive")
	if code != 0 {
		t.Fatalf("interactive exit code %d", code)
	}
	for _, want := range []string{"eco> ", "org_acme_01", "prj_edge_01", "GREETING", "candidate", "unknown shell command", "usage: projects <orgId>", "Bye."} {
		if !strings.Contains(out, want) {
			t.Fatalf("interactive output missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "User:") != 1 {
		t.Fatalf("commands after exit should not run:\n%s", out)
	}

	code, out, _ = runIn(t, cfg, "orgs\n", "shell")
	if code != 0 || !strings.Contains(out, "Acme") {
		t.Fatalf("shell alias with EOF: %s", out)
	}
}
