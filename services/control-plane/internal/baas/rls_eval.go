package baas

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/jackc/pgx/v5"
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

func isBlockedAnonTable(table string) bool {
	return blockedAnonTables[strings.ToLower(strings.TrimSpace(table))]
}

func (h *Handler) resolveProjectPostgresURL(ctx context.Context, projectID string) (string, bool) {
	dbs, err := h.Store.ListDatabases(ctx, projectID)
	if err == nil {
		for _, db := range dbs {
			if h.Cipher != nil {
				if db.ConnectionURIDirectEnc != "" {
					if pt, err := h.Cipher.Decrypt(db.ConnectionURIDirectEnc); err == nil && isUsablePostgresURI(pt) {
						return strings.TrimSpace(pt), true
					}
				}
				if db.ConnectionURIPooledEnc != "" {
					if pt, err := h.Cipher.Decrypt(db.ConnectionURIPooledEnc); err == nil && isUsablePostgresURI(pt) {
						return strings.TrimSpace(pt), true
					}
				}
			}
			if isUsablePostgresURI(db.ConnectionURI) {
				return strings.TrimSpace(db.ConnectionURI), true
			}
		}
	}
	if isUsablePostgresURI(h.FallbackDatabaseURL) {
		return strings.TrimSpace(h.FallbackDatabaseURL), true
	}
	return "", false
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

func (h *Handler) connectProjectPostgres(ctx context.Context, uri string) (*pgx.Conn, error) {
	if err := httputil.ValidatePublicPostgresURL(ctx, uri, h.AllowPrivateNetworkProbes); err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig(uri)
	if err != nil {
		return nil, errors.New("invalid database connection url")
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	connCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return pgx.ConnectConfig(connCtx, cfg)
}

func (h *Handler) applyRLSSQLToLiveDB(ctx context.Context, projectID, schemaName, tableName, sqlText string) error {
	uri, ok := h.resolveProjectPostgresURL(ctx, projectID)
	if !ok {
		return errors.New("no live project database attached; policy saved in metadata only")
	}
	conn, err := h.connectProjectPostgres(ctx, uri)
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
