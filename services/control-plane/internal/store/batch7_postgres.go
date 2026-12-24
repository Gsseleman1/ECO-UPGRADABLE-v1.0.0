package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Batch 7: Password Auth & Personal Access Tokens ----------

func (s *PostgresStore) CreateUserWithPassword(ctx context.Context, email, name, passwordHash string) (domain.User, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if strings.TrimSpace(name) == "" {
		name = strings.Split(norm, "@")[0]
	}
	u := domain.User{
		ID:           NewID("usr"),
		Email:        norm,
		Name:         strings.TrimSpace(name),
		PasswordHash: passwordHash,
		HasPassword:  passwordHash != "",
		CreatedAt:    time.Now().UTC(),
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO users (id, email, name, avatar_url, password_hash, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$6)`,
		u.ID, u.Email, u.Name, u.AvatarURL, u.PasswordHash, u.CreatedAt,
	)
	return u, mapPGError(err)
}

func (s *PostgresStore) UpdateUserPassword(ctx context.Context, userID, passwordHash string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET password_hash=$2, updated_at=NOW() WHERE id=$1`, userID, passwordHash)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) CreateAPIToken(ctx context.Context, tok domain.APIToken) (domain.APIToken, error) {
	if tok.ID == "" {
		tok.ID = NewID("pat")
	}
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = time.Now().UTC()
	}
	if len(tok.Scopes) == 0 {
		tok.Scopes = []string{"*"}
	}
	scopesJSON, _ := json.Marshal(tok.Scopes)
	var orgArg any
	if tok.OrgID != "" {
		orgArg = tok.OrgID
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO api_tokens (id, user_id, org_id, name, token_prefix, token_hash, scopes, expires_at, last_used_at, revoked_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11)`,
		tok.ID, tok.UserID, orgArg, tok.Name, tok.TokenPrefix, tok.TokenHash, string(scopesJSON),
		tok.ExpiresAt, tok.LastUsedAt, tok.RevokedAt, tok.CreatedAt,
	)
	return tok, mapPGError(err)
}

func (s *PostgresStore) ListAPITokens(ctx context.Context, userID string) ([]domain.APIToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, COALESCE(org_id, ''), name, token_prefix, token_hash, scopes, expires_at, last_used_at, revoked_at, created_at
		FROM api_tokens WHERE user_id=$1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.APIToken, 0)
	for rows.Next() {
		var t domain.APIToken
		var scopesRaw []byte
		if err := rows.Scan(&t.ID, &t.UserID, &t.OrgID, &t.Name, &t.TokenPrefix, &t.TokenHash, &scopesRaw, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(scopesRaw, &t.Scopes)
		if t.Scopes == nil {
			t.Scopes = []string{}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetAPITokenByHash(ctx context.Context, tokenHash string) (domain.APIToken, error) {
	var t domain.APIToken
	var scopesRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, COALESCE(org_id, ''), name, token_prefix, token_hash, scopes, expires_at, last_used_at, revoked_at, created_at
		FROM api_tokens WHERE token_hash=$1`, tokenHash).
		Scan(&t.ID, &t.UserID, &t.OrgID, &t.Name, &t.TokenPrefix, &t.TokenHash, &scopesRaw, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.CreatedAt)
	if err != nil {
		return t, mapPGError(err)
	}
	_ = json.Unmarshal(scopesRaw, &t.Scopes)
	if t.Scopes == nil {
		t.Scopes = []string{}
	}
	return t, nil
}

func (s *PostgresStore) TouchAPIToken(ctx context.Context, tokenID string, usedAt time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE api_tokens SET last_used_at=$2 WHERE id=$1`, tokenID, usedAt.UTC())
	return mapPGError(err)
}

func (s *PostgresStore) RevokeAPIToken(ctx context.Context, userID, tokenID string) (domain.APIToken, error) {
	var t domain.APIToken
	var scopesRaw []byte
	err := s.pool.QueryRow(ctx, `
		UPDATE api_tokens SET revoked_at=COALESCE(revoked_at, NOW())
		WHERE id=$1 AND user_id=$2
		RETURNING id, user_id, COALESCE(org_id, ''), name, token_prefix, token_hash, scopes, expires_at, last_used_at, revoked_at, created_at`,
		tokenID, userID).
		Scan(&t.ID, &t.UserID, &t.OrgID, &t.Name, &t.TokenPrefix, &t.TokenHash, &scopesRaw, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.CreatedAt)
	if err != nil {
		return t, mapPGError(err)
	}
	_ = json.Unmarshal(scopesRaw, &t.Scopes)
	return t, nil
}

// ---------- Batch 7: Database Backups ----------

func (s *PostgresStore) ListDatabaseBackups(ctx context.Context, projectID, dbID string) ([]domain.DatabaseBackup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, database_id, project_id, label, status, size_mb, wal_lsn, backup_type, created_by, created_at, completed_at,
		       COALESCE(wal_start_lsn,''), COALESCE(wal_end_lsn,''), COALESCE(archive_uri,''), COALESCE(checksum_sha256,''), COALESCE(storage_mode,'stub'), verified_at,
		       COALESCE(backup_format,'logical_sql'), COALESCE(retention_days,30)
		FROM database_backups WHERE project_id=$1 AND database_id=$2 ORDER BY created_at DESC`, projectID, dbID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.DatabaseBackup, 0)
	for rows.Next() {
		var b domain.DatabaseBackup
		if err := rows.Scan(&b.ID, &b.DatabaseID, &b.ProjectID, &b.Label, &b.Status, &b.SizeMB, &b.WALLSN, &b.BackupType, &b.CreatedBy, &b.CreatedAt, &b.CompletedAt,
			&b.WALStartLSN, &b.WALEndLSN, &b.ArchiveURI, &b.ChecksumSHA256, &b.StorageMode, &b.VerifiedAt, &b.BackupFormat, &b.RetentionDays); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetDatabaseBackup(ctx context.Context, projectID, dbID, backupID string) (domain.DatabaseBackup, error) {
	var b domain.DatabaseBackup
	err := s.pool.QueryRow(ctx, `
		SELECT id, database_id, project_id, label, status, size_mb, wal_lsn, backup_type, created_by, created_at, completed_at,
		       COALESCE(wal_start_lsn,''), COALESCE(wal_end_lsn,''), COALESCE(archive_uri,''), COALESCE(checksum_sha256,''), COALESCE(storage_mode,'stub'), verified_at,
		       COALESCE(backup_format,'logical_sql'), COALESCE(retention_days,30)
		FROM database_backups WHERE project_id=$1 AND database_id=$2 AND id=$3`, projectID, dbID, backupID).
		Scan(&b.ID, &b.DatabaseID, &b.ProjectID, &b.Label, &b.Status, &b.SizeMB, &b.WALLSN, &b.BackupType, &b.CreatedBy, &b.CreatedAt, &b.CompletedAt,
			&b.WALStartLSN, &b.WALEndLSN, &b.ArchiveURI, &b.ChecksumSHA256, &b.StorageMode, &b.VerifiedAt, &b.BackupFormat, &b.RetentionDays)
	return b, mapPGError(err)
}

func (s *PostgresStore) CreateDatabaseBackup(ctx context.Context, b domain.DatabaseBackup) (domain.DatabaseBackup, error) {
	if b.ID == "" {
		b.ID = NewID("bkp")
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	if b.Status == "" {
		b.Status = "completed"
	}
	if b.BackupType == "" {
		b.BackupType = "manual"
	}
	if b.StorageMode == "" {
		b.StorageMode = "stub"
	}
	if b.BackupFormat == "" {
		b.BackupFormat = "logical_sql"
	}
	if b.RetentionDays <= 0 {
		b.RetentionDays = 30
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO database_backups (id, database_id, project_id, label, status, size_mb, wal_lsn, backup_type, created_by, created_at, completed_at,
		                              wal_start_lsn, wal_end_lsn, archive_uri, checksum_sha256, storage_mode, verified_at, backup_format, retention_days)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
		b.ID, b.DatabaseID, b.ProjectID, b.Label, b.Status, b.SizeMB, b.WALLSN, b.BackupType, b.CreatedBy, b.CreatedAt, b.CompletedAt,
		b.WALStartLSN, b.WALEndLSN, b.ArchiveURI, b.ChecksumSHA256, b.StorageMode, b.VerifiedAt, b.BackupFormat, b.RetentionDays,
	)
	return b, mapPGError(err)
}

func (s *PostgresStore) UpdateDatabaseBackup(ctx context.Context, b domain.DatabaseBackup) (domain.DatabaseBackup, error) {
	if b.StorageMode == "" {
		b.StorageMode = "stub"
	}
	if b.BackupFormat == "" {
		b.BackupFormat = "logical_sql"
	}
	if b.RetentionDays <= 0 {
		b.RetentionDays = 30
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE database_backups SET status=$2, size_mb=$3, wal_lsn=$4, completed_at=$5, wal_start_lsn=$6, wal_end_lsn=$7, archive_uri=$8, checksum_sha256=$9, storage_mode=$10, verified_at=$11, backup_format=$12, retention_days=$13 WHERE id=$1`,
		b.ID, b.Status, b.SizeMB, b.WALLSN, b.CompletedAt, b.WALStartLSN, b.WALEndLSN, b.ArchiveURI, b.ChecksumSHA256, b.StorageMode, b.VerifiedAt, b.BackupFormat, b.RetentionDays,
	)
	if err != nil {
		return b, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return b, ErrNotFound
	}
	return b, nil
}

// ---------- Batch 7: Git Integration & Preview Environments ----------

func (s *PostgresStore) GetGitConnection(ctx context.Context, projectID string) (domain.GitConnection, error) {
	var gc domain.GitConnection
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, org_id, provider, repo_owner, repo_name, production_branch,
		       auto_deploy_enabled, preview_deploys_enabled, webhook_secret_ciphertext, webhook_secret_prefix,
		       last_delivery_id, last_delivery_status, last_commit_sha, last_commit_message, last_branch, last_pushed_at,
		       created_at, updated_at
		FROM project_git_connections WHERE project_id=$1`, projectID).
		Scan(&gc.ID, &gc.ProjectID, &gc.OrgID, &gc.Provider, &gc.RepoOwner, &gc.RepoName, &gc.ProductionBranch,
			&gc.AutoDeployEnabled, &gc.PreviewDeploysEnabled, &gc.WebhookSecret, &gc.WebhookSecretPrefix,
			&gc.LastDeliveryID, &gc.LastDeliveryStatus, &gc.LastCommitSHA, &gc.LastCommitMessage, &gc.LastBranch, &gc.LastPushedAt,
			&gc.CreatedAt, &gc.UpdatedAt)
	if err != nil {
		return gc, mapPGError(err)
	}
	return normalizeGitConnection(gc), nil
}

func (s *PostgresStore) UpsertGitConnection(ctx context.Context, gc domain.GitConnection) (domain.GitConnection, error) {
	if gc.ID == "" {
		gc.ID = NewID("git")
	}
	if gc.OrgID == "" {
		if p, err := s.GetProject(ctx, gc.ProjectID); err == nil {
			gc.OrgID = p.OrgID
		}
	}
	gc = normalizeGitConnection(gc)
	now := time.Now().UTC()
	var out domain.GitConnection
	err := s.pool.QueryRow(ctx, `
		INSERT INTO project_git_connections (
			project_id, id, org_id, provider, repo_owner, repo_name, production_branch,
			auto_deploy_enabled, preview_deploys_enabled, webhook_secret_ciphertext, webhook_secret_prefix,
			last_delivery_id, last_delivery_status, last_commit_sha, last_commit_message, last_branch, last_pushed_at,
			created_at, updated_at
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$18)
		ON CONFLICT (project_id) DO UPDATE SET
			provider = EXCLUDED.provider,
			repo_owner = EXCLUDED.repo_owner,
			repo_name = EXCLUDED.repo_name,
			production_branch = EXCLUDED.production_branch,
			auto_deploy_enabled = EXCLUDED.auto_deploy_enabled,
			preview_deploys_enabled = EXCLUDED.preview_deploys_enabled,
			webhook_secret_ciphertext = CASE WHEN EXCLUDED.webhook_secret_ciphertext <> '' THEN EXCLUDED.webhook_secret_ciphertext ELSE project_git_connections.webhook_secret_ciphertext END,
			webhook_secret_prefix = CASE WHEN EXCLUDED.webhook_secret_prefix <> '' THEN EXCLUDED.webhook_secret_prefix ELSE project_git_connections.webhook_secret_prefix END,
			last_delivery_id = CASE WHEN EXCLUDED.last_delivery_id <> '' THEN EXCLUDED.last_delivery_id ELSE project_git_connections.last_delivery_id END,
			last_delivery_status = CASE WHEN EXCLUDED.last_delivery_status <> '' THEN EXCLUDED.last_delivery_status ELSE project_git_connections.last_delivery_status END,
			last_commit_sha = CASE WHEN EXCLUDED.last_commit_sha <> '' THEN EXCLUDED.last_commit_sha ELSE project_git_connections.last_commit_sha END,
			last_commit_message = CASE WHEN EXCLUDED.last_commit_message <> '' THEN EXCLUDED.last_commit_message ELSE project_git_connections.last_commit_message END,
			last_branch = CASE WHEN EXCLUDED.last_branch <> '' THEN EXCLUDED.last_branch ELSE project_git_connections.last_branch END,
			last_pushed_at = COALESCE(EXCLUDED.last_pushed_at, project_git_connections.last_pushed_at),
			updated_at = NOW()
		RETURNING id, project_id, org_id, provider, repo_owner, repo_name, production_branch,
		          auto_deploy_enabled, preview_deploys_enabled, webhook_secret_ciphertext, webhook_secret_prefix,
		          last_delivery_id, last_delivery_status, last_commit_sha, last_commit_message, last_branch, last_pushed_at,
		          created_at, updated_at`,
		gc.ProjectID, gc.ID, gc.OrgID, gc.Provider, gc.RepoOwner, gc.RepoName, gc.ProductionBranch,
		gc.AutoDeployEnabled, gc.PreviewDeploysEnabled, gc.WebhookSecret, gc.WebhookSecretPrefix,
		gc.LastDeliveryID, gc.LastDeliveryStatus, gc.LastCommitSHA, gc.LastCommitMessage, gc.LastBranch, gc.LastPushedAt, now,
	).Scan(&out.ID, &out.ProjectID, &out.OrgID, &out.Provider, &out.RepoOwner, &out.RepoName, &out.ProductionBranch,
		&out.AutoDeployEnabled, &out.PreviewDeploysEnabled, &out.WebhookSecret, &out.WebhookSecretPrefix,
		&out.LastDeliveryID, &out.LastDeliveryStatus, &out.LastCommitSHA, &out.LastCommitMessage, &out.LastBranch, &out.LastPushedAt,
		&out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return out, mapPGError(err)
	}
	return normalizeGitConnection(out), nil
}

func (s *PostgresStore) DeleteGitConnection(ctx context.Context, projectID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM project_git_connections WHERE project_id=$1`, projectID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) CreateGitHubWebhookDelivery(ctx context.Context, d domain.GitHubWebhookDelivery) (domain.GitHubWebhookDelivery, error) {
	if d.ID == "" {
		d.ID = NewID("gwd")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO github_webhook_deliveries (
			id, project_id, org_id, delivery_id, event_type, branch, commit_sha, commit_message,
			pusher, status, deployment_id, preview_url, error_message, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		d.ID, d.ProjectID, d.OrgID, d.DeliveryID, d.EventType, d.Branch, d.CommitSHA, d.CommitMessage,
		d.Pusher, d.Status, d.DeploymentID, d.PreviewURL, d.ErrorMessage, d.CreatedAt)
	return d, mapPGError(err)
}

func (s *PostgresStore) GetGitHubWebhookDeliveryByDeliveryID(ctx context.Context, projectID, deliveryID string) (domain.GitHubWebhookDelivery, error) {
	var d domain.GitHubWebhookDelivery
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, org_id, delivery_id, event_type, branch, commit_sha, commit_message,
		       pusher, status, deployment_id, preview_url, error_message, created_at
		FROM github_webhook_deliveries WHERE project_id=$1 AND delivery_id=$2`, projectID, deliveryID).
		Scan(&d.ID, &d.ProjectID, &d.OrgID, &d.DeliveryID, &d.EventType, &d.Branch, &d.CommitSHA, &d.CommitMessage,
			&d.Pusher, &d.Status, &d.DeploymentID, &d.PreviewURL, &d.ErrorMessage, &d.CreatedAt)
	return d, mapPGError(err)
}

func (s *PostgresStore) ListGitHubWebhookDeliveries(ctx context.Context, projectID string, limit int) ([]domain.GitHubWebhookDelivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, org_id, delivery_id, event_type, branch, commit_sha, commit_message,
		       pusher, status, deployment_id, preview_url, error_message, created_at
		FROM github_webhook_deliveries WHERE project_id=$1 ORDER BY created_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.GitHubWebhookDelivery, 0)
	for rows.Next() {
		var d domain.GitHubWebhookDelivery
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.OrgID, &d.DeliveryID, &d.EventType, &d.Branch, &d.CommitSHA, &d.CommitMessage,
			&d.Pusher, &d.Status, &d.DeploymentID, &d.PreviewURL, &d.ErrorMessage, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListPreviewDeployments(ctx context.Context, projectID string) ([]domain.Deployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, target, environment, branch, commit_sha, commit_message, preview_url, status, created_by, created_at, finished_at, pr_number, is_preview, archived_at,
		       COALESCE(git_branch, ''), COALESCE(git_commit_sha, ''), COALESCE(git_commit_message, ''), COALESCE(trigger_source, 'manual')
		FROM deployments WHERE project_id=$1 AND is_preview = TRUE ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.Deployment, 0)
	for rows.Next() {
		var d domain.Deployment
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Target, &d.Environment, &d.Branch, &d.CommitSHA, &d.CommitMessage, &d.PreviewURL, &d.Status, &d.CreatedBy, &d.CreatedAt, &d.FinishedAt, &d.PRNumber, &d.IsPreview, &d.ArchivedAt,
			&d.GitBranch, &d.GitCommitSHA, &d.GitCommitMessage, &d.TriggerSource); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ArchivePRPreviews(ctx context.Context, projectID string, prNumber int) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE deployments SET status='archived', archived_at=NOW()
		WHERE project_id=$1 AND is_preview=TRUE AND pr_number=$2 AND status <> 'archived'`, projectID, prNumber)
	if err != nil {
		return 0, mapPGError(err)
	}
	return int(tag.RowsAffected()), nil
}
