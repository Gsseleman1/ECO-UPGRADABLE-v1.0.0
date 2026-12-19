package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const envVarCols = "id, project_id, key, encrypted_value, key_version, environment, is_secret, description, created_by, updated_by, created_at, updated_at"

func scanEnvVar(row pgx.Row) (domain.EnvVar, error) {
	var v domain.EnvVar
	err := row.Scan(&v.ID, &v.ProjectID, &v.Key, &v.EncryptedValue, &v.KeyVersion, &v.Environment, &v.IsSecret, &v.Description, &v.CreatedBy, &v.UpdatedBy, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return v, ErrNotFound
		}
		return v, mapPGError(err)
	}
	return v, nil
}

func (s *PostgresStore) ListEnvVars(ctx context.Context, projectID, environment string) ([]domain.EnvVar, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)", projectID).Scan(&exists); err != nil {
		return nil, mapPGError(err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	q := "SELECT " + envVarCols + " FROM project_env_vars WHERE project_id=$1"
	args := []any{projectID}
	if environment != "" {
		q += " AND environment=$2"
		args = append(args, environment)
	}
	q += " ORDER BY environment, key"
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.EnvVar, 0)
	for rows.Next() {
		v, err := scanEnvVar(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetEnvVar(ctx context.Context, projectID, envVarID string) (domain.EnvVar, error) {
	return scanEnvVar(s.pool.QueryRow(ctx, "SELECT "+envVarCols+" FROM project_env_vars WHERE project_id=$1 AND id=$2", projectID, envVarID))
}

func (s *PostgresStore) FindEnvVar(ctx context.Context, projectID, environment, key string) (domain.EnvVar, error) {
	return scanEnvVar(s.pool.QueryRow(ctx, "SELECT "+envVarCols+" FROM project_env_vars WHERE project_id=$1 AND environment=$2 AND key=$3", projectID, environment, key))
}

func (s *PostgresStore) CreateEnvVar(ctx context.Context, v domain.EnvVar) (domain.EnvVar, error) {
	if v.ID == "" {
		v.ID = NewID("env")
	}
	now := time.Now().UTC()
	v.CreatedAt, v.UpdatedAt = now, now
	_, err := s.pool.Exec(ctx, "INSERT INTO project_env_vars ("+envVarCols+") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)",
		v.ID, v.ProjectID, v.Key, v.EncryptedValue, v.KeyVersion, v.Environment, v.IsSecret, v.Description, v.CreatedBy, v.UpdatedBy, now, now)
	if err != nil {
		return v, mapPGError(err)
	}
	return v, nil
}

func (s *PostgresStore) UpdateEnvVar(ctx context.Context, v domain.EnvVar) (domain.EnvVar, error) {
	now := time.Now().UTC()
	tag, err := s.pool.Exec(ctx, "UPDATE project_env_vars SET encrypted_value=$3, key_version=$4, is_secret=$5, description=$6, updated_by=$7, updated_at=$8 WHERE project_id=$1 AND id=$2",
		v.ProjectID, v.ID, v.EncryptedValue, v.KeyVersion, v.IsSecret, v.Description, v.UpdatedBy, now)
	if err != nil {
		return v, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return v, ErrNotFound
	}
	return s.GetEnvVar(ctx, v.ProjectID, v.ID)
}

func (s *PostgresStore) DeleteEnvVar(ctx context.Context, projectID, envVarID string) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM project_env_vars WHERE project_id=$1 AND id=$2", projectID, envVarID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const auditCols = "a.id, a.org_id, COALESCE(a.project_id,''), a.actor_id, COALESCE(a.actor_user_id,''), COALESCE(a.actor_email,''), a.action, a.resource_type, a.resource_id, COALESCE(a.summary,''), a.metadata, COALESCE(a.request_id,''), a.created_at"

// enrichAuditPG fills derived audit fields before insert.
func (s *PostgresStore) enrichAuditPG(ctx context.Context, log *domain.AuditLog) {
	if log.ActorUserID == "" {
		log.ActorUserID = log.ActorID
	}
	if log.ActorID == "" {
		log.ActorID = log.ActorUserID
	}
	if log.ActorEmail == "" && log.ActorUserID != "" {
		_ = s.pool.QueryRow(ctx, "SELECT email FROM users WHERE id=$1", log.ActorUserID).Scan(&log.ActorEmail)
	}
	if log.ProjectID == "" {
		var q string
		switch log.ResourceType {
		case "project":
			q = "SELECT id FROM projects WHERE id=$1"
		case "deployment":
			q = "SELECT project_id FROM deployments WHERE id=$1"
		case "r2_bucket":
			q = "SELECT project_id FROM r2_buckets WHERE id=$1"
		case "database":
			q = "SELECT project_id FROM database_instances WHERE id=$1"
		case "webhook":
			q = "SELECT project_id FROM webhooks WHERE id=$1"
		case "upgrade_run":
			q = "SELECT project_id FROM upgrade_runs WHERE id=$1"
		case "env_var":
			q = "SELECT project_id FROM project_env_vars WHERE id=$1"
		}
		if q != "" {
			_ = s.pool.QueryRow(ctx, q, log.ResourceID).Scan(&log.ProjectID)
		}
		if log.ProjectID == "" && log.Metadata != nil {
			if pid, ok := log.Metadata["project_id"].(string); ok {
				log.ProjectID = pid
			}
		}
	}
	if log.OrgID == "" && log.ProjectID != "" {
		_ = s.pool.QueryRow(ctx, "SELECT org_id FROM projects WHERE id=$1", log.ProjectID).Scan(&log.OrgID)
	}
	if log.Summary == "" {
		log.Summary = defaultAuditSummary(*log)
	}
}

func (s *PostgresStore) listAuditPG(ctx context.Context, where string, scopeID string, f domain.AuditFilter) ([]domain.AuditLog, error) {
	q := "SELECT " + auditCols + " FROM audit_logs a WHERE " + where
	args := []any{scopeID}
	add := func(cond string, v any) {
		args = append(args, v)
		q += " AND " + cond + "=$" + itoa(len(args))
	}
	if f.Action != "" {
		if strings.HasSuffix(f.Action, "*") {
			args = append(args, strings.TrimSuffix(f.Action, "*")+"%")
			q += " AND a.action LIKE $" + itoa(len(args))
		} else {
			add("a.action", f.Action)
		}
	}
	if f.ResourceType != "" {
		add("a.resource_type", f.ResourceType)
	}
	if f.Actor != "" {
		args = append(args, "%"+strings.ToLower(f.Actor)+"%")
		n := "$" + itoa(len(args))
		q += " AND (lower(COALESCE(a.actor_email,'')) LIKE " + n + " OR lower(COALESCE(a.actor_user_id, a.actor_id)) LIKE " + n + ")"
	}
	args = append(args, normalizeAuditLimit(f.Limit))
	q += " ORDER BY a.created_at DESC, a.id DESC LIMIT $" + itoa(len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.AuditLog, 0)
	for rows.Next() {
		var l domain.AuditLog
		var meta []byte
		if err := rows.Scan(&l.ID, &l.OrgID, &l.ProjectID, &l.ActorID, &l.ActorUserID, &l.ActorEmail, &l.Action, &l.ResourceType, &l.ResourceID, &l.Summary, &meta, &l.RequestID, &l.CreatedAt); err != nil {
			return nil, err
		}
		if len(meta) > 0 {
			_ = json.Unmarshal(meta, &l.Metadata)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	b := []byte{}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func (s *PostgresStore) ListAuditLogsByOrg(ctx context.Context, orgID string, f domain.AuditFilter) ([]domain.AuditLog, error) {
	return s.listAuditPG(ctx, "a.org_id=$1", orgID, f)
}

func (s *PostgresStore) ListAuditLogsByProject(ctx context.Context, projectID string, f domain.AuditFilter) ([]domain.AuditLog, error) {
	return s.listAuditPG(ctx, "a.project_id=$1", projectID, f)
}
