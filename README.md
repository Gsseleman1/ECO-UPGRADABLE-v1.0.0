# PopDeploy

> **Rebrand note:** The platform formerly known as **ECO UPGRADABLE** is now **PopDeploy**. Internal identifiers are intentionally unchanged for backward compatibility: environment variables (`ECO_*`), the `eco_pat_` token prefix, `X-Eco-*` webhook headers, API routes, database tables/migrations, Go module and pnpm package names, and the legacy `eco-cli` binary (still built by `make build-cli` alongside `popdeploy`, with identical commands and flags).

> **Status: Production v1.0.0+ (Upgrades 1–9 Hardened)** — Live at [popdeploy.dev](https://popdeploy.dev) with real Postgres (Neon), Cloudflare Workers & R2, Resend email, GitHub & Google OAuth 2.0, Stripe & Flutterwave billing, Vercel & Supabase Migration Engine, and full security hardening (SSRF IP guard, brute-force lockout, body limits, HSTS/CSP, RBAC/IDOR enforcement).

Cloudflare-first unified cloud platform combining a Supabase-style data & identity experience with a Vercel-style edge deployment & upgrade workflow.

## Architecture

PopDeploy is a **modular-monolith** control plane paired with a **Cloudflare-first** data plane:

```
            ┌──────────────────────┐        ┌──────────────────────────┐
 Developers │  apps/console        │        │  popdeploy (v0.10.0)        │
 ──────────►│  Next.js App Router  │        │  + examples/             │
            └──────────┬───────────┘        └────────────┬─────────────┘
                       │  REST /api/v1 (JWT or PAT)      │
            ┌──────────▼─────────────────────────────────▼─────────────┐
            │  services/control-plane — Go modular monolith            │
            │  identity · orgs · projects · deployments · storage (R2) │
            │  databases · upgrades · env vars · webhooks · git/PR     │
            │  jobs · observability · metering · billing · regions     │
            └──────┬───────────────┬────────────────┬─────────────────┘
                   │               │                │
            Postgres 17         Redis 7       NATS 2 JetStream        Cloudflare edge
            (state, migrations) (rate limits) (async jobs, DLQ)       (Workers/Pages/R2)
```

- `services/control-plane` — Go HTTP API. Uses Postgres 17 via `pgx/v5` when `DATABASE_URL` is reachable, otherwise a pre-seeded in-memory store; NATS JetStream job bus with in-process fallback.
- `apps/console` — Next.js developer console: Overview with the Getting Started checklist, Deployments & PR previews, Storage, Databases & backups, Env vars, Upgrades, Usage & Billing, Identity, Audit, Settings (PATs, Git, region policy). Demo Mode fallback when the API is offline.
- `packages/shared-types` — shared TypeScript API contracts.
- `examples/hello-eco-worker` — runnable sample Worker with `eco.json` and `deploy.sh`.
- `migrations/` (`001`–`012`), `seeds/demo_seed.sql`, `docker-compose.yml`.

Details: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Feature matrix (Batches 1–9)

| Area | Capabilities | Batch |
|---|---|---|
| Foundation | pnpm + Turborepo monorepo, Docker Compose, migrations 001–005, demo seed, ADRs 0001–0003 | 1 |
| Identity & RBAC | JWT login, orgs, members, roles `viewer < developer < admin < owner`, projects | 1 |
| Deployments | Workers/Pages deployments, rollback, async jobs | 1–2 |
| Storage | R2 buckets, objects, SigV4 presigned PUT/GET, CORS, public access, bucket usage | 1–3 |
| Databases | Postgres 17 provisioning, pause/resume, branching, deletion | 1–4 |
| Upgrade Engine | Preflight checks, canary & blue-green staged rollouts, pause/advance/rollback, release catalog | 1–2, 5 |
| Jobs | Persisted jobs, retries, dead-letter queue | 2, 3, 6 |
| popdeploy | Login, deploy, db, storage, env, upgrade, logs, webhooks, jobs, audit, interactive shell | 3–9 |
| Observability | Structured logs, metrics JSON, Prometheus `/metrics` | 4 |
| Webhooks | Outbound signed event notifications, deliveries, test sends | 4 |
| Console auth | Sign-in page, session persistence, demo personas | 5 |
| Env vars & secrets | AES-256-GCM encryption, reveal with audit + rate limit, key ring & rotation | 5–6 |
| Audit log | Org & project audit trails with filters | 5 |
| Cloudflare adapters | Credential-safe `stub`/`live` R2 and deployment adapters | 6 |
| Usage metering | Project/org usage, custom events, `/usage` | 3, 6 |
| Hardening | Password auth (bcrypt), Personal Access Tokens, security headers, API rate limiting | 7 |
| DB backups | Backup & restore records | 7 |
| Git & PR previews | Repo connections, HMAC-verified Git webhooks, push auto-deploy, PR preview environments | 7 |
| Billing | Plans, subscriptions, quota utilization, itemized invoices, mark paid | 8 |
| Multi-region | Region catalog, project region policy, data residency enforcement, ADR 0004 | 8 |
| Developer experience | Getting Started checklist, `examples/hello-eco-worker`, `popdeploy init`, docs suite | 9 |

## 5-minute local quickstart

```bash
pnpm install
make build-cli
(cd services/control-plane && go run ./cmd/server) &          # :8080, in-memory demo mode
pnpm --filter @eco/console dev &                              # :3000

export PATH="$PWD/services/control-plane/bin:$PATH"
popdeploy login --email gidion@acmecloud.dev --api http://localhost:8080
cd examples/hello-eco-worker && ./deploy.sh --dry-run && ./deploy.sh
```

Full guide: [docs/QUICKSTART.md](docs/QUICKSTART.md).

## Infrastructure: Docker Compose or bare metal

```bash
# Docker Compose
docker compose up -d
export DATABASE_URL=postgres://eco:eco_dev_password@localhost:5432/eco_upgradable?sslmode=disable
export NATS_URL=nats://localhost:4222 REDIS_URL=redis://localhost:6379

# Bare metal: run Postgres 17, Redis 7 and nats-server -js natively, then
make migrate && make seed
```

`make dev` starts infrastructure, the control plane and the console together (requires Docker).

## popdeploy highlights (v0.10.0)

```bash
popdeploy login --email gidion@acmecloud.dev
popdeploy init                                   # scaffold eco.json (new in 0.10.0)
popdeploy deploy --project prj_edge_01 --wait
popdeploy db create --project prj_edge_01 --name primary --wait
popdeploy storage bucket create --project prj_edge_01 --name assets
popdeploy env set --project prj_edge_01 --key API_GREETING --value "Hello"
popdeploy upgrade preflight --project prj_edge_01 --target 2.5.0
popdeploy billing status --org org_acme_01
popdeploy regions list --jurisdiction EU
popdeploy interactive
```

All commands: [docs/CLI.md](docs/CLI.md).

## Documentation

| Document | Contents |
|---|---|
| [docs/QUICKSTART.md](docs/QUICKSTART.md) | Zero to first deployment |
| [docs/API.md](docs/API.md) | Control plane REST API reference (all routes) |
| [docs/CLI.md](docs/CLI.md) | popdeploy v0.10.0 command reference |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Architecture, multi-region & hybrid topology |
| [docs/STATUS.md](docs/STATUS.md) | Batch-by-batch status, verification matrix, Phase 2 checklist |
| [examples/hello-eco-worker](examples/hello-eco-worker/README.md) | Sample Worker & deploy script |

ADRs: [0001 Modular monolith control plane](docs/adr/0001-modular-monolith-control-plane.md) · [0002 Cloudflare-first data plane](docs/adr/0002-cloudflare-first-data-plane.md) · [0003 Upgrade engine architecture](docs/adr/0003-upgrade-engine-architecture.md) · [0004 Multi-region & hybrid topology](docs/adrs/0004-multi-region-and-hybrid-topology.md)

## Configuration

See [`.env.example`](.env.example). Key variables:

| Variable | Default | Purpose |
|---|---|---|
| `DATABASE_URL` | empty | Postgres 17 DSN; in-memory store when empty/unreachable |
| `NATS_URL` | empty | NATS JetStream URL; in-process job bus fallback |
| `REDIS_URL` | empty | Redis for distributed API rate limiting; in-memory fallback |
| `JWT_SECRET` | dev secret | HS256 signing secret — change outside local development |
| `R2_MODE` | `stub` | `stub` or `live` Cloudflare R2 |
| `CLOUDFLARE_DEPLOY_MODE` | `stub` | `stub` or `live` Workers/Pages deployments |
| `WEBHOOK_MODE` | `stub` | Outbound webhook delivery mode |
| `ECO_ENCRYPTION_KEY` / `ECO_ENCRYPTION_KEYS` | dev placeholder | Env var encryption key / versioned key ring |
| `ECO_API_RATE_LIMIT` | `300` | API requests per minute per actor/IP (0 disables) |
| `ECO_REVEAL_RATE_LIMIT` | `5` | Secret reveals per user per project per minute |
| `NEXT_PUBLIC_API_URL` | `http://localhost:8080` | Console → control plane URL |

## Production & Operations Guides (`v1.0.0`)

- [`docs/PRODUCTION.md`](./docs/PRODUCTION.md) — Complete production cutover & operations checklist (secrets, TLS, Postgres 17 HA & tenant isolation, Redis/NATS, alerting, zero-downtime upgrades, Go/No-Go table)
- [`docs/CLOUDFLARE_LIVE.md`](./docs/CLOUDFLARE_LIVE.md) — Live Cloudflare R2 & Workers/Pages credentials, multi-probe verification, and rollback
- [`docs/PAYMENTS_PRODUCTION.md`](./docs/PAYMENTS_PRODUCTION.md) — Stripe webhook security, 300s replay protection, and durable idempotency
- [`docs/SSO_MFA_SETUP.md`](./docs/SSO_MFA_SETUP.md) — TOTP MFA enrollment, recovery code regeneration, and OIDC/SAML IdP setup
- [`apps/console/e2e/README.md`](./apps/console/e2e/README.md) — Runnable Playwright browser E2E smoke suite
- [`docs/API.md`](./docs/API.md) — Complete 119-route HTTP API reference
- [`docs/CLI.md`](./docs/CLI.md) — `popdeploy v1.0.0` command reference
- [`docs/STATUS.md`](./docs/STATUS.md) — Platform status & verification history

## Verification

```bash
cd services/control-plane
go build ./... && go vet ./... && gofmt -l .
go test -count=1 ./... && go test -race -count=1 ./...
cd ../.. && make build-cli
ECO_INTEGRATION=1 ./scripts/test-integration.sh
examples/hello-eco-worker/deploy.sh --dry-run
pnpm --filter @eco/shared-types typecheck
pnpm --filter @eco/console typecheck && pnpm --filter @eco/console build
ECO_E2E_BASE_URL=http://127.0.0.1:3100 ECO_E2E_DEMO=1 pnpm --filter @eco/console test:e2e
```

## Make targets

```bash
make infra-up / infra-down   # docker compose up/down
make migrate / seed          # apply migrations/*.sql (001–018) / demo seed
make dev                     # infra + control plane (:8080) + console (:3000)
make dev-api / dev-console   # run one of them
make build-cli               # build services/control-plane/bin/popdeploy (and bin/eco-cli)
make test / test-integration # unit tests / ECO_INTEGRATION=1 suite
make build                   # Go build + typecheck + console build
```

## v1.0.0 Production Foundation Highlights

- **119 HTTP routes** across **18 idempotent Postgres 17 migrations (`001`–`018`)** with dual `PostgresStore` and pre-seeded `MemoryStore`.
- **14 Next.js 15 Console pages** verified end-to-end with **7 Playwright Chromium E2E smoke specs** (`apps/console/e2e/smoke.spec.ts`).
- **`popdeploy v1.0.0`** with full TTY/JSON output, interactive shell, bundle deploys, Cloudflare live probes, backup verify & restore dry-run, MFA, billing, and observability retention/pruning.
- **Safe local defaults with live cutover flags:** Cloudflare R2/Workers, tenant Postgres isolation (`schema` / `database`), Stripe payment webhooks, and OIDC/SAML SSO all default to safe local/stub modes and switch cleanly to live production via environment variables documented in [`docs/PRODUCTION.md`](./docs/PRODUCTION.md).
