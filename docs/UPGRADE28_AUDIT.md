# Upgrade 28 — Post-Upgrade-27 Live Audit, Stress Test & Hardening

**Date:** December 25, 2026  
**Scope:** Live production verification (`https://api.popdeploy.dev`, `https://popdeploy.dev`), headless Chromium audit across all 29 console routes (desktop & mobile), full-stack local end-to-end app test (Postgres 17.12 + Redis 8.0.2 + NATS 2.10.24), adversarial testing, 200-worker high-concurrency stress test, and Upgrade 28 remediation.

---

## 1. Live Production Upgrade 27 Benchmark (`api.popdeploy.dev` & `popdeploy.dev`)

Each endpoint was warmed (1 request), then benchmarked with **30 sequential** and **50 concurrent** read-only `GET` requests. All 640 live benchmark requests returned `200 OK` (0 errors).

| Endpoint | Pre-U27 P50 / P95 | Post-U27 Seq (30) P50 / P95 / P99 | Post-U27 Conc (50) P50 / P95 / P99 | Cache Hits | Delta vs Pre-U27 |
|---|---:|---:|---:|---|---|
| `GET /api/v1/flags/prj_demo/manifest.json` | 404 ms / 1,834 ms | **227 ms** / **249 ms** / 251 ms | 467 ms / 571 ms / 963 ms | 30/30 seq, 50/50 conc (`HIT`) | **-43.8% P50, -86.4% P95** |
| `GET /api/v1/waf/prj_demo/manifest.json` | 755 ms / 1,420 ms | **230 ms** / **246 ms** / 255 ms | 457 ms / 528 ms / 550 ms | 30/30 seq, 50/50 conc (`HIT`) | **-69.5% P50, -82.7% P95** |
| `GET /healthz` | — | 229 ms / 341 ms / 414 ms | 497 ms / 588 ms / 640 ms | N/A | At network RTT floor |
| `GET /api/v1/auth/config` | — | 230 ms / 247 ms / 247 ms | 472 ms / 545 ms / 610 ms | N/A | — |
| `GET https://popdeploy.dev/` | — | 242 ms / 269 ms / 325 ms | 493 ms / 574 ms / 854 ms | Next.js `HIT` | — |
| `GET https://popdeploy.dev/welcome` | — | 244 ms / 264 ms / 270 ms | 505 ms / 558 ms / 568 ms | Next.js `HIT` | — |
| `GET https://popdeploy.dev/guide` | — | 241 ms / 263 ms / 265 ms | 478 ms / 564 ms / 602 ms | Next.js `HIT` | — |
| `GET https://popdeploy.dev/login` | — | 238 ms / 266 ms / 266 ms | 517 ms / 596 ms / 607 ms | Next.js `HIT` | — |

### Live HTTP Security Headers Verified
Both `https://api.popdeploy.dev` and `https://popdeploy.dev` return all 6 strict hardening headers:
- `Strict-Transport-Security: max-age=63072000; includeSubDomains; preload`
- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Referrer-Policy: strict-origin-when-cross-origin`
- `Permissions-Policy: camera=(), microphone=(), geolocation=()`
- `Content-Security-Policy`: strict `default-src 'none'; frame-ancestors 'none'; base-uri 'none'` on API, strict app CSP with Turnstile & OAuth allowlists on Console.

### Live Headless Chromium Audit (All 29 Routes × 2 Viewports = 58 Checks)
- **Zero** uncaught JS page errors (`pageerror`), **zero** React hydration mismatches, **zero** broken images across all 29 routes on desktop (`1440×900`) and mobile (`390×844`).
- **1 layout bug detected:** `/welcome` had an **18 px horizontal overflow** (`scrollWidth = 408 > innerWidth = 390`) on mobile caused by the root `LandingPage` container lacking `overflow-x-hidden`.

---

## 2. Local Full-Stack E2E & High-Concurrency Stress Test

Executed against the compiled Go control-plane binary backed by local Postgres 17.12, Redis 8.0.2, and NATS 2.10.24:
- **200-worker high-concurrency stress test (2,000 requests):** **4,267 RPS**, P50 **30 ms**, P95 **153 ms**, P99 **173 ms**, max **179 ms**, **0 × 5xx / network errors**, RSS memory **20.4 MB → 42.9 MB** (bounded, no leak).
- **Cross-tenant IDOR isolation:** Verified Tenant B is blocked (`403/404`) from reading Tenant A's project, feature flags, WAF policy, and queues.
- **SSRF protection:** Verified private/loopback URLs (`127.0.0.1`) are rejected (`400 ssrf_blocked / invalid_target_url`) on both Queues and Webhooks.
- **Instant manifest cache invalidation:** Verified `MISS → HIT → 304 → mutate → instant MISS` on both Feature Flags (create + kill-switch) and WAF (policy update).

---

## 3. Genuine Gaps & Bugs Found & Fixed in Upgrade 28

### High Severity

1. **Global `CORS` middleware broke `OPTIONS` preflight for all public SDK/Edge endpoints**
   - **File:** `services/control-plane/internal/middleware/middleware.go`
   - **Repro:** `OPTIONS /api/v1/flags/prj_demo/manifest.json` (and `/baas/`, `/waf/`, `/ai/`, `/messaging/`, `/storage/`, `/img/`) with `Origin: https://customer-app.example.com` returned `204` **without** `Access-Control-Allow-Origin: *` and **without** `X-PopDeploy-Key` / `CF-IPCountry` in `Access-Control-Allow-Headers`. Every handler's own `PublicPreflight` route was dead code because global `CORS` short-circuited `OPTIONS` before `mux`.
   - **Fix:** Added `isPublicSDKPath(path)` in `middleware.CORS` to set wildcard `Access-Control-Allow-Origin: *`, full SDK request headers, and exposed PopDeploy response headers on all public SDK/edge paths while preserving strict origin allowlisting on console API routes.

2. **`cmd/server/main.go` omitted `APIPublicURL` when constructing `builds.Runner`**
   - **File:** `services/control-plane/cmd/server/main.go`
   - **Repro:** Upgrade 27 wired `APIPublicURL: cfg.APIPublicURL` in `server.go` only for the `deps.BuildRunner == nil` fallback used in tests; the production entrypoint in `cmd/server/main.go` left `BuildRunner.APIPublicURL == ""`, so self-hosted builds still fell back to `https://api.popdeploy.dev`.
   - **Fix:** Passed `APIPublicURL: cfg.APIPublicURL` directly into `builds.Runner` in `cmd/server/main.go`.

3. **Chunked oversized request bodies (> 2 MB) returned `400 unexpected EOF` instead of `413 Payload Too Large`**
   - **File:** `services/control-plane/internal/httputil/response.go`
   - **Repro:** Streaming a 2.5 MB JSON payload with chunked transfer encoding (no `Content-Length`) to `POST /api/v1/auth/login` hit `io.LimitReader(r.Body, 1<<20)` inside `httputil.DecodeJSON`, truncating to `unexpected EOF` (`400`) before `http.MaxBytesReader` could raise `*http.MaxBytesError`.
   - **Fix:** Removed the redundant 1 MB `io.LimitReader` in `DecodeJSON` so `middleware.MaxBodySize`'s `http.MaxBytesReader` enforces the 2 MB cap cleanly, exported `httputil.IsBodyTooLarge`, and upgraded `http: request body too large` decode errors in `httputil.WriteError` to `413 payload_too_large`.

### Medium Severity

4. **Non-deterministic `ETag` on Flags & WAF `/manifest.json` broke `304 Not Modified` across 15 s TTL refreshes**
   - **Files:** `services/control-plane/internal/flags/handlers.go`, `services/control-plane/internal/waf/handlers.go`
   - **Repro:** Live `If-None-Match` checks after the 15 s cache TTL expired returned `200 MISS` with a brand-new `ETag` because `generated_at: time.Now()` was included in the SHA-256 input.
   - **Fix:** Hashed only deterministic manifest content (`project_id`, `count`, `flags` / `policy`, `rules`) for `ETag`, keeping `generated_at` in the response body. Unchanged manifests now return `304 Not Modified` across cache TTL refreshes.

5. **Mobile horizontal overflow (18 px) on `/welcome` at `390×844`**
   - **File:** `apps/console/src/components/LandingPage.tsx`
   - **Repro:** Headless Chromium reported `documentElement.scrollWidth = 408` vs `window.innerWidth = 390` due to the ambient hero glow and comparison table lacking root `overflow-x-hidden`.
   - **Fix:** Added `relative overflow-x-hidden` to `LandingPage`'s root container.

6. **Missing `OPTIONS /api/v1/flags/{projectId}/manifest.json` route & HTTP server `IdleTimeout` / `MaxHeaderBytes`**
   - **Files:** `services/control-plane/internal/server/server.go`, `services/control-plane/cmd/server/main.go`
   - **Fix:** Registered `OPTIONS /api/v1/flags/{projectId}/manifest.json` for parity with WAF, and added `IdleTimeout: 120 * time.Second` and `MaxHeaderBytes: 1 << 20` (1 MB) on `http.Server` while preserving streaming SSE support.
