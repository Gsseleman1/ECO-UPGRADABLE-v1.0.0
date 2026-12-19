# ECO UPGRADABLE — System Architecture

ECO UPGRADABLE is a Cloudflare-first unified cloud platform engineered as a **modular-monolith Go control plane** paired with a **Next.js App Router developer console**, a **Go CLI (`eco-cli`)**, and a **global edge + regional stateful data plane**.

---

## 1. High-Level Topology

```
                          ┌──────────────────────────────────────────┐
                          │   Clients: Console (Next.js) / eco-cli   │
                          │   / Git Webhooks / External APIs         │
                          └────────────────────┬─────────────────────┘
                                               │ HTTPS + JWT / PAT (eco_pat_*)
                                               ▼
┌────────────────────────────────────────────────────────────────────────────────────┐
│                    Go Control Plane (Modular Monolith :8080)                       │
│  Middleware: RequestID -> CORS -> SecurityHeaders -> Recover -> Logger ->          │
│              RateLimiter (Redis/Mem) -> Observability -> Usage Metering            │
├──────────────┬───────────────┬──────────────┬──────────────┬───────────────────────┤
│ identity     │ deployments   │ databases    │ storage (R2) │ upgrades              │
│ orgs/projects│ gitint/PRs    │ backups/PITR │ envvars(GCM) │ webhooks / audit      │
│ billing      │ regions       │ jobs (async) │ metering     │ observability (/metrics)
└──────┬───────┴───────┬───────┴──────┬───────┴──────┬───────┴───────────────────────┘
       │               │              │              │
       ▼               ▼              ▼              ▼
┌──────────────┐ ┌───────────┐ ┌─────────────┐ ┌─────────────────────────────────────┐
│ Postgres 17  │ │  Redis 7  │ │   NATS 2    │ │        Data Plane Adapters          │
│ (pgx/v5)     │ │ RateLimit │ │  JetStream  │ │ • Cloudflare Workers / Pages / R2   │
│ Migrations   │ │ & Cache   │ │  eco.jobs.> │ │ • Regional Postgres (US/EU/AF/APAC) │
│ 001..012     │ │           │ │  DLQ + Ack  │ │ • Hybrid / BYOC Cell Agents         │
└──────────────┘ └───────────┘ └─────────────┘ └─────────────────────────────────────┘
```

```mermaid
flowchart LR
  UI[Next.js Console / eco-cli] --> API[Go Control Plane API]
  Git[GitHub / GitLab / Origin] -->|HMAC-SHA256| API
  API --> PG[(Postgres 17)]
  API --> Redis[(Redis 7)]
  API --> NATS[(NATS JetStream)]
  NATS --> Workers[Async Job Workers + DLQ]
  API --> CF[Cloudflare Edge: Workers / Pages / R2]
  Workers --> RegDB[Regional Postgres & Backups]
  Workers --> Hybrid[Hybrid / BYOC Cell Agents]
```

---

## 2. Control Plane vs. Data Plane Boundaries

- **Control Plane (`services/control-plane`):** Owns identity, RBAC (`viewer < developer < admin < owner`), Personal Access Tokens (`eco_pat_*`), organization & project lifecycle, declarative deployment orchestration, R2 bucket & lifecycle configuration, Postgres lifecycle/branching/backups, encrypted environment variables, upgrade rollout orchestration, webhook delivery, usage metering, billing/invoicing, and regional residency enforcement.
- **Data Plane:** Serves end-user traffic directly on Cloudflare Workers, Pages, and R2 (with optional jurisdiction routing) and connects applications directly to regional Postgres 17 instances. Control-plane outages do not interrupt already-deployed edge workloads or running databases.
- **Dual-Backend Store (`internal/store`):** Every domain operation runs against a single `store.Store` interface backed by Postgres 17 (`pgx/v5`) in production/integration and a thread-safe seeded `MemoryStore` for zero-dependency local development and unit tests.

---

## 3. Core Subsystems

### 3.1 Security, Identity & Encryption Key Ring
- **Authentication:** HS256 JWT sessions (`POST /api/v1/auth/login`, `/register`, password hashing via bcrypt) and revocable SHA-256 hashed Personal Access Tokens (`eco_pat_*`) with optional expiry and `last_used_at` tracking.
- **HTTP Hardening:** Configurable CORS, `X-Request-Id`, panic recovery, security headers (`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Permissions-Policy`, `Content-Security-Policy`), and Redis-backed (with in-memory fallback) sliding-window rate limiting.
- **Encryption Key Ring (`internal/envvars`):** Project environment variables are encrypted at rest with AES-256-GCM using versioned keys (`v1:...`, `v2:...`). Supports zero-downtime key rotation (`POST .../env-vars/rotate`), rate-limited secret reveals, and mandatory audit logging of both successful and denied (`403`) reveal attempts.

### 3.2 Durable Async Jobs (NATS JetStream)
- Long-running operations (database provisioning, branching, pausing/resuming, staged upgrades, backup creation/restore) enqueue durable jobs onto NATS JetStream (`eco.jobs.>`) with persisted state in the `jobs` table.
- Supports configurable max attempts, exponential backoff retries, idempotent execution, and dead-letter queue (`dead_letter`) inspection + manual retry from both the Console and `eco-cli`.

### 3.3 Git Integration & PR Preview Pipeline
- Projects connect to GitHub, GitLab, or Origin repositories (`PUT /api/v1/projects/{projectId}/git`) with generated HMAC-SHA256 webhook secrets.
- Incoming webhooks (`POST /api/v1/webhooks/git/{projectId}`) verify `X-Hub-Signature-256` / `X-Eco-Git-Signature`:
  - `push` to `default_branch` triggers a production deployment.
  - `pull_request` `opened` / `synchronize` provisions an isolated PR preview (`https://pr-<n>-<slug>.pages.dev`) and records `deployment.preview_created` usage.
  - `pull_request` `closed` archives active PR previews.

### 3.4 Usage Metering & Billing Engine
- `internal/metering` records fine-grained `usage_events` per org/project/meter across deployments, previews, R2 operations, databases, backups, upgrades, webhooks, and secret reveals.
- `internal/billing` layers structured pricing plans (`free` $0, `pro` $29/mo, `enterprise` $299/mo), org subscriptions (`org_subscriptions`), real-time quota utilization & soft warnings (`ok | warning | exceeded`), itemized invoice generation (`INV-YYYYMM-XXXX`) combining monthly base + per-meter overages, and payment settlement (`mark-paid`) with full audit trails.

### 3.5 Multi-Region & Hybrid Readiness
- `internal/regions` exposes the region catalog (`global-edge`, `us-east`, `eu-west`, `af-south`, `ap-south`) with provider, jurisdiction, capabilities, and latency tier.
- Project region policies (`primary_region`, `data_residency`) are enforced at both policy update time and stateful resource provisioning time (Postgres databases & R2 buckets), returning `400 residency_violation` on mismatch. See [ADR-0004](./adrs/0004-multi-region-and-hybrid-topology.md) for the full regional cell and BYOC hybrid roadmap.
