package store

import (
	"context"
	"encoding/json"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
)

// ReleaseTransition computes release row updates (and an optional audit entry) from the
// locked set of release manifests for one project + environment.
type ReleaseTransition func(locked []domain.ReleaseManifest) (updates []domain.ReleaseManifest, audit *domain.AuditLog, err error)

// ApplyReleaseTransition runs fn inside a single transaction after taking a transaction-scoped
// advisory lock for the project and row locks (SELECT ... FOR UPDATE) on every release manifest
// of the target release's environment. Concurrent promotions/rollbacks are serialized.
func (s *PostgresStore) ApplyReleaseTransition(ctx context.Context, projectID, releaseID string, fn ReleaseTransition) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var env string
	if err := tx.QueryRow(ctx, `SELECT environment FROM release_manifests WHERE id = $1 AND project_id = $2`, releaseID, projectID).Scan(&env); err != nil {
		return mapPGError(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 36))`, "release:"+projectID+":"+env); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT `+releaseManifestCols+` FROM release_manifests WHERE project_id = $1 AND environment = $2 ORDER BY version_number FOR UPDATE`, projectID, env)
	if err != nil {
		return err
	}
	locked := make([]domain.ReleaseManifest, 0)
	for rows.Next() {
		m, err := scanReleaseManifest(rows)
		if err != nil {
			rows.Close()
			return err
		}
		locked = append(locked, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	updates, audit, err := fn(locked)
	if err != nil {
		return err
	}
	for _, m := range updates {
		reportJSON, err := json.Marshal(m.PreflightReport)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE release_manifests
			SET preflight_status = $2, preflight_report = $3, rollout_percent = $4, status = $5,
			    previous_release_id = $6, promoted_at = $7, rolled_back_at = $8, rollback_duration_ms = $9
			WHERE id = $1 AND project_id = $10`,
			m.ID, m.PreflightStatus, reportJSON, m.RolloutPercent, m.Status,
			m.PreviousReleaseID, m.PromotedAt, m.RolledBackAt, m.RollbackDurationMs, projectID,
		)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
	}
	if audit != nil {
		a := *audit
		if a.ID == "" {
			a.ID = NewID("aud")
		}
		if a.RequestID == "" {
			a.RequestID = httputil.RequestID(ctx)
		}
		if a.ActorUserID == "" {
			a.ActorUserID = a.ActorID
		}
		if a.ActorID == "" {
			a.ActorID = a.ActorUserID
		}
		metaRaw, _ := json.Marshal(a.Metadata)
		if a.Metadata == nil {
			metaRaw = []byte("{}")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO audit_logs (id, org_id, actor_id, action, resource_type, resource_id, metadata, project_id, actor_user_id, actor_email, summary, request_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			a.ID, a.OrgID, a.ActorID, a.Action, a.ResourceType, a.ResourceID, metaRaw, a.ProjectID, a.ActorUserID, a.ActorEmail, a.Summary, a.RequestID); err != nil {
			return mapPGError(err)
		}
	}
	return tx.Commit(ctx)
}
