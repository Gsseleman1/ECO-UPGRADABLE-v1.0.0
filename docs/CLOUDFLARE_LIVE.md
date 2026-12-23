# Cloudflare Live Mode & Production Cutover Guide

PopDeploy ships **credential-safe by default** (`CLOUDFLARE_R2_MODE=stub`, `CLOUDFLARE_DEPLOY_MODE=stub`), ensuring local development, CI, and developer previews never make accidental external network calls or mutate production Cloudflare accounts.

When you are ready to connect a real Cloudflare account in staging or production, follow this guide.

---

## 1. Required Cloudflare API Token Scopes

Create a dedicated, least-privilege **Custom API Token** in the Cloudflare Dashboard (*My Profile → API Tokens → Create Token*):

| Capability | Resource Scope | Permission | Required When |
| --- | --- | --- | --- |
| Token self-check | User → API Tokens | Read | Any `live` mode |
| R2 Bucket Control Plane | Account → Workers R2 Storage | Edit | `CLOUDFLARE_R2_MODE=live` |
| Workers Scripts & Deployments | Account → Workers Scripts | Edit | `CLOUDFLARE_DEPLOY_MODE=live` |
| Pages Projects (optional) | Account → Cloudflare Pages | Edit | Deploying Pages targets |
| Account Settings (optional) | Account → Account Settings | Read | Multi-account verification |

For **R2 S3-compatible presigned URLs**, generate an **R2 API Token** (*R2 → Manage R2 API Tokens*) with *Object Read & Write* scoped to your staging or production buckets, and store the resulting `R2_ACCESS_KEY_ID` and `R2_SECRET_ACCESS_KEY` in your secrets manager.

---

## 2. Staging vs. Production Environment Matrix

| Variable | Local / Dev (Default) | Staging | Production |
| --- | --- | --- | --- |
| `CLOUDFLARE_R2_MODE` | `stub` | `live` | `live` |
| `CLOUDFLARE_DEPLOY_MODE` | `stub` | `live` | `live` |
| `CLOUDFLARE_ACCOUNT_ID` | `demo-cf-account-001` | Staging CF Account ID | Production CF Account ID (isolated) |
| `CLOUDFLARE_API_TOKEN` | *(empty)* | Scoped staging token (90d TTL) | Scoped prod token (90d TTL, IP-restricted) |
| `R2_ACCESS_KEY_ID` | *(empty)* | Staging R2 S3 key | Prod R2 S3 key |
| `R2_SECRET_ACCESS_KEY` | *(empty)* | Staging R2 S3 secret | Prod R2 S3 secret |
| `R2_ENDPOINT` | `https://demo-cf-account-001.r2.cloudflarestorage.com` | `https://<staging-acct>.r2.cloudflarestorage.com` | `https://<prod-acct>.r2.cloudflarestorage.com` |

> **Security Rule:** Never reuse the same Cloudflare Account ID or API token across staging and production. All control-plane diagnostics mask `CLOUDFLARE_ACCOUNT_ID` (e.g. `cf_acc...`) and never return raw tokens or R2 secrets in API responses or logs.

---

## 3. Multi-Probe Verification Before Cutover

The control plane exposes two read-only diagnostic endpoints (requiring `viewer+` for status and `admin+` for live verification):

- `GET /api/v1/system/cloudflare/status` — zero network calls; inspects active modes and missing env vars.
- `POST /api/v1/system/cloudflare/verify` — runs up to **3 read-only Cloudflare API probes** in `live` mode:
  1. `token_verify` — `GET /client/v4/user/tokens/verify` (validates token is active)
  2. `r2_buckets_probe` — `GET /client/v4/accounts/{accountId}/r2/buckets?per_page=1` (when `CLOUDFLARE_R2_MODE=live`)
  3. `workers_scripts_probe` — `GET /client/v4/accounts/{accountId}/workers/scripts` (when `CLOUDFLARE_DEPLOY_MODE=live`)

Each probe returns `name`, `status` (`pass | fail | skipped`), `detail`, and `latency_ms`, plus top-level `ready_for_live: true|false`.

### Verify via `popdeploy`

```bash
# 1. Inspect current adapter configuration (no network calls)
popdeploy cloudflare status

# 2. Run read-only live capability probes (admin+ required)
popdeploy cloudflare verify --json
```

Only proceed with production cutover when `verified: true` and `ready_for_live: true` and all enabled probes report `status: "pass"`.

---

## 4. Production Cutover Steps

1. **Provision credentials** in your secret store (Vault, AWS Secrets Manager, Doppler, or Kubernetes SealedSecrets).
2. **Enable R2 live mode first** (`CLOUDFLARE_R2_MODE=live`, `CLOUDFLARE_DEPLOY_MODE=stub`), restart the control plane, and run `popdeploy cloudflare verify`.
3. **Smoke-test R2**: create a test bucket, generate a presigned URL, upload/download an object, and delete the bucket.
4. **Enable Workers/Pages live deploy** (`CLOUDFLARE_DEPLOY_MODE=live`), restart, and re-run `popdeploy cloudflare verify`.
5. **Deploy the starter bundle**:
   ```bash
   popdeploy deploy --project <projectId> --bundle ./examples/hello-eco-worker
   ```
6. **Confirm** in the Console (`/settings` → *Cloudflare Adapter Readiness*) that both adapters report `live_ready` and `ready_for_live: true`.

---

## 5. Emergency Rollback to Stub Mode

If Cloudflare API credentials expire, hit rate limits, or require immediate isolation without taking down the control plane:

1. Set `CLOUDFLARE_R2_MODE=stub` and/or `CLOUDFLARE_DEPLOY_MODE=stub`.
2. Restart the control-plane process (graceful `SIGTERM` drains in-flight HTTP requests and JetStream workers).
3. Confirm `GET /api/v1/system/cloudflare/status` returns `"status": "stub_ready"` and `popdeploy cloudflare verify` skips all external probes cleanly.
