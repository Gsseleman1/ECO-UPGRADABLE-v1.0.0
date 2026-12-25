# PopDeploy Upgrade 34 — Reproducible Qualification Evidence Pack

**Measured Date:** 2026-12-26 (EAT / UTC+3)  
**Source Version:** `v1.0.0-upgrade34`  
**Environment Class:** `integration_fixture` (Real PostgreSQL 17.12 + Go `-race` control plane; clearly separated from staging drills and production observations)  
**Database Engine:** PostgreSQL 17.12 (`postgres://eco:***@127.0.0.1:5432/eco_upgradable`)

---

## 1. Adversarial Multi-Tenant & Identity Security Suite (`adversarial_security`)

- **Test:** `TestUpgrade34_AdversarialSecuritySuite`
- **Rerun Command:** `ECO_INTEGRATION=1 go test -race -v -run TestUpgrade34_AdversarialSecuritySuite ./internal/integration/...`
- **Environment Class:** `integration_fixture` | **Provider Mode:** `real_postgres_17_local`
- **Tenants / Users / Concurrency:** 2 orgs, 5 identities (4 authenticated + anonymous), 24 concurrent workers on constrained `MaxConns=4` pool
- **Measured Results:**
  - **240 concurrent pooled `SET LOCAL` RLS operations** (SELECT / INSERT / UPDATE / DELETE / intentional check-constraint SQL exception + ROLLBACK / cross-tenant forged INSERT): **0 cross-tenant leaks**, **0 stale `popdeploy.user_id` claims**.
  - **Credential Boundaries:** Absent token (`401`), malformed JWT (`401`), wrong-scope `anon` key on operator route (`401`/`403`), expired end-user JWT (`401`), rotated API key grace window (`200` during grace → `401` after expiry), and instant JWT `jti` revocation across `/auth/user`, `/rest/{table}`, and `/realtime/stream` (`401`).
  - **Full Control-Plane Cross-Org Ownership Matrix:** **13/13** cross-org requests against Org A resource IDs (releases, rollback, operations, migrations, portable exit bundle, budget, evidence, BaaS keys & rotate) returned `403`/`404` with **0 secret leakage**.
  - **Idempotent Failure-Path Safety:** **8 concurrent duplicate `Idempotency-Key`** requests converged to **1 unique operation ID**, and a conflicting `Idempotency-Key` on the same `resource_key` returned `409 resource_locked`.
  - **Step Timings:** `[45ms, 2517ms (includes bcrypt), 23ms, 15ms]` (total `2,603 ms`).
- **Known Omissions:**
  - Does not replace an independent third-party penetration test in staging.
  - External OAuth callback replay requires live provider OAuth client credentials.

---

## 2. Scaled Backup/Restore & Post-Cutover Reconciliation Drill (`backup_restore_drill`)

- **Test:** `TestUpgrade34_ScaledBackupRestoreAndReconciliation`
- **Rerun Command:** `ECO_INTEGRATION=1 go test -race -v -run TestUpgrade34_ScaledBackupRestoreAndReconciliation ./internal/integration/...`
- **Environment Class:** `integration_fixture` | **Provider Mode:** `real_postgres_17_local`
- **Dataset:** 4 PopApp tables (`profiles`, `feed_posts`, `direct_messages`, `pop_coin_ledger`), **10,500 initial rows** → **10,550 post-reconciliation rows**, **933,298 bytes** SQL dump artifact.
- **Measured Results:**
  - `pg_dump` Backup Duration: **79 ms**
  - Fresh Scratch DB `psql` Restore RTO: **76 ms**
  - Deterministic Post-Cutover Delta Reconciliation (50 writes replayed **2x** idempotently): **10 ms** (**0 lost writes**, **0 duplicate ledger rows**)
  - RPO: **0 seconds** (snapshot + deterministic delta replay)
  - Schema Object Parity: **9 indexes**, **12 constraints** (PK/FK/UNIQUE/CHECK), **4 `BIGSERIAL` sequences** (exact `last_value` parity), **4 native Postgres RLS policies**
  - Dump Artifact SHA-256: `dc92657c7c6237e55bb19891742dae0bff12c21a69e841169b4c59d5983224ce`
  - Post-Reconciliation Content Parity SHA-256: `cf70db25f5c63df658e8bdf4c2d793e2d8f9993a0ba3bce9d2fcaeea5ec06792`
- **Known Omissions:**
  - 933 KB local Postgres 17.12 fixture; >= 1 GB staging restoration from separately retained object-storage backups is a separate staging qualification gate.
  - Excludes R2 object-bucket bulk restore and DNS cutover propagation time.

---

## 3. Staged 10 / 50 / 100-User PopApp Load & Idempotent Sandbox Ledger (`popapp_load_ledger`)

- **Test:** `TestUpgrade34_PopAppLoadAndIdempotentSandboxLedger`
- **Rerun Command:** `ECO_INTEGRATION=1 go test -race -v -run TestUpgrade34_PopAppLoadAndIdempotentSandboxLedger ./internal/integration/...`
- **Environment Class:** `integration_fixture` | **Provider Mode:** `real_postgres_17_local`
- **Workload:** 100 synthetic PopApp wallets seeded with 1,000 POP Coins each; each virtual user executes live HTTP control-plane reads + atomic POP Coin purchases (`-25`) + **2x duplicate sandbox webhook redelivery** (`+50` with shared `idempotency_key`).
- **Measured Tiers:**

| Concurrency Tier | Operations | Wall Time | Throughput | p50 | p95 | p99 | 5xx Errors |
|---|---:|---:|---:|---:|---:|---:|---:|
| **10 VUs** | 40 | 17 ms | 2,352.9 ops/s | 1 ms | 10 ms | 11 ms | 0 |
| **50 VUs** | 200 | 54 ms | 3,703.7 ops/s | 3 ms | 41 ms | 44 ms | 0 |
| **100 VUs** | 400 | 57 ms | 7,017.5 ops/s | 6 ms | 33 ms | 43 ms | 0 |
| **Combined** | **640** | **128 ms** | **5,000.0 ops/s** | **4 ms** | **38 ms** | **43 ms** | **0** |

- **Financial Integrity Assertions:**
  - Negative wallet balances: **0**
  - Duplicate webhook credits: **0**
  - Exact Wallet / Ledger Reconciliation: `SUM(wallets) == SUM(ledger) == 104,000 POP Coins`
- **Known Omissions:**
  - Sandbox POP Coin ledger only; no live Stripe, Flutterwave, or M-Pesa monetary settlement.
  - Local single-node PostgreSQL 17.12 loop; multi-region WAN tail latency must be validated in an isolated staging soak.
