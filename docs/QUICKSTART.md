# PopDeploy — Quickstart (zero to first deployment)

This guide takes a brand-new engineer from a fresh checkout to a deployed sample Worker, then through logs, usage, billing and an upgrade preflight. Times assume dependencies are already installed (Go 1.22+, Node 20+, pnpm 10+).

## 1. Get the infrastructure (≈1 min)

**Option A — Docker Compose**

```bash
docker compose up -d          # Postgres 17, Redis 7, NATS 2 JetStream
```

**Option B — bare metal (no Docker)**

```bash
# Postgres 17 (example: a local cluster on port 5432)
pg_ctl -D /path/to/pgdata -o "-p 5432" start
createdb -h 127.0.0.1 eco_upgradable   # user "eco" / password "eco_dev_password" as in .env.example
for f in migrations/*.sql; do psql "$DATABASE_URL" -f "$f"; done
psql "$DATABASE_URL" -f seeds/demo_seed.sql

redis-server --port 6379 &
nats-server -js -p 4222 &
```

**Option C — zero dependencies (in-memory dev mode)**

Skip infrastructure entirely. With `DATABASE_URL` unset or unreachable the control plane uses a pre-seeded in-memory store, and without `NATS_URL` it uses the in-process job bus.

## 2. Start the control plane and console (≈1 min)

```bash
cp .env.example .env          # optional; edit DATABASE_URL / NATS_URL if needed
pnpm install

# terminal 1
cd services/control-plane && go run ./cmd/server      # http://localhost:8080
# terminal 2
pnpm --filter @eco/console dev                        # http://localhost:3000
```

Check the API:

```bash
curl -s http://localhost:8080/healthz
# {"backend":"memory","service":"eco-control-plane","status":"ok"}
```

Open `http://localhost:3000/login` and sign in as the demo owner `gidion@acmecloud.dev` (or click **Continue in Demo Mode**). The **Getting Started** checklist on the Overview page tracks the steps below from live project data.

## 3. Authenticate with popdeploy (≈30 s)

```bash
make build-cli
export PATH="$PWD/services/control-plane/bin:$PATH"
popdeploy --version                                      # popdeploy 0.9.0
popdeploy login --email gidion@acmecloud.dev --api http://localhost:8080
popdeploy whoami
popdeploy orgs list
popdeploy projects list --org org_acme_01                # e.g. prj_edge_01
```

## 4. Deploy `examples/hello-eco-worker` (≈1 min)

```bash
cd examples/hello-eco-worker
./deploy.sh --dry-run                                  # prints every popdeploy command
ECO_API_URL=http://localhost:8080 ECO_PROJECT_ID=prj_edge_01 ./deploy.sh
```

The script logs in, sets the encrypted `API_GREETING` env var, creates the `assets` R2 bucket and the `primary` Postgres 17 database (skipping either if it already exists), deploys to Workers and waits for the job.

Prefer doing it by hand, or scaffold your own project:

```bash
mkdir my-app && cd my-app && popdeploy init               # writes eco.json
popdeploy env set --project prj_edge_01 --key API_GREETING --value "Habari!"
popdeploy storage bucket create --project prj_edge_01 --name assets
popdeploy db create --project prj_edge_01 --name primary --wait
popdeploy deploy --project prj_edge_01 --target workers --wait
```

## 5. Inspect logs, jobs, usage and billing

```bash
popdeploy logs --project prj_edge_01 --limit 10
popdeploy jobs list --project prj_edge_01
popdeploy db list --project prj_edge_01
popdeploy billing status --org org_acme_01
popdeploy billing invoices --org org_acme_01
popdeploy audit --project prj_edge_01 --limit 10
```

In the console: `/deployments`, `/databases`, `/storage`, `/env`, `/usage` (Usage & Billing) and `/audit`.

## 6. Run an upgrade preflight

```bash
popdeploy upgrade releases
popdeploy upgrade preflight --project prj_edge_01 --target 2.5.0
```

The preflight runs structured compatibility checks and is recorded in the project audit log as `upgrade.preflight` (exit code `3` means the upgrade is blocked). In the console, open `/upgrades` to run preflight and start a staged canary or blue-green rollout.

## Next steps

- [API reference](API.md) · [CLI reference](CLI.md) · [Architecture](ARCHITECTURE.md) · [Status](STATUS.md)
- ADRs: [0001 modular monolith](adr/0001-modular-monolith-control-plane.md), [0002 Cloudflare-first data plane](adr/0002-cloudflare-first-data-plane.md), [0003 upgrade engine](adr/0003-upgrade-engine-architecture.md), [0004 multi-region & hybrid topology](adrs/0004-multi-region-and-hybrid-topology.md)
