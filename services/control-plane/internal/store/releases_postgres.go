package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func scanReleaseManifest(row pgx.Row) (domain.ReleaseManifest, error) {
	var m domain.ReleaseManifest
	var reportRaw []byte
	err := row.Scan(
		&m.ID, &m.OrgID, &m.ProjectID, &m.Environment, &m.VersionNumber,
		&m.ArtifactDigest, &m.CommitSHA, &m.FrameworkAdapter, &m.RuntimeCompatDate,
		&m.SchemaVersion, &m.EnvConfigDigest, &m.FlagSnapshotDigest,
		&m.PreflightStatus, &reportRaw, &m.RolloutPercent, &m.Status,
		&m.PreviousReleaseID, &m.PromotedAt, &m.RolledBackAt, &m.RollbackDurationMs,
		&m.CreatedBy, &m.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ReleaseManifest{}, ErrNotFound
		}
		return domain.ReleaseManifest{}, err
	}
	if len(reportRaw) > 0 {
		_ = json.Unmarshal(reportRaw, &m.PreflightReport)
	}
	return m, nil
}

const releaseManifestCols = `
	id, org_id, project_id, environment, version_number,
	artifact_digest, commit_sha, framework_adapter, runtime_compat_date,
	schema_version, env_config_digest, flag_snapshot_digest,
	preflight_status, preflight_report, rollout_percent, status,
	previous_release_id, promoted_at, rolled_back_at, rollback_duration_ms,
	created_by, created_at
`

func (s *PostgresStore) ListReleaseManifests(ctx context.Context, projectID, environment string, limit int) ([]domain.ReleaseManifest, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows pgx.Rows
	var err error
	if environment != "" {
		rows, err = s.pool.Query(ctx,
			`SELECT `+releaseManifestCols+` FROM release_manifests WHERE project_id = $1 AND environment = $2 ORDER BY version_number DESC, created_at DESC LIMIT $3`,
			projectID, environment, limit,
		)
	} else {
		rows, err = s.pool.Query(ctx,
			`SELECT `+releaseManifestCols+` FROM release_manifests WHERE project_id = $1 ORDER BY version_number DESC, created_at DESC LIMIT $2`,
			projectID, limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.ReleaseManifest, 0)
	for rows.Next() {
		m, err := scanReleaseManifest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetReleaseManifest(ctx context.Context, projectID, releaseID string) (domain.ReleaseManifest, error) {
	var row pgx.Row
	if projectID != "" {
		row = s.pool.QueryRow(ctx, `SELECT `+releaseManifestCols+` FROM release_manifests WHERE id = $1 AND project_id = $2`, releaseID, projectID)
	} else {
		row = s.pool.QueryRow(ctx, `SELECT `+releaseManifestCols+` FROM release_manifests WHERE id = $1`, releaseID)
	}
	return scanReleaseManifest(row)
}

func (s *PostgresStore) GetLiveReleaseManifest(ctx context.Context, projectID, environment string) (domain.ReleaseManifest, error) {
	if environment == "" {
		environment = "production"
	}
	row := s.pool.QueryRow(ctx,
		`SELECT `+releaseManifestCols+` FROM release_manifests WHERE project_id = $1 AND environment = $2 AND status = 'live' ORDER BY version_number DESC LIMIT 1`,
		projectID, environment,
	)
	return scanReleaseManifest(row)
}

func (s *PostgresStore) NextReleaseVersion(ctx context.Context, projectID, environment string) (int, error) {
	if environment == "" {
		environment = "production"
	}
	var next int
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(version_number), 0) + 1 FROM release_manifests WHERE project_id = $1 AND environment = $2`,
		projectID, environment,
	).Scan(&next)
	return next, err
}

func (s *PostgresStore) CreateReleaseManifest(ctx context.Context, m domain.ReleaseManifest) (domain.ReleaseManifest, error) {
	if m.ID == "" {
		m.ID = NewID("rel")
	}
	if m.Environment == "" {
		m.Environment = "production"
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if m.VersionNumber <= 0 {
		next, err := s.NextReleaseVersion(ctx, m.ProjectID, m.Environment)
		if err != nil {
			return domain.ReleaseManifest{}, err
		}
		m.VersionNumber = next
	}
	reportJSON, err := json.Marshal(m.PreflightReport)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO release_manifests (
			id, org_id, project_id, environment, version_number,
			artifact_digest, commit_sha, framework_adapter, runtime_compat_date,
			schema_version, env_config_digest, flag_snapshot_digest,
			preflight_status, preflight_report, rollout_percent, status,
			previous_release_id, promoted_at, rolled_back_at, rollback_duration_ms,
			created_by, created_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22
		)`,
		m.ID, m.OrgID, m.ProjectID, m.Environment, m.VersionNumber,
		m.ArtifactDigest, m.CommitSHA, m.FrameworkAdapter, m.RuntimeCompatDate,
		m.SchemaVersion, m.EnvConfigDigest, m.FlagSnapshotDigest,
		m.PreflightStatus, reportJSON, m.RolloutPercent, m.Status,
		m.PreviousReleaseID, m.PromotedAt, m.RolledBackAt, m.RollbackDurationMs,
		m.CreatedBy, m.CreatedAt,
	)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	return m, nil
}

func (s *PostgresStore) UpdateReleaseManifest(ctx context.Context, m domain.ReleaseManifest) (domain.ReleaseManifest, error) {
	reportJSON, err := json.Marshal(m.PreflightReport)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE release_manifests
		SET preflight_status = $2,
		    preflight_report = $3,
		    rollout_percent = $4,
		    status = $5,
		    previous_release_id = $6,
		    promoted_at = $7,
		    rolled_back_at = $8,
		    rollback_duration_ms = $9
		WHERE id = $1`,
		m.ID, m.PreflightStatus, reportJSON, m.RolloutPercent, m.Status,
		m.PreviousReleaseID, m.PromotedAt, m.RolledBackAt, m.RollbackDurationMs,
	)
	if err != nil {
		return domain.ReleaseManifest{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.ReleaseManifest{}, ErrNotFound
	}
	return m, nil
}

const idempotentOpCols = `
	id, org_id, project_id, idempotency_key, operation_type, resource_key,
	state, provider_ref, checkpoint, attempts, lease_owner, lease_expires_at,
	last_error, created_at, updated_at
`

func scanIdempotentOp(row pgx.Row) (domain.IdempotentOperation, error) {
	var op domain.IdempotentOperation
	var cpRaw []byte
	err := row.Scan(
		&op.ID, &op.OrgID, &op.ProjectID, &op.IdempotencyKey, &op.OperationType, &op.ResourceKey,
		&op.State, &op.ProviderRef, &cpRaw, &op.Attempts, &op.LeaseOwner, &op.LeaseExpiresAt,
		&op.LastError, &op.CreatedAt, &op.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.IdempotentOperation{}, ErrNotFound
		}
		return domain.IdempotentOperation{}, err
	}
	op.Checkpoint = map[string]any{}
	if len(cpRaw) > 0 {
		_ = json.Unmarshal(cpRaw, &op.Checkpoint)
	}
	return op, nil
}

func (s *PostgresStore) ListIdempotentOperations(ctx context.Context, projectID string, limit int) ([]domain.IdempotentOperation, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+idempotentOpCols+` FROM idempotent_operations WHERE project_id = $1 ORDER BY updated_at DESC LIMIT $2`,
		projectID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.IdempotentOperation, 0)
	for rows.Next() {
		op, err := scanIdempotentOp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetIdempotentOperation(ctx context.Context, projectID, opID string) (domain.IdempotentOperation, error) {
	var row pgx.Row
	if projectID != "" {
		row = s.pool.QueryRow(ctx, `SELECT `+idempotentOpCols+` FROM idempotent_operations WHERE id = $1 AND project_id = $2`, opID, projectID)
	} else {
		row = s.pool.QueryRow(ctx, `SELECT `+idempotentOpCols+` FROM idempotent_operations WHERE id = $1`, opID)
	}
	return scanIdempotentOp(row)
}

func (s *PostgresStore) GetIdempotentOperationByKey(ctx context.Context, orgID, idempotencyKey string) (domain.IdempotentOperation, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+idempotentOpCols+` FROM idempotent_operations WHERE org_id = $1 AND idempotency_key = $2`,
		orgID, idempotencyKey,
	)
	return scanIdempotentOp(row)
}

func (s *PostgresStore) AcquireIdempotentOperation(ctx context.Context, op domain.IdempotentOperation, leaseTTL time.Duration) (domain.OperationAcquireResult, error) {
	if leaseTTL <= 0 {
		leaseTTL = 30 * time.Second
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.OperationAcquireResult{}, err
	}
	defer tx.Rollback(ctx)

	// Serialize concurrent attempts on the same resource key and idempotency key.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)), pg_advisory_xact_lock(hashtext($2))`,
		"res:"+op.ResourceKey, "idem:"+op.OrgID+":"+op.IdempotencyKey); err != nil {
		return domain.OperationAcquireResult{}, err
	}

	now := time.Now().UTC()
	exp := now.Add(leaseTTL)

	existing, err := scanIdempotentOp(tx.QueryRow(ctx,
		`SELECT `+idempotentOpCols+` FROM idempotent_operations WHERE org_id = $1 AND idempotency_key = $2`,
		op.OrgID, op.IdempotencyKey,
	))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return domain.OperationAcquireResult{}, err
	}
	if err == nil {
		if existing.State == domain.OperationStateSucceeded {
			_ = tx.Commit(ctx)
			return domain.OperationAcquireResult{Operation: existing, Acquired: false, Existing: true}, nil
		}
		if existing.State == domain.OperationStateRunning && existing.LeaseExpiresAt != nil && existing.LeaseExpiresAt.After(now) {
			_ = tx.Commit(ctx)
			return domain.OperationAcquireResult{Operation: existing, Acquired: false, Existing: true}, nil
		}
		// Check if another active unexpired operation holds resource_key
		holder, hErr := scanIdempotentOp(tx.QueryRow(ctx,
			`SELECT `+idempotentOpCols+` FROM idempotent_operations
			 WHERE resource_key = $1 AND id <> $2 AND state = 'running' AND lease_expires_at > $3 LIMIT 1`,
			existing.ResourceKey, existing.ID, now,
		))
		if hErr == nil {
			_ = tx.Commit(ctx)
			return domain.OperationAcquireResult{Operation: holder, Acquired: false, LockedByOther: true}, nil
		}
		if !errors.Is(hErr, ErrNotFound) {
			return domain.OperationAcquireResult{}, hErr
		}
		// Resume from checkpoint
		updated, uErr := scanIdempotentOp(tx.QueryRow(ctx, `
			UPDATE idempotent_operations
			SET state = 'running', attempts = attempts + 1, lease_owner = $2, lease_expires_at = $3, updated_at = $4
			WHERE id = $1
			RETURNING `+idempotentOpCols,
			existing.ID, op.LeaseOwner, exp, now,
		))
		if uErr != nil {
			return domain.OperationAcquireResult{}, uErr
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.OperationAcquireResult{}, err
		}
		return domain.OperationAcquireResult{Operation: updated, Acquired: true, Existing: true}, nil
	}

	// New idempotency key: check resource lock
	holder, hErr := scanIdempotentOp(tx.QueryRow(ctx,
		`SELECT `+idempotentOpCols+` FROM idempotent_operations
		 WHERE resource_key = $1 AND state = 'running' AND lease_expires_at > $2 LIMIT 1`,
		op.ResourceKey, now,
	))
	if hErr == nil {
		_ = tx.Commit(ctx)
		return domain.OperationAcquireResult{Operation: holder, Acquired: false, LockedByOther: true}, nil
	}
	if !errors.Is(hErr, ErrNotFound) {
		return domain.OperationAcquireResult{}, hErr
	}

	if op.ID == "" {
		op.ID = NewID("op")
	}
	if op.Checkpoint == nil {
		op.Checkpoint = map[string]any{}
	}
	cpJSON, _ := json.Marshal(op.Checkpoint)
	created, cErr := scanIdempotentOp(tx.QueryRow(ctx, `
		INSERT INTO idempotent_operations (
			id, org_id, project_id, idempotency_key, operation_type, resource_key,
			state, provider_ref, checkpoint, attempts, lease_owner, lease_expires_at,
			last_error, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,'running',$7,$8,1,$9,$10,'',$11,$11)
		RETURNING `+idempotentOpCols,
		op.ID, op.OrgID, op.ProjectID, op.IdempotencyKey, op.OperationType, op.ResourceKey,
		op.ProviderRef, cpJSON, op.LeaseOwner, exp, now,
	))
	if cErr != nil {
		return domain.OperationAcquireResult{}, cErr
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.OperationAcquireResult{}, err
	}
	return domain.OperationAcquireResult{Operation: created, Acquired: true, Existing: false}, nil
}

func (s *PostgresStore) SaveOperationCheckpoint(ctx context.Context, opID, leaseOwner, providerRef string, checkpoint map[string]any, leaseTTL time.Duration) (domain.IdempotentOperation, error) {
	now := time.Now().UTC()
	var exp *time.Time
	if leaseTTL > 0 {
		t := now.Add(leaseTTL)
		exp = &t
	}
	var cpJSON []byte
	if checkpoint != nil {
		cpJSON, _ = json.Marshal(checkpoint)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE idempotent_operations
		SET provider_ref = CASE WHEN $3 <> '' THEN $3 ELSE provider_ref END,
		    checkpoint = COALESCE($4::jsonb, checkpoint),
		    lease_expires_at = COALESCE($5, lease_expires_at),
		    updated_at = $6
		WHERE id = $1 AND ($2 = '' OR lease_owner = '' OR lease_owner = $2)
		RETURNING `+idempotentOpCols,
		opID, leaseOwner, providerRef, nullIfEmptyBytes(cpJSON), exp, now,
	)
	return scanIdempotentOp(row)
}

func (s *PostgresStore) CompleteIdempotentOperation(ctx context.Context, opID, leaseOwner, providerRef string, checkpoint map[string]any) (domain.IdempotentOperation, error) {
	now := time.Now().UTC()
	var cpJSON []byte
	if checkpoint != nil {
		cpJSON, _ = json.Marshal(checkpoint)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE idempotent_operations
		SET state = 'succeeded',
		    provider_ref = CASE WHEN $3 <> '' THEN $3 ELSE provider_ref END,
		    checkpoint = COALESCE($4::jsonb, checkpoint),
		    lease_expires_at = NULL,
		    last_error = '',
		    updated_at = $5
		WHERE id = $1 AND ($2 = '' OR lease_owner = '' OR lease_owner = $2)
		RETURNING `+idempotentOpCols,
		opID, leaseOwner, providerRef, nullIfEmptyBytes(cpJSON), now,
	)
	return scanIdempotentOp(row)
}

func (s *PostgresStore) FailIdempotentOperation(ctx context.Context, opID, leaseOwner, lastErr string, requiresAttention bool) (domain.IdempotentOperation, error) {
	now := time.Now().UTC()
	state := domain.OperationStateFailed
	if requiresAttention {
		state = domain.OperationStateRequiresAttention
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE idempotent_operations
		SET state = $3, last_error = $4, lease_expires_at = NULL, updated_at = $5
		WHERE id = $1 AND ($2 = '' OR lease_owner = '' OR lease_owner = $2)
		RETURNING `+idempotentOpCols,
		opID, leaseOwner, state, lastErr, now,
	)
	return scanIdempotentOp(row)
}

func nullIfEmptyBytes(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func (s *PostgresStore) RevokeProjectToken(ctx context.Context, tok domain.ProjectRevokedToken) error {
	if tok.RevokedAt.IsZero() {
		tok.RevokedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO project_revoked_tokens (jti, project_id, user_id, revoked_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (jti) DO NOTHING`,
		tok.JTI, tok.ProjectID, tok.UserID, tok.RevokedAt, tok.ExpiresAt,
	)
	return err
}

func (s *PostgresStore) IsProjectTokenRevoked(ctx context.Context, projectID, jti string) (bool, error) {
	if jti == "" {
		return false, nil
	}
	var exists bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM project_revoked_tokens WHERE jti = $1 AND ($2 = '' OR project_id = $2))`,
		jti, projectID,
	).Scan(&exists)
	return exists, err
}
