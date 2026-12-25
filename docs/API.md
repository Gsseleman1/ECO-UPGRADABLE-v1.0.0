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
| GET | `/api/v1/projects/{projectId}/databases/{dbId}/connection` | viewer (reveal: developer+) | Pooled & direct connection strings, masked by default; `?reveal=true` returns plaintext credentials (audited) |
| GET | `/api/v1/system/databases/provisioner` | viewer (any org) | Active database provisioner (`stub` / `live` Neon); `?probe=true` checks the Neon API |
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


## Milestone 2: Live Neon Tenant Postgres

Set `DATABASE_PROVISIONER_MODE=live` and `NEON_API_KEY` to provision new databases as real Neon projects. Optional: `NEON_API_BASE_URL` (default `https://console.neon.tech/api/v2`), `NEON_DEFAULT_REGION` (default `aws-us-east-1`), `NEON_ORG_ID`.

`POST /api/v1/projects/{projectId}/databases` accepts an optional `neon_region` (e.g. `aws-eu-central-1`). Neon database responses include `provider: "neon"`, `external_project_id`, `external_branch_id`, `neon_region`, `neon_host`, `neon_database` and `neon_role`; `connection_uri` / `masked_uri` are masked. Encrypted URIs are never serialized.

```http
GET /api/v1/projects/prj_edge_01/databases/db_123/connection?reveal=true
```

```json
{
  "database_id": "db_123",
  "name": "neon-shop",
  "provider": "neon",
  "neon_region": "aws-eu-central-1",
  "pooled_uri": "postgresql://neondb_owner:***@ep-xxx-pooler.eu-central-1.aws.neon.tech/neondb?sslmode=require",
  "direct_uri": "postgresql://neondb_owner:***@ep-xxx.eu-central-1.aws.neon.tech/neondb?sslmode=require",
  "masked_pooled_uri": "postgresql://neondb_owner:••••••••@ep-xxx-pooler.eu-central-1.aws.neon.tech/neondb?sslmode=require",
  "masked_direct_uri": "postgresql://neondb_owner:••••••••@ep-xxx.eu-central-1.aws.neon.tech/neondb?sslmode=require",
  "revealed": true,
  "pooling_enabled": true
}
```

Errors: `400 invalid_neon_region`, `502 neon_provision_failed` / `neon_branch_failed` / `neon_delete_failed`, `409 database_has_branches`, `409 neon_not_configured`, `403 insufficient_role` (viewer reveal).


## Milestone 3: Real Billing & Payments (Stripe + East Africa Mobile Money)

| Method | Path | Auth | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/orgs/{orgId}/billing/providers` | Viewer+ | Reports `billing_mode` (`live`/`stub`), `stripe_enabled`, `mobile_money_enabled`, supported East Africa currencies/networks, plan pricing in USD/TZS/KES/UGX, org `billing_state`, and `stripe_customer_exists`. |
| `POST` | `/api/v1/orgs/{orgId}/billing/checkout` | Admin+ | When the body includes `provider`, starts a **plan checkout**: `{ "plan_id": "pro", "provider": "stripe" \| "flutterwave" \| "stub", "currency?": "USD" \| "TZS" \| "KES" \| "UGX", "phone_number?": "+255…", "network?": "MPESA" \| "TIGOPESA" \| "AIRTEL" \| "HALOPESA" \| "MTN", "success_url?", "cancel_url?" }`. Live Stripe returns a pending payment + hosted `checkout_url`; live Flutterwave returns `pending` with `checkout_url`/`flw_ref`/`tx_ref`. In `stub` mode, or when the provider key is unset, checkout is simulated instantly (`simulated: true`, payment `succeeded`, plan upgraded). Bodies **without** `provider` keep the existing invoice checkout behaviour unchanged. |
| `POST` | `/api/v1/orgs/{orgId}/billing/portal` | Admin+ | Creates a Stripe Customer Portal session (`portal_url`) when a Stripe customer exists; otherwise returns `available: false` with an explanatory message. Optional body `{ "return_url": "https://…" }`. |
| `GET` | `/api/v1/orgs/{orgId}/billing/payments` | Viewer+ | Lists the organization's plan payment history (newest first) plus `billing_state`. |
| `POST` | `/api/v1/billing/webhooks/stripe` | Public, `Stripe-Signature` HMAC-SHA256 verified | Idempotently handles `checkout.session.completed` (activate plan, store customer/subscription), `customer.subscription.updated`, `customer.subscription.deleted` (downgrade to free, `canceled`), `invoice.payment_succeeded`. Replays return `idempotent_replay: true`. Configure in Stripe as `https://<api-host>/api/v1/billing/webhooks/stripe`. |
| `POST` | `/api/v1/billing/webhooks/flutterwave` | Public, `verif-hash` verified | Idempotently handles `charge.completed`: verifies the transaction with Flutterwave (`GET /v3/transactions/{id}/verify`), checks amount and currency, marks the payment `succeeded` and upgrades the org plan. Configure in Flutterwave as `https://<api-host>/api/v1/billing/webhooks/flutterwave` with the same secret hash as `FLUTTERWAVE_WEBHOOK_HASH`. |

## Milestone 4: Custom Domains & Branded URLs

Authenticated and project-scoped. Viewers can read; developer, admin and owner can add, verify and delete.

| Method | Path | Role | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/projects/{projectId}/domains` | Viewer+ | Lists the project's custom domains (each with `txt_record` and `cname_record`) plus `custom_domain_mode` (`live` \| `stub`), `app_domain` and `default_cname_target`. |
| `POST` | `/api/v1/projects/{projectId}/domains` | Developer+ | Body `{ "hostname": "app.example.com", "target_type": "worker" \| "console" \| "r2" }`. Validates an RFC 1123 hostname (rejects protocols, paths, ports, spaces, wildcards, IP addresses, localhost and single-label names; `400 invalid_hostname`), returns `409 domain_exists` when the hostname is already registered in any project (case-insensitive). Generates `verification_token` (`popdeploy-verify=<hex>`) and the CNAME target, and in live mode registers a Cloudflare Custom Hostname. `201` returns `{ domain, txt_record, cname_record, custom_domain_mode }`. |
| `POST` | `/api/v1/projects/{projectId}/domains/{domainId}/verify` | Developer+ | Resolves TXT `_popdeploy-verify.<hostname>` and CNAME `<hostname>` with the system resolver. When both match, sets `dns_verified = true`; stub mode then sets `ssl_status = active`, live mode polls the Cloudflare Custom Hostname SSL status (`active`, `pending`, `failed`). Returns `{ domain, verified, txt_matched, cname_matched, observed_txt, observed_cname, ssl_status, message, txt_record, cname_record }`. A flattened CNAME (provider ALIAS/CNAME flattening) is accepted when the TXT matches and the hostname and target resolve to a shared address. |
| `DELETE` | `/api/v1/projects/{projectId}/domains/{domainId}` | Developer+ | Deletes the Cloudflare Custom Hostname (when registered) and the database row. Returns `{ deleted: true, id, hostname }`. |

CNAME target selection: `edge.<POPDEPLOY_APP_DOMAIN>` when set; otherwise `<worker>.<CLOUDFLARE_WORKERS_SUBDOMAIN>.workers.dev` when the workers subdomain is set (worker name from the latest ready production deployment, else the project slug); otherwise `edge.popdeploy.dev`.

Configuration: `CUSTOM_DOMAIN_MODE` (`stub` default \| `live`), `CLOUDFLARE_ZONE_ID` (zone with Cloudflare for SaaS enabled), `CLOUDFLARE_API_TOKEN` (needs SSL and Certificates edit on that zone), `POPDEPLOY_APP_DOMAIN`. `live` without a zone ID or token falls back to stub behaviour and logs a warning.

## Upgrade 1: Plan Quotas & Guardrails

| Method | Path | Role | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/orgs/{orgId}/quotas` | Viewer+ | Returns `{ org_id, plan, enforcement_enabled, resources, limits, upgrade_path }`. `resources` is an array of `{ key, label, used, limit, percent, exceeded }` for `projects`, `databases`, `buckets`, `custom_domains`, `deployments_today` (UTC day). Counts are org-wide across all projects. |

Per-plan limits: `free`/`starter` = 3 projects, 2 databases, 3 buckets, 2 custom domains, 20 deployments/day; `pro` = 20 / 10 / 25 / 25 / 500; `enterprise` = 200 / 100 / 250 / 250 / 10,000.

When `QUOTA_ENFORCEMENT_ENABLED=true` (default), these endpoints return **HTTP 429** with `error.code = "quota_exceeded"` and `error.details = { resource, used, limit, plan, upgrade_path: "/billing" }` once the org is at its limit:

- `POST /api/v1/orgs/{orgId}/projects` (`projects`)
- `POST /api/v1/projects/{projectId}/databases` and `POST /api/v1/projects/{projectId}/databases/{dbId}/branch` (`databases`)
- `POST /api/v1/projects/{projectId}/storage/buckets` (`buckets`)
- `POST /api/v1/projects/{projectId}/domains` (`custom_domains`)
- `POST /api/v1/projects/{projectId}/deployments` and `POST /api/v1/projects/{projectId}/deployments/bundle` (`deployments_today`)

Each denial writes a `quota.exceeded` audit event. Example:

```json
{
  "error": {
    "code": "quota_exceeded",
    "message": "Projects limit reached for the free plan (3 of 3 used). Upgrade your plan to add more.",
    "details": { "resource": "projects", "used": 3, "limit": 3, "plan": "free", "upgrade_path": "/billing" }
  }
}
```

Configuration: `QUOTA_ENFORCEMENT_ENABLED` (default `true`).

## GitHub Auto-Deploy & Branch Previews (Upgrade 2)
| Method | Path | Auth / Role | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/projects/{projectId}/git` | Viewer+ | Get project GitHub connection (masked webhook secret only) and ready-to-paste `webhook_url`. |
| `PUT` | `/api/v1/projects/{projectId}/git` | Developer+ | Connect or update GitHub repo (`repo_owner`, `repo_name`, `production_branch`, `auto_deploy_enabled`, `preview_deploys_enabled`). Returns generated `webhook_secret` once on initial connect. |
| `DELETE` | `/api/v1/projects/{projectId}/git` | Developer+ | Disconnect GitHub repository from project. |
| `POST` | `/api/v1/projects/{projectId}/git/rotate-secret` | Developer+ | Rotate encrypted webhook secret and return the new plaintext secret once. |
| `GET` | `/api/v1/projects/{projectId}/git/deliveries` | Viewer+ | List recent GitHub webhook deliveries newest-first (`?limit=25`). |
| `POST` | `/api/v1/projects/{projectId}/git/test-webhook` | Developer+ | Simulate a GitHub `push` event (`{ branch, commit_message, commit_sha }`) through the live auto-deploy/preview pipeline. |
| `POST` | `/api/v1/webhooks/github/{projectId}` | Public (HMAC-SHA256) | GitHub webhook receiver verified via `X-Hub-Signature-256`. Handles `ping` and `push` (production deploys, branch previews, delivery deduplication, and daily deployment quota enforcement). |

## Upgrade 3: Live Worker Metrics, Runtime Logs & Custom Domain Routing

### `GET /api/v1/projects/{projectId}/workers/metrics?window=1h|24h|7d`
- **RBAC:** Viewer+
- **Response:** `{ project_id, worker_name, worker_url, window, source ("cloudflare_live"|"stub"), warning?, totals: { requests, errors, error_rate, subrequests, cpu_time_p50_ms, cpu_time_p99_ms, duration_p50_ms, duration_p99_ms }, series: [...], generated_at }`

### `GET /api/v1/projects/{projectId}/workers/logs?level=all|info|warn|error&q=&limit=50`
- **RBAC:** Viewer+
- **Response:** `{ logs: WorkerRuntimeLog[], total, project_id, worker_name, worker_url, mode, source }`

### `POST /api/v1/projects/{projectId}/workers/logs/probe`
- **RBAC:** Developer+
- **Body (optional):** `{ "path": "/" }`
- **Response (201):** `{ log: WorkerRuntimeLog, worker_url, target_url, mode }`

### `POST /api/v1/projects/{projectId}/domains/{domainId}/bind-worker`
- **RBAC:** Developer+
- **Precondition:** Custom domain must have `dns_verified: true` (otherwise `400 domain_not_verified`).
- **Body (optional):** `{ "worker_script_name": "edge-commerce-api" }` (defaults to project Worker script name)
- **Response (200):** `{ domain: CustomDomain, worker_routing_mode: "live" | "stub" }`

---

## Upgrade 4: Production Hardening, Auth Config & Security Alerts

### `GET /api/v1/auth/config`
- **Auth:** Public (no token required)
- **Response (200):** `{ demo_login_enabled: boolean, signup_enabled: true, email_delivery_mode: "resend_live" | "log" }`

### `GET /api/v1/orgs/{orgId}/security/overview`
- **RBAC:** Viewer+
- **Response (200):** `{ score: 0..100, grade: "A".."F", posture: { demo_login_enabled, quota_enforcement_enabled, rate_limit_enabled, rate_limits: { auth_per_min, api_per_min, webhook_per_min }, encryption_configured, jwt_secret_strong, cors_restricted, email_delivery_mode }, checks: SecurityCheck[], policy: OrgSecurityPolicy, unacknowledged_alerts: number }`

### `GET /api/v1/orgs/{orgId}/security/policy` & `PUT /api/v1/orgs/{orgId}/security/policy`
- **RBAC:** Viewer+ (`GET`), Admin/Owner (`PUT`)
- **PUT Body:** `{ alert_email, alert_webhook_url, notify_on_rate_limit, notify_on_auth_failures, notify_on_quota_exceeded, require_verified_email }`
- **Audit:** Writes `security.policy_updated`.

### `GET /api/v1/orgs/{orgId}/security/alerts`
- **RBAC:** Viewer+
- **Response (200):** `{ alerts: SecurityAlert[], unacknowledged_count: number }` (newest first, up to 50)

### `POST /api/v1/orgs/{orgId}/security/alerts/test`
- **RBAC:** Admin/Owner
- **Response (201):** `{ alert: SecurityAlert, dispatched: { email: boolean, webhook: boolean } }`

### `POST /api/v1/orgs/{orgId}/security/alerts/{alertId}/ack`
- **RBAC:** Admin/Owner
- **Response (200):** Updated `SecurityAlert` with `acknowledged_at` and `acknowledged_by`.

---

## Upgrade 6 — OAuth 2.0 Sign-In (GitHub & Google)

### `GET /api/v1/auth/config` (updated)
- **Auth:** Public (no token required)
- **Response (200):** `{ demo_login_enabled: boolean, signup_enabled: true, email_delivery_mode: "resend_live" | "log", oauth_providers: { github: boolean, google: boolean } }`

### `GET /api/v1/auth/oauth/{provider}/start`
- **Auth:** Public (`provider` is `github` or `google`; returns `503 oauth_not_configured` when env vars are unset)
- **Behavior:** Sets `HttpOnly` `SameSite=Lax` `popdeploy_oauth_state` cookie (HMAC-SHA256 signed, 10m TTL) and `302` redirects to the provider's OAuth authorize URL.

### `GET /api/v1/auth/oauth/{provider}/callback`
- **Auth:** Public (OAuth redirect target: `https://api.popdeploy.dev/api/v1/auth/oauth/github/callback` and `.../google/callback`)
- **Behavior:** Validates state cookie, exchanges code, verifies email, links or creates user + starter workspace, records `auth.oauth_signup` / `auth.oauth_login` audit event, mints a single-use 2-minute `oauth_exchange` code, and `302` redirects to `<CONSOLE_PUBLIC_URL>/auth/callback?code=...&provider=...&is_new=true|false`.

### `POST /api/v1/auth/oauth/exchange`
- **Auth:** Public (rate-limited under `auth` class)
- **Body:** `{ "code": "<single-use-code>", "is_new": false }`
- **Response (200):** `{ token, user, org, project, memberships, is_new }` (replay returns `400 invalid_or_expired_token`).
