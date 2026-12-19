import type {
  DatabaseInstance,
  Deployment,
  MemberRecord,
  Organization,
  OrgRole,
  Project,
  R2Bucket,
  R2Object,
  UpgradeRelease,
  UpgradeRun,
  User,
} from "@eco/shared-types";

export const DEMO_USERS: Record<OrgRole, User> = {
  owner: { id: "usr_owner_01", email: "gidion@acmecloud.dev", name: "Gidion Seleman", created_at: "2026-12-10T08:00:00Z" },
  admin: { id: "usr_admin_02", email: "amara@acmecloud.dev", name: "Amara Okafor", created_at: "2026-12-10T08:00:00Z" },
  developer: { id: "usr_dev_03", email: "dev@acmecloud.dev", name: "Kofi Mensah", created_at: "2026-12-10T08:00:00Z" },
  viewer: { id: "usr_view_04", email: "auditor@acmecloud.dev", name: "Neema Hassan", created_at: "2026-12-10T08:00:00Z" },
};

export const INITIAL_DEMO_STATE = {
  orgs: [
    {
      id: "org_acme_01",
      name: "Acme Cloud",
      slug: "acme-cloud",
      plan: "enterprise",
      role: "owner" as OrgRole,
      created_at: "2026-12-10T08:00:00Z",
      updated_at: "2026-12-18T00:00:00Z",
    },
  ] as Organization[],

  members: [
    { org_id: "org_acme_01", user_id: "usr_owner_01", email: "gidion@acmecloud.dev", name: "Gidion Seleman", role: "owner", joined_at: "2026-12-10T08:00:00Z" },
    { org_id: "org_acme_01", user_id: "usr_admin_02", email: "amara@acmecloud.dev", name: "Amara Okafor", role: "admin", joined_at: "2026-12-11T09:15:00Z" },
    { org_id: "org_acme_01", user_id: "usr_dev_03", email: "dev@acmecloud.dev", name: "Kofi Mensah", role: "developer", joined_at: "2026-12-12T14:30:00Z" },
    { org_id: "org_acme_01", user_id: "usr_view_04", email: "auditor@acmecloud.dev", name: "Neema Hassan", role: "viewer", joined_at: "2026-12-13T11:00:00Z" },
  ] as MemberRecord[],

  projects: [
    {
      id: "prj_edge_01",
      org_id: "org_acme_01",
      name: "Edge Commerce API",
      slug: "edge-commerce-api",
      region: "auto",
      platform_version: "2.4.0",
      status: "active",
      created_at: "2026-12-10T10:00:00Z",
      updated_at: "2026-12-18T02:00:00Z",
    },
    {
      id: "prj_pay_02",
      org_id: "org_acme_01",
      name: "KiliPay Ledger",
      slug: "kilipay-ledger",
      region: "eu",
      platform_version: "2.3.1",
      status: "active",
      created_at: "2026-12-11T10:00:00Z",
      updated_at: "2026-12-18T01:00:00Z",
    },
  ] as Project[],

  deployments: [
    {
      id: "dep_01",
      project_id: "prj_edge_01",
      target: "cloudflare-workers",
      environment: "production",
      branch: "main",
      commit_sha: "9f4a2c1",
      commit_message: "feat(edge): add R2 image transform cache headers",
      preview_url: "https://edge-commerce-api.eco.workers.dev",
      status: "ready",
      created_by: "usr_dev_03",
      created_at: "2026-12-18T01:40:00Z",
      finished_at: "2026-12-18T01:42:00Z",
    },
    {
      id: "dep_02",
      project_id: "prj_edge_01",
      target: "cloudflare-pages",
      environment: "preview",
      branch: "feat/checkout-v2",
      commit_sha: "3b8e7d0",
      commit_message: "chore(ui): faster cart hydration",
      preview_url: "https://feat-checkout-v2.edge-commerce-api.pages.dev",
      status: "ready",
      created_by: "usr_dev_03",
      created_at: "2026-12-17T22:15:00Z",
      finished_at: "2026-12-17T22:16:30Z",
    },
    {
      id: "dep_03",
      project_id: "prj_pay_02",
      target: "cloudflare-workers",
      environment: "production",
      branch: "main",
      commit_sha: "c71d90a",
      commit_message: "fix(ledger): idempotency key validation",
      preview_url: "https://kilipay-ledger.eco.workers.dev",
      status: "ready",
      created_by: "usr_admin_02",
      created_at: "2026-12-17T15:00:00Z",
      finished_at: "2026-12-17T15:02:00Z",
    },
  ] as Deployment[],

  buckets: [
    {
      id: "bkt_assets_01",
      project_id: "prj_edge_01",
      name: "storefront-assets",
      jurisdiction: "auto",
      public_access: true,
      custom_domain: "cdn.acmecloud.dev",
      object_count: 2,
      total_size_bytes: 3145728,
      created_at: "2026-12-10T10:30:00Z",
    },
    {
      id: "bkt_backups_02",
      project_id: "prj_edge_01",
      name: "pg-wal-archives",
      jurisdiction: "eu",
      public_access: false,
      custom_domain: "",
      object_count: 1,
      total_size_bytes: 52428800,
      created_at: "2026-12-11T11:00:00Z",
    },
    {
      id: "bkt_receipts_03",
      project_id: "prj_pay_02",
      name: "ledger-receipts",
      jurisdiction: "eu",
      public_access: false,
      custom_domain: "",
      object_count: 1,
      total_size_bytes: 1048576,
      created_at: "2026-12-11T12:00:00Z",
    },
  ] as R2Bucket[],

  objects: [
    { id: "obj_01", bucket_id: "bkt_assets_01", object_key: "hero/banner-2026.webp", content_type: "image/webp", size_bytes: 2097152, etag: '"a1b2c3d4e5"', uploaded_by: "usr_dev_03", uploaded_at: "2026-12-17T21:00:00Z" },
    { id: "obj_02", bucket_id: "bkt_assets_01", object_key: "catalog/sku-manifest.json", content_type: "application/json", size_bytes: 1048576, etag: '"f6e5d4c3b2"', uploaded_by: "usr_dev_03", uploaded_at: "2026-12-18T00:00:00Z" },
    { id: "obj_03", bucket_id: "bkt_backups_02", object_key: "2026-12-18/wal-00001.tar.gz", content_type: "application/gzip", size_bytes: 52428800, etag: '"9988776655"', uploaded_by: "usr_admin_02", uploaded_at: "2026-12-18T02:00:00Z" },
    { id: "obj_04", bucket_id: "bkt_receipts_03", object_key: "2026/12/tx-88412.pdf", content_type: "application/pdf", size_bytes: 1048576, etag: '"1122334455"', uploaded_by: "usr_admin_02", uploaded_at: "2026-12-17T23:00:00Z" },
  ] as R2Object[],

  databases: [
    {
      id: "db_primary_01",
      project_id: "prj_edge_01",
      name: "commerce-primary",
      engine: "postgres",
      version: "17.2",
      tier: "small",
      region: "iad-us-east",
      status: "running",
      pooling_enabled: true,
      storage_gb: 50,
      connection_uri: "postgres://eco_app:ecopg_live_94f8a2@commerce-primary.db.eco-upgradable.internal:6432/commerce?sslmode=require",
      masked_uri: "postgres://eco_app:••••••••@commerce-primary.db.eco-upgradable.internal:6432/commerce?sslmode=require",
      created_at: "2026-12-10T10:15:00Z",
    },
    {
      id: "db_staging_02",
      project_id: "prj_edge_01",
      name: "commerce-staging",
      engine: "postgres",
      version: "17.2",
      tier: "micro",
      region: "iad-us-east",
      status: "paused",
      pooling_enabled: true,
      storage_gb: 20,
      connection_uri: "postgres://eco_app:ecopg_stg_18c3b1@commerce-staging.db.eco-upgradable.internal:6432/commerce?sslmode=require",
      masked_uri: "postgres://eco_app:••••••••@commerce-staging.db.eco-upgradable.internal:6432/commerce?sslmode=require",
      created_at: "2026-12-11T10:15:00Z",
    },
    {
      id: "db_ledger_03",
      project_id: "prj_pay_02",
      name: "ledger-eu-core",
      engine: "postgres",
      version: "17.2",
      tier: "medium",
      region: "fra-eu-central",
      status: "running",
      pooling_enabled: true,
      storage_gb: 100,
      connection_uri: "postgres://eco_app:ecopg_eu_77d2e9@ledger-eu-core.db.eco-upgradable.internal:6432/ledger?sslmode=require",
      masked_uri: "postgres://eco_app:••••••••@ledger-eu-core.db.eco-upgradable.internal:6432/ledger?sslmode=require",
      created_at: "2026-12-11T11:30:00Z",
    },
  ] as DatabaseInstance[],

  releases: [
    {
      version: "3.0.0-canary.1",
      channel: "canary",
      min_compatible_version: "2.4.0",
      breaking: true,
      summary: "Next-gen Hyperdrive SQL multiplexer & strict RBAC v2",
      release_notes: "Requires platform >= 2.4.0. Drops legacy v1 token format and enables native Cloudflare Hyperdrive connection multiplexing.",
      released_at: "2026-12-17T18:00:00Z",
    },
    {
      version: "2.5.0",
      channel: "stable",
      min_compatible_version: "2.3.0",
      breaking: false,
      summary: "Workers Smart Placement v2 & automated WAL snapshots",
      release_notes: "Improves edge-to-DB p95 latency by 28%, adds pre-upgrade automated DB snapshots, and introduces canary traffic shifting.",
      released_at: "2026-12-16T10:00:00Z",
    },
    {
      version: "2.4.0",
      channel: "stable",
      min_compatible_version: "2.2.0",
      breaking: false,
      summary: "Cloudflare R2 jurisdiction routing & Postgres 17.2 pooling",
      release_notes: "Adds EU/FedRAMP R2 jurisdiction enforcement, PgBouncer transaction pooling defaults, and zero-downtime worker bindings.",
      released_at: "2026-12-04T10:00:00Z",
    },
  ] as UpgradeRelease[],

  upgradeRuns: [
    {
      id: "upg_seed_01",
      project_id: "prj_edge_01",
      from_version: "2.3.1",
      to_version: "2.4.0",
      strategy: "blue-green",
      status: "completed",
      initiated_by: "usr_admin_02",
      started_at: "2026-12-16T14:00:00Z",
      completed_at: "2026-12-16T14:00:42Z",
      steps: [
        { name: "preflight", status: "completed", duration_ms: 410, message: "All 4 compatibility checks passed" },
        { name: "snapshot", status: "completed", duration_ms: 1280, message: "Captured Postgres WAL snapshot snap_92a1c" },
        { name: "migrate", status: "completed", duration_ms: 950, message: "Applied schema and R2 binding migrations" },
        { name: "rollout", status: "completed", duration_ms: 1640, message: "Blue-green Worker traffic cutover complete" },
        { name: "verify", status: "completed", duration_ms: 520, message: "Edge health probes and DB pool checks green" },
      ],
    },
  ] as UpgradeRun[],
};

export function formatBytes(bytes: number): string {
  if (bytes === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  return (bytes / Math.pow(1024, idx)).toFixed(idx === 0 ? 0 : 1) + " " + units[idx];
}

export function roleRank(role: OrgRole): number {
  switch (role) {
    case "viewer": return 1;
    case "developer": return 2;
    case "admin": return 3;
    case "owner": return 4;
  }
}

export function hasMinRole(current: OrgRole, min: OrgRole): boolean {
  return roleRank(current) >= roleRank(min);
}
