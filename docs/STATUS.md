# PopDeploy — Platform Status

**Current Release:** `v1.0.0` — **Production-Ready Foundation Complete**
**Last Updated:** December 26, 2026
**Architecture:** Go Modular Monolith Control Plane + Cloudflare-First Data Plane + Next.js 15 Console + `popdeploy v1.0.0`

---

## Upgrade 37 — P0/P1 Hardening: Live Reliability, Rate Limiting, Latency & Build Job Durability (December 26, 2026)

Hardening-only release (no new features) focused on production reliability under load, multi-replica correctness, and recovery from interrupted builds.

- **Trusted-proxy client IP & multi-replica Redis rate limiting (`internal/middleware/clientip.go`, `ratelimit.go`, `redis_pool.go`):**
  - `X-Forwarded-For`, `CF-Connecting-IP`, `True-Client-IP` and `X-Real-IP` are honored only when the immediate TCP peer is a trusted proxy. `TRUSTED_PROXIES` accepts comma-separated IPs/CIDRs, `private`, or `none`. When unset (`auto`), loopback, RFC1918/ULA private, link-local and CGNAT (`100.64.0.0/10`) peers are trusted, which matches Railway/Cloudflare edge sidecars. A direct public client that sends a random `X-Forwarded-For` can no longer mint fresh rate-limit buckets.
  - Behind a trusted proxy the client is the right-most `X-Forwarded-For` hop that is not itself trusted, so client-supplied values to its left are ignored.
  - Redis/Upstash rate limiting now reuses a bounded pool of TCP/TLS connections (previously one dial per request), pipelines `INCR` + `EXPIRE ... NX`, retries once on a stale pooled connection, and opens a 2s circuit breaker during a Redis outage before falling back to the in-memory counter. `X-RateLimit-Limit`, `X-RateLimit-Remaining`, `X-RateLimit-Reset`, `X-RateLimit-Backend` and `Retry-After` stay accurate. The route limiter shares one Redis client instead of allocating one per request.
- **Stale-while-revalidate caches & pgxpool tuning (`internal/observability/ttlcache.go`, `internal/platformstatus/handlers.go`, `internal/evidence/handlers.go`, `internal/store/pool_tuning.go`, `postgres.go`):**
  - `NewSWRCache(ttl, staleGrace)`: `/platform/status` (10s fresh), `/platform/probes` and `/platform/evidence` (15s fresh) keep entries servable for a 90s stale grace window. A request in that window gets the stale payload immediately while exactly one background refresh (15s timeout, panic recovery) reloads it, removing the multi-second cold-miss stall. `Invalidate`/`InvalidateAll` clear fresh and stale entries and bump a generation so an in-flight refresh cannot resurrect data from before a mutation.
  - pgxpool defaults: `PG_MAX_CONNS=25` (was a fixed 15), `PG_MIN_CONNS=2`, `PG_MAX_CONN_LIFETIME=30m`, `PG_MAX_CONN_IDLE_TIME=5m`, `PG_HEALTH_CHECK_PERIOD=30s`, and `PG_STATEMENT_TIMEOUT_MS=30000` applied as the `statement_timeout` runtime parameter so runaway queries cannot hold pool connections.
- **HTTP timeouts, graceful shutdown & fail-fast production DB boot (`cmd/server/main.go`, `internal/store/boot.go`, `internal/httputil/streaming.go`):**
  - `http.Server` now sets `ReadHeaderTimeout` 10s, `ReadTimeout` 30s, `WriteTimeout` 60s and `IdleTimeout` 120s (overridable via `HTTP_*_TIMEOUT`). Realtime SSE, live build-log SSE and observability log streams call `ClearStreamDeadlines`, which clears per-request deadlines through `http.ResponseController`, so streams are not cut at 60s.
  - `SIGTERM`/`SIGINT` drain timeout increased from 5s to 20s (`SHUTDOWN_TIMEOUT`). Shutdown stops accepting connections, cancels background workers and the build runner, then explicitly flushes durable telemetry (`telemetry_flushed_on_shutdown`) before the deferred Postgres pool close.
  - In production (`config.IsProductionEnv`, same check as Upgrade 36), an empty `DATABASE_URL` or Postgres unreachable after 3 attempts (~3s backoff) exits with `production_database_unavailable` instead of falling back to in-memory storage. Development and tests still fall back to memory.
- **Build job durability (`internal/jobs/ack_heartbeat.go`, `nats_bus.go`, `manager.go`, `internal/deployments/stuck_sweeper.go`, `internal/store/stuck_sweep_*.go`):**
  - While a JetStream job is executing, the worker calls `msg.InProgress()` every 20s (well under the 60s `AckWait`) and stops when the handler finishes, so builds longer than 60s are not redelivered and double-executed. The in-memory bus is unaffected.
  - A background sweeper (`STUCK_DEPLOYMENT_SWEEP_INTERVAL` default 1m, `STUCK_DEPLOYMENT_MAX_AGE` default 15m) marks deployments stuck in `queued`/`building`, and Git build runs stuck in `queued`/`running`, as `failed` with reason `build_timed_out_or_interrupted`. Updates are conditional on the current status, and each change writes a `deployment.failed_stuck` / `build_run.failed_stuck` audit entry.
- **Tests:** `internal/integration/upgrade37_hardening_test.go` plus unit tests in `internal/middleware`, `internal/observability`, `internal/jobs`, `internal/deployments` and `internal/store` cover spoofed forwarding headers, Redis pooling/concurrency/transient fallback, SWR latency and single-flight refresh, invalidation races, production boot failure, pgxpool statement timeout, SSE surviving `WriteTimeout`, shutdown telemetry flush, the stuck sweeper on memory and Postgres, and the NATS heartbeat lifecycle.

## Upgrade 36 — P0 Hardening: Tenant Isolation, Security & Release Correctness (December 26, 2026)

Hardening-only release (no new features) to bring existing BaaS, storage, realtime and release flows to production-grade isolation.

- **BaaS REST tenant isolation (`internal/baas/tenant_scope.go`, `rls_eval.go`, `rest_api.go`, `rest_query.go`):**
  - Removed the fallback that ran Auto-REST queries (and live RLS DDL) against the control-plane Postgres `public` schema when a project had no isolated tenant database. `ECO_TENANT_DATABASE_URL` defaults to `DATABASE_URL`, so this fallback exposed control-plane tables.
  - REST now resolves only the project's own isolated target: a dedicated non-public tenant schema (`tenant_schema` / `search_path=eco_tenant_*`) on a shared cluster, or a dedicated/Neon database that is not the control-plane database. SQL is schema-qualified to that tenant schema. Without an isolated target, requests use the project-scoped in-memory table store.
  - The anon blocklist now covers every control-plane table. `service_role` is refused internal platform table names whenever the project has no isolated tenant target, and catalog tables (`pg_*`, `schema_migrations`) are refused for every role.
- **Public image endpoint security (`internal/mediaopt/image_access.go`, `handlers_images.go`):** `GET /api/v1/img/{projectId}/{bucket}/{key...}` serves unsigned requests only when the bucket is explicitly `public_access=true`. Private objects require a valid, unexpired HMAC signed download token (`?token=` / `?sig=`) bound to the project, bucket and object key. Missing/tampered/expired tokens return `401`, tokens scoped to another object return `403`, and unsigned private access returns `403`. Authorization runs before the transform cache. Path traversal (`..`, encoded traversal, NUL, backslashes, leading slashes) returns `400`.
- **Strict end-user JWT + Realtime SSE RLS (`internal/baas/handlers.go`, `rest_api.go`):** Any presented end-user credential (Bearer header, non-Bearer `Authorization`, or `token` query param) that is empty, malformed, badly signed, expired, revoked or issued for another project returns `401` on Auto-REST. It is never downgraded to `anon`. Only requests with no token proceed as `anon`. SSE subscriptions capture the subscriber identity and key role. Before broadcasting row payloads they enforce project membership, block platform/catalog tables for non-service roles, and apply SELECT RLS to the row (or `old_record` for DELETE). Events that fail the check are dropped.
- **Atomic releases, real deployment rollback & CLI canary parity (`internal/releases/*`, `internal/store/releases_atomic_*.go`, `internal/deployments/*`, `internal/jobs/manager.go`, `internal/builds/runner.go`, `internal/templates/handlers.go`, `packages/cli`):**
  - Release promotion and rollback run inside one Postgres transaction with a per project/environment advisory lock and `SELECT ... FOR UPDATE` on the environment's release rows. The previous live release is demoted, the target is promoted, and the audit entry is written in the same transaction, so concurrent operations always leave exactly one live release. The memory store serializes the same transition under its mutex.
  - Deploy adapters' Cloudflare external IDs are persisted on the deployment (`manifest_json.cloudflare_external_id`). Deployment rollback passes the previous good deployment's external ID to the Cloudflare adapter so traffic is routed back to that artifact.
  - The CLI now sends `rollout_percent`. The API accepts `rollout_percent` and falls back to legacy `traffic_percent`, validates `1..100`, and keeps the exact canary percentage (e.g. 25%).
- **Fail-fast production secrets (`internal/config/production_secrets.go`, `cmd/server/main.go`):** When `ENVIRONMENT`, `APP_ENV`, `ECO_ENV`, `ENV` or `GO_ENV` is `production`/`prod`, the server refuses to start if `JWT_SECRET` (also used for BaaS end-user JWTs and signed storage URLs) or `ECO_ENCRYPTION_KEY`/`ECO_ENCRYPTION_KEYS` is empty, shorter than 32 characters, or a known dev default. The fatal error lists each invalid secret. Development and tests are unaffected.
- **Tests:** `internal/integration/upgrade36_hardening_test.go` covers all five areas adversarially. Existing BaaS SSE tests now subscribe with the owning end-user token, and image tests mark their bucket public, matching the secured behavior.

## Upgrade 35 — Production Stress-Test Performance, Lossless Telemetry, Background Probes & CI Gate Hardening (December 26, 2026)

- **Single-Pass SQL Rollup & Single-Flight Short-TTL Cache (`internal/observability/ttlcache.go`, `internal/store/telemetry_*.go`, `internal/platformstatus/handlers.go`, `internal/evidence/handlers.go`):**
  - Collapsed the 4 sequential rolling-window queries (`1h`, `24h`, `7d`, `30d`) into one PostgreSQL `FILTER (WHERE bucket_start >= ...)` query (`QueryAllRollingSLOReports`) and parallelized cold-miss reads on `GET /api/v1/platform/status`.
  - Added a zero-dependency generic single-flight `TTLCache[T]` (10s TTL on `/platform/status` keyed by `window`, 15s TTL on `/platform/evidence` and `/platform/probes`) with `Cache-Control: public, max-age=5, stale-while-revalidate=10`, `X-Cache: HIT|MISS`, and immediate invalidation on incident mutations, probe sweeps, and pilot runs.
  - Measured on PostgreSQL 17.12 (100 concurrent requests @ 25 VUs): `/platform/status?window=1h` `p50=3.28ms`, `p95=11.81ms`, `p99=23.49ms`; `/platform/evidence` `p50=2.88ms`; `/platform/probes` `p50=1.99ms`.
- **Lossless Batched Durable Telemetry & Middleware Ordering (`internal/observability/telemetry_durable.go`, `internal/observability/durable.go`, `internal/server/server.go`):**
  - Replaced sequential per-bucket inserts with a single `pgx.Batch` round-trip (`UpsertTelemetryRouteBucketsBatch`) and 10s flush timeout.
  - On transient DB failure/timeout, unsent bucket deltas are merged back into `telemetryPending` (bounded at `MaxPendingTelemetryBuckets = 2000`) with a structured `telemetry_flush_failed_requeued` warning — verified at **100% exact parity (0 dropped requests)** across simulated multi-failure retry and live 403-request Postgres 17.12 bursts.
  - Wrapped `obs.Middleware` outside `RouteRateLimiter` and `MaxBodySize` with low-cardinality short-circuit route normalization so `429` and `413` responses are counted in durable telemetry without affecting 5xx-based availability SLO.
- **Fast `Content-Length` `413` Guard, Automatic Background Probes & Upstash TLS Rate Limiter (`internal/middleware/middleware.go`, `internal/middleware/ratelimit.go`, `internal/platformstatus/probes.go`, `cmd/server/main.go`):**
  - Verified fast `413 payload_too_large` rejection on `r.ContentLength` and explicit `Content-Length` header before reading body bytes (with `http.MaxBytesReader` chunked backstop at 2 MiB).
  - Added automatic startup + periodic (`POPDEPLOY_PROBE_INTERVAL`, default `15m`) background 5-journey synthetic probe runner in `cmd/server/main.go` so `/probes` populates automatically after deploy without manual trigger.
  - Extended `RouteRateLimiter` / `APIRateLimiter` to support TLS `rediss://` + Redis 6 ACL `AUTH user pass` (Upstash) and emit `X-RateLimit-Backend: redis|memory`.
- **GitHub Actions CI Release Gate Fixes (`.github/workflows/ci.yml`):**
  - Added `redis:7` service, `nats:2.10 -js` JetStream startup step, `go-version-file: services/control-plane/go.mod`, and `postgresql-client-17` (`pg_dump`/`psql` 17 parity) to `go-control-plane`.
  - Fixed `@popdeploy/sdk` typecheck command to `npx -y -p typescript@5.8 tsc --noEmit`.
  - Migrated `console-build-and-e2e` from `npm install --prefix apps/console` to `pnpm/action-setup@v4` + root `pnpm install --no-frozen-lockfile` so `workspace:*` dependencies resolve cleanly.

## Upgrade 34 — Adversarial Security Suite, Scaled Backup/Restore & Reconciliation, 10/50/100-VU Load & Reproducible Evidence Pack (December 26, 2026)

- **Reproducible Qualification Metadata Schema (`internal/domain/evidence.go`, `internal/evidence/baseline.go`, `internal/openapi/schemas.go`):** Extended `PilotEvidenceSummary` with `source_commit`, `environment_class` (`integration_fixture` | `staging_drill` | `production_observation`), `dataset_bytes`, `tenants_tested`, `users_tested`, `concurrency`, `region`, `provider_mode`, `measurement_definition`, `artifact_sha256`, `known_omissions`, `rerun_command`, and schema-object counts (`indexes_verified`, `constraints_verified`, `sequences_verified`, `rls_policies_verified`), all OpenAPI 3.1 lint-verified.
- **Adversarial Multi-Tenant & Identity Security Suite (`internal/integration/upgrade34_adversarial_security_test.go`):** Verified 240 concurrent pooled `SET LOCAL` RLS operations across 24 workers on a `MaxConns=4` pool (commit, rollback, SQL exception — 0 cross-tenant leaks, 0 stale claims), credential boundaries (401 absent/malformed/expired/wrong-scope, rotated key grace/expiry, instant JWT revocation across `/auth/user`, `/rest/{table}`, `/realtime/stream`), 13/13 cross-org control-plane ownership blocks (403/404, 0 secret leaks), and 8× concurrent duplicate `Idempotency-Key` convergence + `409 resource_locked`.
- **Scaled Backup/Restore + Reconciliation & 10/50/100-VU Load (`internal/integration/upgrade34_scaled_recovery_and_load_test.go`):** Verified real `pg_dump` (79ms, 933,298 bytes) + fresh scratch-DB `psql` restore (76ms) across 4 tables / 10,500 rows (9 indexes, 12 constraints, 4 sequences with exact `last_value`, 4 RLS policies) + 2× idempotent post-cutover delta replay of 50 writes (10ms) to 10,550 rows with 100% SHA-256 parity; plus staged 10/50/100-VU load (640 ops, 0 5xx, p50=4ms, p95=38ms, p99=43ms, exact 104,000 POP Coin wallet/ledger parity, 0 duplicate webhook credits).
- **Console UI, CI Gate & Docs:** Upgraded `PilotEvidencePanel` with 6 suite cards, Environment Class pills, schema-object & dataset badges, Known Omissions disclosures, and rerun commands; added Upgrade 34 CI gate in `.github/workflows/ci.yml`; published `docs/UPGRADE34_QUALIFICATION_EVIDENCE.md`; updated `/guide`, `/` Overview, `LandingPage.tsx`, and Interactive Tutorial Step 16.

## Upgrade 33 — Durable Rolling-Window Telemetry, Per-Route Latency, Synthetic Journey Probes & Canonical OpenAPI 3.1 (December 25, 2026)

- **Database Migration (`migrations/047_durable_telemetry_and_probes.sql`):** Adds idempotent `telemetry_route_buckets` (1-minute UTC route/region buckets) and `synthetic_journey_probes` tables with descending time indexes (verified twice idempotently on PostgreSQL 17.12).
- **Durable Rolling-Window Telemetry & Per-Route Latency (`internal/domain/telemetry.go`, `internal/store/telemetry_*.go`, `internal/observability/telemetry_durable.go`):**
  - Normalizes HTTP route patterns (no high-cardinality raw UUIDs) and flushes 1-minute buckets asynchronously every 5 seconds and on `FlushTelemetry(ctx)` into PostgreSQL so deploys/restarts never wipe availability history.
  - Upgraded `GET /api/v1/platform/status` and `GET /api/v1/observability/slo` with durable `rolling_windows` (`1h`, `24h`, `7d`, `30d`) carrying explicit `request_based` denominator definitions, `observation_hours`, and honest `window_sufficient` booleans, plus `per_route_latency` (`p50`/`p95`/`p99`, sample counts, 5xx rate).
- **Synthetic Customer-Journey Probes (`internal/platformstatus/probes.go`):**
  - Public `GET /api/v1/platform/probes` and authenticated `POST /api/v1/platform/probes/run` executing and persisting 5 real probes separating `control_plane` (`control_plane_health`) from `data_plane` (`auth_session`, `authenticated_db_rw`, `private_storage_signed`, `realtime_sse`).
- **Canonical OpenAPI 3.1.0 Contract & CI Conformance Gate (`internal/openapi/{spec,schemas,paths_core,paths_platform,compatibility,conformance_test}.go`, `.github/workflows/ci.yml`):**
  - Replaced legacy `api.popdeploy.io` with canonical `https://api.popdeploy.dev` (+ `http://localhost:8080`), declared every path template `{param}`, `Idempotency-Key`, typed schemas, `ErrorEnvelope` 4xx/5xx responses, and explicit `security` (`BearerAuth`, `EndUserJWT`, `ProjectAPIKey`, or `[]` public) on every route.
  - Added strict structural OpenAPI 3.1 linter + live HTTP auth conformance test suite wired into CI.
- **Console UI & Showcase (`/status`, `StatusTelemetryPanel.tsx`, `/guide`, `/welcome`, `/`, Tutorial Step 15, E2E Test 48):** Added interactive `1h`/`24h`/`7d`/`30d` rolling SLO tabs with honest sufficiency badges, per-route latency table, and Control Plane vs Customer Data Plane probe dashboard with **Run Probe Sweep**.

---

## Upgrade 32 — Complete 13-Page Engineering Advisory Gap-Closure Audit & Hardening Pass (December 25, 2026)

- **Database Migration (`migrations/046_status_incidents_and_key_rotation.sql`):** Adds idempotent `platform_incidents` table plus `expires_at` and `rotated_from_key_id` columns on `project_api_keys` (verified twice idempotently on PostgreSQL 17.12).
- **Public Status, Incidents & Live SLO Error-Budget Burn Rate (`internal/platformstatus/handlers.go`, `internal/observability/metrics.go`, `apps/console/src/app/status/page.tsx`):**
  - Public `GET /api/v1/platform/status` (CORS, `ETag` + `304 Not Modified`) probing PostgreSQL primary and reporting 6 platform subsystems, live 99.9% SLO error-budget burn rate, active/recent incidents, and 5-subprocessor transparency inventory.
  - Admin `POST /api/v1/platform/incidents` and `PATCH /api/v1/platform/incidents/{incidentId}` + authenticated `GET /api/v1/observability/slo` with `X-Request-Id` correlation.
  - Standalone public `/status` page in PopDeploy Black/Red/White theme, plus showcase links across `/`, `/welcome`, `/guide`, and Interactive Tutorial Step 14.
- **Zero-Downtime Project API Key Rotation (`internal/baas/handlers.go`, `BaaSKeysTab.tsx`):**
  - `POST /api/v1/orgs/{orgId}/projects/{projectId}/baas/keys/{keyId}/rotate` issues a successor key while keeping the previous key valid for a configurable `grace_period_seconds` (1h–72h, or `0` for immediate cutover), automatically enforcing expiry (`401 invalid_api_key`) and recording `baas.api_key.rotated` audit logs.
- **CLI & SDK Contract Parity (`packages/cli`, `packages/sdk`):**
  - Added `popdeploy status`, `releases list|promote|rollback`, `migrate list|export`, and `budget` commands with 10/10 passing `node --test` end-to-end checks.
  - Upgraded `@popdeploy/sdk` `auth.signOut()`/`auth.logout()` to revoke server-side JWT `jti` via `POST /auth/logout`, added authenticated realtime SSE exponential-backoff reconnect, and added `platform.status()`/`compatibility()`.
- **Automated CI Release Gate, Runbooks & Scorecard:** Added `.github/workflows/ci.yml`, `docs/RUNBOOKS.md`, and `docs/UPGRADE32_ADVISORY_GAP_CLOSURE.md` (closing all software-solvable gaps; live payment keys & public npm publish explicitly paused by owner pending business certificates).

---

## Upgrade 31 — Synthetic PopApp Social App Pilot, Timed Backup/Restore & Canary Rollback Drills, and Reliability Evidence Pack (December 25, 2026)

- **Database Migration (`migrations/045_pilot_evidence_packs.sql`):** Adds idempotent `pilot_evidence_runs` table with JSONB measured telemetry and composite indexes (verified twice idempotently on PostgreSQL 17.12).
- **Go Control Plane (`internal/domain/evidence.go`, `internal/store/evidence_*.go`, `internal/evidence/*`, `internal/openapi/spec.go`, `internal/server/server.go`):**
  - Public `GET /api/v1/platform/evidence` (CORS, `Cache-Control: public, max-age=30`, deterministic SHA-256 `ETag` + `304 Not Modified`).
  - Org-scoped `GET /api/v1/projects/{projectId}/evidence` (Viewer+) and `POST /api/v1/projects/{projectId}/evidence/run-pilot` (Developer+, executes 6 live timed checks + canary rollback and persists measured telemetry).
- **Measured PostgreSQL 17.12 Drills (`internal/integration/upgrade31_popapp_pilot_test.go`, `docs/UPGRADE31_PILOT_EVIDENCE.md`):**
  - `TestUpgrade31_PopAppFullStackPilot`: 3 end-users (`alice`, `bob`, `charlie`), native `SET LOCAL` RLS (public `feed_posts`, private `direct_messages` with 0-row leak for `bob`), instant `401 token_revoked` on logout, signed R2 tamper/cross-project guard, durable queue DLQ replay, release canary 5%→25%→100% + **1 ms** internal (**3 ms** HTTP) timed rollback, and 402 budget hard-cap enforcement.
  - `TestUpgrade31_TimedBackupRestoreDrill`: Real `pg_dump` (**68 ms**) + scratch-DB `psql` restore RTO (**31 ms**), **0 s** RPO, **100% SHA-256 parity** across 3 tables / 85 rows (`82c15c29c3b8a7fdfd08df092d6d49384816affc99beeebd82ca6e72a32b40f7`).
- **Console UI (`/observability`, `/guide`, `/`, `/welcome`, Tutorial Step 13, E2E Test 46):** `PilotEvidencePanel` displays all 4 verified drill cards with real measured numbers and an interactive **Run Live Pilot Drill** button.

---

## Upgrade 25 — On-the-Fly Edge Image Optimization & Signed R2 Storage SDK (December 25, 2026)

- **Database Migration (`migrations/041_edge_image_opt_and_signed_r2.sql`):** Adds idempotent `image_opt_settings`, `storage_signed_tokens`, and `image_transform_events` tables with indexes (verified twice idempotently on Postgres 17.12 with `psql -v ON_ERROR_STOP=1`).
- **Go Control Plane (`internal/mediaopt`, `internal/domain/mediaopt.go`, `internal/store/mediaopt_*.go`, `internal/sites/router_gen.go`, `internal/server/server.go`):**
  - Pure-Go bilinear image decoder/resizer/encoder (`image/png`, `image/jpeg`, `scale-down`/`contain`/`cover` fit modes, 4096px decompression-bomb guard) with in-memory LRU/TTL cache (`X-PopDeploy-Image-Cache: HIT|MISS`, `ETag`, `Cache-Control`, original/transformed byte headers) and Postgres transform telemetry.
  - Real HMAC-SHA256 signed upload/download token service (SHA-256 token hash persistence, expiry enforcement, single-use upload protection, `max_bytes` cap, content-type allowlist, live R2 forwarding + local blob store).
  - Edge Router Worker `/_popdeploy/img/<bucket>/<key>` reverse proxy wired into `GenerateEdgeRouterWorkerWithOptions`.
- **`@popdeploy/sdk` (`packages/sdk/src/storage.ts`):** Added `pop.storage.createSignedUploadUrl`, `createSignedUrl`, `upload`, and `getOptimizedImageUrl`.
- **Console UI & Showcase (`apps/console`):** Enhanced `/storage` with tabbed **Edge Image Optimizer** (KPI strip, policy settings, Interactive Transform Tester with live `MISS -> HIT` cache badge & preview) and **Signed R2 SDK** (signed URL generator, 1-click sample PNG upload tester, token status table) working in both Demo and Live modes; updated `/guide`, `LandingPage`, Overview `/`, and onboarding checklist (13 steps).
- **Verified:** 31/31 Go packages passed with `-race` (unit + Postgres 17.12 integration), `@popdeploy/sdk` `tsc --noEmit` clean, 31/31 Next.js pages built, and 42/42 Playwright E2E tests passed in both Demo Mode and Live Mode (Postgres 17.12).

---

## Upgrade 21 — Full-Stack PR Preview Branches (Edge Preview + Isolated Postgres DB Branch, Schema Diff & Auto-Teardown) (December 25, 2026)

- **Database Migration (`migrations/037_preview_db_branches.sql`):** Adds idempotent `preview_db_branches` and `preview_branch_events` tables (verified twice with `ON_ERROR_STOP=1` on Postgres 17.12).
- **Go Control Plane (`internal/previewbranches` + `internal/builds/runner.go` + `internal/gitint/handlers.go` + `internal/server/server.go`):**
  - Supports both live Neon Branches API (`DATABASE_PROVISIONER_MODE=live` + `NEON_API_KEY`) and isolated Postgres schemas (`pr_<num>_<shortid>`) with credential masking.
  - Live `information_schema` Schema Diff engine generating safe, copyable Promotion SQL (`CREATE TABLE IF NOT EXISTS` / `ALTER TABLE ... ADD COLUMN IF NOT EXISTS`).
  - 6 RBAC-protected REST endpoints (`GET/POST /preview-branches`, `GET /diff`, `POST /reseed`, `DELETE`, `GET /events`).
  - Wired into `builds.Runner` (auto-provisions/reuses PR DB branch and streams injected `DATABASE_URL` in live SSE build logs) and GitHub `pull_request` `closed` webhook (automatic teardown when PR closes/merges).
- **Console UI + Showcase:** Added modular `PreviewBranchesPanel`, `CreatePreviewBranchModal`, and `SchemaDiffModal` wired into both `/deployments` (Preview Environments tab) and `/databases` (PR Preview Branches tab), plus updated `/guide`, `LandingPage`, Overview `/`, and `tutorial-steps.ts`.

---

## Upgrade 18 — Full Multi-File Static / SPA / SSR Edge Asset CDN, Custom Redirects/Headers & Atomic Rollbacks (December 25, 2026)

- **Database Migration (`migrations/034_edge_site_bundles.sql`):** Adds `site_asset_manifests` (project asset manifest history with `files_json`, `r2_prefix`, `spa_fallback`, and `is_active`) and `site_routing_rules` (`redirect | rewrite | header` edge routing rules). Verified twice idempotently on Postgres 17.12.
- **Go Control Plane (`internal/sites` + `internal/builds/runner.go` + `internal/server/server.go`):**
  - `CollectAssetBundle`: safely walks build output directories (rejecting symlinks escaping root, skipping dotfiles, enforcing 500-file / 50 MB / 25 MB per-file limits), computes SHA-256 ETags, accurate MIME types, and optimal `Cache-Control` (`immutable` for hashed assets vs `must-revalidate` for HTML).
  - `GenerateEdgeRouterWorker`: emits a self-contained ES-module Cloudflare Worker supporting custom `301/302/307/308` redirects, path rewrites, ETag `304 Not Modified`, R2/inline asset serving, SPA `/index.html` fallback, custom security/response headers, and `/_popdeploy/manifest` metadata.
  - Wired into `builds.Runner` for Vite, Next.js, Astro, and static builds plus 5 RBAC-protected REST endpoints (`GET /sites/manifests`, `POST /sites/manifests/{id}/promote`, `GET/POST/DELETE /sites/rules`) with atomic zero-rebuild rollback/promote.
- **Console UI + Tutorial & Showcase:** Added Black/Red/White `EdgeAssetCdnPanel` on `/deployments` (expandable file inspector, SHA-256 ETags, immutable cache badges, one-click Instant Rollback / Promote, and Redirect/Rewrite/Header rule manager) and updated `/guide`, interactive tutorial steps, `LandingPage.tsx`, and Overview `/`.

---

## Upgrade 11 — Fix `/login` OAuth Demo-Mode Trap, Clean Production Login UI & Neon Demo-Data Cleanup (December 25, 2026)

- **Root cause fixed (`apps/console/src/app/login/page.tsx`):** `/login` previously short-circuited on `if (demoMode || !apiOnline)` and skipped `GET /api/v1/auth/config`, and `startOAuth()` sent **Continue with Google/GitHub** to `/auth/callback?code=demo_oauth_*` whenever a stale Demo Mode flag was saved in `localStorage`. Once the health check settles, a reachable live API is now always the source of truth: `/login` calls `apiClient.getAuthConfig({ forceLive: true })` regardless of the saved demo flag, and OAuth buttons always exit Demo Mode and redirect to `apiClient.oauthStartUrl(provider)` when the API is reachable. The `demo_oauth_*` shortcut is only used when the API is offline.
- **`getAuthConfig({ forceLive })` (`apps/console/src/lib/api.ts`):** Optional `forceLive` bypasses the in-browser demo response so the real `demo_login_enabled`, `oauth_providers`, and Turnstile settings are read even if the client was in Demo Mode. New helpers `clearStoredDemoMode()` and `hasStoredDemoSession()` remove the persisted `eco_auth_demo` flag and any stored `demo_jwt_*` session.
- **Auth context (`apps/console/src/components/ConsoleProvider.tsx`):** New `exitDemoMode()` leaves Demo Mode, clears the persisted demo flag/session, and signs out an active demo session. If the live server reports `demo_login_enabled === false`, `/login` calls it automatically so users are never stuck in Demo Mode on production. `signOut()` now clears the persisted demo flag and resets `demoMode` to `false` whenever the API is online (offline keeps Demo Mode).
- **OAuth callback (`apps/console/src/app/auth/callback/page.tsx`):** Only `demo_oauth_*` codes use the demo shortcut. A real OAuth `code` clears the persisted demo flag, calls `apiClient.setMode(false)`, and is exchanged with the live API, so `exchangeOAuthCode` can never return the Acme Cloud demo owner because of a stale flag or the provider's initial `demoMode = true` state.
- **Clean production login UI:** Demo controls start hidden until the server config answers, so production never flashes them. When `demo_login_enabled === false`, the `(leave empty for demo accounts)` password hint, `Continue with Demo Account`, `Demo personas`, and `Continue in Demo Mode` are all hidden. Offline Demo Mode and explicit demo entry (when demo login is enabled) are preserved.
- **Sign In Turnstile widget fix (`apps/console/src/app/login/page.tsx`):** The `view === "signin"` form was missing `<TurnstileWidget />` (it was only rendered on Create Account and Forgot Password), even though `POST /api/v1/auth/login` enforces Turnstile when enabled, so email/password Sign In would have been rejected with `HTTP 400` in production. The Sign In form now renders the dark-theme Turnstile widget right above the **Sign in** button, and the button stays disabled until a Turnstile token is issued (`busy !== null || (turnstileEnabled && !mfaRequired && !turnstileToken)`). The widget is hidden and the token requirement is skipped on the second step when `mfaRequired` is true, because the TOTP/recovery-code submit goes to `POST /api/v1/auth/mfa/challenge`, which does not re-check Turnstile.
- **`scripts/clean-demo-data.sql`:** Idempotent, foreign-key-safe production reset in a single `BEGIN; ... COMMIT;`. Removes demo projects `prj_edge_01`/`prj_pay_02` (and projects of `org_acme_01`), demo org `org_acme_01` (`acme-cloud`), and demo users `usr_owner_01`, `usr_admin_02`, `usr_dev_03`, `usr_view_04` plus any `%@acmecloud.dev` user, including tenant rows in tables without foreign keys (`observability_logs`, `observability_retention_policies`, `worker_runtime_logs`, `audit_logs`, `payment_webhook_events`) and `org_invites.invited_by` (NO ACTION). Real users and their orgs/projects are preserved. If `popdeployhq@gmail.com` exists, every organization it owns is upgraded to `plan = 'enterprise'` (and `org_subscriptions.plan_id` when a row exists).
- **Verification:** `gofmt` & `go vet` clean, **19/19** Go packages passing with `-race` + `ECO_INTEGRATION=1` against Postgres 17.12, Next.js production build (**24/24** pages), and **27/27** Playwright E2E tests passing in both Demo Mode and Live Mode (including 3 new Upgrade 11 cases: stale `eco_auth_demo=1` still fetches live `/api/v1/auth/config` and **Continue with Google** goes to `/api/v1/auth/oauth/google/start` instead of `demo_oauth_*`; `demo_login_enabled: false` hides every demo control and clears the stale flag; a real OAuth callback code is exchanged with the live API despite a stale demo session). `scripts/clean-demo-data.sql` ran twice (idempotent) on a cloned Postgres 17.12 database `eco_clean_test` with zero FK errors: demo org/users/projects removed, a seeded `PopDeployHQ@gmail.com` owner org and its subscription upgraded `free` → `enterprise`, and unrelated real users/orgs/projects untouched.

## Upgrade 22 — AI Edge Gateway, Semantic Cache & pgvector Studio (December 25, 2026)

- **Migration `038_ai_gateway_pgvector.sql` (idempotent):** Adds `ai_gateway_configs`, `ai_gateway_requests`, `ai_vector_collections`, and `ai_vector_documents` tables with indexes.
- **Control Plane (`internal/aigateway`):** OpenAI-compatible `POST /api/v1/ai/{projectId}/v1/chat/completions` with project BaaS API key + JWT auth, SHA-256 semantic prompt cache (Redis + in-memory TTL, `X-PopDeploy-Cache: HIT/MISS`, `$0.00` on HIT), multi-provider fallback (`xai`, `openai`, `anthropic`, `gemini`), encrypted provider keys, per-project monthly spend cap (`429 budget_exceeded`) & RPM limiter, RBAC config/stats endpoints, and built-in `pgvector` Embeddings & Cosine/L2/Inner-Product Similarity Search Studio.
- **SDK (`packages/sdk` — `@popdeploy/sdk`):** Added `pop.ai.chat(messages, opts)` and `pop.ai.vectors(collectionId).upsert/search`.
- **Console UI & Showcase:** Added `/ai` (`AI Gateway`) with Telemetry & Spend, Live Semantic Cache Playground, `pgvector` Studio, and Routing & Guardrails panels, plus updated `/guide`, `LandingPage`, Overview `/`, and onboarding checklist.
## Upgrade 20 — Built-In Privacy-First Edge Web Analytics, Core Web Vitals & Speed Insights (December 25, 2026)

- **Migration `036_edge_web_analytics.sql` (idempotent):** Adds `analytics_pageviews` (cookieless daily salted `session_hash`, zero PII, no raw IP stored), `analytics_vitals` (`LCP`, `INP`, `CLS`, `FCP`, `TTFB` with official ratings), and `analytics_settings` (`enabled`, `vitals_enabled`, `auto_inject_beacon`, `sample_rate`).
- **Go Control Plane (`internal/analytics`, wired into `internal/server`, `internal/sites`, `internal/builds`, `internal/middleware`):** Public wildcard-CORS `POST /api/v1/projects/{projectId}/analytics/collect` (plus `OPTIONS` preflight) and `< 2 KB` zero-dependency cookieless `GET /api/v1/projects/{projectId}/analytics/beacon.js` (SPA route tracking + `PerformanceObserver` Web Vitals + `navigator.sendBeacon`); RBAC-protected `GET /analytics/summary?range=24h|7d|30d` (pageviews, unique visitors, time-series, top pages/referrers/devices/countries, p75 Core Web Vitals, 0–100 Real Experience Score) and `GET`/`PUT /analytics/settings`; automatic first-party Edge beacon injection (`/_popdeploy/beacon.js` & `/_popdeploy/collect`) inside the Edge Asset CDN Router Worker.
- **Console UI + Tutorial & Showcase:** Added `/analytics` (`Web Analytics` in sidebar) with Real Experience Score gauge, Core Web Vitals p75 cards, SVG traffic chart, breakdown tables, Send Test Beacon button, and Edge Beacon settings + script snippet; updated `/guide`, `LandingPage`, Overview `/`, and guided tour steps.

## Upgrade 10 — Cloudflare Turnstile Bot Protection, Two-Step TOTP 2FA QR & `popd_*` PATs + `@popdeploy/cli` (December 25, 2026)

- **Migration `028_totp_and_pats.sql` (idempotent):** Enhances `user_mfa` (`last_verified_at`, `created_at`, partial index `idx_user_mfa_enabled`) and `api_tokens` (`idx_api_tokens_user_created`, `idx_api_tokens_prefix`) for fast indexed MFA and Personal Access Token lookups.
- **Cloudflare Turnstile Bot Protection (`internal/identity/turnstile.go`, `config.go`, `security/handlers.go`):** Added `TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET_KEY`, and `TURNSTILE_VERIFY_URL` with server-side `TurnstileVerifier` wired into `POST /api/v1/auth/signup`, `POST /api/v1/auth/login`, and `POST /api/v1/auth/forgot-password`. Exposed `turnstile_enabled` & `turnstile_site_key` on `GET /api/v1/auth/config`, added `turnstile_bot_protection` check to `/security/overview`, updated Next.js CSP (`script-src` & `frame-src`) for `https://challenges.cloudflare.com`, and wired the dark-theme `TurnstileWidget` into Console `/login`.
- **Two-Step Authenticator App TOTP 2FA (`token.go`, `mfa.go`, `handlers.go`, `QrCodeSvg.tsx`):** Added short-lived (5-min) purpose-scoped MFA challenge tokens (`SignMFAChallenge` / `VerifyMFAChallenge` rejected by regular API auth), `POST /api/v1/auth/mfa/challenge` (rate-limited + brute-force lockout + single-use recovery code consumption), `POST /api/v1/auth/mfa/confirm`, `POST /api/v1/auth/mfa/disable` (with password or TOTP verification), zero-dependency pure-TS inline `QrCodeSvg` scanner on `/settings`, and seamless two-step challenge verification on `/login`.
- **Branded `popd_*` Personal Access Tokens & `@popdeploy/cli` (`packages/cli`):** Upgraded `GeneratePAT` to mint 32-byte `popd_*` tokens while preserving backward compatibility for legacy `eco_pat_*` tokens in `IsPAT`. Added zero-dependency Node 20+ ESM CLI `@popdeploy/cli` (`popdeploy login`, `whoami`, `projects`, `env pull`, `deploy`, `0600` credential storage) with `node:test` suite and a live CLI Quickstart panel on Console `/settings`.
- **Verification:** `gofmt` & `go vet` clean, **19/19** Go packages passing with `-race` + Postgres 17.12 integration tests (`028_totp_and_pats.sql` applied twice idempotently), `@popdeploy/cli` `node:test` suite passing, Next.js production build (**24/24** pages), and **24/24** Playwright E2E tests passing in both demo and live modes.

## Upgrade 9 — Full-System Audit, Safe Legacy Brand Scrub & Advanced Security Hardening (December 25, 2026)

- **SSRF Outbound IP Defense (`internal/httputil/ssrf.go`):** Added `IsPrivateOrReservedIP`, `ValidatePublicHost`, `ValidatePublicURL`, `ValidatePublicPostgresURL`, and `NewSafeHTTPClient` (dial-time IP verification + redirect validation blocking `127.0.0.0/8`, `::1`, RFC1918 `10/8`, `172.16/12`, `192.168/16`, link-local & cloud metadata `169.254.0.0/16`, `fe80::/10`, CGNAT `100.64.0.0/10`, and `0.0.0.0/8`). Wired into all 4 outbound sinks: `migrations/verify-postgres`, `migrations/verify-cutover`, `workers/logs/probe`, `webhooks` (`Create`/`Update`/`deliver`), and `security` (`AlertWebhookURL` / `SendTestAlert`). Controlled via `ALLOW_PRIVATE_NETWORK_PROBES` (defaults to `false`).
- **Brute-Force Lockout & Auth Hardening (`internal/identity/lockout.go`, `token.go`, `password.go`, `handlers.go`):** Added thread-safe bounded per-email + per-IP login failure tracker (8 failed attempts / 15 min → `HTTP 429 account_temporarily_locked` with `Retry-After`, audit log, and `brute_force` security alert; resets on successful login). Enforced 72-byte bcrypt ceiling across `HashPassword`, `VerifyPassword`, `Register`, `Signup`, `ResetPassword`, and `Login`. Hardened `TokenSigner.Verify` to decode the JWT header and strictly require `alg == "HS256"` (blocking `alg: none` and algorithm confusion).
- **DoS Limits, Error Hygiene, RBAC, CORS & Security Headers:** Added global `middleware.MaxBodySize` (2 MB default API cap, 25 MB upload cap → `413 payload_too_large`), sanitized all 15 HTTP 500 raw `err.Error()` leaks, enforced `orgId == project.OrgID` in `Guard.RequireProjectRole`, strengthened API headers (`HSTS`, strict `Content-Security-Policy`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`), tightened production CORS defaults, and added `poweredByHeader: false` + full security headers (HSTS, CSP, X-Frame-Options, Referrer-Policy, Permissions-Policy) in `apps/console/next.config.ts`.
- **Production Security Readiness:** Extended `GET /api/v1/orgs/{orgId}/security/overview` (and Demo Mode parity in `/settings`) with live readiness checks for `ssrf_guard`, `brute_force_lockout`, `request_size_limits`, and `oauth_providers`.
- **Safe Legacy Brand Scrub:** Updated `/healthz` service name from `eco-control-plane` to `popdeploy-control-plane`, removed hidden `Cloudflare-First Plane` span, scrubbed visible `acmecloud.dev` form placeholders and outdated preview README banner while preserving Go module paths, Postgres DB name, `@eco/*` workspace packages, and `ECO_*` env var compatibility.
- **Verification:** `gofmt` & `go vet` clean, **18/18** Go unit packages (`-race`) including new `TestUpgrade9_*` security tests + Postgres 17.12 integration suite (`-race`), Next.js production build (**24/24** pages), and Playwright E2E suite in both demo and live modes.

## Milestone 1 — Real User Sign-Up, Passwords & Email Verification (December 24, 2026)

- **Migration `019_real_auth.sql`** (root `migrations/`, idempotent): normalizes `users.password_hash` to `NOT NULL DEFAULT ''`, adds `users.email_verified`, `users.email_verified_at` and `users.sessions_valid_after`, and creates `auth_tokens` (`id`, `user_id`, `token_hash`, `purpose` ∈ `email_verify` | `password_reset`, `expires_at`, `used_at`, `created_at`) with indexes on `token_hash` and `(user_id, purpose, created_at)`. Accounts that existed before the migration (including seeded demo accounts) are backfilled as verified; the backfill only runs when the column is first added, and `seeds/demo_seed.sql` marks the demo accounts verified.
- **Store:** `domain.User` gains `EmailVerified`, `EmailVerifiedAt`, `SessionsValidAfter`; new `domain.AuthToken`; `Store` gains `CreateAuthToken`, `GetAuthTokenByHash`, `MarkAuthTokenUsed`, `InvalidateAuthTokens`, `MarkUserEmailVerified`, `RevokeUserSessions` (implemented in `real_auth_memory.go` / `real_auth_postgres.go`).
- **Config:** `AUTH_ALLOW_DEMO_LOGIN` (default `true`), `RESEND_API_KEY` (optional), `EMAIL_FROM` (default `PopDeploy <noreply@popdeploy.dev>`), `CONSOLE_PUBLIC_URL` (default `http://localhost:3000`).
- **Mailer (`internal/identity/mailer.go`):** `Mailer` interface; `ResendMailer` (`POST https://api.resend.com/emails`) when `RESEND_API_KEY` is set, otherwise `LogMailer` which logs a structured preview with the link and never fails sign-up.
- **Endpoints:** `POST /api/v1/auth/signup` (user + default workspace + owner membership + `My First App` starter project, 24h verification token stored as SHA-256, session token; preview token only in dev log-mailer mode), `POST /api/v1/auth/verify-email`, `POST /api/v1/auth/resend-verification`, `POST /api/v1/auth/forgot-password` (always 200), `POST /api/v1/auth/reset-password` (revokes earlier session JWTs). `/auth/login` requires the bcrypt password for password accounts and keeps passwordless demo login unless `AUTH_ALLOW_DEMO_LOGIN=false`. `/auth/me` returns `email_verified`, `email_verified_at` and `has_password`. Existing `/auth/register` is unchanged.
- **Console:** `/login` gains **Sign In** / **Create Account** tabs, a password field, “Continue with Demo Account”, and inline **Forgot password** / **Reset password** views (also opened by `?reset_token=`); new `/verify-email` page handles `?verify_token=` (and `/login?verify_token=` redirects there); `AppShell` shows a subtle unverified-email banner with **Resend verification email** only when `user.email_verified === false`. PopDeploy Black/Red/White theme and the Overview layout are unchanged.
- **Verification:** `gofmt -l .` clean, `go vet ./...` clean, `go test -race -count=1 ./...` with `ECO_INTEGRATION=1` (Postgres 17, Redis, NATS) passed; new tests `real_auth_test.go` (memory + Postgres persistence, duplicate 409, wrong password 401, verification, resend, forgot/reset, session revocation, demo login disabled, preview tokens hidden with Resend) and `mailer_test.go`. `pnpm --filter @eco/console build` succeeded (15 routes) and Playwright smoke suite passed **7/7**; a browser walkthrough covered sign-up → banner → verify → password login → forgot/reset → login with the new password.

## Milestone 2 — Real Tenant Postgres Databases via the Neon API (December 24, 2026)

- **Migration `020_neon_databases.sql`** (root `migrations/`, idempotent): adds `provider` (`stub` default | `local_postgres` | `neon`), `external_project_id`, `external_branch_id`, `connection_uri_pooled_enc`, `connection_uri_direct_enc`, `neon_region`, `neon_host`, `neon_database`, `neon_role` to `database_instances`, backfills `provider='local_postgres'` for existing local tenant databases, and widens the `provision_mode` check to allow `neon`. For Neon databases `connection_uri` stores only the **masked** URI; the pooled and direct URIs are stored AES-256-GCM encrypted with the same key ring used for env vars (`ECO_ENCRYPTION_KEYS` / `ECO_ENCRYPTION_KEY`).
- **Store:** `Store.SetDatabaseProviderMeta` (memory + Postgres). Provider metadata is loaded alongside the existing database columns, and in-memory lifecycle updates preserve it.
- **Config:** `DATABASE_PROVISIONER_MODE` (`stub` default | `live`), `NEON_API_KEY` (optional, required for live), `NEON_API_BASE_URL` (default `https://console.neon.tech/api/v2`), `NEON_DEFAULT_REGION` (default `aws-us-east-1`), `NEON_ORG_ID` (optional, for organization API keys). `live` without `NEON_API_KEY` logs a warning and falls back to stub.
- **Neon client (`internal/databases/neon_client.go`):** `NeonClient` calls Neon REST API v2 with `Authorization: Bearer <NEON_API_KEY>`: `CreateDatabase` (`POST /projects`, parses project id, primary branch id, database, role, password, endpoint host and `connection_uris`, and derives pooled `-pooler` and direct URIs), `CreateBranch` (`POST /projects/{id}/branches` with parent branch and a read-write endpoint), `DeleteBranch`, `DeleteDatabase` (404 treated as already deleted) and `LiveProbe` / `GetProjectStatus` (`GET /projects`). `NeonProvisioner` implements the existing `Provisioner` interface (`Mode() == "neon"`).
- **Handlers:** live create provisions a Neon project (optional `neon_region` in the request body; otherwise the platform region is mapped to the closest Neon region) and rolls the Neon project back if the DB insert fails. Branching a Neon database creates a real Neon branch; deleting a Neon branch deletes the Neon branch, and deleting a Neon root deletes the Neon project (409 `database_has_branches` while child branches still exist). Existing stub/local_postgres databases are unchanged.
- **Endpoints:** `GET /api/v1/projects/{projectId}/databases/{dbId}/connection` (viewer+; masked pooled & direct URIs by default; `?reveal=true` returns plaintext for developer/admin/owner, 403 for viewers, audited as `database.connection_revealed` / `database.connection_reveal_denied`, `Cache-Control: no-store`). `GET /api/v1/system/databases/provisioner` (viewer+ in any org; `?probe=true` runs a live Neon API check).
- **Console:** Databases page shows a `Provisioner: Neon Live | Stub` pill, a `Neon Live` / `Stub` provider badge per database, a **Neon Region** selector (`aws-us-east-1`, `aws-eu-central-1`, `aws-ap-southeast-1`, …) in the Provision modal, and a **Connection Strings (Pooled & Direct)** panel with Reveal / Hide + Copy. For Neon databases, Reveal calls the connection endpoint; stub databases keep their existing client-side reveal. Black/Red/White theme and existing E2E selectors are unchanged.
- **Verification:** `gofmt -l .` clean, `go vet ./...` clean, `go test -race -count=1 ./...` with `ECO_INTEGRATION=1` passed, including new `internal/databases/neon_provisioner_test.go` (mock Neon HTTP server), `internal/server/neon_databases_test.go` (live lifecycle, masking, reveal RBAC, stub default, missing-key fallback) and `internal/integration/neon_provisioner_test.go` (Postgres 17: migration 020, encrypted at rest, restart persistence, lifecycle, branch/delete). `pnpm --filter @eco/console build` succeeded (15 routes); Playwright smoke passed 7/7 in demo mode and 7/7 against the live control plane; a browser walkthrough against a mock Neon API verified the pill, badge, masked → revealed pooled/direct URIs and UI provisioning.

## Milestone 3 — Real Billing & Payments: Stripe + East Africa Mobile Money (December 24, 2026)

- **Migration `021_real_billing.sql`** (root `migrations/`, idempotent): creates `billing_subscriptions` (per-org live billing metadata: `billing_provider` ∈ `stub|stripe|flutterwave`, `external_customer_id`, `external_subscription_id`, `payment_channel` ∈ `card|mobile_money`, `currency` ∈ `USD|TZS|KES|UGX`), `billing_payments` (`id`, `org_id`, `provider`, `payment_channel`, `plan_id`, `amount_cents`, `currency`, `status` ∈ `pending|succeeded|failed|canceled`, `external_ref`, `checkout_url`, `phone_number`, `network`, `created_at`, `updated_at`) and `billing_webhook_events` (`provider`, `event_id`, `received_at`; primary key `(provider, event_id)`) for strict webhook idempotency.
- **Store:** `domain.BillingProviderState`, `domain.BillingPayment`; `Store` gains `GetBillingProviderState`, `UpsertBillingProviderState`, `FindOrgByBillingExternalID`, `CreateBillingPayment`, `GetBillingPayment`, `GetBillingPaymentByExternalRef`, `UpdateBillingPayment`, `ListBillingPayments`, `RecordBillingWebhookEvent`, `DeleteBillingWebhookEvent` (implemented in `real_billing_memory.go` / `real_billing_postgres.go`).
- **Config:** `BILLING_PROVIDER_MODE` (`stub` default | `live`); Stripe `STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET`, `STRIPE_PRICE_PRO`, `STRIPE_PRICE_TEAM` (price for the Enterprise plan; `STRIPE_PRICE_ENTERPRISE` alias), `STRIPE_API_BASE_URL` (default `https://api.stripe.com`); Flutterwave `FLUTTERWAVE_SECRET_KEY`, `FLUTTERWAVE_WEBHOOK_HASH`, `FLUTTERWAVE_API_BASE_URL` (default `https://api.flutterwave.com/v3`). In `live` mode a provider whose secret key is unset falls back to simulated checkout.
- **Clients (`internal/billing/`):** `stripe_client.go` — `CreateCheckoutSession` (`POST /v1/checkout/sessions`, form-encoded, `mode=subscription`, price, success/cancel URLs, `metadata[org_id]`, `metadata[plan_id]`, `client_reference_id`), `CreatePortalSession` (`POST /v1/billing_portal/sessions`), and `VerifyStripeSignature` (HMAC-SHA256 over `<t>.<payload>`, constant-time compare, 5-minute timestamp tolerance, multiple `v1=` signatures supported). `mobile_money_client.go` — Flutterwave v3 mobile money for Tanzania (`TZS`: MPESA, TIGOPESA, AIRTEL, HALOPESA), Kenya (`KES`: MPESA) and Uganda (`UGX`: MTN, AIRTEL); `InitiateMobileMoneyPayment` uses the direct charge API (`POST /charges?type=mobile_money_tanzania|mpesa|mobile_money_uganda`) when a phone number is given, otherwise hosted checkout (`POST /payments`); `VerifyTransaction` (`GET /transactions/{id}/verify`) and constant-time `verif-hash` verification.
- **Endpoints:** `GET /api/v1/orgs/{orgId}/billing/providers`, `POST /api/v1/orgs/{orgId}/billing/checkout` (plan checkout when the body carries `provider`; requests without `provider` keep the existing invoice checkout unchanged), `POST /api/v1/orgs/{orgId}/billing/portal`, `GET /api/v1/orgs/{orgId}/billing/payments`, `POST /api/v1/billing/webhooks/stripe` (public, `Stripe-Signature` verified; `checkout.session.completed`, `customer.subscription.updated`, `customer.subscription.deleted` → free/canceled, `invoice.payment_succeeded`), `POST /api/v1/billing/webhooks/flutterwave` (public, `verif-hash` verified; `charge.completed` is re-verified with Flutterwave, amount/currency checked, then the plan is upgraded). Both webhooks are idempotent on provider retries.
- **Console:** the Usage & Billing page gains a **Payment Methods & Checkout** card: **Billing Mode** badge (`Live`/`Stub`), **Card (Stripe — USD)** vs **Mobile Money (Tanzania / Kenya / Uganda)** toggle, plan selector, country/currency (`TZS`, `KES`, `UGX`), network selector, phone input (`+255…`), local-currency price, **Manage Subscription (Stripe Portal)** (shown when a Stripe customer exists) and a **Payment History** table. Black/Red/White theme and existing E2E selectors unchanged; demo mode simulates checkout client-side.
- **Verification:** `gofmt -l .` clean, `go vet ./...` clean, `ECO_INTEGRATION=1 ECO_REPO_ROOT=… go test -race -count=1 ./...` — **131/131 passed**, including `internal/server/real_billing_test.go` (providers, stub fallback, live-without-keys fallback, legacy invoice checkout compatibility, Stripe checkout/portal/signature/tolerance/idempotency/subscription lifecycle, Flutterwave TZ/KE/UG initiation + `verif-hash` + verify + upgrade + replay, failed verification) and `internal/integration/real_billing_test.go` (Postgres 17.12, migration 021 applied twice, restart persistence). `pnpm --filter @eco/console build` succeeded (15 routes); Playwright smoke **7/7** demo mode and **7/7** against the live control plane; browser walkthrough against the live API verified the card, mobile-money selectors, simulated checkout and payment history.

## Executive Summary

**PopDeploy `v1.0.0` — Production-Ready Foundation Complete.** All planned Phase 1 (Batches 1–9), Phase 2 (Batches 1–4), and Final Production Cutover Foundation (Batches 1–2) milestones are implemented, verified end-to-end, and packaged.

- **Control Plane (`services/control-plane`):** **119 HTTP routes** (100% documented 1:1 in `docs/API.md`) across **18 idempotent Postgres 17 migrations (`001`–`018`)** with dual `PostgresStore` + pre-seeded `MemoryStore`.
- **Console (`apps/console`):** **14 Next.js 15 App Router routes** with JWT auth + MFA + Demo Mode, live polling, full production UI cards, and a **verified runnable Playwright Chromium E2E smoke suite (7/7 specs passing)**.
- **CLI (`popdeploy v1.0.0`):** Complete command-line client with TTY tables, `--json` output, interactive REPL, bundle deploys, Cloudflare multi-probe verify, backup verify & restore dry-run, placement advisor, scoped PATs, MFA, checkout stubs, and durable observability retention & pruning.
- **Production Operations Docs:** `docs/PRODUCTION.md`, `docs/CLOUDFLARE_LIVE.md`, `docs/PAYMENTS_PRODUCTION.md`, `docs/SSO_MFA_SETUP.md`, `docs/API.md`, `docs/CLI.md`, and `apps/console/e2e/README.md`.

---

## Final Production Batch 2 Delivery Summary (`v1.0.0`)

- **Migration `018_observability_retention.sql`:** Added `observability_retention_policies` (`org_id`, `log_retention_days`, `metric_retention_days`, `auto_prune_enabled`, `prune_interval_minutes`, `last_pruned_at`, `updated_at`), supporting indexes on `observability_logs` and `observability_metric_rollups`, and default seed for `org_acme_01`.
- **Durable Observability Retention & Auto-Pruning:** Added `GET/PUT /api/v1/orgs/{orgId}/observability/retention` (viewer+ / admin+ with 1..3650d and 5..1440m bounds validation + `observability.retention_updated` audit log), `POST /api/v1/orgs/{orgId}/observability/prune` (prunes both expired org logs and expired metric rollups, updates `last_pruned_at`, records `observability.pruned`), background `Hub.StartRetentionPruner` goroutine wired in `cmd/server/main.go` with graceful shutdown, and `ECO_LOG_RETENTION_DAYS` / `ECO_METRIC_RETENTION_DAYS` / `ECO_OBSERVABILITY_AUTO_PRUNE` config flags.
- **Console & CLI (`v1.0.0`):** Added **Observability Retention Policy** card (`ObservabilityRetentionCard`) with **Run Prune Now** on Console `/settings`, bumped `popdeploy` to `v1.0.0`, and added `popdeploy observability retention`, `popdeploy observability prune`, and `popdeploy db restore-dry-run`.
- **Runnable Browser E2E Tests:** Installed `@playwright/test` in `@eco/console`, updated `playwright.config.ts` to auto-detect system Chrome/Chromium (or `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH`) and honor `ECO_E2E_BASE_URL`, verified all **7/7 Playwright E2E specs passing** against the built Next.js 15 console, and updated `apps/console/e2e/README.md`.
- **Final Production Checklist & 1:1 Docs Audit:** Authored `docs/PRODUCTION.md`, audited all **119/119** routes 1:1 against `docs/API.md` (0 missing), and updated `docs/CLI.md` and `README.md` to `v1.0.0`.

### Final Production Batch 2 Verification (`v1.0.0`)
- `gofmt -l .`: **0 unformatted files**; `go build ./...`, `go vet ./...`, `make build-cli` (`popdeploy 1.0.0`): **clean**.
- `go test -count=1 ./...`: **81/81 unit tests passed**; `go test -race -count=1 ./...`: **passed (0 races)**.
- `ECO_INTEGRATION=1 ./scripts/test-integration.sh`: **16/16 passed** against live Postgres 17.12, Redis 8, and NATS 2.10.24 JetStream across all 18 migrations (including `TestObservabilityRetentionPolicyAndPrunePersistsAcrossRestart`).
- `pnpm --filter @eco/shared-types typecheck`, `pnpm --filter @eco/console typecheck`, `pnpm --filter @eco/console build`: **clean (14/14 routes)**.
- `ECO_E2E_BASE_URL=http://127.0.0.1:3100 ECO_E2E_DEMO=1 pnpm --filter @eco/console test:e2e`: **7/7 Playwright Chromium E2E specs passed**.
- **Final Artifact:** `/workspace/artifacts/eco-upgradable-final-production.tar.gz` (mirrored to `/workspace/artifacts/eco-upgradable-latest.tar.gz`).

---

## Final Production Batch 1 Delivery Summary (`v1.0.0-rc1`)

- **Migration `017_production_foundation.sql`:** Extended `database_instances` (`isolation_level`, `tenant_db`, `tenant_role`), extended `database_backups` (`backup_format`, `retention_days`), and added `payment_webhook_events` for durable idempotency.
- **Multi-probe Live Cloudflare Verification & Guide:** Extended `POST /api/v1/system/cloudflare/verify` to run up to 3 read-only probes in `live` mode (`token_verify`, `r2_buckets_probe`, `workers_scripts_probe`) with per-probe `status`, `detail`, `latency_ms`, and `ready_for_live`, never leaking secrets; expanded `docs/CLOUDFLARE_LIVE.md` with scopes, staging/prod matrix, cutover, and stub rollback.
- **Stronger Tenant Postgres Isolation & Backup Dry-Run:** Added `ECO_DB_ISOLATION_MODE` (`schema` | `database` | `dedicated_cluster_stub`) supporting dedicated per-tenant Postgres databases + least-privilege roles (`eco_db_<id>`, `eco_role_<id>`) with graceful fallback and clean teardown, backup `backup_format` (`logical_sql` | `pg_basebackup_stub`) & `retention_days`, and non-destructive `POST /api/v1/projects/{projectId}/databases/{dbId}/backups/{backupId}/restore-dry-run`.
- **Payment Processor Production-Readiness:** Added durable `payment_webhook_events` idempotency (`200 already_processed`, `idempotent_replay: true` on duplicate `event_id`), Stripe-style `Stripe-Signature` 300-second timestamp replay protection (`401 webhook_timestamp_expired`), and `docs/PAYMENTS_PRODUCTION.md`.
- **SSO / MFA Production Hardening:** Added login-time MFA enforcement (`401 mfa_required` -> TOTP or recovery code), `POST /api/v1/auth/mfa/recovery-codes/regenerate` (requiring current TOTP, returning 8 fresh codes once), SSO domain enforcement (`403 sso_enforced`), inline MFA code input on Console `/login`, **Regenerate Recovery Codes** on Console `/settings`, and `docs/SSO_MFA_SETUP.md`.

### Final Production Batch 1 Verification (`v1.0.0-rc1`)
- `gofmt -l .`, `go build ./...`, `go vet ./...`: clean.
- `go test -count=1 ./...`: **79/79 unit tests passed**; `go test -race -count=1 ./...`: **passed (0 races)**; `make build-cli`: clean.
- `ECO_INTEGRATION=1 ./scripts/test-integration.sh`: **15/15 passed** against live Postgres 17.12, Redis 8, and NATS 2.10.24 JetStream across all 17 migrations (including `TestProductionBatch1HardeningPersistsAcrossRestart`).
- `pnpm --filter @eco/shared-types typecheck`, `pnpm --filter @eco/console typecheck`, `pnpm --filter @eco/console build`: **0 errors** (14 static pages).

---

## Phase 2 Delivery Summary (Batches 1–4)

### Phase 2 Batch 1 — Live Cloudflare Verification & `eco.json` Bundle Uploads
- **Live Cloudflare verification path:** Credential-safe `GET /api/v1/system/cloudflare/status` and `POST /api/v1/system/cloudflare/verify` (masked account ID, zero network calls in default `stub` mode, read-only token verify in `live` mode), startup diagnostics, `docs/CLOUDFLARE_LIVE.md`, Console Cloudflare Adapter Readiness card, and `popdeploy cloudflare status|verify`.
- **`eco.json` bundle upload deploys (`migration 013`):** `deployment_bundles` table, `POST /api/v1/projects/{projectId}/deployments/bundle` (parses/validates `eco.json` from `.tar.gz`/`.zip`/JSON, checks `env_required` warnings, stores SHA-256 artifacts, enqueues async deploys), `GET .../bundle`, `popdeploy deploy --bundle`, `examples/hello-eco-worker/deploy.sh --bundle`, and Console manifest previews.

### Phase 2 Batch 2 — Tenant Postgres Provisioning, WAL Backups & Regional Placement
- **Tenant Postgres & WAL-style backups (`migration 014`):** Dual `Provisioner` (`stub` default + `local_postgres` mode creating isolated `eco_tenant_<id>` schemas), real `pg_current_wal_lsn()` `.tar.gz` archives with SHA-256 manifests, and `POST .../backups/{backupId}/verify` + `popdeploy db backup-verify`.
- **Regional workload placement:** `internal/regions/placement.go` (`POST .../placement/recommend`) scoring regions by data residency, capability (`postgres`/`r2`/`workers`), primary-region affinity, latency tier, and health, returning primary + failover regions and wired into DB, R2, and deployment provisioning + Console Placement Advisor + `popdeploy placement recommend`.

### Phase 2 Batch 3 — Payment Processor Stub & SSO/MFA + PAT Scopes
- **Stripe-style payments (`migration 015`):** `payment_customers` and `payment_checkout_sessions` tables, `POST/GET .../billing/checkout`, `POST .../complete-stub`, and HMAC-SHA256 verified `POST /api/v1/webhooks/payments` settling invoices idempotently + Console checkout controls + `popdeploy billing checkout`.
- **SSO/MFA + PAT scopes (`migration 015`):** AES-256-GCM encrypted TOTP MFA (`GET/POST/DELETE /api/v1/auth/mfa/*`) with 8 SHA-256 recovery codes, per-org OIDC/SAML SSO config (`GET/PUT /api/v1/orgs/{orgId}/sso`, `POST /api/v1/auth/sso/authorize`), and enforced PAT scopes (`read:all`, `read:projects`, `write:deployments`, `write:databases`, `write:storage`, `write:env`, `admin:billing`, `admin:security`, `*`) + Console Security card + `popdeploy mfa` & `popdeploy tokens create --scopes`.

### Phase 2 Batch 4 — Durable Observability & Browser E2E Scaffolding (v0.10.0)
- **Durable observability (`migration 016`):**
  - Added `observability_logs` (indexed by project, level, component + `created_at DESC`) and `observability_metric_rollups` (unique `(bucket_start, window_minutes)`).
  - Extended `internal/observability.Hub` with bounded non-blocking async log persistence, deterministic `Flush(ctx)`, periodic & on-demand `FlushMetricsRollup(ctx)`, and graceful `Close(ctx)` on `SIGTERM`.
  - Added 4 endpoints: `GET /api/v1/observability/logs/history`, `GET /api/v1/observability/metrics/history`, `POST /api/v1/observability/metrics/snapshot`, and `POST /api/v1/observability/logs/prune`.
  - Upgraded Console `/settings` Observability card with **Live Ring / Durable History** toggle, **Snapshot Metrics** button, and **Durable Metrics Rollups** hourly table.
  - Bumped `popdeploy` to **v0.10.0** with `popdeploy logs --project <id> --history` and `popdeploy observability metrics [--history] | snapshot`.
- **Browser E2E test scaffolding (`apps/console/e2e/`):**
  - Added `apps/console/playwright.config.ts`, `apps/console/e2e/smoke.spec.ts` (7 specs covering `/login`, `/`, `/deployments`, `/databases`, `/usage`, `/upgrades`, `/settings`), `apps/console/e2e/README.md`, and `test:e2e` / `test:e2e:list` scripts in `apps/console/package.json`.

---

## Complete Platform Inventory (Phase 1 Batches 1–9 + Phase 2 Batches 1–4)

| Layer | Inventory |
| --- | --- |
| **Migrations** | 16 idempotent SQL migrations (`001_initial_schema.sql` through `016_durable_observability.sql`) |
| **HTTP API** | **115 routes** documented 1:1 in `docs/API.md` |
| **Control Plane** | Modular monolith in `services/control-plane/internal/`: `audit`, `billing`, `bundles`, `cli`, `cloudflare`, `config`, `databases`, `deployments`, `domain`, `envvars`, `gitint`, `httputil`, `identity`, `jobs`, `metering`, `middleware`, `observability`, `orgs`, `payments`, `projects`, `regions`, `server`, `storage`, `store`, `upgrades`, `webhooks` |
| **Console UI** | 14 Next.js 15 static/App Router pages (`/`, `/login`, `/deployments`, `/databases`, `/storage`, `/upgrades`, `/env`, `/usage`, `/audit`, `/identity`, `/settings`, etc.) + Playwright E2E suite |
| **CLI** | `popdeploy v0.10.0` — `init`, `login`, `whoami`, `logout`, `orgs`, `projects`, `deploy` (incl. `--bundle`), `db` (incl. `backups`, `backup-verify`), `storage`, `env`, `upgrade`, `git`, `tokens` (incl. `--scopes`), `mfa`, `billing` (incl. `checkout`), `regions`, `placement`, `cloudflare`, `logs` (incl. `--history`), `observability`, `webhooks`, `jobs`, `audit`, `interactive` |
| **Examples & Docs** | `examples/hello-eco-worker/`, `README.md`, `docs/QUICKSTART.md`, `docs/API.md`, `docs/CLI.md`, `docs/ARCHITECTURE.md`, `docs/CLOUDFLARE_LIVE.md`, ADRs `0001`–`0004` |

---

## Final Verification Matrix (v0.10.0)

| Check | Result |
| --- | --- |
| `gofmt -l .` | Clean (0 unformatted files) |
| `go build ./...` & `go vet ./...` | Clean (0 warnings/errors) |
| `go test -count=1 ./...` | **72/72 unit tests passed** |
| `go test -race -count=1 ./...` | **Passed (0 data races)** |
| `make build-cli` | `popdeploy 0.10.0` built cleanly |
| `ECO_INTEGRATION=1 ./scripts/test-integration.sh` | **14/14 passed** against live Postgres 17.12, Redis 8, NATS 2.10.24 JetStream across all 16 migrations (including `TestPhase2Batch4DurableObservabilityPersistsAcrossRestart`) |
| Live smoke test | Verified `POST /api/v1/observability/metrics/snapshot`, `popdeploy logs --project prj_edge_01 --history`, `popdeploy observability metrics --history`, and clean `SIGTERM` exit 0 |
| `pnpm --filter @eco/shared-types typecheck` | **0 errors** |
| `pnpm --filter @eco/console typecheck` | **0 errors** |
| `pnpm --filter @eco/console build` | **0 errors** (14 static pages generated) |
| Playwright E2E scaffolding | TypeScript syntax verified for `playwright.config.ts` and `e2e/smoke.spec.ts` |

---

## Remaining Production-Cutover Boundaries & Phase 3 Roadmap

### Current Stub / Preview Boundaries
- Default data-plane adapters for Cloudflare Workers/Pages, R2, outbound webhooks, payment checkout settlement, and SSO IdP redirects run in safe `stub` mode unless live credentials are configured (`live` Cloudflare path is wired and documented in `docs/CLOUDFLARE_LIVE.md`, untested against a live Cloudflare account).
- `ECO_DB_PROVISION_MODE=local_postgres` isolates tenant schemas in one Postgres cluster; dedicated per-tenant Postgres instances/clusters and real PITR WAL replay are Phase 3.
- Regional placement is control-plane scoring & policy enforcement; actual multi-region compute/DB routing requires regional workers.

### Phase 3 Roadmap
1. Live Cloudflare end-to-end verification (real Workers upload, R2 object lifecycle, custom domains/TLS).
2. Dedicated tenant Postgres cluster orchestration + continuous WAL archiving to R2 + automated PITR restore.
3. Live Stripe Billing integration (webhooks, payment methods, proration, dunning).
4. Full OIDC/SAML IdP token exchange & SCIM directory sync.
5. Distributed regional data-plane agents & active-active failover.
6. CI pipeline executing the Playwright E2E suite against an ephemeral Docker Compose stack.

## Milestone 4 — Custom Domains & Branded URLs (December 24, 2026)

- **Migration `022_custom_domains.sql`** (idempotent): `custom_domains` table (`id`, `project_id` FK → `projects` ON DELETE CASCADE, `hostname`, `target_type` `worker|console|r2`, `verification_token`, `cname_target`, `dns_verified`, `ssl_status` `pending|active|failed`, `cloudflare_hostname_id`, `last_error`, `last_checked_at`, `created_at`, `updated_at`), unique index on `LOWER(hostname)` and an index on `project_id`.
- **Store:** `domain.CustomDomain` plus `ListCustomDomains`, `GetCustomDomain`, `FindCustomDomainByHostname`, `CreateCustomDomain`, `UpdateCustomDomain`, `DeleteCustomDomain` in `custom_domains_memory.go` / `custom_domains_postgres.go`.
- **Config:** `CUSTOM_DOMAIN_MODE` (`stub` default \| `live`), `CLOUDFLARE_ZONE_ID`, `POPDEPLOY_APP_DOMAIN`.
- **Backend (`internal/domains/`):** injectable `DNSResolver` (production: `net.DefaultResolver`), `CloudflareHostnamesClient` (create / get / delete custom hostnames), RFC hostname validation, TXT + CNAME verification, audit events `domain.created`, `domain.verified`, `domain.deleted`. Routes registered in `internal/server/server.go` with project RBAC; no existing routes changed.
- **Console:** new `/domains` page in the Black/Red/White theme with an **Add Custom Domain** form (hostname + Worker | Console | R2), per-domain cards with **DNS Verified / Pending** and **SSL Active / Pending** badges, copyable TXT and CNAME records, **Verify DNS** with live check feedback, **Delete** (confirm), a mode badge, and a collapsible **Platform Domain Setup Guide** for `popdeploy.dev` / `api.popdeploy.dev`. **Domains** added to the sidebar and mobile nav; demo mode simulates the flow.

## Upgrade 1 — Public Landing Page & Free-Tier Quota Guardrails (December 25, 2026)

- **Config:** `QUOTA_ENFORCEMENT_ENABLED` (default `true`). Set to `false` to disable enforcement; `GET .../quotas` then reports `enforcement_enabled: false`.
- **Limits (`internal/billing/quotas.go`, org-wide):**

| Plan | Projects | Postgres databases | R2 buckets | Custom domains | Deployments / day (UTC) |
| --- | --- | --- | --- | --- | --- |
| `free` (alias `starter`) | 3 | 2 | 3 | 2 | 20 |
| `pro` | 20 | 10 | 25 | 25 | 500 |
| `enterprise` | 200 | 100 | 250 | 250 | 10,000 |

- **Plan resolution:** the org's `org_subscriptions` plan; otherwise `organizations.plan` when it names a known plan; otherwise `free`. Canceled subscriptions fall back to `free`. The seeded demo org `org_acme_01` is `enterprise`, so existing tests and demos keep generous limits. New sign-ups create `free` orgs (with one starter project), which protects the owner's Neon and Cloudflare accounts from abuse.
- **API:** `GET /api/v1/orgs/{orgId}/quotas` (Viewer+) returns `{ org_id, plan, enforcement_enabled, resources: [{ key, label, used, limit, percent, exceeded }], limits, upgrade_path }`. Resource keys: `projects`, `databases`, `buckets`, `custom_domains`, `deployments_today`.
- **Enforcement:** `CreateProject`, `CreateDatabase` (and database `Branch`, which creates a new instance), `CreateBucket`, custom domain `Create`, `CreateDeployment` and bundle upload deploys. When the limit is reached the API returns **HTTP 429** `quota_exceeded` with details `{ resource, used, limit, plan, upgrade_path: "/billing" }` and writes a `quota.exceeded` audit event. Quota bookkeeping errors never block requests. No migration is required.
- **Console:** new `LandingPage` component (Black/Red/White) with navbar (Features, Stack, Pricing, Sign In, Start Free), hero with terminal deploy preview (`popdeploy.dev` → `edge-commerce-api.popdeployhq.workers.dev`), 4-card core stack, pricing grid (Free $0 / TZS 0, Pro $29 / TZS 75,400, Enterprise $299 / TZS 777,400) and footer. Always available at `/welcome`.
- **Smart root `/`:** signed-in users and demo mode (including the Playwright flow) see the unchanged Overview Console. Unauthenticated visitors in live mode (API reachable, no session) see the public landing page without the console shell.
- **`/login?tab=signup`** opens the Create Account tab (`?mode=signup` still works).
- **Plan Quotas & Guardrails card** on `/usage` and the new `/billing` alias: progress bars for Projects, Postgres Databases, R2 Buckets, Custom Domains and Daily Deploys, with **Nearing limit** (≥ 80%) and **Limit reached** badges. Demo mode computes the same shape locally.
- **Tests:** `internal/server/quotas_test.go` (limits table, demo-org counts, free-plan 429s + audit, pro-plan headroom, enforcement disabled). Playwright adds tests 9–12 (`/welcome`, `/login?tab=signup`, `/billing` quotas card, signed-in `/` overview).

## Upgrade 2: GitHub Auto-Deploy on `git push` & Branch Previews (Complete)
- **Migration `023_github_autodeploy.sql`:** adds `project_git_connections` (encrypted webhook secrets via `ECO_ENCRYPTION_KEY` / `ECO_ENCRYPTION_KEYS`), `github_webhook_deliveries` (idempotent per `(project_id, delivery_id)`), and Git metadata columns on `deployments` (`git_branch`, `git_commit_sha`, `git_commit_message`, `trigger_source`).
- **Control Plane API:**
  - `GET/PUT/DELETE /api/v1/projects/{projectId}/git` (Viewer read, Developer+ write), `POST /api/v1/projects/{projectId}/git/rotate-secret`, `GET /api/v1/projects/{projectId}/git/deliveries`, and `POST /api/v1/projects/{projectId}/git/test-webhook`.
  - Public HMAC-SHA256 verified receiver `POST /api/v1/webhooks/github/{projectId}` supporting `ping`, `push` to production branch, branch preview deploys (`<slug>-pr-<branch>.<subdomain>.workers.dev`), delivery deduplication, tag/deletion ignore, and free-plan quota enforcement (`429 quota_exceeded`).
- **Console UI (`/deployments`):** integrated **Git Auto-Deploy** tab with repo connect/disconnect, one-click Webhook URL & secret copy/rotate, **Simulate Git Push** tester, Recent Webhook Deliveries feed, and Git branch/commit/preview badges on the Deployments table.
- **Verification:** `gofmt`, `go vet`, `ECO_INTEGRATION=1 go test -race -count=1 ./...`, `pnpm --filter @eco/console build`, and Playwright E2E **13/13** passing in both demo mode and live mode.

## Upgrade 3 — Live Worker Logs, Metrics & Custom Domain Routing (December 25, 2026)

- **Migration `024_worker_routing_observability.sql`** (idempotent): extends `custom_domains` with `worker_script_name`, `worker_route_status` (`pending` | `active` | `failed`), `worker_domain_id`, `worker_routed_at`, and `worker_route_error`, and creates `worker_runtime_logs` with indexes on `(project_id, created_at DESC)` and `(project_id, level, created_at DESC)`.
- **Live Worker Analytics (`GET /api/v1/projects/{projectId}/workers/metrics?window=1h|24h|7d`):** Viewer+. Queries Cloudflare GraphQL Analytics API (`workersInvocationsAdaptive`) when `CLOUDFLARE_DEPLOY_MODE=live` with `CLOUDFLARE_API_TOKEN` + `CLOUDFLARE_ACCOUNT_ID` (returning `source: "cloudflare_live"` with non-fatal `warning` if token lacks Analytics:Read or script has zero invocations), and returns clearly labeled `source: "stub"` simulated metrics in stub mode.
- **Live Worker Logs & Edge Probe (`GET /api/v1/projects/{projectId}/workers/logs`, `POST /api/v1/projects/{projectId}/workers/logs/probe`):** Persists and filters structured edge/deployment/routing/runtime logs by level (`all`|`info`|`warn`|`error`) and substring query `q`. Developer+ can trigger one-click edge probes recording real HTTP status, latency (`duration_ms`), and `cf-ray` header.
- **Custom Domain Worker Routing (`POST /api/v1/projects/{projectId}/domains/{domainId}/bind-worker`):** Developer+. Binds verified custom domains to the project's Cloudflare Worker script via Cloudflare Workers Custom Domains API (`PUT /accounts/{account_id}/workers/domains`, with automatic zone lookup fallback when `CLOUDFLARE_ZONE_ID` is unset), records a `routing` log entry and `domain.worker_bound` audit event, and cleans up the Cloudflare Workers Domain binding best-effort on domain deletion.
- **Console UI (`/observability` & `/domains`):** New dedicated Black/Red/White `/observability` page with time window switcher (`1h`/`24h`/`7d`), source pill (`Cloudflare Live` vs `Simulated`), 4 KPI cards, invocation volume chart, and live Worker logs console with level filters, search, Auto-Refresh (5s), and **Probe Live Worker**. `/domains` adds Worker Routing status badges (`Routed · <worker>`, `Ready to Route`, `Pending DNS`) and one-click **Bind to Worker** / **Re-bind Worker** actions.
- **Verification:** Go `-race` + Postgres integration tests, Next.js 15 production build, and 15/15 Playwright E2E tests in both demo mode and live mode all pass.

## Upgrade 4 — Production Hardening (Auth/Demo-Login Controls, Per-Route Rate Limits & Security Alerts) (December 25, 2026)

- **Migration `025_production_hardening.sql`** (idempotent): creates `security_alerts` (indexed on `(org_id, created_at DESC)`) and `org_security_policies` for per-organization alert routing and auth hardening preferences.
- **HTTP Security Headers & Per-Route Rate Limiter:**
  - All API responses carry `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, and `Permissions-Policy: camera=(), microphone=(), geolocation=()`.
  - Per-client-IP + route-class (`auth`, `webhook`, `api`) fixed-window limiter with periodic stale-bucket cleanup, `X-RateLimit-Limit` / `X-RateLimit-Remaining` / `X-RateLimit-Reset` headers, `429 rate_limit_exceeded` + `Retry-After`, and exemptions for `/healthz`, `/readyz`, `/metrics`, and `OPTIONS`.
  - Configured via `RATE_LIMIT_ENABLED` (default `true`), `RATE_LIMIT_AUTH_PER_MIN` (default `30`), `RATE_LIMIT_API_PER_MIN` (default `300`), and `RATE_LIMIT_WEBHOOK_PER_MIN` (default `120`).
- **Control Plane API:**
  - `GET /api/v1/auth/config` (public): returns `{ demo_login_enabled, signup_enabled, email_delivery_mode }` so setting `AUTH_ALLOW_DEMO_LOGIN=false` on Railway immediately hides Demo Sign-In on `/login`.
  - `GET /api/v1/orgs/{orgId}/security/overview` (Viewer+): returns production readiness `score` (0–100), `grade` (`A`–`F`), `posture`, 7 scored `checks` with exact Railway env remediation hints, org `policy`, and `unacknowledged_alerts` count.
  - `GET/PUT /api/v1/orgs/{orgId}/security/policy` (Viewer read, Admin/Owner write), `GET /api/v1/orgs/{orgId}/security/alerts` (Viewer+), `POST /api/v1/orgs/{orgId}/security/alerts/{alertId}/ack` (Admin/Owner), and `POST /api/v1/orgs/{orgId}/security/alerts/test` (Admin/Owner, with best-effort email/webhook dispatch).
  - Quota exceeded events (`429 quota_exceeded`) best-effort record a `warning` / `quota` security alert when enabled by org policy.
- **Console UI:**
  - `/login` queries `GET /api/v1/auth/config` in live mode and hides Demo Login personas & buttons when `demo_login_enabled === false`.
  - `/settings` adds the Black/Red/White **Production Hardening & Security Alerts** panel (`ProductionHardeningCard`) with Readiness Score/Grade, Rate-Limit Guardrails pills, 7-item Checklist, Alerting & Security Policy form, and Security Alerts Feed with **Send Test Alert** and **Acknowledge**.
- **Verification:** `gofmt -l .`, `go vet ./...`, `ECO_INTEGRATION=1 go test -race -count=1 ./...`, `pnpm --filter @eco/console build`, and Playwright E2E **16/16** passing in both demo mode and live mode.

---

## Upgrade 5 — Interactive New-User Guided Tutorial, Vercel+Supabase Positioning & Full Zero-Error Audit (December 25, 2026)

- **Interactive Guided Tour Modal (`apps/console/src/components/GuidedTourModal.tsx`, `apps/console/src/lib/tutorial-steps.ts`):** 8-step Black/Red/White walkthrough covering Overview, Edge Deployments & GitHub Auto-Deploy, Managed Postgres 17, Edge Object Storage (R2), Custom Domains & Worker Routing, Live Worker Observability & Logs, Plan Quotas & Billing, and Production Hardening & Security Alerts. Accessible from the `AppShell` header (`Guided Tour`), Overview header/Getting Started CTA (`Start Guided Tour`), `/guide` hero CTA, and auto-launched once right after fresh account sign-up on `/login`. Includes progress bar, clickable step pills, 3-step quickstart bullets, Pro Tips, `Take me there →` navigation, and persisted progress in `localStorage`.
- **Interactive Quickstart Guide Handbook (`apps/console/src/app/guide/page.tsx`):** Added **Guide** to the sidebar navigation with a searchable, category-filterable feature handbook, expandable walkthrough cards, and a persisted **"Your First 5 Minutes on PopDeploy"** interactive milestone checklist.
- **Unified Vercel + Supabase Positioning (`apps/console/src/components/LandingPage.tsx`):** Updated hero badge/copy and added the dedicated **"Why PopDeploy Replaces Vercel + Supabase"** side-by-side comparison table (`#compare`) across 8 core platform capabilities (including USD cards + East Africa Mobile Money).
- **Honest Signup Email-Delivery Reporting (`services/control-plane/internal/identity/real_auth.go`, `real_auth_test.go`):** `POST /api/v1/auth/signup` now inspects mailer errors, returning `verification_sent: mailErr == nil` and a safe `verification_error` hint (never leaking API keys) while logging the underlying error server-side; `EmailVerificationBanner` surfaces the notice when present.
- **Full System Verification:** `gofmt` clean, `go vet ./...` clean, 16/16 Go test packages pass with `-race` + `ECO_INTEGRATION=1` against Postgres 17, Next.js 15 builds 20/20 pages, and 20/20 Playwright E2E tests pass in both **demo mode** and **live mode** — including a zero-error audit across all 17 Console routes (zero `pageerror`, zero `console.error`, zero HTTP 5xx).

---

## Upgrade 6 — Continue with GitHub & Continue with Google (OAuth 2.0 Sign-In) (December 25, 2026)

- **Migration `026_oauth_identities.sql`** (idempotent): creates `user_oauth_identities` (`UNIQUE (provider, provider_user_id)`, indexed on `user_id`) and expands `auth_tokens.purpose` `CHECK` constraint to allow `'oauth_exchange'`.
- **OAuth 2.0 Control Plane API (`services/control-plane/internal/identity/oauth.go`):**
  - `GET /api/v1/auth/config` now includes `oauth_providers: { github: boolean, google: boolean }` so `/login` dynamically shows only configured providers.
  - `GET /api/v1/auth/oauth/{provider}/start` validates provider (`github`|`google`), generates an HMAC-SHA256 signed CSRF `state` (10-minute TTL) stored in an `HttpOnly` `SameSite=Lax` cookie (`popdeploy_oauth_state`), and `302` redirects to GitHub (`read:user user:email`) or Google (`openid email profile`).
  - `GET /api/v1/auth/oauth/{provider}/callback` verifies CSRF state + cookie, exchanges the authorization code, requires a verified email from GitHub (`/user/emails`) or Google (`userinfo`), finds/links an existing user or creates a brand-new verified user with an auto-provisioned free starter workspace + project, logs `auth.oauth_signup` / `auth.oauth_login`, and redirects to `<CONSOLE_PUBLIC_URL>/auth/callback?code=<single-use-code>&provider=<provider>&is_new=<true|false>` (never placing raw JWTs in redirect URLs).
  - `POST /api/v1/auth/oauth/exchange` validates and consumes the 2-minute single-use `oauth_exchange` token (rejecting replays with `400 invalid_or_expired_token`) and returns `{ token, user, org, project, memberships, is_new }`.
  - OAuth routes are automatically classified under the `auth` per-route rate limit class.
- **Console UI (`/login` & `/auth/callback`):**
  - Black/Red/White **Continue with GitHub** and **Continue with Google** buttons with inline brand SVGs on `/login` (Sign In & Create Account tabs), plus clean `?oauth_error=...` handling.
  - Dedicated `/auth/callback` page (rendered without sidebar chrome) exchanges the single-use code, adopts the session, auto-launches the Guided Tour for new OAuth users (`is_new=true`), and navigates to `/`.
- **Verification:** `gofmt -l .` clean, `go vet ./...`, 16/16 Go packages pass (`-race` + Postgres 17 integration), Next.js 15 builds 21/21 pages, and **21/21** Playwright E2E tests pass in both **demo mode** and **live mode** (including the 18-route zero-error audit).

---

## Upgrade 7 — Deeply Wired "Migrate from Vercel & Supabase" Engine & Wizard (December 25, 2026)

Built a real, end-to-end migration engine and 4-step Console Wizard wired directly into PopDeploy's live subsystems (Git Auto-Deploy, Encrypted Env/Secrets, Postgres 17 + Quotas, R2 Storage + Quotas, Deployments, Observability probes, Custom Domains, and Audit Logs):

- **Database Migration (`migrations/027_migration_wizard.sql`):** Idempotent `migration_runs` table with `steps_json` JSONB, target resource IDs, imported secret counts, verified table counts, and `(org_id, project_id, updated_at DESC)` index; implemented `GetLatestMigrationRun` & `UpsertMigrationRun` across `MemoryStore` and `PostgresStore`.
- **Control Plane Migration Engine (`services/control-plane/internal/migrations/`):**
  - `GET /api/v1/orgs/{orgId}/projects/{projectId}/migrations/state` — returns persisted `migration_run` plus a live real-time snapshot across Git Auto-Deploy, Env Vars, Postgres Databases, R2 Buckets, latest Deployment, and Custom Domains, with auto-computed 4-stage readiness percentage.
  - `POST .../migrations/env-import` — full `.env` / `vercel env pull` parser (comments, `export`, single/double quotes, escapes, inline comments, key validation) with a **Vercel & Supabase Key Analyzer** flagging `SUPABASE_*`, `DATABASE_URL`, and `VERCEL_*` keys for remapping, masking all values in API responses, and upserting directly into PopDeploy's AES-256-GCM encrypted env store with audit logging (`migration.env_imported`).
  - `POST .../migrations/verify-postgres` — strict 5-second timeout, read-only (`pgx.ReadOnly`) Postgres schema/table/row/extension inspector that never logs, stores, or echoes credentials; detects Supabase internal schemas (`auth`, `storage`, `realtime`), computes a side-by-side **Table Parity Diff**, and generates tailored `pg_dump --schema=public --no-owner --no-acl | psql` commands (`migration.postgres_verified`).
  - `POST .../migrations/verify-storage` — inspects live PopDeploy R2 bucket object counts & byte totals and generates tailored `rclone copy` & `aws s3 sync` mirror commands (`migration.storage_verified`).
  - `POST .../migrations/verify-cutover` — checks latest deployment & custom domain Worker routing, runs a safe live HTTP health probe against the preview URL, marks migration `completed` when ready, and returns an instant-rollback DNS cutover checklist (`migration.cutover_verified`).
- **Console UI (`apps/console/src/app/migrate/page.tsx` + Sidebar + Landing Page + Overview + Guide):** Full Black/Red/White 4-step wizard with live readiness bar, inline GitHub connect, `.env` bulk importer & file upload, inline Postgres DB & R2 bucket quick-provisioning (respecting plan quotas), live parity diff table, one-click-copy CLI commands, and cutover verification.
- **Full System Verification:** `gofmt` clean, `go vet ./...` clean, all Go packages pass `go test -race ./...` + `ECO_INTEGRATION=1` against Postgres 17.12, Next.js 15 builds 22/22 pages cleanly, and all 22/22 Playwright E2E tests pass in both **demo mode** and **live mode** (including `/migrate` in the full-platform zero-error audit).


---

## Upgrade 8 — Public Privacy Policy & Terms of Service Pages (December 25, 2026)

- **Public legal routes:** Added standalone, unauthenticated **/privacy** (Privacy Policy) and **/terms** (Terms of Service) pages in the Black/Red/White PopDeploy design, with the glowing red Zap + PopDeploy header linking to /welcome, top nav (Home, the other legal page, Sign In), effective date **December 25, 2026**, an "On this page" section index, and contact popdeployhq@gmail.com. AppShell renders both routes without the console sidebar/top bar, so visitors and the Google OAuth branding verification crawler get HTTP 200 with full HTML and no redirect to /login.
- **Privacy Policy content:** information collected (account email/name, bcrypt-hashed passwords, GitHub read:user user:email and Google openid email profile OAuth profile + verified email, billing/usage metadata, audit logs and rate-limit telemetry), subprocessors (Cloudflare Workers & R2, Neon, Resend, Upstash Redis, Railway), AES-256-GCM encryption of env vars/secrets, Migration Wizard read-only Postgres inspection that never stores or logs source credentials, OAuth HttpOnly/Secure/SameSite=Lax CSRF state cookie and signed session tokens, retention/deletion/user rights, and contact (PopDeploy, Dar es Salaam, Tanzania).
- **Terms of Service content:** acceptance & eligibility, account security & OAuth sign-in, platform services (Edge Workers, Managed Postgres, R2, Custom Domains, GitHub Auto-Deploy, Migration Wizard), free-tier quotas and paid plans, acceptable use, 100% customer content ownership, availability, disclaimers, limitation of liability, termination, governing law, and contact.
- **Links:** Landing page footer now links to **Privacy Policy** and **Terms of Service**; /login shows "By continuing, you agree to PopDeploy's Terms of Service and Privacy Policy."
- **Verification:** Next.js 15 builds 24/24 pages cleanly; Playwright E2E passes in demo mode, including /privacy and /terms in the full-platform zero-error route audit and a new public legal-pages test.

---

## Upgrade 12 — In-Browser SQL Editor & Table Explorer (SQL Studio) (December 25, 2026)

- **Database Migration (`migrations/029_sql_studio.sql`, idempotent):** Adds `sql_saved_queries` and `sql_query_history` tables referencing `projects(id)` and `database_instances(id)` with `ON DELETE CASCADE` and indexes `idx_sql_saved_queries_db` and `idx_sql_query_history_db`. Verified idempotent on local Postgres 17.12.
- **Control Plane SQL Studio API (`services/control-plane/internal/databases/sql_studio.go` + Memory/Postgres stores):**
  - `GET /api/v1/projects/{projectId}/databases/{dbId}/sql/schema` (`RoleViewer`+): Live schema introspection (`information_schema` + `pg_index` primary keys + `pg_stat_user_tables` estimated row counts, excluding system schemas) with built-in Demo SQL engine fallback for stub databases.
  - `GET /api/v1/projects/{projectId}/databases/{dbId}/sql/tables/{schema}/{table}/rows` (`RoleViewer`+): Paginated, sortable table browser using `pgx.Identifier.Sanitize()` and strict column allowlist validation against real table columns (SQL injection impossible).
  - `POST /api/v1/projects/{projectId}/databases/{dbId}/sql/query` (`RoleViewer`+ for `read_only: true`; `RoleDeveloper`+ enforced for `read_only: false` with `403` for viewers): SSRF-validated live Postgres connection (10s connect timeout), `pgx.ReadOnly`/`pgx.ReadWrite` transactions, `SET LOCAL statement_timeout = '8000ms'`, JSON-safe formatting for UUIDs/timestamps/numerics/JSONB/arrays/bytea (truncated at 2 KB), structured `422` SQL errors with `error_message` & `sqlstate`, automatic `sql_query_history` recording, and `database.sql_executed` audit logs.
  - `GET / POST / DELETE .../sql/saved` and `GET .../sql/history`: Full saved query CRUD and 50-entry query execution history.
- **Console UI (`apps/console/src/components/SqlStudioPanel.tsx`, `apps/console/src/app/databases/page.tsx`):** Black/Red/White SQL Studio integrated directly into `/databases` with an **Open SQL Studio** button per database card and a **Databases / SQL Studio** tab bar, searchable Schema Explorer with PK badges and row estimates, paginated/sortable Table Data viewer, monospace SQL Editor (`Cmd/Ctrl + Enter`), quick query chips, Read-Only Guard toggle (ON by default), CSV/JSON export, Saved Queries, and Query History.
- **Full System Verification:** `gofmt -l .` clean, `go vet ./...` clean, **19/19** Go packages pass `go test -race ./...` + `ECO_INTEGRATION=1` against Postgres 17.12, Next.js 15 builds **24/24** pages cleanly, and **28/28** Playwright E2E tests pass in both **Demo Mode** and **Live Mode**.

## Upgrade 13 — One-Click Starter Templates (December 25, 2026)

- **Database Migration (`migrations/030_starter_templates.sql`, idempotent):** Adds `template_launches` (`id`, `org_id` → `organizations` ON DELETE CASCADE, `project_id` → `projects` ON DELETE CASCADE, `template_id`, `template_name`, `deployment_id`, `database_id`, `bucket_id`, `live_url`, `created_by`, `created_at`) and index `idx_template_launches_org (org_id, created_at DESC)`. Applied twice cleanly on local Postgres 17.12.
- **Control Plane (`services/control-plane/internal/templates/` + `store/templates_memory.go`, `store/templates_postgres.go`):**
  - Catalog of 4 production starters, each shipping a genuine ES-module Cloudflare Worker (syntax-checked and executed locally): `edge-api-postgres` (JSON REST `/`, `/health`, `/api/items` with CORS + `starter-db` Postgres), `saas-starter` (Black/Red/White HTML landing page, `/api/status`, `/api/health` + `saas-db` Postgres + public `<slug>-saas-assets` R2 bucket), `r2-media-uploader` (`/api/assets` metadata & upload-ready validation + public `<slug>-media-cdn` R2 bucket), `webhook-worker` (constant-time HMAC-SHA256 verification via `crypto.subtle` on `POST /webhook` + auto-generated 32-byte `WEBHOOK_SECRET`).
  - `GET /api/v1/templates` (public catalog with `worker_script_preview`), `POST /api/v1/orgs/{orgId}/templates/deploy` (`RoleDeveloper`+), `GET /api/v1/orgs/{orgId}/templates/launches` (`RoleViewer`+).
  - Deploy flow reuses the real platform services: org quota guard (projects, daily deployments, databases when included, buckets when included; `429 quota_exceeded` before anything is created), `CreateProject` with unique slug allocation, `databases.Handler.ProvisionForTemplate` (same live Neon / local_postgres / stub provisioner path as `POST /databases`), `storage.Handler.ProvisionBucketForTemplate` (same store + R2 client path as `POST /storage/buckets`, enables managed public access), AES-256-GCM sealed env vars via the real key ring (`DATABASE_URL` decrypted from the provisioned database, `WEBHOOK_SECRET` from `crypto/rand`), and the real Cloudflare deploy adapter with the template script as `BundleBytes` and the starter env vars as Worker bindings. The completed deployment is inserted with its live URL (`https://<slug>.<workers-subdomain>.workers.dev` in live mode). Failures roll back the created project, database and bucket. Records `template_launches`, usage event `template.deployed`, and audit `template.deployed`.
  - Response: `{ template, project, deployment, database, bucket, env_vars_created, live_url, steps, launch, adapter_mode, build_logs }`; database connection strings are masked in the response.
- **Console UI (`apps/console/src/app/templates/page.tsx`):** Black/Red/White **Starter Templates** page with category pills (All, Full-Stack, API, Storage, Automation), template cards with stack chips, estimated deploy time, expandable **Inspect Worker Code** preview and red **Deploy in 1 Click**; deploy modal with optional project name, environment choice, step-by-step checklist (Project, Postgres DB, R2 Bucket, Encrypted Secrets, Edge Worker Deploy) and success card with live URL plus **Open Overview**, **Open SQL Studio** (when a DB is included) and **Open Deployments**. **Recent Launches** list per organization. **Templates** added to the sidebar/mobile nav, and a **Deploy a Starter in 1 Click** strip on Overview. Demo Mode creates real in-memory demo projects, databases, buckets, env vars, deployments and launches.
- **Verification:** `gofmt -l .` clean, `go vet ./...` clean, **20/20** Go packages with tests pass `go test -race ./...` with `ECO_INTEGRATION=1` on Postgres 17.12 (including `internal/templates` unit tests and `TestUpgrade13_PostgresStarterTemplateDeployEndToEnd`), Next.js 15 builds **25/25** pages, and **29/29** Playwright E2E tests pass in both **Demo Mode** and **Live Mode**.

## Upgrade 14 — Live Log Streaming (SSE) & Automatic Downtime / 5xx Alerts (Verified)
- **Database Migration:** `migrations/031_live_monitoring_alerts.sql` (idempotent `uptime_monitors` and `uptime_incidents` tables with project indexes, verified twice on Postgres 17.12).
- **In-Process Live Log Broker & SSE Stream:** Thread-safe `LogBroker` (`internal/observability/broker.go`) wired into observability log ingest, Worker probe logs, and uptime monitor check/incident events. `GET /api/v1/projects/{projectId}/logs/stream` supports both `Authorization: Bearer` and `?token=` for native `EventSource`, streams initial tail + live `event: log` frames + 15s keepalives, with `Flush()`/`Unwrap()` added across all HTTP middleware `ResponseWriter` wrappers.
- **Uptime & 5xx Monitor Engine:** Full CRUD + immediate check + incidents timeline endpoints (`/api/v1/projects/{projectId}/monitors`, `/{monitorId}/check`, `/monitors/incidents`) with SSRF URL validation, consecutive-failure thresholds, automatic `open`/`resolved` incident tracking, Resend email + SSRF-safe JSON webhook alert delivery, security alert recording, and a 30s background monitor loop tied to graceful shutdown.
- **Console UI (`/observability`):** Added `LiveLogStreamPanel.tsx` (real-time SSE terminal with `LIVE`/`PAUSED` badge, level/search filters, auto-scroll, clear, and Emit Test Log / Probe) and `UptimeMonitorsCard.tsx` (create monitor form, UP/DOWN/PENDING status badges, HTTP status & latency, Run Check Now, Enable/Pause, Delete, and Incidents Timeline with email/webhook delivery badges).
- **Verification:** `21/21` Go packages with `-race` (including `TestUpgrade14_PostgresLiveLogsSSEAndUptimeAlertsEndToEnd`), `25/25` Next.js 15 pages built cleanly, and `30/30` Playwright E2E tests passing in both Demo Mode and Live Mode.

## Upgrade 15 — Real Git-to-Build Pipeline with Live Build Logs (SSE) & PR Previews
- **Database Migration:** `migrations/032_git_build_pipeline.sql` (idempotent `project_build_configs`, `build_runs`, `build_run_logs` tables + indexes, verified 2x on Postgres 17.12).
- **Control Plane (`internal/builds`):**
  - Framework auto-detector (`nextjs`, `vite`, `astro`, `hono`, `cloudflare-worker`, `node-api`, `static`) inspecting `package.json`, framework configs, `wrangler.toml`, and `index.html`.
  - Bounded asynchronous sandboxed build runner (`os.MkdirTemp` workspace, `exec.CommandContext` argv for `git clone`, path-traversal blocking on `root_directory`, scrubbed build environment never leaking `DATABASE_URL`, `JWT_SECRET`, `CLOUDFLARE_API_TOKEN`, or `ENCRYPTION_KEY`).
  - Line-by-line log streaming to `build_run_logs`, in-process `BuildLogBroker`, and `observability.LogBroker`, plus real Cloudflare Worker packaging/deployment (including `-pr-<n>` preview URLs and linked `Deployment` records) and optional SSRF-safe GitHub PR preview comments.
  - Endpoints: `GET/PUT /api/v1/projects/{projectId}/build-config`, `GET/POST /api/v1/projects/{projectId}/builds`, `GET /api/v1/projects/{projectId}/builds/{buildId}`, and SSE `GET /api/v1/projects/{projectId}/builds/{buildId}/logs/stream` (Bearer + `?token=`), plus GitHub push/`pull_request` webhook integration in `internal/gitint`.
- **Console UI (`/deployments`):** `BuildPipelinePanel` with Build Configuration card, Trigger Build & Deploy bar, Build Runs list, and real-time SSE Build Log Terminal with color-coded step tags, detected framework chip, duration, and clickable **Open Preview URL** button.

## Upgrade 16 — Production Never Falls Back to Demo Mode (Verified)
- **Root cause:** `ConsoleProvider` started with `demoMode = true`, `user = DEMO_USERS.owner`, `org_acme_01` / `prj_edge_01`. On a reachable live API it still hydrated a stale `eco_auth_demo=1` / `demo_jwt_*` session as Demo Mode, and with no stored session it silently called `login("gidion@acmecloud.dev")`; when production rejected that (`AUTH_ALLOW_DEMO_LOGIN=false`, 403) the `catch` flipped the browser into in-browser Demo Mode and loaded the Acme Cloud demo dataset.
- **ConsoleProvider fix (`apps/console/src/components/ConsoleProvider.tsx`):** initial state is now `demoMode = false`, neutral `EMPTY_USER`, and empty org/project ids. When the live API is reachable the provider reads `/api/v1/auth/config` (`forceLive`). If `demo_login_enabled === false`, any stale demo flag/session is cleared, a real stored live token is hydrated as live, and a missing/expired session ends signed-out (`signedIn = false`, `demoMode = false`, empty orgs/projects/user) — never Demo Mode. If demo logins are allowed, stored live/demo sessions are hydrated as before, but no session means signed-out (the `/` landing page) instead of a silent demo-owner auto-login. Offline Demo Mode (API unreachable, incl. `ECO_E2E_DEMO=1`) is unchanged. `continueAsDemo`, `switchRole`, and `refreshWorkspace` can no longer enter or reload Demo Mode when the live API disables it.
- **Protected routes (`apps/console/src/components/AppShell.tsx`):** when `ready && !signedIn && !demoMode`, any route other than `/`, `/welcome`, `/login`, `/verify-email`, `/auth/callback`, `/privacy`, `/terms`, `/guide` shows a short "Redirecting to sign in..." gate and redirects to `/login?next=<route>`.
- **Regression test:** Playwright test 32 seeds a stale demo session, simulates a reachable API with `demo_login_enabled: false`, and asserts `/` renders the landing page with no Acme Cloud / Edge Commerce API / KiliPay Ledger / `@acmecloud.dev` text, the stale session is wiped, `/deployments` redirects to `/login`, `/login` hides all demo controls, and public routes stay reachable.
- **Verification:** `25/25` Next.js 15 pages built cleanly; `32/32` Playwright E2E passing in Demo Mode (API offline) and `32/32` in Live Mode. Manual check against a local API with `AUTH_ALLOW_DEMO_LOGIN=false` and a stale `demo_jwt_owner` session: `/` shows the landing page, stale token/flag wiped, protected routes redirect to `/login`, no demo text or demo controls.

## Upgrade 17 — Project End-User Auth (BaaS), Auto-Generated REST API, Visual RLS Policy Builder, Realtime Change Stream & `@popdeploy/sdk` (Complete)
- **Database (`migrations/033_project_baas_realtime.sql`):** Adds `project_api_keys`, `project_end_users`, `project_rls_policies`, and `project_realtime_events` (idempotent, verified twice on Postgres 17.12).
- **Control Plane (`services/control-plane/internal/baas/` + `internal/store/baas_*.go`):**
  - Project-scoped `anon` (`pk_live_*`) & `service_role` (`sk_live_*`) API keys with SHA-256 hashing and revocation.
  - Project End-User Auth (`/api/v1/baas/{projectId}/auth/signup|login|user`) with project-scoped HS256 JWTs, ban/unban, and delete controls.
  - Auto-Generated REST API (`/api/v1/baas/{projectId}/rest/{table}`) supporting `GET` (`select`, `limit` <= 500, `offset`, `order`, `eq`/`neq`/`gt`/`lt`/`ilike`), `POST`, `PATCH`, and `DELETE` with strict identifier regex validation, parameterized SQL, internal table blocking for `anon`, live Postgres + in-memory fallback, Visual RLS policy enforcement, and automatic `postgres_changes` SSE broadcast.
  - CORS updated to allow `apikey` and `X-API-Key` headers.
- **Zero-Dependency SDK (`packages/sdk`):** `@popdeploy/sdk` with `createClient(projectUrl, apiKey)`, `.auth`, `.from(table)`, and `.channel(table).on("postgres_changes", ...).subscribe()`.
- **Console UI + Tutorial & Showcase Updates:**
  - New `/baas` (`Backend & SDK`) page with 4 Black/Red/White tabs (API Keys & SDK Quickstart, End-User Auth, Visual RLS Policy Builder, Auto-REST & Realtime Playground).
  - Updated `/guide`, `tutorial-steps.ts`, `LandingPage.tsx`, and `/` Overview with **"Why PopDeploy Beats Vercel + Supabase Together"** and full walkthroughs for BaaS, SQL Studio, Starter Templates, Live SSE Logs & Uptime Alerts, and Git-to-Build.
- **Verification:** 23/23 Go packages pass with `-race` (including `TestBaaS_Auth_REST_RLS_Realtime` and `TestUpgrade17_PostgresBaaSRealtimeEndToEnd`), `@popdeploy/sdk` passes strict `tsc --noEmit`, 26/26 Next.js 15 pages build cleanly, and 34/34 Playwright E2E tests pass in both Demo Mode and Live Mode.

### Upgrade 19 — Scheduled Cron Workers & Database Event Webhooks (2026-12-25)
- **Database (`migrations/035_cron_and_db_webhooks.sql`):** Added idempotent `cron_jobs`, `cron_job_runs`, and `db_event_webhooks` tables with indexes (verified twice on Postgres 17.12).
- **Go Control Plane (`internal/automation` + `internal/baas` hook):**
  - 5-field cron parser (`ValidateCron`, `NextRunAfter`) supporting `*`, `*/n`, ranges, and comma lists.
  - SSRF-safe HTTP dispatcher (`httputil.NewSafeHTTPClient`) with `X-PopDeploy-Signature: sha256=<hmac>`, `X-PopDeploy-Event`, and `X-PopDeploy-Delivery` headers, 30s cancellable scheduler loop, and automatic async `db_event_webhooks` fan-out whenever Auto-REST emits `INSERT`/`UPDATE`/`DELETE` (plus `observability.LogBroker` logging).
  - 10 project-scoped API endpoints (`GET/POST/PATCH/DELETE /crons`, `POST /crons/{id}/run`, `GET /crons/{id}/runs`, `GET/POST/DELETE /db-webhooks`, `POST /db-webhooks/{id}/test`).
- **Console UI + Tutorial & Showcase:** New `/automation` (`Cron & Triggers`) studio with Scheduled Cron Workers (presets, Enable/Pause, Run Now, Execution History drawer) and Database Event Webhooks (table + event toggles, delivery counters, Send Test Event), plus updated `/guide`, `LandingPage.tsx`, and Overview `/`.
- **Verification:** `25/25` Go packages passed with `-race` (including `TestUpgrade19_PostgresCronAndDBWebhooksEndToEnd` on Postgres 17.12), `27/27` Next.js 15 pages built cleanly, `36/36` Playwright E2E passed in both Demo Mode and Live Mode.

## Upgrade 23: Edge Feature Flags, A/B Experiments & Instant Kill Switches
- **Database:** `migrations/039_edge_feature_flags.sql` (`feature_flags`, `feature_flag_events`).
- **Control Plane:** `internal/flags` deterministic SHA-256 sticky bucketing, targeting rules (`country`, `user_id`, `email_domain`, `device`), 1-click Instant Kill Switch with audit logging, A/B lift + Upgrade 20 Core Web Vitals LCP attribution, and Edge Router Worker `/_popdeploy/flags` route.
- **SDK & Console:** `@popdeploy/sdk` `pop.flags`, `/flags` Console studio, and `/guide` + `LandingPage` + Overview `/` showcase updates.
## Upgrade 24: Durable Background Queues (with Dead-Letter Replay) & Transactional Email Studio
- **Database (`migrations/040_queues_and_email_studio.sql`):** Idempotent `job_queues`, `queue_messages`, `email_templates`, and `email_deliveries` tables.
- **Control Plane (`internal/messaging`):** SSRF-safe HMAC-SHA256 signed HTTP job dispatcher, exponential backoff retries, Dead-Letter Queue (DLQ) with 1-click replay, reusable `{{variable}}` email template studio with HTML XSS escaping and Resend/sandbox delivery logging, plus `sk_live_*` SDK endpoints.
- **SDK (`@popdeploy/sdk`):** Added `pop.queues.enqueue(...)` and `pop.emails.send(...)`.
- **Console UI & Showcase:** Added `/queues` (`Queues & Email`), sidebar nav, `/guide` highlight, LandingPage comparison row, Overview strip, and onboarding checklist item.

## Upgrade 26 — Per-Project Edge WAF, Sliding-Window Rate Limiting & Geo/Bot Shield (Verified 2026-12-25)
- **Database Migration:** `migrations/042_edge_waf_and_shield.sql` (`waf_policies`, `waf_rules`, `waf_events`), applied twice idempotently on Postgres 17.12.
- **Control Plane & Edge Router:** `internal/domain/waf.go`, `internal/store/waf_memory.go`, `internal/store/waf_postgres.go`, `internal/waf/{limiter,engine,handlers,waf_test}.go`, `internal/sites/router_gen.go` (`/_popdeploy/waf` + inline Edge WAF shield), and `internal/integration/upgrade26_waf_test.go`.
- **SDK & Console:** `packages/sdk/src/waf.ts` (`pop.waf.evaluate`, `pop.waf.getPolicyManifest`), `/waf` Console workspace (Policy & Geo/Bot Shield, Custom Rules & Events, Live Request Simulator), `/guide` highlight, `LandingPage` comparison row, Overview `/` strip, and 14-step onboarding checklist.
- **Verification:** 32/32 Go test packages passed with `-race` (unit + Postgres 17.12 integration), `@popdeploy/sdk` `tsc --noEmit` passed, 32/32 Next.js console pages built cleanly, and 43/43 Playwright E2E tests passed in both Demo and Live modes.

## Upgrade 27 — Edge Hardening & Manifest Caching (Verified 2026-12-25)
- **Inline Edge WAF Rate Limiting (`internal/sites/router_gen.go`):** The generated Edge Router Worker now enforces sliding-window rate limits inline with an isolate-scoped `Map<string, number[]>` bounded to 5,000 keys (oldest-key eviction). It applies per-rule `action: "rate_limit"` (`rate_limit_rpm`, 60s window) and the project-level `rate_limit_requests` / `rate_limit_window_seconds`. In `enforce` mode, over-limit requests get `429 Too Many Requests` with `Retry-After`, `X-RateLimit-Limit`, `X-RateLimit-Remaining: 0`, `X-PopDeploy-WAF-Action: rate_limited`, and `Content-Type: application/json`. In `monitor` mode, would-be blocks and rate limits are allowed through with `X-PopDeploy-WAF-Action: logged`. Allowed requests under an active limit carry `X-RateLimit-Limit` and `X-RateLimit-Remaining`.
- **15s Write-Invalidated Manifest Cache (`internal/flags/handlers.go`, `internal/waf/handlers.go`):** `GET /api/v1/flags/{projectId}/manifest.json` and `GET /api/v1/waf/{projectId}/manifest.json` now serve from a thread-safe, lazily initialized in-memory cache (15s TTL, keyed by projectID) with `X-PopDeploy-Manifest-Cache: HIT|MISS`, `ETag`, `304 Not Modified`, and `Cache-Control: public, max-age=15`. Flag create/update/delete/kill-switch and WAF policy update/rule create/update/delete invalidate the project entry immediately, and a generation guard stops a concurrent stale fill from overwriting an invalidation.
- **Consistent `API_PUBLIC_URL` in Build Runner (`internal/builds/runner.go`, `internal/server/server.go`):** `builds.Runner.APIPublicURL` (from `cfg.APIPublicURL` / `API_PUBLIC_URL`) is now passed as `EdgeRouterOptions.FlagsAPIBaseURL` for Git builds, matching the promote path, so staging/self-hosted builds point their Edge Router at the configured control plane instead of `https://api.popdeploy.dev`.
- **No database migration required.**
- **Verification:** 32/32 Go test packages passed with `-race` (unit + Postgres 17.12 integration). The Node.js execution test of the generated Worker confirmed `node --check` passes, 100 requests from one IP against a 50 req / 60s limit give exactly 50×200 + 50×429, monitor mode gives 100×200 (logged), `/admin` gives 403, `KP` gives 403, and a per-rule 5 rpm limit gives 5×200 + 3×429.

---

## Upgrade 28 — Live Production Audit, Stress Test & Hardening (December 25, 2026)

Verified Upgrade 27 live on `https://api.popdeploy.dev` & `https://popdeploy.dev` (Flags manifest P50 `404ms → 227ms` / P95 `1,834ms → 249ms`, WAF manifest P50 `755ms → 230ms` / P95 `1,420ms → 246ms`, 100% cache `HIT`s), audited all 29 live routes in headless Chromium (desktop + mobile), ran full-stack E2E + adversarial + 200-worker stress tests (4,267 RPS, zero 5xx), documented findings in `docs/UPGRADE28_AUDIT.md`, and shipped 6 targeted fixes (no DB migration required):

- **Public SDK/Edge CORS Preflight Fix (`internal/middleware/middleware.go`, `internal/server/server.go`):** Added `isPublicSDKPath()` in global `CORS` middleware so `OPTIONS` preflight from customer-hosted custom domains returns `204` with `Access-Control-Allow-Origin: *`, full SDK headers (`X-PopDeploy-Key`, `CF-IPCountry`, `apikey`, `x-popdeploy-simulate-fail`), and exposed PopDeploy headers across `/api/v1/baas/`, `/api/v1/flags/`, `/api/v1/waf/`, `/api/v1/ai/`, `/api/v1/messaging/`, `/api/v1/storage/`, `/api/v1/img/`, and `/analytics/`, while preserving strict origin allowlisting on console API routes. Also registered `OPTIONS /api/v1/flags/{projectId}/manifest.json`.
- **Production `API_PUBLIC_URL` Wiring & HTTP Server Limits (`cmd/server/main.go`):** Passed `APIPublicURL: cfg.APIPublicURL` into `builds.Runner` in the production entrypoint (fixing self-hosted builds that previously fell back to `https://api.popdeploy.dev`), and added `IdleTimeout: 120s` and `MaxHeaderBytes: 1 MB` on `http.Server`.
- **Chunked Oversized Body `413` Fix (`internal/httputil/response.go`):** Removed redundant 1 MB `io.LimitReader` in `DecodeJSON` so `http.MaxBytesReader` fires cleanly, exported `IsBodyTooLarge`, and upgraded `http: request body too large` decode errors in `WriteError` to `413 payload_too_large` instead of `400 invalid_json`.
- **Deterministic Manifest `ETag` Across Cache TTLs (`internal/flags/handlers.go`, `internal/waf/handlers.go`):** Excluded `generated_at` from the SHA-256 `ETag` input so unchanged manifests continue returning `304 Not Modified` even after the 15 s in-memory cache refreshes.
- **Mobile Layout Fix (`apps/console/src/components/LandingPage.tsx`):** Added `relative overflow-x-hidden` on `LandingPage`'s root container to eliminate the 18 px horizontal overflow on `/welcome` at `390×844`.
- **Verification:** 32/32 Go `-race` unit test packages passed, 32/32 Go `-race` Postgres 17.12 integration packages passed, Next.js 15.5.31 production build (32/32 pages) passed, SDK `tsc --noEmit` passed, and live patched binary verification passed (chunked `413`, all 7 public SDK CORS preflights, strict console CORS, and 200-worker stress test with zero 5xx).

### Upgrade 29 — Immutable Full-Stack Release Manifests, Idempotent Provisioning Operations, Transaction-Scoped RLS & 2×2 Tenant/User Isolation Gate
- **Database Migration (`migrations/043_release_manifests_and_operations.sql`):** Idempotent migration adding `release_manifests`, `idempotent_operations`, and `project_revoked_tokens`.
- **Immutable Release Orchestrator (`internal/releases/`):** Auto-computes deterministic SHA-256 `env_config_digest` (keys + timestamps only, never plaintext secrets) and `flag_snapshot_digest`, enforces strict preflight gate (`409 preflight_not_passed` on destructive DDL or missing env keys), supports gradual canary promotion (`5%`, `25%`, `100%`), and 1-click timed rollback with `rollback_duration_ms` and audit logging.
- **Crash-Resumable Idempotent Operations:** Exclusive per-resource lease locking (`409 resource_locked`), transactional Postgres advisory locks, checkpoint persistence (`provider_ref`), and zero-duplication resume after worker crash/lease expiry.
- **Native Transaction-Scoped RLS & JWT Revocation (`internal/baas/`):** Every project end-user JWT carries a unique `jti`, `POST /api/v1/baas/{projectId}/auth/logout` immediately revokes tokens across `/auth/user`, `/rest/{table}`, and `/realtime/stream` SSE reconnects (`401 token_revoked`), and all Postgres Auto-REST queries execute inside transactions with `set_config(..., true)` (`SET LOCAL`) so pooled connections never leak identity.
- **Mandatory 2-Org × 2-User Isolation Matrix (`internal/integration/upgrade29_isolation_matrix_test.go`):** Verified against Postgres 17.12 with `-race`.
- **Console UI:** Added **Full-Stack Releases** tab on `/deployments` (`ReleaseManifestsPanel.tsx`) plus highlights on `/guide`, `LandingPage.tsx`, and Overview `/`.


---

## Upgrade 30 — Migration Safety System, Budget Guardrails, OpenAPI 3.1 Spec & Honest GA/Beta Compatibility Matrix (2026-12-25)

- **Migration `044_migration_runs_and_budgets.sql`**: Idempotently creates `migration_safety_runs`, `project_budgets`, and `project_budget_events` on PostgreSQL 17.12 (verified with double-apply).
- **6-Step Migration Safety System (`internal/migrationsafety`)**: `/api/v1/projects/{projectId}/migrations` supporting `popdeploy_hosting_existing_supabase` wedge, `supabase_plus_vercel`, `supabase`, and `vercel` modes through Discover → Plan → SHA-256 Parity Rehearsal → Cutover Approval Gate (`409 parity_not_passed` on mismatch) → Cutover / Instant Rollback → Portable Exit Bundle (`lock_in_free: true`).
- **Per-Project Budget Alerts & Hard Spend Caps (`internal/budgets`)**: `/api/v1/projects/{projectId}/budget` with non-duplicating 50%/80%/100% threshold alerts, `block_paid_overages` hard cap enforcement (`402 budget_hard_cap_exceeded` wired into AI Edge Gateway `ChatCompletions`), and monthly reset.
- **Live OpenAPI 3.1 Spec & Honest Compatibility Matrix (`internal/openapi`)**: Public ETag-cached `GET /api/v1/openapi.json` (OpenAPI `3.1.0`, `304 Not Modified`) and `GET /api/v1/platform/compatibility` (GA / Beta / Experimental / Planned matrix).
- **Console UI & Showcase**: Interactive `MigrationSafetyPanel` on `/migrate`, `BudgetGuardrailsPanel` on `/billing`, and `CompatibilityMatrixPanel` + OpenAPI 3.1 links on `/welcome`, `/guide`, `/` Overview, and Tutorial Step 12.
