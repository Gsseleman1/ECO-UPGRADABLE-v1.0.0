package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"
)

// Version is the popdeploy version string.
const Version = "1.0.0"

const rootHelp = "PopDeploy CLI (popdeploy) v" + Version + ` - PopDeploy command-line client

USAGE
  popdeploy [global flags] <command> [subcommand] [flags]

AUTHENTICATION
  login --email <email> [--name <name>] [--api <url>]   Log in and save credentials (0600 config file)
  whoami [--json]                                       Show the current user and org roles
  logout                                                Remove saved credentials
  tokens list [--json]                                  List your Personal Access Tokens

ORGANIZATIONS & PROJECTS
  orgs list [--json]                                    List organizations you belong to
  projects list --org <orgId> [--json]                  List projects in an organization
  audit --org <orgId> [--action <a>] [--resource-type <t>] [--actor <email>] [--limit <n>] [--json]
                                                        Show organization audit logs
  audit --project <projectId> [...]                     Show project audit logs

DEPLOYMENTS
  deploy --project <projectId> [--branch main] [--commit <sha>] [--env production|preview]
         [--target workers|pages] [--wait] [--json]     Trigger a deployment

DATABASES
  db list --project <projectId> [--json]                List Postgres databases
  db create --project <projectId> --name <name> [--region <region>] [--tier nano|micro|small|medium]
            [--pooling=true] [--wait] [--json]          Provision a Postgres database
  db backups --project <projectId> --db <dbId> [--json] List backups for a Postgres database

STORAGE
  storage bucket create --project <projectId> --name <name> [--jurisdiction auto|eu|fedramp]
            [--public=false] [--json]                   Create a Cloudflare R2 bucket

UPGRADES
  upgrade preflight --project <projectId> --target <version> [--json]
                                                        Run upgrade preflight checks (exit code 3 if blocked)
  upgrade releases [--json]                             List the release catalog

ENVIRONMENT VARIABLES
  env list --project <projectId> [--env production|preview|development|all] [--json]
                                                        List env vars (secrets are masked)
  env set --project <projectId> --key <KEY> --value <VALUE> [--env production] [--secret[=false]]
          [--description <text>] [--json]               Create or update an env var (admin+)
  env delete --project <projectId> --id <envVarId>      Delete an env var (admin+)

OBSERVABILITY & ASYNC JOBS
  logs --project <projectId> [--level debug|info|warn|error] [--component <name>] [--q <search>]
       [--history] [--limit 50] [--json]                Show live or durable structured project logs
  observability metrics [--history] [--limit 24] [--json]
                                                        Show live metrics or durable hourly metric rollups
  webhooks list --project <projectId> [--json]          List project webhooks
  jobs list --project <projectId> [--status <status>] [--json]
                                                        List background jobs (incl. retries / dead_letter)
  git status --project <projectId> [--json]             Show project Git integration status

BILLING & REGIONS
  billing status --org <orgId> [--json]                 Show org billing plan & quota utilization
  billing invoices --org <orgId> [--json]               List org invoices
  regions list [--capability <c>] [--jurisdiction <j>] [--json]
                                                        List available regions & capabilities

SCAFFOLDING
  init [--name <name>] [--target workers|pages] [--region <region>] [--dir <path>]
       [--force] [--print] [--json]                     Scaffold a starter eco.json manifest

INTERACTIVE
  interactive | shell                                   Start an interactive shell (eco> prompt)

OTHER
  version | --version                                   Print the CLI version
  help | --help | -h                                    Show this help
  <command> --help                                      Show help for a command

GLOBAL FLAGS
  --config <path>   Config file (default: $ECO_CONFIG_PATH or ~/.eco/config.json)
  --no-color        Disable ANSI colors

ENVIRONMENT VARIABLES
  ECO_API_URL       Default control plane URL for 'login' (default http://localhost:8080)
  ECO_CONFIG_PATH   Config file path
  NO_COLOR          Disable ANSI colors when set

EXAMPLES
  popdeploy login --email gideon@acmecloud.dev
  popdeploy orgs list
  popdeploy deploy --project prj_edge_01 --wait
  popdeploy env set --project prj_edge_01 --key DATABASE_URL --value postgres://... --secret
  popdeploy upgrade preflight --project prj_edge_01 --target 2.5.0
  popdeploy interactive
`

var commandHelp = map[string]string{
	"login": `USAGE
  popdeploy login --email <email> [--name <name>] [--api <url>]

Logs in (find-or-create user) and stores the JWT in the config file.

FLAGS
  --email <email>   Account email (required)
  --name <name>     Display name for new accounts
  --api <url>       Control plane URL (default $ECO_API_URL or http://localhost:8080)

EXAMPLE
  popdeploy login --email gideon@acmecloud.dev --api http://localhost:8080
`,
	"whoami":   "USAGE\n  popdeploy whoami [--json]\n\nShows the signed-in user and organization roles.\n",
	"orgs":     "USAGE\n  popdeploy orgs list [--json]\n\nLists organizations you belong to.\n",
	"projects": "USAGE\n  popdeploy projects list --org <orgId> [--json]\n\nLists projects in an organization.\n\nEXAMPLE\n  popdeploy projects list --org org_acme_01\n",
	"deploy": `USAGE
  popdeploy deploy --project <projectId> [--branch main] [--commit <sha>] [--env production|preview]
                 [--target workers|pages] [--wait] [--timeout 2m] [--json]

Triggers a Cloudflare Workers/Pages deployment (async job; --wait polls until done).

EXAMPLE
  popdeploy deploy --project prj_edge_01 --branch main --target workers --wait
`,
	"db": `USAGE
  popdeploy db list --project <projectId> [--json]
  popdeploy db create --project <projectId> --name <name> [--region <region>] [--tier nano|micro|small|medium]
                    [--pooling=true] [--wait] [--json]

EXAMPLES
  popdeploy db list --project prj_edge_01
  popdeploy db create --project prj_edge_01 --name analytics --tier small --wait
`,
	"storage": "USAGE\n  popdeploy storage bucket create --project <projectId> --name <name> [--jurisdiction auto|eu|fedramp] [--public=false] [--json]\n\nEXAMPLE\n  popdeploy storage bucket create --project prj_edge_01 --name assets-prod\n",
	"upgrade": `USAGE
  popdeploy upgrade preflight --project <projectId> --target <version> [--json]
  popdeploy upgrade releases [--json]

'preflight' exits with code 3 when the upgrade is blocked.

EXAMPLE
  popdeploy upgrade preflight --project prj_edge_01 --target 2.5.0
`,
	"env": `USAGE
  popdeploy env list --project <projectId> [--env production|preview|development|all] [--json]
  popdeploy env set --project <projectId> --key <KEY> --value <VALUE> [--env production] [--secret[=false]] [--description <text>] [--json]
  popdeploy env delete --project <projectId> --id <envVarId>

Values are encrypted at rest (AES-256-GCM). Secrets are masked on list.

EXAMPLES
  popdeploy env list --project prj_edge_01 --env production
  popdeploy env set --project prj_edge_01 --key API_TOKEN --value s3cr3t --secret
  popdeploy env set --project prj_edge_01 --key LOG_LEVEL --value debug --secret=false --env preview
`,
	"logs": `USAGE
  popdeploy logs --project <projectId> [--level info|warn|error] [--component <name>] [--q <search>] [--limit 50] [--json]

EXAMPLE
  popdeploy logs --project prj_edge_01 --level error --limit 20
`,
	"webhooks": `USAGE
  popdeploy webhooks list --project <projectId> [--json]

EXAMPLE
  popdeploy webhooks list --project prj_edge_01
`,
	"jobs": `USAGE
  popdeploy jobs list --project <projectId> [--status queued|running|completed|failed|dead_letter] [--json]

EXAMPLE
  popdeploy jobs list --project prj_edge_01 --status dead_letter
`,
	"audit": `USAGE
  popdeploy audit --org <orgId> [--action <action|prefix*>] [--resource-type <type>] [--actor <email|id>] [--limit <n>] [--json]
  popdeploy audit --project <projectId> [same filters]

EXAMPLE
  popdeploy audit --project prj_edge_01 --action 'env_var.*' --limit 20
`,
	"interactive": `USAGE
  popdeploy interactive        (alias: popdeploy shell)

Starts a REPL. Commands:
  help                                   Show shell commands
  whoami                                 Current user
  orgs                                   List organizations
  projects <orgId>                       List projects in an organization
  deploy <projectId>                     Trigger a deployment
  db list <projectId>                    List databases
  db create <projectId> <name>           Provision a database
  storage bucket create <projectId> <name>
  upgrade preflight <projectId> <version>
  upgrade releases
  env list <projectId> [environment]
  env set <projectId> <KEY> <VALUE> [environment]
  audit <orgId>                          Organization audit logs
  audit project <projectId>              Project audit logs
  logs <projectId> [level]               Structured project logs
  webhooks list <projectId>              List project webhooks
  jobs list <projectId> [status]         List background jobs
  exit | quit                            Leave the shell
`,
	"logout": "USAGE\n  popdeploy logout\n\nRemoves saved credentials.\n",
}

// ---------- color & tables ----------

type ctxKey string

const colorKey ctxKey = "color"

var colorEnabled bool
var noColorFlag bool

func detectColor(env Env) bool {
	if noColorFlag || env.Getenv("NO_COLOR") != "" || env.Getenv("ECO_NO_COLOR") != "" {
		return false
	}
	if env.Getenv("ECO_FORCE_COLOR") != "" {
		return true
	}
	f, ok := env.Stdout.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func colorize(code, s string) string {
	if !colorEnabled {
		return s
	}
	return "[" + code + "m" + s + "[0m"
}

func bold(s string) string  { return colorize("1", s) }
func green(s string) string { return colorize("32", s) }
func red(s string) string   { return colorize("31", s) }
func dim(s string) string   { return colorize("2", s) }

// printTable renders aligned columns; the header row is bold when color is enabled.
func printTable(w io.Writer, header []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, bold(strings.Join(header, "	")))
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "	"))
	}
	_ = tw.Flush()
	if len(rows) == 0 {
		fmt.Fprintln(w, dim("(no results)"))
	}
}

// statusColor colors common status words.
func statusColor(s string) string {
	switch s {
	case "running", "ready", "completed", "active", "live", "passed":
		return green(s)
	case "failed", "blocked", "deleted":
		return red(s)
	case "paused", "warning", "provisioning", "queued", "building":
		return colorize("33", s)
	}
	return s
}

// ---------- env vars & audit commands ----------

type envVarView struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Value       string `json:"value"`
	Environment string `json:"environment"`
	IsSecret    bool   `json:"is_secret"`
	KeyVersion  string `json:"key_version"`
	Description string `json:"description"`
	UpdatedAt   string `json:"updated_at"`
}

func cmdEnv(args []string, env Env, configPath string) error {
	if len(args) == 0 {
		return errors.New("usage: popdeploy env list|set|delete ... (see 'popdeploy env --help')")
	}
	switch args[0] {
	case "list", "ls":
		fs := newFlagSet("env list", env)
		project := fs.String("project", "", "project ID")
		environment := fs.String("env", "all", "production|preview|development|all")
		asJSON := fs.Bool("json", false, "print JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *project == "" {
			return errors.New("env list requires --project <projectId>")
		}
		cfg, err := loadConfig(configPath)
		if err != nil {
			return err
		}
		var res struct {
			EnvVars []envVarView `json:"env_vars"`
		}
		path := "/api/v1/projects/" + url.PathEscape(*project) + "/env-vars?environment=" + url.QueryEscape(*environment)
		if err := call(context.Background(), http.MethodGet, cfg.APIURL, path, cfg.Token, nil, &res); err != nil {
			return err
		}
		if *asJSON {
			printJSON(env.Stdout, res.EnvVars)
			return nil
		}
		rows := [][]string{}
		for _, v := range res.EnvVars {
			secret := "no"
			if v.IsSecret {
				secret = "yes"
			}
			rows = append(rows, []string{v.ID, v.Environment, v.Key, v.Value, secret, v.KeyVersion, v.Description})
		}
		printTable(env.Stdout, []string{"ID", "ENVIRONMENT", "KEY", "VALUE", "SECRET", "KEY VERSION", "DESCRIPTION"}, rows)
		return nil
	case "set":
		fs := newFlagSet("env set", env)
		project := fs.String("project", "", "project ID")
		key := fs.String("key", "", "variable key")
		value := fs.String("value", "", "variable value")
		environment := fs.String("env", "production", "production|preview|development")
		secret := fs.Bool("secret", true, "mark as secret (masked on list)")
		desc := fs.String("description", "", "description")
		asJSON := fs.Bool("json", false, "print JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *project == "" || *key == "" {
			return errors.New("env set requires --project <projectId> and --key <KEY>")
		}
		valueSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "value" {
				valueSet = true
			}
		})
		if !valueSet {
			return errors.New("env set requires --value <VALUE>")
		}
		cfg, err := loadConfig(configPath)
		if err != nil {
			return err
		}
		body := map[string]any{"key": *key, "value": *value, "environment": *environment, "is_secret": *secret}
		if *desc != "" {
			body["description"] = *desc
		}
		var saved envVarView
		if err := call(context.Background(), http.MethodPost, cfg.APIURL, "/api/v1/projects/"+url.PathEscape(*project)+"/env-vars", cfg.Token, body, &saved); err != nil {
			return err
		}
		if *asJSON {
			printJSON(env.Stdout, saved)
			return nil
		}
		fmt.Fprintf(env.Stdout, "%s %s=%s (%s, id %s, key version %s)\n", green("Saved"), saved.Key, saved.Value, saved.Environment, saved.ID, saved.KeyVersion)
		return nil
	case "delete", "rm":
		fs := newFlagSet("env delete", env)
		project := fs.String("project", "", "project ID")
		id := fs.String("id", "", "env var ID")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *project == "" || *id == "" {
			return errors.New("env delete requires --project <projectId> and --id <envVarId>")
		}
		cfg, err := loadConfig(configPath)
		if err != nil {
			return err
		}
		var res map[string]any
		if err := call(context.Background(), http.MethodDelete, cfg.APIURL, "/api/v1/projects/"+url.PathEscape(*project)+"/env-vars/"+url.PathEscape(*id), cfg.Token, nil, &res); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "Deleted env var %s\n", *id)
		return nil
	}
	return fmt.Errorf("unknown env subcommand %q (use list, set, delete)", args[0])
}

type auditEntry struct {
	ID           string `json:"id"`
	ProjectID    string `json:"project_id"`
	ActorEmail   string `json:"actor_email"`
	ActorID      string `json:"actor_id"`
	Action       string `json:"action"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	Summary      string `json:"summary"`
	CreatedAt    string `json:"created_at"`
}

func cmdAudit(args []string, env Env, configPath string) error {
	fs := newFlagSet("audit", env)
	org := fs.String("org", "", "organization ID")
	project := fs.String("project", "", "project ID")
	action := fs.String("action", "", "filter by action (suffix * for prefix match)")
	rtype := fs.String("resource-type", "", "filter by resource type")
	actor := fs.String("actor", "", "filter by actor email or id")
	limit := fs.Int("limit", 50, "maximum entries")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if (*org == "") == (*project == "") {
		return errors.New("audit requires exactly one of --org <orgId> or --project <projectId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	q := url.Values{}
	if *action != "" {
		q.Set("action", *action)
	}
	if *rtype != "" {
		q.Set("resource_type", *rtype)
	}
	if *actor != "" {
		q.Set("actor", *actor)
	}
	q.Set("limit", fmt.Sprint(*limit))
	path := "/api/v1/orgs/" + url.PathEscape(*org) + "/audit-logs?"
	if *project != "" {
		path = "/api/v1/projects/" + url.PathEscape(*project) + "/audit-logs?"
	}
	var res struct {
		Logs []auditEntry `json:"audit_logs"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, path+q.Encode(), cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res.Logs)
		return nil
	}
	rows := [][]string{}
	for _, l := range res.Logs {
		when := l.CreatedAt
		if t, err := time.Parse(time.RFC3339Nano, l.CreatedAt); err == nil {
			when = t.Local().Format("2006-01-02 15:04:05")
		}
		actor := l.ActorEmail
		if actor == "" {
			actor = l.ActorID
		}
		rows = append(rows, []string{when, actor, l.Action, l.ResourceType, l.ResourceID, l.Summary})
	}
	printTable(env.Stdout, []string{"TIME", "ACTOR", "ACTION", "RESOURCE", "RESOURCE ID", "SUMMARY"}, rows)
	return nil
}

func cmdDBList(args []string, env Env, configPath string) error {
	fs := newFlagSet("db list", env)
	project := fs.String("project", "", "project ID")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *project == "" {
		return errors.New("db list requires --project <projectId>")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Databases []map[string]any `json:"databases"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/projects/"+url.PathEscape(*project)+"/databases", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res.Databases)
		return nil
	}
	rows := [][]string{}
	for _, d := range res.Databases {
		str := func(k string) string {
			if v, ok := d[k]; ok && v != nil {
				return fmt.Sprint(v)
			}
			return ""
		}
		rows = append(rows, []string{str("id"), str("name"), statusColor(str("status")), str("tier"), str("region"), str("branch_name")})
	}
	printTable(env.Stdout, []string{"ID", "NAME", "STATUS", "TIER", "REGION", "BRANCH"}, rows)
	return nil
}

func cmdReleases(args []string, env Env, configPath string) error {
	fs := newFlagSet("upgrade releases", env)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var res struct {
		Releases []map[string]any `json:"releases"`
	}
	if err := call(context.Background(), http.MethodGet, cfg.APIURL, "/api/v1/upgrades/releases", cfg.Token, nil, &res); err != nil {
		return err
	}
	if *asJSON {
		printJSON(env.Stdout, res.Releases)
		return nil
	}
	rows := [][]string{}
	for _, r := range res.Releases {
		str := func(k string) string {
			if v, ok := r[k]; ok && v != nil {
				return fmt.Sprint(v)
			}
			return ""
		}
		breaking := ""
		if b, _ := r["breaking"].(bool); b {
			breaking = colorize("31", "breaking")
		}
		rows = append(rows, []string{str("version"), str("channel"), breaking, str("min_from_version"), str("worker_compat_date"), str("summary")})
	}
	printTable(env.Stdout, []string{"VERSION", "CHANNEL", "", "MIN FROM", "COMPAT DATE", "SUMMARY"}, rows)
	return nil
}

func cmdLogout(env Env, configPath string) error {
	if err := os.Remove(configPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fmt.Fprintln(env.Stdout, "Logged out.")
	return nil
}

// ---------- interactive shell ----------

// splitArgs tokenizes a REPL line honoring single and double quotes.
func splitArgs(line string) []string {
	var out []string
	var cur strings.Builder
	inWord := false
	var quote rune
	for _, c := range line {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote = c
			inWord = true
		case c == ' ' || c == '	':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(c)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

// translateShell maps a REPL command line to normal CLI arguments.
func translateShell(toks []string) ([]string, error) {
	need := func(n int, usage string) error {
		if len(toks) < n+1 {
			return errors.New("usage: " + usage)
		}
		return nil
	}
	switch toks[0] {
	case "whoami":
		return append([]string{"whoami"}, toks[1:]...), nil
	case "orgs":
		return []string{"orgs", "list"}, nil
	case "projects":
		if err := need(1, "projects <orgId>"); err != nil {
			return nil, err
		}
		return []string{"projects", "list", "--org", toks[1]}, nil
	case "deploy":
		if err := need(1, "deploy <projectId> [--wait]"); err != nil {
			return nil, err
		}
		return append([]string{"deploy", "--project", toks[1], "--wait"}, toks[2:]...), nil
	case "db":
		if len(toks) >= 3 && toks[1] == "list" {
			return []string{"db", "list", "--project", toks[2]}, nil
		}
		if len(toks) >= 4 && toks[1] == "create" {
			return append([]string{"db", "create", "--project", toks[2], "--name", toks[3], "--wait"}, toks[4:]...), nil
		}
		return nil, errors.New("usage: db list <projectId> | db create <projectId> <name>")
	case "storage":
		if len(toks) >= 5 && toks[1] == "bucket" && toks[2] == "create" {
			return append([]string{"storage", "bucket", "create", "--project", toks[3], "--name", toks[4]}, toks[5:]...), nil
		}
		return nil, errors.New("usage: storage bucket create <projectId> <name>")
	case "upgrade", "upgrades":
		if len(toks) >= 2 && toks[1] == "releases" {
			return []string{"upgrade", "releases"}, nil
		}
		if len(toks) >= 4 && toks[1] == "preflight" {
			return []string{"upgrade", "preflight", "--project", toks[2], "--target", toks[3]}, nil
		}
		return nil, errors.New("usage: upgrade preflight <projectId> <version> | upgrade releases")
	case "env":
		if len(toks) >= 3 && (toks[1] == "list" || toks[1] == "ls") {
			a := []string{"env", "list", "--project", toks[2]}
			if len(toks) >= 4 {
				a = append(a, "--env", toks[3])
			}
			return a, nil
		}
		if len(toks) >= 5 && toks[1] == "set" {
			a := []string{"env", "set", "--project", toks[2], "--key", toks[3], "--value", toks[4]}
			if len(toks) >= 6 {
				a = append(a, "--env", toks[5])
			}
			return a, nil
		}
		return nil, errors.New("usage: env list <projectId> [environment] | env set <projectId> <KEY> <VALUE> [environment]")
	case "audit":
		if len(toks) >= 3 && toks[1] == "project" {
			return append([]string{"audit", "--project", toks[2]}, toks[3:]...), nil
		}
		if err := need(1, "audit <orgId> | audit project <projectId>"); err != nil {
			return nil, err
		}
		return append([]string{"audit", "--org", toks[1]}, toks[2:]...), nil
	case "logs":
		if err := need(1, "logs <projectId> [level]"); err != nil {
			return nil, err
		}
		a := []string{"logs", "--project", toks[1]}
		if len(toks) >= 3 {
			a = append(a, "--level", toks[2])
		}
		return append(a, toks[min(3, len(toks)):]...), nil
	case "webhooks":
		if len(toks) >= 3 && (toks[1] == "list" || toks[1] == "ls") {
			return append([]string{"webhooks", "list", "--project", toks[2]}, toks[3:]...), nil
		}
		return nil, errors.New("usage: webhooks list <projectId>")
	case "jobs":
		if len(toks) >= 3 && (toks[1] == "list" || toks[1] == "ls") {
			a := []string{"jobs", "list", "--project", toks[2]}
			if len(toks) >= 4 {
				a = append(a, "--status", toks[3])
			}
			return a, nil
		}
		return nil, errors.New("usage: jobs list <projectId> [status]")
	case "login":
		return toks, nil
	}
	return nil, fmt.Errorf("unknown shell command %q (type 'help')", toks[0])
}

func runInteractive(env Env, configPath string) int {
	fmt.Fprintln(env.Stdout, bold("PopDeploy interactive shell")+" (popdeploy "+Version+"). Type 'help' for commands, 'exit' to quit.")
	if _, err := loadConfig(configPath); err != nil {
		fmt.Fprintln(env.Stdout, dim("Not logged in. Use: login --email <email>"))
	}
	reader := bufio.NewReader(env.Stdin)
	for {
		fmt.Fprint(env.Stdout, colorize("36", "eco> "))
		line, err := reader.ReadString('\n')
		if line == "" && err != nil {
			fmt.Fprintln(env.Stdout)
			return 0
		}
		toks := splitArgs(strings.TrimSpace(line))
		if len(toks) > 0 {
			switch toks[0] {
			case "exit", "quit", "\\q":
				fmt.Fprintln(env.Stdout, "Bye.")
				return 0
			case "help", "?":
				fmt.Fprint(env.Stdout, commandHelp["interactive"])
			default:
				args, terr := translateShell(toks)
				if terr != nil {
					fmt.Fprintln(env.Stdout, red("error: ")+terr.Error())
				} else {
					_ = runWithConfig(args, env, configPath, true)
				}
			}
		}
		if err != nil {
			fmt.Fprintln(env.Stdout)
			return 0
		}
	}
}
