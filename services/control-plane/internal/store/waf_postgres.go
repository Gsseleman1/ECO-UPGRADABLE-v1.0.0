package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func unmarshalStringList(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func marshalStringList(items []string) string {
	if items == nil {
		items = []string{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func (s *PostgresStore) GetWafPolicy(ctx context.Context, projectID string) (domain.WafPolicy, error) {
	var p domain.WafPolicy
	var countriesRaw, blockedRaw, allowedRaw string
	err := s.pool.QueryRow(ctx, `
		SELECT project_id, org_id, enabled, mode, rate_limit_requests, rate_limit_window_seconds,
		       turnstile_challenge_enabled, block_known_bots, blocked_countries, blocked_ips, allowed_ips, updated_at
		FROM waf_policies
		WHERE project_id = $1
	`, projectID).Scan(
		&p.ProjectID, &p.OrgID, &p.Enabled, &p.Mode, &p.RateLimitRequests, &p.RateLimitWindowSeconds,
		&p.TurnstileChallengeEnabled, &p.BlockKnownBots, &countriesRaw, &blockedRaw, &allowedRaw, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		orgID := ""
		if proj, pErr := s.GetProject(ctx, projectID); pErr == nil {
			orgID = proj.OrgID
		}
		return domain.DefaultWafPolicy(orgID, projectID), nil
	}
	if err != nil {
		return domain.WafPolicy{}, err
	}
	p.BlockedCountries = unmarshalStringList(countriesRaw)
	p.BlockedIPs = unmarshalStringList(blockedRaw)
	p.AllowedIPs = unmarshalStringList(allowedRaw)
	return p, nil
}

func (s *PostgresStore) UpsertWafPolicy(ctx context.Context, policy domain.WafPolicy) (domain.WafPolicy, error) {
	if policy.OrgID == "" {
		if proj, pErr := s.GetProject(ctx, policy.ProjectID); pErr == nil {
			policy.OrgID = proj.OrgID
		}
	}
	if policy.Mode == "" {
		policy.Mode = "enforce"
	}
	if policy.RateLimitRequests <= 0 {
		policy.RateLimitRequests = 120
	}
	if policy.RateLimitWindowSeconds <= 0 {
		policy.RateLimitWindowSeconds = 60
	}
	policy.UpdatedAt = time.Now().UTC()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO waf_policies (
			project_id, org_id, enabled, mode, rate_limit_requests, rate_limit_window_seconds,
			turnstile_challenge_enabled, block_known_bots, blocked_countries, blocked_ips, allowed_ips, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (project_id) DO UPDATE SET
			org_id = EXCLUDED.org_id,
			enabled = EXCLUDED.enabled,
			mode = EXCLUDED.mode,
			rate_limit_requests = EXCLUDED.rate_limit_requests,
			rate_limit_window_seconds = EXCLUDED.rate_limit_window_seconds,
			turnstile_challenge_enabled = EXCLUDED.turnstile_challenge_enabled,
			block_known_bots = EXCLUDED.block_known_bots,
			blocked_countries = EXCLUDED.blocked_countries,
			blocked_ips = EXCLUDED.blocked_ips,
			allowed_ips = EXCLUDED.allowed_ips,
			updated_at = EXCLUDED.updated_at
	`,
		policy.ProjectID, policy.OrgID, policy.Enabled, policy.Mode,
		policy.RateLimitRequests, policy.RateLimitWindowSeconds,
		policy.TurnstileChallengeEnabled, policy.BlockKnownBots,
		marshalStringList(policy.BlockedCountries),
		marshalStringList(policy.BlockedIPs),
		marshalStringList(policy.AllowedIPs),
		policy.UpdatedAt,
	)
	if err != nil {
		return domain.WafPolicy{}, err
	}
	return s.GetWafPolicy(ctx, policy.ProjectID)
}

func (s *PostgresStore) ListWafRules(ctx context.Context, projectID string) ([]domain.WafRule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, project_id, name, priority, match_field, match_op, match_value,
		       action, rate_limit_rpm, enabled, created_at, updated_at
		FROM waf_rules
		WHERE project_id = $1
		ORDER BY priority ASC, created_at ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.WafRule, 0)
	for rows.Next() {
		var r domain.WafRule
		if err := rows.Scan(
			&r.ID, &r.OrgID, &r.ProjectID, &r.Name, &r.Priority, &r.MatchField, &r.MatchOp, &r.MatchValue,
			&r.Action, &r.RateLimitRPM, &r.Enabled, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetWafRule(ctx context.Context, projectID, ruleID string) (domain.WafRule, error) {
	var r domain.WafRule
	err := s.pool.QueryRow(ctx, `
		SELECT id, org_id, project_id, name, priority, match_field, match_op, match_value,
		       action, rate_limit_rpm, enabled, created_at, updated_at
		FROM waf_rules
		WHERE project_id = $1 AND id = $2
	`, projectID, ruleID).Scan(
		&r.ID, &r.OrgID, &r.ProjectID, &r.Name, &r.Priority, &r.MatchField, &r.MatchOp, &r.MatchValue,
		&r.Action, &r.RateLimitRPM, &r.Enabled, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WafRule{}, ErrNotFound
	}
	return r, err
}

func (s *PostgresStore) CreateWafRule(ctx context.Context, rule domain.WafRule) (domain.WafRule, error) {
	now := time.Now().UTC()
	if rule.ID == "" {
		rule.ID = NewID("wafr")
	}
	if rule.OrgID == "" {
		if proj, pErr := s.GetProject(ctx, rule.ProjectID); pErr == nil {
			rule.OrgID = proj.OrgID
		}
	}
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = now
	}
	rule.UpdatedAt = now
	_, err := s.pool.Exec(ctx, `
		INSERT INTO waf_rules (
			id, org_id, project_id, name, priority, match_field, match_op, match_value,
			action, rate_limit_rpm, enabled, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
	`,
		rule.ID, rule.OrgID, rule.ProjectID, rule.Name, rule.Priority,
		rule.MatchField, rule.MatchOp, rule.MatchValue, rule.Action,
		rule.RateLimitRPM, rule.Enabled, rule.CreatedAt, rule.UpdatedAt,
	)
	if err != nil {
		return domain.WafRule{}, err
	}
	return rule, nil
}

func (s *PostgresStore) UpdateWafRule(ctx context.Context, rule domain.WafRule) (domain.WafRule, error) {
	rule.UpdatedAt = time.Now().UTC()
	tag, err := s.pool.Exec(ctx, `
		UPDATE waf_rules
		SET name = $1, priority = $2, match_field = $3, match_op = $4, match_value = $5,
		    action = $6, rate_limit_rpm = $7, enabled = $8, updated_at = $9
		WHERE project_id = $10 AND id = $11
	`,
		rule.Name, rule.Priority, rule.MatchField, rule.MatchOp, rule.MatchValue,
		rule.Action, rule.RateLimitRPM, rule.Enabled, rule.UpdatedAt,
		rule.ProjectID, rule.ID,
	)
	if err != nil {
		return domain.WafRule{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.WafRule{}, ErrNotFound
	}
	return s.GetWafRule(ctx, rule.ProjectID, rule.ID)
}

func (s *PostgresStore) DeleteWafRule(ctx context.Context, projectID, ruleID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM waf_rules WHERE project_id = $1 AND id = $2`, projectID, ruleID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) RecordWafEvent(ctx context.Context, ev domain.WafEvent) (domain.WafEvent, error) {
	if ev.ID == "" {
		ev.ID = NewID("wafe")
	}
	if ev.OrgID == "" {
		if proj, pErr := s.GetProject(ctx, ev.ProjectID); pErr == nil {
			ev.OrgID = proj.OrgID
		}
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO waf_events (
			id, org_id, project_id, client_ip, country, method, path, user_agent,
			action, rule_id, rule_name, status_code, latency_ms, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
	`,
		ev.ID, ev.OrgID, ev.ProjectID, ev.ClientIP, ev.Country, ev.Method, ev.Path, ev.UserAgent,
		ev.Action, ev.RuleID, ev.RuleName, ev.StatusCode, ev.LatencyMs, ev.CreatedAt,
	)
	if err != nil {
		return domain.WafEvent{}, err
	}
	return ev, nil
}

func (s *PostgresStore) ListWafEvents(ctx context.Context, projectID, action string, limit int) ([]domain.WafEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	action = strings.TrimSpace(strings.ToLower(action))
	var rows pgx.Rows
	var err error
	if action != "" {
		rows, err = s.pool.Query(ctx, `
			SELECT id, org_id, project_id, client_ip, country, method, path, user_agent,
			       action, rule_id, rule_name, status_code, latency_ms, created_at
			FROM waf_events
			WHERE project_id = $1 AND LOWER(action) = $2
			ORDER BY created_at DESC
			LIMIT $3
		`, projectID, action, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, org_id, project_id, client_ip, country, method, path, user_agent,
			       action, rule_id, rule_name, status_code, latency_ms, created_at
			FROM waf_events
			WHERE project_id = $1
			ORDER BY created_at DESC
			LIMIT $2
		`, projectID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.WafEvent, 0, limit)
	for rows.Next() {
		var ev domain.WafEvent
		if err := rows.Scan(
			&ev.ID, &ev.OrgID, &ev.ProjectID, &ev.ClientIP, &ev.Country, &ev.Method, &ev.Path, &ev.UserAgent,
			&ev.Action, &ev.RuleID, &ev.RuleName, &ev.StatusCode, &ev.LatencyMs, &ev.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
