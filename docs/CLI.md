# PopDeploy CLI (popdeploy) v1.0.0 — Command Reference

`popdeploy` is the command-line client for the PopDeploy control plane (Developer Preview release).

```bash
make build-cli                      # builds services/control-plane/bin/popdeploy (and bin/eco-cli)
export PATH="$PWD/services/control-plane/bin:$PATH"
popdeploy --version                   # PopDeploy CLI (popdeploy) v1.0.0
popdeploy --help
popdeploy <command> --help
```

## Global flags & environment

| Flag / variable | Purpose |
|---|---|
| `--config <path>` | Config file (default `$ECO_CONFIG_PATH`, then `~/.eco/config.json`, 0600) |
| `--no-color` / `NO_COLOR` | Disable ANSI colors |
| `ECO_API_URL` | Default control plane URL for `login` (default `http://localhost:8080`) |
| `--json` (most commands) | Machine-readable JSON output for scripting |

Exit codes: `0` success, `1` error, `2` usage error, `3` upgrade preflight blocked.

## Authentication

```bash
popdeploy login --email gidion@acmecloud.dev [--name "Gidion"] [--api http://localhost:8080]
popdeploy whoami [--json]
popdeploy logout
popdeploy tokens list [--json]
```

`login` stores the session JWT in the config file. Personal Access Tokens (`eco_pat_…`) can be created in the console (`/settings`) or via `POST /api/v1/auth/tokens`.

## Scaffolding (new in v1.0.0)

```bash
popdeploy init [--name <name>] [--target workers|pages] [--region <region>] [--dir <path>] [--force] [--print] [--json]
```

Writes a starter `eco.json` manifest into the current directory (or `--dir`). The project name defaults to the directory name and is normalized to lowercase-kebab-case. `--print` prints the manifest without writing; `--force` overwrites an existing `eco.json`.

```json
{
  "name": "hello-eco-worker",
  "target": "workers",
  "region": "global-edge",
  "entry": "src/index.ts",
  "env_required": ["API_GREETING"],
  "storage_buckets": ["assets"],
  "databases": ["primary"]
}
```

## Organizations & Projects

```bash
popdeploy orgs list [--json]
popdeploy projects list --org <orgId> [--json]
```

## Deployments

```bash
popdeploy deploy --project <projectId> [--branch main] [--commit <sha>] [--env production|preview] \
  [--target workers|pages] [--wait] [--timeout 2m] [--json]
```

## Databases & Backups

```bash
popdeploy db list --project <projectId> [--json]
popdeploy db create --project <projectId> --name <name> [--region <region>] [--tier nano|micro|small|medium] [--pooling=true] [--wait] [--json]
popdeploy db backups --project <projectId> --db <dbId> [--json]
```

## Storage (R2)

```bash
popdeploy storage bucket create --project <projectId> --name <name> [--jurisdiction auto|eu|fedramp] [--public=false] [--json]
```

## Environment Variables

```bash
popdeploy env list --project <projectId> [--env production|preview|development|all] [--json]
popdeploy env set --project <projectId> --key <KEY> --value <VALUE> [--env production] [--secret[=false]] [--description <text>] [--json]
popdeploy env delete --project <projectId> --id <envVarId>
```

## Upgrade Engine

```bash
popdeploy upgrade preflight --project <projectId> --target <version> [--json]   # exit code 3 if blocked
popdeploy upgrade releases [--json]
```

## Git Integration

```bash
popdeploy git status --project <projectId> [--json]
```

## Observability, Webhooks & Jobs

```bash
popdeploy logs --project <projectId> [--level info|warn|error] [--component <name>] [--q <search>] [--limit 50] [--json]
popdeploy webhooks list --project <projectId> [--json]
popdeploy jobs list --project <projectId> [--status queued|running|completed|failed|dead_letter] [--json]
```

## Billing & Regions

```bash
popdeploy billing status --org <orgId> [--json]
popdeploy billing invoices --org <orgId> [--json]
popdeploy regions list [--capability <capability>] [--jurisdiction <jurisdiction>] [--json]
```

## Audit Logs

```bash
popdeploy audit --org <orgId> [--action <action>] [--resource-type <type>] [--actor <email>] [--limit <n>] [--json]
popdeploy audit --project <projectId> [same filters]
```
`--action 'upgrade.*'` matches by prefix (e.g. `upgrade.preflight`, `upgrade.applied`).

## Interactive shell

```bash
popdeploy interactive     # alias: popdeploy shell
eco> whoami
eco> projects list org_acme_01
eco> deploy prj_edge_01
eco> exit
```

The shell accepts positional shorthand for common commands and supports `help` and `exit`.

## Scripting with `--json`

```bash
# Project IDs in an org
popdeploy projects list --org org_acme_01 --json | jq -r '.projects[].id'

# Is the latest deployment ready?
popdeploy deploy --project prj_edge_01 --wait --json | jq -r '.status'

# Count dead-lettered jobs
popdeploy jobs list --project prj_edge_01 --status dead_letter --json | jq '.jobs | length'

# Current plan
popdeploy billing status --org org_acme_01 --json | jq -r '.plan.id'

# EU regions that support Postgres
popdeploy regions list --jurisdiction EU --capability postgres --json | jq -r '.regions[].code'

# Use a separate config (e.g. CI with its own credentials)
popdeploy --config ./ci-eco.json login --email ci@example.com --api "$ECO_API_URL"
```

## End-to-end example

See [`examples/hello-eco-worker`](../examples/hello-eco-worker/README.md) and its `deploy.sh`, and the [Quickstart](QUICKSTART.md).

---

## Phase 2 Commands (`popdeploy v1.0.0`)

### Bundle Upload Deploys
```bash
popdeploy deploy --project prj_edge_01 --bundle ./examples/hello-eco-worker [--wait] [--json]
```

### Cloudflare Adapter Verification
```bash
popdeploy cloudflare status [--json]
popdeploy cloudflare verify [--json]
```

### WAL Backup Verification & Regional Placement
```bash
popdeploy db backup-verify --project prj_edge_01 --db <dbId> --backup <backupId> [--json]
popdeploy placement recommend --project prj_edge_01 --workload postgres|r2|workers [--json]
```

### Scoped PATs, MFA & Billing Checkout
```bash
popdeploy tokens create --name "ci-deploy" --scopes "read:projects,write:deployments" [--json]
popdeploy mfa status [--json]
popdeploy mfa enroll [--json]
popdeploy mfa verify --code <6-digit-or-recovery-code> [--json]
popdeploy billing checkout --org org_acme_01 --invoice <invoiceId> [--complete-stub] [--json]
```

### Durable Observability
```bash
popdeploy logs --project prj_edge_01 --history [--level debug|info|warn|error] [--component <name>] [--q <search>] [--limit 50] [--json]
popdeploy observability metrics [--history] [--limit 24] [--json]
popdeploy observability snapshot [--json]
```

## Production Batch 2 Commands (`v1.0.0`)

```bash
# View per-org observability retention policy
popdeploy observability retention --org org_acme_01

# Update log/metric retention windows & auto-prune schedule
popdeploy observability retention --org org_acme_01 --set --log-days 30 --metric-days 90 --auto-prune true --interval 60

# Manually prune expired logs and metric rollups for an org
popdeploy observability prune --org org_acme_01

# Run a non-destructive restore dry-run on a database backup
popdeploy db restore-dry-run --project prj_edge_01 --db db_pg_01 --backup bkp_01
```
