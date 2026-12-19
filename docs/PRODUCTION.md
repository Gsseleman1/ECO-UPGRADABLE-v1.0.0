# ECO UPGRADABLE — Production Cutover & Operations Checklist (`v1.0.0`)

This guide is the operator-ready checklist for deploying **ECO UPGRADABLE** to production. It covers architecture, secrets, TLS/ingress, Postgres 17 HA & tenant isolation, Redis/NATS clustering, Cloudflare live cutover, payment webhooks, SSO/MFA, durable observability retention, zero-downtime upgrades, and a final Go/No-Go sign-off table.

---

## 1. Architecture Summary

ECO UPGRADABLE is a **modular-monolith control plane** paired with a **Cloudflare-first data plane**:

- **Control Plane (`services/control-plane`):** Single Go binary (`cmd/server`) exposing **119 HTTP routes** across identity/RBAC/MFA/SSO, projects, deployments/bundles, R2 storage, managed Postgres & backups, background jobs, upgrade engine, webhooks, durable observability, usage metering, encrypted env vars, Git previews, billing/payments, regions/placement, and audit logs.
- **Primary Database:** PostgreSQL 17 (`migrations/001_*.sql` through `018_observability_retention.sql`, all idempotent).
- **Rate Limiting & Cache:** Redis 8 (distributed API rate limiter with safe in-memory fallback).
- **Async Job Bus:** NATS JetStream (`ECO_JOBS` stream + `ECO_JOBS_DLQ` dead-letter stream).
- **Console UI (`apps/console`):** Next.js 15 App Router (14 routes, static/SSR ready, Playwright E2E verified).
- **Data Plane:** Cloudflare Workers/Pages + Cloudflare R2 (default `stub` for local/CI; switchable to `live`).

---

## 2. Required Production Environment Variables & Secrets

Never run production with default placeholder secrets. Store all secrets in a secret manager (Vault, AWS Secrets Manager, GCP Secret Manager, or Kubernetes ExternalSecrets).

| Variable | Required in Prod | Guidance |
|---|---|---|
| `ENV` | Yes | Set to `production`. |
| `PORT` | Optional | Default `8080`. |
| `DATABASE_URL` | Yes | Postgres 17 DSN with `sslmode=require` or `verify-full`. |
| `REDIS_URL` | Yes | Redis 8 TLS URL (`rediss://...`) for distributed rate limiting. |
| `NATS_URL` | Yes | NATS JetStream cluster URL(s) with TLS + credentials/NKeys. |
| `JWT_SECRET` | Yes | Random >= 32-byte secret (`openssl rand -hex 32`). Never leave the dev placeholder. |
| `ECO_ENCRYPTION_KEYS` | Yes | Versioned AES-256-GCM key ring: `v2:<64-hex>,v1:<64-hex>` (first key is primary). |
| `CORS_ALLOWED_ORIGINS` | Yes | Exact HTTPS Console origin(s), e.g. `https://console.example.com`. Never `*`. |
| `ECO_API_RATE_LIMIT` | Recommended | Default `300` req/min per actor/IP. Tune to expected traffic. |
| `ECO_REVEAL_RATE_LIMIT` | Recommended | Default `5` secret reveals/min per user/project. |
| `CLOUDFLARE_R2_MODE` | Yes (live) | `live` (requires `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`, `R2_ENDPOINT`). |
| `CLOUDFLARE_DEPLOY_MODE` | Yes (live) | `live` (requires `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN`). |
| `ECO_DB_PROVISION_MODE` | Yes (live) | `postgres` for real tenant provisioning; `stub` for sandbox. |
| `ECO_DB_ISOLATION_MODE` | Yes | `schema` (default) or `database` (strongest per-tenant DB + role isolation). |
| `ECO_TENANT_DATABASE_URL` | Recommended | Dedicated Postgres cluster DSN for tenant DBs (defaults to `DATABASE_URL`). |
| `ECO_BACKUP_DIR` | Yes | Persistent volume path for physical/logical backup artifacts. |
| `PAYMENT_MODE` | Yes (live) | `stripe_stub` or `live` with real Stripe webhook signing secret. |
| `ECO_PAYMENT_WEBHOOK_SECRET` | Yes | Stripe webhook signing secret (`whsec_...`). Never leave dev placeholder. |
| `ECO_LOG_RETENTION_DAYS` | Recommended | Default `30` (per-org overrides in `observability_retention_policies`). |
| `ECO_METRIC_RETENTION_DAYS` | Recommended | Default `90`. |
| `ECO_OBSERVABILITY_AUTO_PRUNE` | Recommended | Default `true` (background pruner goroutine). |
| `NEXT_PUBLIC_API_URL` | Yes (Console) | Public HTTPS URL of the control plane, e.g. `https://api.example.com`. |

### Encryption KeyRing Rotation Procedure (`ECO_ENCRYPTION_KEYS`)
1. Generate a new 32-byte hex key: `openssl rand -hex 32`.
2. Prepend it as the new primary version while retaining old keys for decryption:
   `ECO_ENCRYPTION_KEYS="v2:<new-64-hex>,v1:<old-64-hex>"`.
3. Rolling-restart the control plane; verify `env_var_encryption_configured` logs `primary_key_version=v2`.
4. Rotate project secrets via `POST /api/v1/projects/{projectId}/env-vars/rotate` (or `eco-cli env rotate`).
5. Confirm via `GET /api/v1/projects/{projectId}/env-vars/key-status` that zero rows remain on `v1`, then remove `v1` from `ECO_ENCRYPTION_KEYS`.

---

## 3. TLS, Reverse Proxy / Ingress, CORS & Security Headers

- Terminate **TLS 1.2/1.3** at your edge proxy / ingress (Cloudflare Tunnel, ALB, NGINX, Envoy, or Caddy) with automatic certificate renewal (ACME / ACM / Cloudflare Origin CA).
- Forward `X-Forwarded-For` and `X-Request-Id` headers; the control plane preserves/generates `X-Request-Id` and emits security headers (`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Content-Security-Policy`) via `middleware.SecurityHeaders`.
- Restrict `CORS_ALLOWED_ORIGINS` strictly to your production Console domain(s).
- Do **not** expose `GET /metrics` on the public internet; restrict `/metrics` at the ingress to your Prometheus / VPC scraper CIDR.
- Expose `GET /healthz` (liveness) and `GET /readyz` (readiness — verifies Postgres connectivity) to your load balancer health checks.

---

## 4. PostgreSQL 17 HA, Tenant Isolation & Disaster Recovery

### High Availability
- Run PostgreSQL 17 in a managed HA topology (primary + synchronous/async standby across AZs, e.g. RDS Multi-AZ, Cloud SQL HA, Crunchy/CloudNativePG, or Patroni).
- Apply all migrations `migrations/001_*.sql` through `migrations/018_observability_retention.sql` before starting new control-plane replicas; every migration is idempotent.

### Tenant Isolation Mode Selection (`ECO_DB_ISOLATION_MODE`)
- `schema`: Creates isolated per-tenant schemas on the tenant Postgres cluster. Lowest overhead; ideal for high-density multi-tenant dev/staging.
- `database`: Provisions a dedicated Postgres database (`eco_db_<id>`) and least-privilege role (`eco_role_<id>`) per tenant instance, revoking `PUBLIC` access and tearing down cleanly on delete. **Recommended for production multi-tenancy.**
- `dedicated_cluster_stub`: Metadata contract for future dedicated per-tenant cluster provisioning.

### Physical Backups, Verification & PITR Runbook
1. Configure `ECO_BACKUP_DIR` on durable, encrypted storage (or replicate to encrypted R2/S3 with object lock).
2. Schedule periodic backups via `POST /api/v1/projects/{projectId}/databases/{dbId}/backups` (supports `logical_sql` and `pg_basebackup_stub` formats plus per-backup `retention_days`).
3. Verify backup integrity regularly:
   - `POST .../backups/{backupId}/verify` (SHA-256 checksum & artifact validation)
   - `POST .../backups/{backupId}/restore-dry-run` (or `eco-cli db restore-dry-run`) — non-destructive dry-run validation of backup restorability without mutating production data.
4. Pair logical/per-tenant backups with cluster-level WAL archiving (e.g. `pgBackRest` or managed PITR) for sub-minute RPO across the control-plane database.

---

## 5. Redis HA & NATS JetStream Clustering + DLQ Monitoring

- **Redis 8:** Run Redis Sentinel or Redis Cluster with TLS + AUTH (`rediss://`). If Redis is transiently unreachable, the API rate limiter fails open to in-process memory so traffic is not dropped, while logging warnings.
- **NATS JetStream:** Run a 3-node or 5-node JetStream cluster with persistent SSD file storage and TLS + NKey auth.
- **Dead-Letter Queue (`ECO_JOBS_DLQ`):** Monitor `eco_jobs_total{status="dead_lettered"}` from `/metrics` and alert immediately when `> 0`. Inspect failed job payloads and replay after fixing the root cause.

---

## 6. Live Integrations Cutover

- **Cloudflare Live Cutover (R2 & Workers):** Follow [`docs/CLOUDFLARE_LIVE.md`](./CLOUDFLARE_LIVE.md) — set least-privilege API token scopes, run `POST /api/v1/system/cloudflare/verify` (or `eco-cli cloudflare verify`) to confirm all 3 read-only probes (`token_verify`, `r2_buckets_probe`, `workers_scripts_probe`) pass with `ready_for_live: true`, and keep the stub rollback command handy.
- **Payment Processor & Stripe Webhooks:** Follow [`docs/PAYMENTS_PRODUCTION.md`](./PAYMENTS_PRODUCTION.md) — configure `ECO_PAYMENT_WEBHOOK_SECRET`, verify HMAC-SHA256 + 300s timestamp replay protection (`401 webhook_timestamp_expired`), and confirm durable `payment_webhook_events` idempotency (`200 already_processed`).
- **SSO & MFA Hardening:** Follow [`docs/SSO_MFA_SETUP.md`](./SSO_MFA_SETUP.md) — enroll admin TOTP MFA, test login-time `401 mfa_required` and recovery code regeneration (`POST /api/v1/auth/mfa/recovery-codes/regenerate`), configure Okta/Entra/Google Workspace OIDC/SAML, and test `sso_enforced` (`403`) before rolling out org-wide.

---

## 7. Durable Observability Retention, Metrics & Alerting

- **Per-Org Retention Policies:** Configure via Console `/settings` (**Observability Retention Policy**), `PUT /api/v1/orgs/{orgId}/observability/retention`, or `eco-cli observability retention --org <orgId> --set --log-days 30 --metric-days 90 --auto-prune true`.
- **Background Auto-Pruner:** Enabled by default (`ECO_OBSERVABILITY_AUTO_PRUNE=true`). Periodically prunes expired `observability_logs` and `observability_metric_rollups` for every org with `auto_prune_enabled=true` and updates `last_pruned_at`. Manual pruning is always available via `POST /api/v1/orgs/{orgId}/observability/prune` or `eco-cli observability prune`.
- **Prometheus Scraping:** Scrape `GET /metrics` on a 15–30s interval from an internal Prometheus/VictoriaMetrics instance.
- **Recommended Alerting Thresholds:**
  - HTTP 5xx rate `> 1%` over 5 minutes
  - HTTP p95 latency `> 500ms` over 5 minutes
  - `/readyz` non-200 for `> 30s`
  - `eco_jobs_total{status="dead_lettered"}` increase `> 0`
  - Postgres connection pool utilization `> 80%` or replication lag `> 5s`
  - Backup verify / `restore-dry-run` failure

---

## 8. Zero-Downtime Deployment & Upgrade Checklist

1. **Preflight:** Run `POST /api/v1/projects/{projectId}/upgrades/preflight` (or `eco-cli upgrade preflight`) and verify zero blocking checks.
2. **Database Migrations:** Apply any new idempotent `migrations/*.sql` files *before* rolling new control-plane instances (expand-and-contract pattern).
3. **Canary Rollout:** Roll out 1 control-plane replica first; verify `/healthz`, `/readyz`, error rates, and p95 latency for 10–15 minutes.
4. **Full Rollout & Graceful Shutdown:** Control plane handles `SIGINT`/`SIGTERM` gracefully — drains in-flight HTTP requests, stops job workers & retention pruner, and flushes pending durable observability logs & metric rollups before exiting.
5. **Rollback:** Keep the previous container image tag and `ECO_ENCRYPTION_KEYS` previous key versions ready for instant rollback; use `POST /api/v1/projects/{projectId}/upgrades/{runId}/rollback` for staged platform upgrades.

---

## 9. Pre-Launch Go / No-Go Sign-Off Table

| Area | Verification Check | Owner | Status |
|---|---|---|---|
| Secrets & Crypto | `JWT_SECRET`, `ECO_ENCRYPTION_KEYS`, `ECO_PAYMENT_WEBHOOK_SECRET` rotated off dev placeholders | Platform Eng | [ ] |
| TLS & Network | HTTPS enforced, `CORS_ALLOWED_ORIGINS` locked down, `/metrics` restricted to internal VPC | Infra / SecOps | [ ] |
| Database & Backups | Postgres 17 HA up, migrations `001`–`018` applied, `ECO_DB_ISOLATION_MODE=database`, `restore-dry-run` green | DBA / Platform | [ ] |
| Redis & NATS | Redis 8 TLS + NATS JetStream cluster healthy, `ECO_JOBS_DLQ` alert wired | Infra | [ ] |
| Cloudflare Live | `POST /api/v1/system/cloudflare/verify` returns `ready_for_live: true` across all 3 probes | Platform Eng | [ ] |
| Payments | Stripe webhook endpoint registered, signature & idempotency verified | Billing / Eng | [ ] |
| Identity & Access | Admin MFA enrolled, recovery codes stored, IdP SSO tested | Security | [ ] |
| Observability | Prometheus scraping `/metrics`, retention policy set, auto-pruner active | SRE | [ ] |
| Automated Checks | `go test -race`, `ECO_INTEGRATION=1 ./scripts/test-integration.sh`, `next build`, and Playwright `test:e2e` all green | QA / Eng | [ ] |
