package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) ListProjectAPIKeys(ctx context.Context, projectID string) ([]domain.ProjectAPIKey, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, name, role, key_prefix, key_hash, revoked_at, expires_at, COALESCE(rotated_from_key_id, ''), last_used_at, created_by, created_at
		FROM project_api_keys
		WHERE project_id = $1
		ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.ProjectAPIKey, 0)
	for rows.Next() {
		var k domain.ProjectAPIKey
		if err := rows.Scan(&k.ID, &k.ProjectID, &k.Name, &k.Role, &k.KeyPrefix, &k.KeyHash, &k.RevokedAt, &k.ExpiresAt, &k.RotatedFromKeyID, &k.LastUsedAt, &k.CreatedBy, &k.CreatedAt); err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetProjectAPIKeyByHash(ctx context.Context, projectID, keyHash string) (domain.ProjectAPIKey, error) {
	var k domain.ProjectAPIKey
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, name, role, key_prefix, key_hash, revoked_at, expires_at, COALESCE(rotated_from_key_id, ''), last_used_at, created_by, created_at
		FROM project_api_keys
		WHERE project_id = $1 AND key_hash = $2`, projectID, keyHash).
		Scan(&k.ID, &k.ProjectID, &k.Name, &k.Role, &k.KeyPrefix, &k.KeyHash, &k.RevokedAt, &k.ExpiresAt, &k.RotatedFromKeyID, &k.LastUsedAt, &k.CreatedBy, &k.CreatedAt)
	if err != nil {
		return domain.ProjectAPIKey{}, mapPGError(err)
	}
	return k, nil
}

func (s *PostgresStore) CreateProjectAPIKey(ctx context.Context, key domain.ProjectAPIKey) (domain.ProjectAPIKey, error) {
	if key.ID == "" {
		key.ID = NewID("pak")
	}
	if key.CreatedAt.IsZero() {
		key.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO project_api_keys (id, project_id, name, role, key_prefix, key_hash, revoked_at, expires_at, rotated_from_key_id, last_used_at, created_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10, $11, $12)`,
		key.ID, key.ProjectID, key.Name, key.Role, key.KeyPrefix, key.KeyHash, key.RevokedAt, key.ExpiresAt, key.RotatedFromKeyID, key.LastUsedAt, key.CreatedBy, key.CreatedAt)
	if err != nil {
		return domain.ProjectAPIKey{}, mapPGError(err)
	}
	return key, nil
}

func (s *PostgresStore) GetProjectAPIKey(ctx context.Context, projectID, keyID string) (domain.ProjectAPIKey, error) {
	var k domain.ProjectAPIKey
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, name, role, key_prefix, key_hash, revoked_at, expires_at, COALESCE(rotated_from_key_id, ''), last_used_at, created_by, created_at
		FROM project_api_keys
		WHERE project_id = $1 AND id = $2`, projectID, keyID).
		Scan(&k.ID, &k.ProjectID, &k.Name, &k.Role, &k.KeyPrefix, &k.KeyHash, &k.RevokedAt, &k.ExpiresAt, &k.RotatedFromKeyID, &k.LastUsedAt, &k.CreatedBy, &k.CreatedAt)
	if err != nil {
		return domain.ProjectAPIKey{}, mapPGError(err)
	}
	return k, nil
}

func (s *PostgresStore) SetProjectAPIKeyExpiry(ctx context.Context, projectID, keyID string, expiresAt time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE project_api_keys SET expires_at = $3
		WHERE id = $1 AND project_id = $2`, keyID, projectID, expiresAt.UTC())
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) RevokeProjectAPIKey(ctx context.Context, projectID, keyID string, revokedAt time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE project_api_keys SET revoked_at = $3
		WHERE id = $1 AND project_id = $2`, keyID, projectID, revokedAt.UTC())
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) TouchProjectAPIKey(ctx context.Context, keyID string, usedAt time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE project_api_keys SET last_used_at = $2 WHERE id = $1`, keyID, usedAt.UTC())
	return mapPGError(err)
}

func (s *PostgresStore) ListProjectEndUsers(ctx context.Context, projectID string, limit int) ([]domain.ProjectEndUser, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, email, name, password_hash, role, metadata, email_confirmed, banned, last_sign_in_at, created_at
		FROM project_end_users
		WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.ProjectEndUser, 0)
	for rows.Next() {
		var u domain.ProjectEndUser
		var metaBytes []byte
		if err := rows.Scan(&u.ID, &u.ProjectID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &metaBytes, &u.EmailConfirmed, &u.Banned, &u.LastSignInAt, &u.CreatedAt); err != nil {
			return nil, mapPGError(err)
		}
		u.Metadata = map[string]any{}
		if len(metaBytes) > 0 {
			_ = json.Unmarshal(metaBytes, &u.Metadata)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetProjectEndUserByEmail(ctx context.Context, projectID, email string) (domain.ProjectEndUser, error) {
	var u domain.ProjectEndUser
	var metaBytes []byte
	norm := strings.ToLower(strings.TrimSpace(email))
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, email, name, password_hash, role, metadata, email_confirmed, banned, last_sign_in_at, created_at
		FROM project_end_users
		WHERE project_id = $1 AND LOWER(email) = $2`, projectID, norm).
		Scan(&u.ID, &u.ProjectID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &metaBytes, &u.EmailConfirmed, &u.Banned, &u.LastSignInAt, &u.CreatedAt)
	if err != nil {
		return domain.ProjectEndUser{}, mapPGError(err)
	}
	u.Metadata = map[string]any{}
	if len(metaBytes) > 0 {
		_ = json.Unmarshal(metaBytes, &u.Metadata)
	}
	return u, nil
}

func (s *PostgresStore) GetProjectEndUser(ctx context.Context, projectID, userID string) (domain.ProjectEndUser, error) {
	var u domain.ProjectEndUser
	var metaBytes []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, email, name, password_hash, role, metadata, email_confirmed, banned, last_sign_in_at, created_at
		FROM project_end_users
		WHERE project_id = $1 AND id = $2`, projectID, userID).
		Scan(&u.ID, &u.ProjectID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &metaBytes, &u.EmailConfirmed, &u.Banned, &u.LastSignInAt, &u.CreatedAt)
	if err != nil {
		return domain.ProjectEndUser{}, mapPGError(err)
	}
	u.Metadata = map[string]any{}
	if len(metaBytes) > 0 {
		_ = json.Unmarshal(metaBytes, &u.Metadata)
	}
	return u, nil
}

func (s *PostgresStore) CreateProjectEndUser(ctx context.Context, user domain.ProjectEndUser) (domain.ProjectEndUser, error) {
	if user.ID == "" {
		user.ID = NewID("peu")
	}
	user.Email = strings.ToLower(strings.TrimSpace(user.Email))
	if user.Role == "" {
		user.Role = "authenticated"
	}
	if user.Metadata == nil {
		user.Metadata = map[string]any{}
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	}
	metaBytes, err := json.Marshal(user.Metadata)
	if err != nil {
		return domain.ProjectEndUser{}, err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO project_end_users (id, project_id, email, name, password_hash, role, metadata, email_confirmed, banned, last_sign_in_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10, $11)`,
		user.ID, user.ProjectID, user.Email, user.Name, user.PasswordHash, user.Role, string(metaBytes), user.EmailConfirmed, user.Banned, user.LastSignInAt, user.CreatedAt)
	if err != nil {
		return domain.ProjectEndUser{}, mapPGError(err)
	}
	return user, nil
}

func (s *PostgresStore) UpdateProjectEndUser(ctx context.Context, user domain.ProjectEndUser) (domain.ProjectEndUser, error) {
	if user.Metadata == nil {
		user.Metadata = map[string]any{}
	}
	metaBytes, err := json.Marshal(user.Metadata)
	if err != nil {
		return domain.ProjectEndUser{}, err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE project_end_users
		SET name = $3, role = $4, metadata = $5::jsonb, email_confirmed = $6, banned = $7, last_sign_in_at = $8
		WHERE id = $1 AND project_id = $2`,
		user.ID, user.ProjectID, user.Name, user.Role, string(metaBytes), user.EmailConfirmed, user.Banned, user.LastSignInAt)
	if err != nil {
		return domain.ProjectEndUser{}, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ProjectEndUser{}, ErrNotFound
	}
	return user, nil
}

func (s *PostgresStore) DeleteProjectEndUser(ctx context.Context, projectID, userID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM project_end_users WHERE id = $1 AND project_id = $2`, userID, projectID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListProjectRLSPolicies(ctx context.Context, projectID string) ([]domain.ProjectRLSPolicy, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, schema_name, table_name, policy_name, command, using_expr, check_expr, roles, enabled, applied_sql, created_at
		FROM project_rls_policies
		WHERE project_id = $1
		ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.ProjectRLSPolicy, 0)
	for rows.Next() {
		var p domain.ProjectRLSPolicy
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.SchemaName, &p.TableName, &p.PolicyName, &p.Command, &p.UsingExpr, &p.CheckExpr, &p.Roles, &p.Enabled, &p.AppliedSQL, &p.CreatedAt); err != nil {
			return nil, mapPGError(err)
		}
		if p.Roles == nil {
			p.Roles = []string{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CreateProjectRLSPolicy(ctx context.Context, pol domain.ProjectRLSPolicy) (domain.ProjectRLSPolicy, error) {
	if pol.ID == "" {
		pol.ID = NewID("rls")
	}
	if pol.SchemaName == "" {
		pol.SchemaName = "public"
	}
	if len(pol.Roles) == 0 {
		pol.Roles = []string{"authenticated"}
	}
	if pol.CreatedAt.IsZero() {
		pol.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO project_rls_policies (id, project_id, schema_name, table_name, policy_name, command, using_expr, check_expr, roles, enabled, applied_sql, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		pol.ID, pol.ProjectID, pol.SchemaName, pol.TableName, pol.PolicyName, pol.Command, pol.UsingExpr, pol.CheckExpr, pol.Roles, pol.Enabled, pol.AppliedSQL, pol.CreatedAt)
	if err != nil {
		return domain.ProjectRLSPolicy{}, mapPGError(err)
	}
	return pol, nil
}

func (s *PostgresStore) DeleteProjectRLSPolicy(ctx context.Context, projectID, policyID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM project_rls_policies WHERE id = $1 AND project_id = $2`, policyID, projectID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) InsertProjectRealtimeEvent(ctx context.Context, ev domain.ProjectRealtimeEvent) (domain.ProjectRealtimeEvent, error) {
	if ev.SchemaName == "" {
		ev.SchemaName = "public"
	}
	if ev.Record == nil {
		ev.Record = map[string]any{}
	}
	if ev.OldRecord == nil {
		ev.OldRecord = map[string]any{}
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	recBytes, err := json.Marshal(ev.Record)
	if err != nil {
		return domain.ProjectRealtimeEvent{}, err
	}
	oldBytes, err := json.Marshal(ev.OldRecord)
	if err != nil {
		return domain.ProjectRealtimeEvent{}, err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO project_realtime_events (project_id, schema_name, table_name, event_type, record, old_record, actor_user_id, created_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7, $8)
		RETURNING id`,
		ev.ProjectID, ev.SchemaName, ev.TableName, ev.EventType, string(recBytes), string(oldBytes), ev.ActorUserID, ev.CreatedAt).
		Scan(&ev.ID)
	if err != nil {
		return domain.ProjectRealtimeEvent{}, mapPGError(err)
	}
	return ev, nil
}

func (s *PostgresStore) ListProjectRealtimeEvents(ctx context.Context, projectID, tableName string, limit int) ([]domain.ProjectRealtimeEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		query string
		args  []any
	)
	if strings.TrimSpace(tableName) != "" {
		query = `
			SELECT id, project_id, schema_name, table_name, event_type, record, old_record, actor_user_id, created_at
			FROM project_realtime_events
			WHERE project_id = $1 AND table_name = $2
			ORDER BY id DESC
			LIMIT $3`
		args = []any{projectID, strings.TrimSpace(tableName), limit}
	} else {
		query = `
			SELECT id, project_id, schema_name, table_name, event_type, record, old_record, actor_user_id, created_at
			FROM project_realtime_events
			WHERE project_id = $1
			ORDER BY id DESC
			LIMIT $2`
		args = []any{projectID, limit}
	}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.ProjectRealtimeEvent, 0)
	for rows.Next() {
		var ev domain.ProjectRealtimeEvent
		var recBytes, oldBytes []byte
		if err := rows.Scan(&ev.ID, &ev.ProjectID, &ev.SchemaName, &ev.TableName, &ev.EventType, &recBytes, &oldBytes, &ev.ActorUserID, &ev.CreatedAt); err != nil {
			return nil, mapPGError(err)
		}
		ev.Record = map[string]any{}
		ev.OldRecord = map[string]any{}
		if len(recBytes) > 0 {
			_ = json.Unmarshal(recBytes, &ev.Record)
		}
		if len(oldBytes) > 0 {
			_ = json.Unmarshal(oldBytes, &ev.OldRecord)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
