# PopDeploy — Control Plane API Reference

**Version:** Developer Preview v0.10.0
**Base URL (local):** `http://localhost:8080`

Every route below was checked against the route registrations in
`services/control-plane/internal/server/server.go`.

## Conventions

- All API routes are prefixed with `/api/v1` except the health and metrics endpoints.
- **Authentication:** send `Authorization: Bearer <token>`. Tokens are either a session JWT (from `/auth/login` or `/auth/register`) or a Personal Access Token (`eco_pat_…`).
- **Roles** are hierarchical: `viewer < developer < admin < owner`. Each route lists the minimum role.
- **Errors** use one JSON envelope:
  ```json
  { "error": { "code": "validation_error", "message": "…", "details": null, "request_id": "req_…" } }
  ```
- Every response carries `X-Request-Id`. Rate-limited responses return `429` with `X-RateLimit-*` headers.
- Async operations (deployments, database provisioning, upgrades) return `202 Accepted` with a `job_id` that can be polled at `GET /api/v1/jobs/{jobId}`.

## Health & Metrics

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/healthz` | public | Liveness; reports the active store backend (`postgres` or `memory`) |
| GET | `/readyz` | public | Readiness; pings the datastore (`503 not_ready` on failure) |
| GET | `/metrics` | public | Prometheus text exposition of request/job metrics |

## Auth & Personal Access Tokens

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/api/v1/auth/register` | public | Create a password account (bcrypt; password ≥ 8 chars) |
| POST | `/api/v1/auth/login` | public | Log in. Demo accounts (no password set) log in by email; password accounts must send `password`. With `AUTH_ALLOW_DEMO_LOGIN=false`, accounts without a password get `401 password_required` and unknown emails are not auto-created (`401 invalid_credentials`) |
| POST | `/api/v1/auth/signup` | public | Milestone 1: real sign-up `{email, name, password, org_name?}`. Creates the user (bcrypt), a default workspace (`<name>'s Workspace`), owner membership and starter project `My First App`; sends a 24h email-verification link. `201 {token, user, org, project, memberships, verification_sent, verification_preview_token?}`. `409 email_exists` on duplicate email. `verification_preview_token` is only returned when `RESEND_API_KEY` is unset (dev log mailer). |
| POST | `/api/v1/auth/verify-email` | public | `{token}` marks the email verified (single-use, 24h). `400 invalid_or_expired_token` otherwise. |
| POST | `/api/v1/auth/resend-verification` | authenticated | Issues a fresh verification token (older ones are invalidated) and resends the email. |
| POST | `/api/v1/auth/forgot-password` | public | `{email}` always returns `200` (no email enumeration); sends a 1h reset link if the account exists (`reset_preview_token` only in dev log-mailer mode). |
| POST | `/api/v1/auth/reset-password` | public | `{token, new_password}` sets a new bcrypt password, consumes the token and revokes previously issued session JWTs. |
| GET | `/api/v1/auth/me` | authenticated | Current user and org memberships |
| GET | `/api/v1/auth/tokens` | authenticated | List your PATs (hashes only) |
| POST | `/api/v1/auth/tokens` | authenticated | Create a PAT; the plaintext `eco_pat_…` is returned once |
| DELETE | `/api/v1/auth/tokens/{tokenId}` | authenticated | Revoke a PAT |

## Organizations, Members & Projects

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/orgs` | authenticated | Organizations you belong to |
| POST | `/api/v1/orgs` | authenticated | Create an organization (you become owner) |
| GET | `/api/v1/orgs/{orgId}` | viewer | Get an organization |
| PATCH | `/api/v1/orgs/{orgId}` | admin | Update an organization |
| DELETE | `/api/v1/orgs/{orgId}` | owner | Delete an organization |
| GET | `/api/v1/orgs/{orgId}/members` | viewer | List members and roles |
| POST | `/api/v1/orgs/{orgId}/members` | admin | Add a member |
| PATCH | `/api/v1/orgs/{orgId}/members/{userId}` | admin | Change a member's role (last-owner protection) |
| DELETE | `/api/v1/orgs/{orgId}/members/{userId}` | admin | Remove a member (last-owner protection) |
| GET | `/api/v1/orgs/{orgId}/projects` | viewer | List projects in an organization |
| POST | `/api/v1/orgs/{orgId}/projects` | admin | Create a project |
| GET | `/api/v1/projects/{projectId}` | viewer | Get a project |
| PATCH | `/api/v1/projects/{projectId}` | admin | Update a project |
| DELETE | `/api/v1/projects/{projectId}` | admin | Delete a project |

## Deployments & Preview Environments

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/deployments` | viewer | List deployments |
| POST | `/api/v1/projects/{projectId}/deployments` | developer | Trigger a deployment (`target`: `cloudflare-workers` | `cloudflare-pages`, `environment`, `branch`); async job |
| POST | `/api/v1/projects/{projectId}/deployments/{deploymentId}/rollback` | developer | Roll a deployment back |
| GET | `/api/v1/projects/{projectId}/previews` | viewer | List PR preview environments (active + archived) |

## Git Integration

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/git` | viewer | Git connection status and webhook URL |
| PUT | `/api/v1/projects/{projectId}/git` | admin | Connect or update the repository (provider, repo, production branch, auto-deploy, previews) |
| DELETE | `/api/v1/projects/{projectId}/git` | admin | Disconnect the repository |
| POST | `/api/v1/webhooks/git/{projectId}` | HMAC-SHA256 signature | Inbound Git webhook: push → auto-deploy, PR opened/updated → preview, PR closed → archive preview |

## Storage (Cloudflare R2)

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/storage/buckets` | viewer | List buckets |
| POST | `/api/v1/projects/{projectId}/storage/buckets` | admin | Create a bucket (`jurisdiction`: `auto` |(`any` | `us` | `eu` | `af` | `apac`)| `fedramp`); enforces project data residency (`400 residency_violation`) |
| DELETE | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}` | admin | Delete a bucket |
| GET | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects` | viewer | List objects |
| POST | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/presign` | developer | SigV4 presigned PUT URL |
| POST | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/presign-get` | viewer | SigV4 presigned GET URL |
| DELETE | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/{objectKey...}` | developer | Delete an object (key may contain `/`) |
| GET | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/cors` | viewer | Get bucket CORS rules |
| PUT | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/cors` | admin | Replace bucket CORS rules |
| PATCH | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/public-access` | admin | Toggle public access / custom domain |
| GET | `/api/v1/projects/{projectId}/storage/buckets/{bucketId}/usage` | viewer | Bucket size and object counts |

## Databases (Postgres 17) & Backups

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/databases` | viewer | List database instances |
| POST | `/api/v1/projects/{projectId}/databases` | admin | Provision a database (async job); enforces data residency (`400 residency_violation`) |
| GET | `/api/v1/projects/{projectId}/databases/{dbId}` | viewer | Get a database |
| POST | `/api/v1/projects/{projectId}/databases/{dbId}/pause` | admin | Pause (scale to zero) |
| POST | `/api/v1/projects/{projectId}/databases/{dbId}/resume` | admin | Resume |
| POST | `/api/v1/projects/{projectId}/databases/{dbId}/branch` | developer | Create a branch (optionally point-in-time) |
| DELETE | `/api/v1/projects/{projectId}/databases/{dbId}` | admin | Delete a database |
| GET | `/api/v1/projects/{projectId}/databases/{dbId}/backups` | viewer | List backups |
| POST | `/api/v1/projects/{projectId}/databases/{dbId}/backups` | admin | Create a backup (`manual` | `scheduled` | `pre_upgrade`) |
| POST | `/api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/restore` | admin | Restore a backup |

## Upgrade Engine

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/upgrades/releases` | authenticated | Release catalog |
| GET | `/api/v1/projects/{projectId}/upgrades` | viewer | Project upgrade runs and current version |
| POST | `/api/v1/projects/{projectId}/upgrades/preflight` | developer | Run preflight checks for `target_version` (recorded in the audit log as `upgrade.preflight`) |
| POST | `/api/v1/projects/{projectId}/upgrades/apply` | admin | Start a staged upgrade (`canary` | `blue-green`, optional `auto_advance`) |
| GET | `/api/v1/projects/{projectId}/upgrades/{runId}` | viewer | Get an upgrade run |
| POST | `/api/v1/projects/{projectId}/upgrades/{runId}/pause` | admin | Pause a running upgrade |
| POST | `/api/v1/projects/{projectId}/upgrades/{runId}/advance` | admin | Advance a paused upgrade to the next stage |
| POST | `/api/v1/projects/{projectId}/upgrades/{runId}/rollback` | admin | Roll back to the previous version |

## Environment Variables & Key Rotation

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/env-vars` | viewer | List env vars (`?environment=production|preview|development|all`); secrets masked |
| POST | `/api/v1/projects/{projectId}/env-vars` | admin | Create or update an env var (AES-256-GCM at rest) |
| PATCH | `/api/v1/projects/{projectId}/env-vars/{envVarId}` | admin | Update an env var |
| DELETE | `/api/v1/projects/{projectId}/env-vars/{envVarId}` | admin | Delete an env var |
| POST | `/api/v1/projects/{projectId}/env-vars/{envVarId}/reveal` | admin | Reveal a secret value (audited, rate limited). Non-admin attempts are denied and audited |
| POST | `/api/v1/projects/{projectId}/env-vars/rotate` | admin | Re-encrypt env vars with the primary key version |
| GET | `/api/v1/projects/{projectId}/env-vars/key-status` | admin | Key ring versions and per-version counts |

## Webhooks (outbound event notifications)

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/webhooks` | viewer | List webhooks |
| POST | `/api/v1/projects/{projectId}/webhooks` | admin | Create a webhook (URL + subscribed events) |
| PATCH | `/api/v1/projects/{projectId}/webhooks/{webhookId}` | admin | Update a webhook |
| DELETE | `/api/v1/projects/{projectId}/webhooks/{webhookId}` | admin | Delete a webhook |
| GET | `/api/v1/projects/{projectId}/webhooks/{webhookId}/deliveries` | viewer | Deliveries for one webhook |
| POST | `/api/v1/projects/{projectId}/webhooks/{webhookId}/test` | admin | Send a test delivery |
| GET | `/api/v1/projects/{projectId}/webhook-deliveries` | viewer | All deliveries for the project |

## Observability & Background Jobs

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/logs` | viewer | Structured project logs (`level`, `component`, `q`, `limit`) |
| GET | `/api/v1/observability/logs` | authenticated | Control-plane-wide logs |
| GET | `/api/v1/observability/metrics` | authenticated | Metrics as JSON |
| GET | `/api/v1/projects/{projectId}/jobs` | viewer | Project background jobs (incl. retries / `dead_letter`) |
| GET | `/api/v1/jobs/{jobId}` | authenticated | Get a job (used by `--wait` in popdeploy) |

## Usage & Billing

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/projects/{projectId}/usage` | viewer | Project usage meters (`?meter=`, `?limit=`) |
| POST | `/api/v1/projects/{projectId}/usage/events` | developer | Record a custom usage event |
| GET | `/api/v1/orgs/{orgId}/usage` | viewer | Organization usage roll-up |
| GET | `/api/v1/billing/plans` | authenticated | Plan catalog (Free / Pro / Enterprise) |
| GET | `/api/v1/orgs/{orgId}/billing/subscription` | viewer | Active subscription, plan and quota utilization |
| PUT | `/api/v1/orgs/{orgId}/billing/subscription` | admin | Switch plan (`plan_id`, optional `billing_email`) |
| GET | `/api/v1/orgs/{orgId}/billing/invoices` | viewer | List invoices |
| POST | `/api/v1/orgs/{orgId}/billing/invoices/generate` | admin | Generate an itemized invoice from usage |
| POST | `/api/v1/orgs/{orgId}/billing/invoices/{invoiceId}/mark-paid` | admin | Mark an invoice paid |

## Regions & Data Residency

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/regions` | authenticated | Region catalog (`?capability=`, `?jurisdiction=`) |
| GET | `/api/v1/projects/{projectId}/region-policy` | viewer | Project primary region and data residency policy |
| PUT | `/api/v1/projects/{projectId}/region-policy` | admin | Update `primary_region` / `data_residency` (`any` | `us` | `eu` | `af` | `apac`) |

## Audit Logs

| Method | Path | Min role | Description |
|---|---|---|---|
| GET | `/api/v1/orgs/{orgId}/audit-logs` | viewer | Organization audit trail (`action` with optional trailing `*` prefix match, `resource_type`, `actor`, `limit`) |
| GET | `/api/v1/projects/{projectId}/audit-logs` | viewer | Project audit trail (same filters) |

Unknown routes return `404` with code `route_not_found`.

---

## Phase 2 Endpoints (v0.10.0)

### Live Cloudflare Verification
| Method | Path | Auth / Role | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/system/cloudflare/status` | Viewer+ (any org) | Credential-safe Cloudflare R2 & Workers/Pages mode & readiness report (masked account ID, zero network calls). |
| `POST` | `/api/v1/system/cloudflare/verify` | Admin+ (any org) | Verifies Cloudflare API token (read-only) in `live` mode; returns `stub_skipped` in `stub` mode. |

### Deployment Bundles (`eco.json`)
| Method | Path | Auth / Role | Description |
| --- | --- | --- | --- |
| `POST` | `/api/v1/projects/{projectId}/deployments/bundle` | Developer+ | Upload a `.tar.gz`, `.zip`, or JSON bundle containing `eco.json`, validate manifest & `env_required`, store SHA-256 artifact, and enqueue deployment. |
| `GET` | `/api/v1/projects/{projectId}/deployments/{deploymentId}/bundle` | Viewer+ | Inspect stored bundle metadata, checksum, and parsed `eco.json` manifest. |

### WAL-Style Backup Verification & Regional Placement
| Method | Path | Auth / Role | Description |
| --- | --- | --- | --- |
| `POST` | `/api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/restore-dry-run` | `admin+` | Non-destructive backup restore dry-run validation |
| `POST` | `/api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/verify` | Admin+ | Re-hashes local archive or verifies stub WAL backup checksum and records `verified_at`. |
| `POST` | `/api/v1/projects/{projectId}/placement/recommend` | Viewer+ | Scores regions by data residency, workload capability (`postgres`, `r2`, `workers`), primary affinity, latency tier, and health; returns primary + failover region. |

### Payments (Stripe-Style Checkout & Webhooks)
| Method | Path | Auth / Role | Description |
| --- | --- | --- | --- |
| `POST` | `/api/v1/orgs/{orgId}/billing/checkout` | Admin+ | Create a Stripe-style Checkout Session for an open/issued invoice. |
| `GET` | `/api/v1/orgs/{orgId}/billing/checkout/{sessionId}` | Viewer+ | Inspect a Checkout Session's status and URL. |
| `POST` | `/api/v1/orgs/{orgId}/billing/checkout/{sessionId}/complete-stub` | Admin+ | Complete a checkout session in `stub` mode via an HMAC-signed webhook simulation, marking the invoice `paid`. |
| `POST` | `/api/v1/webhooks/payments` | HMAC-SHA256 | Inbound payment processor webhook (`X-Eco-Payment-Signature`) that settles invoices idempotently. |

### MFA (TOTP) & Organization SSO (OIDC/SAML)
| Method | Path | Auth / Role | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/auth/mfa/status` | Authenticated | Current user's TOTP MFA status and remaining recovery codes. |
| `POST` | `/api/v1/auth/mfa/enroll` | Authenticated | Generate encrypted TOTP secret, `otpauth://` URI, and 8 single-use recovery codes. |
| `POST` | `/api/v1/auth/mfa/verify` | Authenticated | Verify a 6-digit TOTP code or recovery code to enable/confirm MFA. |
| `POST` | `/api/v1/auth/mfa/recovery-codes/regenerate` | Authenticated (TOTP) | Regenerate 8 fresh MFA recovery codes (returned once) |
| `DELETE` | `/api/v1/auth/mfa` | Authenticated | Disable TOTP MFA for the current user. |
| `GET` | `/api/v1/orgs/{orgId}/sso` | Viewer+ | View organization OIDC/SAML SSO configuration (secret masked). |
| `PUT` | `/api/v1/orgs/{orgId}/sso` | Admin+ | Configure organization OIDC/SAML SSO issuer, client ID/secret, domains, and enforcement. |
| `POST` | `/api/v1/auth/sso/authorize` | Public | Resolve email domain to org SSO config and return provider authorize URL (stub flow). |

### Durable Observability (Logs History, Metric Rollups & Retention)
| Method | Path | Auth / Role | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/observability/logs/history` | Viewer+ (any org) | Query durable `observability_logs` (`?project_id=&org_id=&level=&component=&q=&since=&limit=`). |
| `POST` | `/api/v1/observability/logs/prune` | Admin+ (any org) | Delete durable logs older than `retention_days` (default 30). |
| `GET` | `/api/v1/observability/metrics/history` | Viewer+ (any org) | List durable hourly `observability_metric_rollups` newest-first (`?limit=24`). |
| `GET` | `/api/v1/orgs/{orgId}/observability/retention` | `viewer+` | Get per-org durable observability retention policy |
| `PUT` | `/api/v1/orgs/{orgId}/observability/retention` | `admin+` | Update per-org log/metric retention days & auto-prune schedule |
| `POST` | `/api/v1/orgs/{orgId}/observability/prune` | `admin+` | Manually prune expired org logs & metric rollups |
| `POST` | `/api/v1/observability/metrics/snapshot` | Admin+ (any org) | Flush and return the current hourly metrics rollup snapshot immediately. |


`GET /api/v1/auth/me` returns `user.email_verified`, `user.email_verified_at` and `user.has_password` (Milestone 1).
