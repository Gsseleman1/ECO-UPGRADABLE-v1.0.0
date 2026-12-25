# PopDeploy — Operational Runbooks & Security Posture

**Owner:** PopDeploy Platform Engineering  
**Last Updated:** December 25, 2026  
**Security Disclosure:** `security@popdeploy.dev`  
**Incident Escalation:** `incidents@popdeploy.dev`  
**Public Status Page:** `/status` (`GET /api/v1/platform/status`)

---

## 1. Incident Response & Public Status Communication

1. **Detect & Verify:** Inspect `GET /api/v1/observability/slo` (99.9% SLO target, error-budget burn rate: `healthy` < 2x, `warning` >= 2x, `critical` >= 14.4x) and `GET /metrics` (Prometheus).
2. **Publish Initial Notice (< 10 min):** Post an incident on `/status` (or `POST /api/v1/platform/incidents` with Admin JWT) naming affected components (`control-plane`, `postgres`, `edge-router`, `storage-r2`, `realtime-sse`, `queues-email`).
3. **Mitigate (Fail Closed):** Never expose private endpoints or bypass RLS as a fallback. Roll back to the last-known-good release manifest if a recent deploy correlates with the spike.
4. **Resolve & Postmortem:** Update the incident to `resolved` via `PATCH /api/v1/platform/incidents/{incidentId}` with a blameless postmortem link and follow-up regression test.

---

## 2. Zero-Downtime Project API Key Rotation & Emergency Revocation

- **Planned Rotation (Zero Downtime):**
  1. In Console `/baas` (API Keys tab), select a grace window (`1h`, `24h`, or `72h`) and click **Rotate**, or call `POST /api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}/rotate`.
  2. Deploy the newly issued raw key to application environments while the previous key remains valid during the grace window.
  3. After `old_key_expires_at`, requests using the old key are automatically denied with `401 invalid_api_key` (`api key grace period expired`).
- **Compromised Key (Immediate Cutover):**
  1. Rotate with `grace_period_seconds: 0` (Immediate cutover) or call `DELETE /api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}`.
  2. Confirm `baas.api_key.rotated` in `/audit` and verify compromised end-user sessions are revoked via `POST /api/v1/baas/{projectId}/auth/logout`.

---

## 3. PostgreSQL Backup & Scratch-DB Restore Drill (RPO / RTO)

Measured baseline on PostgreSQL 17.12 (`TestUpgrade31_TimedBackupRestoreDrill`): **68 ms** `pg_dump`, **31 ms** scratch-DB `psql` restore RTO, **0 s** RPO, **100% SHA-256 parity**.

```bash
# 1. Take a consistent logical backup
pg_dump "$DATABASE_URL" --no-owner --no-privileges -f /tmp/popdeploy-backup.sql

# 2. Restore into an isolated scratch database (never overwrite primary first)
createdb popdeploy_restore_drill
psql "postgres://eco:eco_dev_password@127.0.0.1:5432/popdeploy_restore_drill?sslmode=disable" \
  -v ON_ERROR_STOP=1 -f /tmp/popdeploy-backup.sql

# 3. Verify row counts & SHA-256 checksums before switching routing
```

*Note:* Database snapshots do not include R2 object payloads. Back up R2 objects and release manifests separately and verify object checksums during migration/recovery.

---

## 4. Full-Stack Canary Promotion & Emergency Rollback

- **Promote:** `popdeploy releases promote --project <id> --release <relId> --traffic 25` → monitor `/api/v1/observability/slo` → promote to `100`.
- **Emergency Rollback:** `popdeploy releases rollback --project <id> --release <relId>` (measured RTO: **1 ms** internal / **3 ms** HTTP).
- **Schema Safety:** Never reverse destructive DDL automatically; use expand → backfill → contract and forward-fix migrations so committed customer writes are preserved.

---

## 5. 2×2 Tenant Isolation Triage

If a cross-tenant access report is received:
1. Run the mandatory 2×2 isolation gate immediately:
   `DATABASE_URL=... ECO_INTEGRATION=1 ECO_REPO_ROOT=. go test -race -v -run TestUpgrade29 ./internal/integration`
2. Verify all Auto-REST queries execute inside transactions with `set_config('popdeploy.user_id', ..., true)` (`SET LOCAL`) so pooled connections never leak identity.
3. Verify R2 signed tokens enforce `project_id` and HMAC-SHA256 signature validation.

---

## 6. Subprocessor Inventory & Data-Flow Transparency

| Subprocessor | Purpose | Data Flow |
| :--- | :--- | :--- |
| **Cloudflare** | Edge Workers, CDN, R2 Storage, DNS, WAF | HTTP traffic, static/SSR artifacts, signed R2 objects |
| **Neon** | Managed PostgreSQL 17, pooling, preview branches | Control-plane metadata & tenant PostgreSQL data |
| **Railway** | Control-plane Go API & background job workers | API orchestration, release manifests, audit logs |
| **Upstash** | Edge rate-limit counters & ephemeral cache | Sliding-window counters (never authoritative registry) |
| **Resend** | Transactional email delivery & studio templates | Recipient emails & transactional payloads |

*Compliance Note:* PopDeploy does not infer SOC 2 / ISO 27001 certification from transport or storage encryption claims; external audits and contractual SLAs are published only after independent verification.
