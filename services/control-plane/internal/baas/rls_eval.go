package baas

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
)

// blockedAnonTables prevents anon/publishable keys from querying internal PopDeploy control-plane tables.
var blockedAnonTables = map[string]bool{
	"users":                   true,
	"organizations":           true,
	"org_members":             true,
	"projects":                true,
	"project_api_keys":        true,
	"project_end_users":       true,
	"project_rls_policies":    true,
	"project_realtime_events": true,
	"cron_jobs":               true,
	"cron_job_runs":           true,
	"db_event_webhooks":       true,
	"env_vars":                true,
	"personal_access_tokens":  true,
	"audit_logs":              true,
	"deployments":             true,
	"domains":                 true,
	"custom_domains":          true,
	"databases":               true,
	"storage_buckets":         true,
	"webhooks":                true,
	"webhook_deliveries":      true,
	"uptime_monitors":         true,
	"uptime_checks":           true,
	"build_runs":              true,
	"build_run_logs":          true,
	"project_build_configs":   true,
	"sql_saved_queries":       true,
	"sql_query_history":       true,
	"template_launches":       true,
	"schema_migrations":       true,
	"billing_accounts":        true,
	"invoices":                true,
	"payment_intents":         true,
	"sessions":                true,
	"totp_secrets":            true,
}

// controlPlaneTables is the full set of internal PopDeploy control-plane tables (plus common
// aliases). Used to make sure service_role keys can never read platform tables either.
var controlPlaneTables = func() map[string]bool {
	m := map[string]bool{
		"api_keys": true, "platform_request_metrics": true, "platform_metrics": true,
		"organization_members": true, "project_env_vars": true, "database_instances": true,
		"r2_buckets": true, "r2_objects": true, "upgrade_runs": true, "upgrade_releases": true,
	}
	for k := range blockedAnonTables {
		m[k] = true
	}
	for _, k := range []string{
		"ai_gateway_configs", "ai_gateway_requests", "ai_vector_collections", "ai_vector_documents",
		"analytics_pageviews", "analytics_settings", "analytics_vitals", "api_tokens", "auth_sessions",
		"auth_tokens", "billing_payments", "billing_plans", "billing_subscriptions", "billing_webhook_events",
		"checkout_sessions", "database_backups", "deployment_bundles", "email_deliveries", "email_templates",
		"env_key_rotations", "feature_flag_events", "feature_flags", "git_connections", "github_webhook_deliveries",
		"idempotent_operations", "image_opt_settings", "image_transform_events", "job_queues", "jobs",
		"migration_runs", "migration_safety_runs", "observability_logs", "observability_metric_rollups",
		"observability_retention_policies", "org_invites", "org_security_policies", "org_sso_configs",
		"org_subscriptions", "payment_customers", "payment_webhook_events", "pilot_evidence_runs",
		"platform_incidents", "preview_branch_events", "preview_db_branches", "project_budget_events",
		"project_budgets", "project_git_connections", "project_revoked_tokens", "queue_messages",
		"release_manifests", "security_alerts", "site_asset_manifests", "site_routing_rules",
		"storage_signed_tokens", "synthetic_journey_probes", "telemetry_route_buckets", "uptime_incidents",
		"usage_events", "user_mfa", "user_oauth_identities", "waf_events", "waf_policies", "waf_rules",
		"worker_runtime_logs",
	} {
		m[k] = true
	}
	return m
}()

func isControlPlaneTable(table string) bool {
	return controlPlaneTables[strings.ToLower(strings.TrimSpace(table))]
}

func isBlockedAnonTable(table string) bool {
	t := strings.ToLower(strings.TrimSpace(table))
	return blockedAnonTables[t] || controlPlaneTables[t]
}

// resolveProjectPostgresURL returns the project's isolated tenant database URI.
// Upgrade 36: the control-plane fallback (FallbackDatabaseURL) is intentionally NOT used,
// so RLS DDL can never be applied to control-plane tables in the public schema.
func (h *Handler) resolveProjectPostgresURL(ctx context.Context, projectID string) (string, bool) {
	t, ok := h.resolveTenantRESTTarget(ctx, projectID)
	if !ok {
		return "", false
	}
	return t.URI, true
}

func isUsablePostgresURI(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	if !strings.HasPrefix(low, "postgres://") && !strings.HasPrefix(low, "postgresql://") {
		return false
	}
	if strings.Contains(low, ".db.eco-upgradable.internal") || strings.Contains(s, "••••") {
		return false
	}
	return true
}

// connectProjectPostgres acquires a pooled connection for the tenant target (Upgrade 38).
// The SSRF / private-network validation still runs before any connection is opened or reused.
func (h *Handler) connectProjectPostgres(ctx context.Context, projectID, uri string) (tenantConn, error) {
	if err := httputil.ValidatePublicPostgresURL(ctx, uri, h.AllowPrivateNetworkProbes); err != nil {
		return nil, err
	}
	return h.tenantPools().acquire(ctx, projectID, uri)
}

func (h *Handler) tenantPools() *TenantPoolManager {
	if h.TenantPools != nil {
		return h.TenantPools
	}
	return DefaultTenantPoolManager()
}

func (h *Handler) applyRLSSQLToLiveDB(ctx context.Context, projectID, schemaName, tableName, sqlText string) error {
	target, ok := h.resolveTenantRESTTarget(ctx, projectID)
	if !ok {
		return errors.New("no isolated tenant database/schema attached; policy saved in metadata only")
	}
	uri := target.URI
	if target.Schema != "public" && (schemaName == "" || strings.EqualFold(schemaName, "public")) {
		// Scope console-authored policies (default schema "public") into the project's tenant schema.
		sqlText = strings.ReplaceAll(sqlText, `"public".`, `"`+target.Schema+`".`)
	} else if schemaName != "" && !strings.EqualFold(schemaName, target.Schema) {
		return errors.New("schema_name does not match the project's tenant schema; policy saved in metadata only")
	}
	conn, err := h.connectProjectPostgres(ctx, projectID, uri)
	if err != nil {
		return fmt.Errorf("connect live db: %w", err)
	}
	defer conn.Close(ctx)
	execCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_, err = conn.Exec(execCtx, sqlText)
	return err
}

// checkTableRLS enforces configured project_rls_policies at the Auto-REST API layer.
// Service role keys bypass RLS. If a table has no enabled policies, requests are allowed.
// Once at least one enabled policy exists on a table, a matching role + expression is required.
func (h *Handler) checkTableRLS(
	ctx context.Context,
	projectID, table, command, keyRole string,
	user *EndUserClaims,
	row map[string]any,
) (bool, string) {
	if keyRole == "service_role" {
		return true, ""
	}
	policies, err := h.Store.ListProjectRLSPolicies(ctx, projectID)
	if err != nil {
		return false, "failed to load rls policies"
	}
	var tablePolicies []domain.ProjectRLSPolicy
	for _, p := range policies {
		if p.Enabled && strings.EqualFold(p.TableName, table) {
			tablePolicies = append(tablePolicies, p)
		}
	}
	if len(tablePolicies) == 0 {
		return true, ""
	}

	cmd := strings.ToUpper(command)
	for _, p := range tablePolicies {
		if p.Command != "ALL" && p.Command != cmd {
			continue
		}
		if !rlsRoleMatches(p.Roles, user) {
			continue
		}
		expr := p.UsingExpr
		if cmd == "INSERT" && strings.TrimSpace(p.CheckExpr) != "" {
			expr = p.CheckExpr
		}
		if evalRLSExpr(expr, user, row) {
			return true, ""
		}
	}
	return false, fmt.Sprintf("row-level security policy denies %s on table %q", cmd, table)
}

func rlsRoleMatches(roles []string, user *EndUserClaims) bool {
	for _, rl := range roles {
		switch strings.ToLower(strings.TrimSpace(rl)) {
		case "public":
			return true
		case "authenticated":
			if user != nil && user.Sub != "" {
				return true
			}
		case "anon":
			if user == nil || user.Sub == "" {
				return true
			}
		}
	}
	return false
}

// evalRLSExpr evaluates common Postgres/Supabase RLS expressions safely in Go.
func evalRLSExpr(expr string, user *EndUserClaims, row map[string]any) bool {
	e := strings.TrimSpace(expr)
	if e == "" || strings.EqualFold(e, "true") {
		return true
	}
	if strings.EqualFold(e, "false") {
		return false
	}
	// Strip outer parentheses if balanced
	if strings.HasPrefix(e, "(") && strings.HasSuffix(e, ")") {
		e = strings.TrimSpace(e[1 : len(e)-1])
	}
	// Handle OR clauses
	if parts := splitTopLevelCI(e, " OR "); len(parts) > 1 {
		for _, p := range parts {
			if evalRLSExpr(p, user, row) {
				return true
			}
		}
		return false
	}
	// Handle AND clauses
	if parts := splitTopLevelCI(e, " AND "); len(parts) > 1 {
		for _, p := range parts {
			if !evalRLSExpr(p, user, row) {
				return false
			}
		}
		return true
	}

	low := strings.ToLower(e)
	if low == "auth.uid() is not null" {
		return user != nil && user.Sub != ""
	}
	if low == "auth.uid() is null" {
		return user == nil || user.Sub == ""
	}
	if strings.Contains(e, "=") {
		sides := strings.SplitN(e, "=", 2)
		lhs := evalRLSTerm(strings.TrimSpace(sides[0]), user, row)
		rhs := evalRLSTerm(strings.TrimSpace(sides[1]), user, row)
		if lhs == "" && rhs == "" {
			return false
		}
		return lhs == rhs
	}
	return false
}

func evalRLSTerm(term string, user *EndUserClaims, row map[string]any) string {
	t := strings.TrimSpace(term)
	// Strip ::text / ::uuid casts
	if idx := strings.Index(t, "::"); idx > 0 {
		t = strings.TrimSpace(t[:idx])
	}
	low := strings.ToLower(t)
	switch low {
	case "auth.uid()":
		if user != nil {
			return user.Sub
		}
		return ""
	case "auth.email()":
		if user != nil {
			return user.Email
		}
		return ""
	case "auth.role()":
		if user != nil && user.Role != "" {
			return user.Role
		}
		return "anon"
	}
	if strings.HasPrefix(t, "'") && strings.HasSuffix(t, "'") && len(t) >= 2 {
		return t[1 : len(t)-1]
	}
	if row != nil {
		if v, ok := row[t]; ok && v != nil {
			return fmt.Sprint(v)
		}
	}
	return ""
}

func splitTopLevelCI(s, sep string) []string {
	upper := strings.ToUpper(s)
	sepUp := strings.ToUpper(sep)
	var out []string
	start := 0
	for {
		idx := strings.Index(upper[start:], sepUp)
		if idx < 0 {
			out = append(out, strings.TrimSpace(s[start:]))
			break
		}
		out = append(out, strings.TrimSpace(s[start:start+idx]))
		start += idx + len(sepUp)
	}
	return out
}
