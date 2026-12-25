-- =============================================================================
-- PopDeploy — Upgrade 11: Production demo-data cleanup (foreign-key-safe, idempotent)
-- =============================================================================
-- Removes the seeded demo tenant from a production Postgres database:
--   * Demo projects : prj_edge_01, prj_pay_02, and every project of the demo org
--   * Demo org      : org_acme_01 (slug 'acme-cloud')
--   * Demo users    : usr_owner_01, usr_admin_02, usr_dev_03, usr_view_04,
--                     and any user whose email ends with '@acmecloud.dev'
--
-- Real users (e.g. popdeployhq@gmail.com) and their organizations/projects are
-- never deleted. If a real user is a member of the demo org, only that demo
-- membership disappears with the demo org; their account and own orgs stay.
--
-- Finally, if a user with LOWER(email) = 'popdeployhq@gmail.com' exists, every
-- organization they own (organization_members.role = 'owner') is upgraded to
-- plan 'enterprise', and their org_subscriptions row (if any) is set to
-- plan_id 'enterprise'.
--
-- Safe to run repeatedly. Everything happens in one transaction.
--
-- Usage:
--   psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f scripts/clean-demo-data.sql
--
-- Dry run (inspect, then undo):
--   psql "$DATABASE_URL" -v ON_ERROR_STOP=1
--   then run the file's statements with the final COMMIT replaced by ROLLBACK,
--   or test on a clone:  createdb -T <db> eco_clean_test
-- =============================================================================

BEGIN;

-- ---------------------------------------------------------------------------
-- 1. Identify demo records
-- ---------------------------------------------------------------------------
CREATE TEMP TABLE _pd_demo_orgs ON COMMIT DROP AS
SELECT id FROM organizations
WHERE id = 'org_acme_01'
   OR slug = 'acme-cloud';

CREATE TEMP TABLE _pd_demo_users ON COMMIT DROP AS
SELECT id FROM users
WHERE id IN ('usr_owner_01', 'usr_admin_02', 'usr_dev_03', 'usr_view_04')
   OR LOWER(email) LIKE '%@acmecloud.dev';

-- Never treat the founder account as a demo user, whatever its id.
DELETE FROM _pd_demo_users
WHERE id IN (SELECT id FROM users WHERE LOWER(email) = 'popdeployhq@gmail.com');

CREATE TEMP TABLE _pd_demo_projects ON COMMIT DROP AS
SELECT id FROM projects
WHERE id IN ('prj_edge_01', 'prj_pay_02')
   OR org_id IN (SELECT id FROM _pd_demo_orgs);

-- Never delete a seeded-id project that a real (non-demo) organization owns.
DELETE FROM _pd_demo_projects p
WHERE EXISTS (
  SELECT 1 FROM projects pr
  WHERE pr.id = p.id
    AND pr.org_id NOT IN (SELECT id FROM _pd_demo_orgs)
    AND pr.org_id IN (
      SELECT m.org_id FROM organization_members m
      WHERE m.user_id NOT IN (SELECT id FROM _pd_demo_users)
    )
);

CREATE TEMP TABLE _pd_demo_buckets ON COMMIT DROP AS
SELECT id FROM r2_buckets WHERE project_id IN (SELECT id FROM _pd_demo_projects);

CREATE TEMP TABLE _pd_demo_invoices ON COMMIT DROP AS
SELECT id FROM invoices WHERE org_id IN (SELECT id FROM _pd_demo_orgs);

-- ---------------------------------------------------------------------------
-- 2. Tables that reference tenants WITHOUT a foreign key (no cascade)
-- ---------------------------------------------------------------------------
DELETE FROM payment_webhook_events
WHERE invoice_id IN (SELECT id FROM _pd_demo_invoices);

DELETE FROM observability_logs
WHERE org_id IN (SELECT id FROM _pd_demo_orgs)
   OR project_id IN (SELECT id FROM _pd_demo_projects);

DELETE FROM observability_retention_policies
WHERE org_id IN (SELECT id FROM _pd_demo_orgs);

DELETE FROM worker_runtime_logs
WHERE org_id IN (SELECT id FROM _pd_demo_orgs)
   OR project_id IN (SELECT id FROM _pd_demo_projects);

DELETE FROM audit_logs
WHERE org_id IN (SELECT id FROM _pd_demo_orgs)
   OR project_id IN (SELECT id FROM _pd_demo_projects)
   OR actor_user_id IN (SELECT id FROM _pd_demo_users)
   OR actor_id IN (SELECT id FROM _pd_demo_users)
   OR LOWER(COALESCE(actor_email, '')) LIKE '%@acmecloud.dev';

-- ---------------------------------------------------------------------------
-- 3. Projects (children cascade: deployments, bundles, databases, backups,
--    buckets, objects, bucket configs, env vars, key rotations, git
--    connections, GitHub deliveries, jobs, upgrade runs, webhooks,
--    deliveries, custom domains, usage events, migration runs)
-- ---------------------------------------------------------------------------
DELETE FROM projects WHERE id IN (SELECT id FROM _pd_demo_projects);

-- Leftover project-scoped rows whose project was already gone (no FK / orphans)
DELETE FROM usage_events WHERE project_id IN (SELECT id FROM _pd_demo_projects);
DELETE FROM migration_runs WHERE project_id IN (SELECT id FROM _pd_demo_projects);
DELETE FROM github_webhook_deliveries WHERE project_id IN (SELECT id FROM _pd_demo_projects);

-- ---------------------------------------------------------------------------
-- 4. Demo organization (children cascade: members, subscriptions, invoices,
--    checkout sessions, billing payments/subscriptions, payment customers,
--    invites, security policies, SSO configs, alerts, usage, migration runs,
--    GitHub deliveries, project git connections; api_tokens.org_id -> NULL)
-- ---------------------------------------------------------------------------
DELETE FROM organizations WHERE id IN (SELECT id FROM _pd_demo_orgs);

DELETE FROM usage_events WHERE org_id IN (SELECT id FROM _pd_demo_orgs);
DELETE FROM migration_runs WHERE org_id IN (SELECT id FROM _pd_demo_orgs);
DELETE FROM github_webhook_deliveries WHERE org_id IN (SELECT id FROM _pd_demo_orgs);
DELETE FROM project_git_connections WHERE org_id IN (SELECT id FROM _pd_demo_orgs);
DELETE FROM observability_retention_policies WHERE org_id IN (SELECT id FROM _pd_demo_orgs);

-- ---------------------------------------------------------------------------
-- 5. Demo users
--    org_invites.invited_by references users with NO ACTION, so remove invites
--    issued by demo users first. Everything else cascades (sessions, auth
--    tokens, memberships, MFA, OAuth identities, PATs).
-- ---------------------------------------------------------------------------
DELETE FROM org_invites
WHERE invited_by IN (SELECT id FROM _pd_demo_users)
   OR LOWER(email) LIKE '%@acmecloud.dev';

-- Rows attributed to demo users that are not FK-bound.
UPDATE security_alerts SET acknowledged_by = NULL
WHERE acknowledged_by IN (SELECT id FROM _pd_demo_users);

DELETE FROM users WHERE id IN (SELECT id FROM _pd_demo_users);

-- ---------------------------------------------------------------------------
-- 6. Founder account: upgrade owned organizations to enterprise
-- ---------------------------------------------------------------------------
UPDATE organizations o
SET plan = 'enterprise', updated_at = NOW()
WHERE o.plan IS DISTINCT FROM 'enterprise'
  AND o.id IN (
    SELECT m.org_id
    FROM organization_members m
    JOIN users u ON u.id = m.user_id
    WHERE LOWER(u.email) = 'popdeployhq@gmail.com'
      AND m.role = 'owner'
  );

UPDATE org_subscriptions s
SET plan_id = 'enterprise', updated_at = NOW()
WHERE s.plan_id IS DISTINCT FROM 'enterprise'
  AND s.org_id IN (
    SELECT m.org_id
    FROM organization_members m
    JOIN users u ON u.id = m.user_id
    WHERE LOWER(u.email) = 'popdeployhq@gmail.com'
      AND m.role = 'owner'
  );

-- ---------------------------------------------------------------------------
-- 7. Summary
-- ---------------------------------------------------------------------------
SELECT
  (SELECT COUNT(*) FROM organizations WHERE id = 'org_acme_01' OR slug = 'acme-cloud') AS demo_orgs_remaining,
  (SELECT COUNT(*) FROM users WHERE LOWER(email) LIKE '%@acmecloud.dev'
      OR id IN ('usr_owner_01', 'usr_admin_02', 'usr_dev_03', 'usr_view_04')) AS demo_users_remaining,
  (SELECT COUNT(*) FROM projects WHERE id IN ('prj_edge_01', 'prj_pay_02')) AS demo_projects_remaining,
  (SELECT COUNT(*) FROM users WHERE LOWER(email) = 'popdeployhq@gmail.com') AS founder_users,
  (SELECT COUNT(*) FROM organizations o
     JOIN organization_members m ON m.org_id = o.id
     JOIN users u ON u.id = m.user_id
    WHERE LOWER(u.email) = 'popdeployhq@gmail.com' AND m.role = 'owner' AND o.plan = 'enterprise') AS founder_enterprise_orgs;

COMMIT;
