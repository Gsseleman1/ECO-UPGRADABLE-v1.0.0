# ADR-0004: Multi-Region and Hybrid Control-Plane Topology

**Status:** Accepted
**Date:** 2026-12-19
**Context:** Batch 8 — Multi-Region & Hybrid Control-Plane Readiness
**Related:** [ADR-0001](../adr/0001-modular-monolith-control-plane.md), [ADR-0002](../adr/0002-cloudflare-first-data-plane.md), [ADR-0003](../adr/0003-upgrade-engine-architecture.md)

---

## 1. Context & Problem Statement

ECO UPGRADABLE starts with a Cloudflare-first global edge data plane (Workers, Pages, R2) paired with a modular-monolith Go control plane backed by Postgres 17, Redis 7, and NATS 2 JetStream. As workloads expand across jurisdictions (US, EU, Africa, APAC) and enterprise customers adopt hybrid or self-hosted footprints, two forces emerge:

1. **Data Residency & Sovereignty:** Regulated workloads (fintech ledgers in EU or East/Southern Africa, healthcare, public sector) require strict guarantees that stateful data (Postgres instances, WAL backups, R2 buckets) never leave an approved jurisdiction (`eu`, `us`, `af`, `apac`).
2. **Latency & Blast-Radius Isolation:** While Cloudflare's global edge executes stateless compute within milliseconds of end users, stateful Postgres primaries and control-plane upgrade orchestrations must be placed close to regional traffic and isolated against single-region outages.

---

## 2. Decision

We adopt a **Global Edge Data Plane + Regional Stateful Placement + Phased Control-Plane Cell Architecture** with an explicit **Hybrid / BYOC Agent** path for enterprise customers.

### 2.1 Region Catalog & Capabilities
Every region is registered in the `regions` catalog (`migrations/012_billing_and_regions.sql`) with:
- `provider`: `cloudflare` | `hybrid` | `self-hosted`
- `jurisdiction`: `GLOBAL` | `US` | `EU` | `AF` | `APAC`
- `capabilities`: explicit feature matrix (e.g., `["workers","pages","r2"]` for `global-edge`, `["workers","r2","postgres"]` for regional cells `us-east`, `eu-west`, `af-south`, `ap-south`)
- `status` & `latency_tier`: operational health and routing hint

### 2.2 Project Region Policy & Provisioning Enforcement
Each project carries:
- `primary_region` (default `global-edge`)
- `data_residency` (`any` | `us` | `eu` | `af` | `apac`, default `any`)

**Enforcement invariant:**
- Updating a project's region policy (`PUT /api/v1/projects/{projectId}/region-policy`) verifies that `primary_region` exists and satisfies `data_residency`, rejecting mismatches with `400 residency_violation`.
- Provisioning stateful resources — Postgres databases (`POST .../databases`) and R2 buckets (`POST .../storage/buckets`) — validates any explicit `region`, `jurisdiction`, or `location_hint` against the project's `data_residency` policy, returning `400 residency_violation` on conflict and defaulting cleanly to a compliant region/jurisdiction when omitted.
- `GET /api/v1/projects/{projectId}/region-policy` continuously audits existing DB and bucket placements against the active policy, surfacing any non-compliant legacy resources for remediation.

### 2.3 Control-Plane Topology: Active-Passive -> Regional Cells
- **Phase 1 (Current / Developer Preview):** Single primary control-plane deployment (active-passive standby via Postgres streaming replication + NATS JetStream mirror + Redis sentinel). Metadata is lightweight; all tenant data traffic stays on the Cloudflare global edge or regional Postgres instances.
- **Phase 2 (Regional Control-Plane Cells):** Partition control-plane cells by jurisdiction (`cell-us`, `cell-eu`, `cell-af`, `cell-apac`) behind a thin global routing directory (Cloudflare Worker + KV/D1 org-to-cell lookup). Each cell owns its own Postgres 17 metadata cluster, NATS JetStream domain, and KMS encryption key ring so even metadata and audit logs stay in-jurisdiction.

### 2.4 Hybrid / Self-Hosted BYOC Agent Model
For `hybrid` and `self-hosted` regions (e.g., `af-south` on regional bare-metal/cloud or customer-owned VPCs):
- Customers deploy a stateless **ECO Edge/Cell Agent** inside their VPC/Kubernetes cluster that establishes an outbound mTLS + NATS leaf-node connection to the control plane (no inbound firewall ports required).
- The control plane dispatches declarative provisioning and upgrade jobs (`eco.jobs.>`) to the regional NATS subject; the agent executes against local Postgres operators and S3-compatible/R2 storage and streams heartbeats, logs, and usage meters back.
- Secrets remain encrypted with per-project / per-cell AES-256-GCM key rings; BYOC cells can bind their own KMS root key.

### 2.5 Upgrade Rollout Rings
Platform upgrades (`internal/upgrades/`) follow multi-region rings to minimize blast radius:
1. **Ring 0 (Canary / Internal):** `global-edge` canary + synthetic projects.
2. **Ring 1 (Low-risk Regional):** Single non-regulated region (e.g. `us-east` staging).
3. **Ring 2 (Broad Regional):** Parallel rollout across `eu-west`, `af-south`, `ap-south` with automated health checks and per-ring pause/rollback gates.
4. **Ring 3 (Enterprise / BYOC):** Opt-in maintenance windows with pre-upgrade DB snapshots (`database_backups`).

---

## 3. Consequences

### Positive
- Hard, testable residency guardrails are enforced today at the API boundary before stateful resources are provisioned.
- Zero breaking changes for global-edge projects (`data_residency = "any"` by default).
- Clear, incremental path from active-passive single control plane to sovereign regional cells and BYOC hybrid agents without rewriting domain packages.

### Trade-offs
- Cross-region projects with `data_residency != "any"` must migrate or recreate legacy non-compliant resources manually (surfaced via the placement compliance summary).
- Regional cells in Phase 2 introduce cross-cell org routing complexity for multi-jurisdiction enterprises.
