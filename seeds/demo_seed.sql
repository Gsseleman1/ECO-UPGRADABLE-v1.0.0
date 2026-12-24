-- Demo seed data for ECO UPGRADABLE
INSERT INTO users (id, email, name, avatar_url) VALUES
  ('usr_owner_01', 'gidion@acmecloud.dev', 'Gidion Seleman', ''),
  ('usr_admin_02', 'amara@acmecloud.dev', 'Amara Okafor', ''),
  ('usr_dev_03',   'dev@acmecloud.dev',   'Kofi Mensah', ''),
  ('usr_view_04',  'auditor@acmecloud.dev', 'Neema Hassan', '')
ON CONFLICT (id) DO NOTHING;

INSERT INTO organizations (id, name, slug, plan) VALUES
  ('org_acme_01', 'Acme Cloud', 'acme-cloud', 'enterprise')
ON CONFLICT (id) DO NOTHING;

INSERT INTO organization_members (org_id, user_id, role) VALUES
  ('org_acme_01', 'usr_owner_01', 'owner'),
  ('org_acme_01', 'usr_admin_02', 'admin'),
  ('org_acme_01', 'usr_dev_03',   'developer'),
  ('org_acme_01', 'usr_view_04',  'viewer')
ON CONFLICT (org_id, user_id) DO NOTHING;

INSERT INTO projects (id, org_id, name, slug, region, platform_version, status) VALUES
  ('prj_edge_01', 'org_acme_01', 'Edge Commerce API', 'edge-commerce-api', 'auto', '2.4.0', 'active'),
  ('prj_pay_02',  'org_acme_01', 'KiliPay Ledger',    'kilipay-ledger',    'eu',   '2.3.1', 'active')
ON CONFLICT (id) DO NOTHING;

INSERT INTO deployments (id, project_id, target, environment, branch, commit_sha, commit_message, preview_url, status, created_by) VALUES
  ('dep_01', 'prj_edge_01', 'cloudflare-workers', 'production', 'main', '9f4a2c1', 'feat(edge): add R2 image transform cache headers', 'https://edge-commerce-api.eco.workers.dev', 'ready', 'usr_dev_03'),
  ('dep_02', 'prj_edge_01', 'cloudflare-pages',   'preview',    'feat/checkout-v2', '3b8e7d0', 'chore(ui): faster cart hydration', 'https://feat-checkout-v2.edge-commerce-api.pages.dev', 'ready', 'usr_dev_03'),
  ('dep_03', 'prj_pay_02',  'cloudflare-workers', 'production', 'main', 'c71d90a', 'fix(ledger): idempotency key validation', 'https://kilipay-ledger.eco.workers.dev', 'ready', 'usr_admin_02')
ON CONFLICT (id) DO NOTHING;

INSERT INTO r2_buckets (id, project_id, name, jurisdiction, public_access, custom_domain, object_count, total_size_bytes) VALUES
  ('bkt_assets_01',  'prj_edge_01', 'storefront-assets', 'auto', true,  'cdn.acmecloud.dev', 2, 3145728),
  ('bkt_backups_02', 'prj_edge_01', 'pg-wal-archives',   'eu',   false, '',                  1, 52428800),
  ('bkt_receipts_03','prj_pay_02',  'ledger-receipts',   'eu',   false, '',                  1, 1048576)
ON CONFLICT (id) DO NOTHING;

INSERT INTO r2_objects (id, bucket_id, object_key, content_type, size_bytes, etag, uploaded_by) VALUES
  ('obj_01', 'bkt_assets_01',  'hero/banner-2026.webp',       'image/webp',       2097152,  '"a1b2c3d4e5"', 'usr_dev_03'),
  ('obj_02', 'bkt_assets_01',  'catalog/sku-manifest.json',   'application/json', 1048576,  '"f6e5d4c3b2"', 'usr_dev_03'),
  ('obj_03', 'bkt_backups_02', '2026-12-18/wal-00001.tar.gz', 'application/gzip', 52428800, '"9988776655"', 'usr_admin_02'),
  ('obj_04', 'bkt_receipts_03','2026/12/tx-88412.pdf',        'application/pdf',  1048576,  '"1122334455"', 'usr_admin_02')
ON CONFLICT (id) DO NOTHING;

INSERT INTO database_instances (id, project_id, name, engine, version, tier, region, status, pooling_enabled, storage_gb, connection_uri) VALUES
  ('db_primary_01', 'prj_edge_01', 'commerce-primary', 'postgres', '17.2', 'small', 'iad-us-east', 'running', true,  50, 'postgres://eco_app:ecopg_live_94f8a2@commerce-primary.db.eco-upgradable.internal:6432/commerce?sslmode=require'),
  ('db_staging_02', 'prj_edge_01', 'commerce-staging', 'postgres', '17.2', 'micro', 'iad-us-east', 'paused',  true,  20, 'postgres://eco_app:ecopg_stg_18c3b1@commerce-staging.db.eco-upgradable.internal:6432/commerce?sslmode=require'),
  ('db_ledger_03',  'prj_pay_02',  'ledger-eu-core',   'postgres', '17.2', 'medium','fra-eu-central','running',true, 100,'postgres://eco_app:ecopg_eu_77d2e9@ledger-eu-core.db.eco-upgradable.internal:6432/ledger?sslmode=require')
ON CONFLICT (id) DO NOTHING;

INSERT INTO upgrade_releases (version, channel, min_compatible_version, breaking, summary, release_notes) VALUES
  ('2.4.0', 'stable', '2.2.0', false, 'Cloudflare R2 jurisdiction routing & Postgres 17.2 pooling', 'Adds EU/FedRAMP R2 jurisdiction enforcement, PgBouncer transaction pooling defaults, and zero-downtime worker bindings.'),
  ('2.5.0', 'stable', '2.3.0', false, 'Workers Smart Placement v2 & automated WAL snapshots', 'Improves edge-to-DB p95 latency by 28%, adds pre-upgrade automated DB snapshots, and introduces canary traffic shifting.'),
  ('3.0.0-canary.1', 'canary', '2.4.0', true, 'Next-gen Hyperdrive SQL multiplexer & strict RBAC v2', 'Requires platform >= 2.4.0. Drops legacy v1 token format and enables native Cloudflare Hyperdrive connection multiplexing.')
ON CONFLICT (version) DO NOTHING;

-- Billing subscription for the demo org, matching organizations.plan ('enterprise').
-- ON CONFLICT keeps any plan an operator later switched to via the API/console.
INSERT INTO org_subscriptions (id, org_id, plan_id, status, billing_email) VALUES
  ('sub_acme_01', 'org_acme_01', 'enterprise', 'active', 'gidion@acmecloud.dev')
ON CONFLICT (org_id) DO NOTHING;

-- Milestone 1: seeded demo accounts are verified so they never see the unverified-email banner.
UPDATE users SET email_verified = TRUE, email_verified_at = COALESCE(email_verified_at, NOW())
WHERE id IN ('usr_owner_01', 'usr_admin_02', 'usr_dev_03', 'usr_view_04') AND email_verified = FALSE;
