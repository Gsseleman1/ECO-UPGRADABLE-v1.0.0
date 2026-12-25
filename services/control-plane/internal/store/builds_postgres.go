package store

import (
	"context"
	"errors"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func (p *PostgresStore) GetBuildConfig(ctx context.Context, projectID string) (domain.ProjectBuildConfig, error) {
	var cfg domain.ProjectBuildConfig
	err := p.pool.QueryRow(ctx, `
		SELECT project_id, framework, root_directory, install_command, build_command,
		       output_directory, entry_file, node_version, auto_detect, pr_comments_enabled, updated_at
		  FROM project_build_configs
		 WHERE project_id = $1
	`, projectID).Scan(
		&cfg.ProjectID, &cfg.Framework, &cfg.RootDirectory, &cfg.InstallCommand, &cfg.BuildCommand,
		&cfg.OutputDirectory, &cfg.EntryFile, &cfg.NodeVersion, &cfg.AutoDetect, &cfg.PRCommentsEnabled, &cfg.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ProjectBuildConfig{}, ErrNotFound
	}
	return cfg, err
}

func (p *PostgresStore) UpsertBuildConfig(ctx context.Context, cfg domain.ProjectBuildConfig) (domain.ProjectBuildConfig, error) {
	if cfg.Framework == "" {
		cfg.Framework = "auto"
	}
	if cfg.NodeVersion == "" {
		cfg.NodeVersion = "20"
	}
	cfg.UpdatedAt = time.Now().UTC()
	var out domain.ProjectBuildConfig
	err := p.pool.QueryRow(ctx, `
		INSERT INTO project_build_configs (
			project_id, framework, root_directory, install_command, build_command,
			output_directory, entry_file, node_version, auto_detect, pr_comments_enabled, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (project_id) DO UPDATE SET
			framework = EXCLUDED.framework,
			root_directory = EXCLUDED.root_directory,
			install_command = EXCLUDED.install_command,
			build_command = EXCLUDED.build_command,
			output_directory = EXCLUDED.output_directory,
			entry_file = EXCLUDED.entry_file,
			node_version = EXCLUDED.node_version,
			auto_detect = EXCLUDED.auto_detect,
			pr_comments_enabled = EXCLUDED.pr_comments_enabled,
			updated_at = EXCLUDED.updated_at
		RETURNING project_id, framework, root_directory, install_command, build_command,
		          output_directory, entry_file, node_version, auto_detect, pr_comments_enabled, updated_at
	`,
		cfg.ProjectID, cfg.Framework, cfg.RootDirectory, cfg.InstallCommand, cfg.BuildCommand,
		cfg.OutputDirectory, cfg.EntryFile, cfg.NodeVersion, cfg.AutoDetect, cfg.PRCommentsEnabled, cfg.UpdatedAt,
	).Scan(
		&out.ProjectID, &out.Framework, &out.RootDirectory, &out.InstallCommand, &out.BuildCommand,
		&out.OutputDirectory, &out.EntryFile, &out.NodeVersion, &out.AutoDetect, &out.PRCommentsEnabled, &out.UpdatedAt,
	)
	return out, err
}

func (p *PostgresStore) CreateBuildRun(ctx context.Context, run domain.BuildRun) (domain.BuildRun, error) {
	if run.ID == "" {
		run.ID = NewID("bld")
	}
	if run.Status == "" {
		run.Status = "queued"
	}
	if run.Branch == "" {
		run.Branch = "main"
	}
	if run.TriggerSource == "" {
		run.TriggerSource = "manual"
	}
	if run.Framework == "" {
		run.Framework = "auto"
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	var out domain.BuildRun
	err := p.pool.QueryRow(ctx, `
		INSERT INTO build_runs (
			id, project_id, deployment_id, repo_url, branch, commit_sha, pr_number,
			trigger_source, framework, status, install_command, build_command,
			output_directory, duration_ms, preview_url, pr_comment_url, error_message,
			started_at, finished_at, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		RETURNING id, project_id, deployment_id, repo_url, branch, commit_sha, pr_number,
		          trigger_source, framework, status, install_command, build_command,
		          output_directory, duration_ms, preview_url, pr_comment_url, error_message,
		          started_at, finished_at, created_at
	`,
		run.ID, run.ProjectID, run.DeploymentID, run.RepoURL, run.Branch, run.CommitSHA, run.PRNumber,
		run.TriggerSource, run.Framework, run.Status, run.InstallCommand, run.BuildCommand,
		run.OutputDirectory, run.DurationMs, run.PreviewURL, run.PRCommentURL, run.ErrorMessage,
		run.StartedAt, run.FinishedAt, run.CreatedAt,
	).Scan(
		&out.ID, &out.ProjectID, &out.DeploymentID, &out.RepoURL, &out.Branch, &out.CommitSHA, &out.PRNumber,
		&out.TriggerSource, &out.Framework, &out.Status, &out.InstallCommand, &out.BuildCommand,
		&out.OutputDirectory, &out.DurationMs, &out.PreviewURL, &out.PRCommentURL, &out.ErrorMessage,
		&out.StartedAt, &out.FinishedAt, &out.CreatedAt,
	)
	return out, err
}

func (p *PostgresStore) UpdateBuildRun(ctx context.Context, run domain.BuildRun) (domain.BuildRun, error) {
	var out domain.BuildRun
	err := p.pool.QueryRow(ctx, `
		UPDATE build_runs SET
			deployment_id = $2,
			commit_sha = $3,
			framework = $4,
			status = $5,
			install_command = $6,
			build_command = $7,
			output_directory = $8,
			duration_ms = $9,
			preview_url = $10,
			pr_comment_url = $11,
			error_message = $12,
			started_at = $13,
			finished_at = $14
		 WHERE id = $1
		RETURNING id, project_id, deployment_id, repo_url, branch, commit_sha, pr_number,
		          trigger_source, framework, status, install_command, build_command,
		          output_directory, duration_ms, preview_url, pr_comment_url, error_message,
		          started_at, finished_at, created_at
	`,
		run.ID, run.DeploymentID, run.CommitSHA, run.Framework, run.Status,
		run.InstallCommand, run.BuildCommand, run.OutputDirectory, run.DurationMs,
		run.PreviewURL, run.PRCommentURL, run.ErrorMessage, run.StartedAt, run.FinishedAt,
	).Scan(
		&out.ID, &out.ProjectID, &out.DeploymentID, &out.RepoURL, &out.Branch, &out.CommitSHA, &out.PRNumber,
		&out.TriggerSource, &out.Framework, &out.Status, &out.InstallCommand, &out.BuildCommand,
		&out.OutputDirectory, &out.DurationMs, &out.PreviewURL, &out.PRCommentURL, &out.ErrorMessage,
		&out.StartedAt, &out.FinishedAt, &out.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BuildRun{}, ErrNotFound
	}
	return out, err
}

func (p *PostgresStore) GetBuildRun(ctx context.Context, buildID string) (domain.BuildRun, error) {
	var out domain.BuildRun
	err := p.pool.QueryRow(ctx, `
		SELECT id, project_id, deployment_id, repo_url, branch, commit_sha, pr_number,
		       trigger_source, framework, status, install_command, build_command,
		       output_directory, duration_ms, preview_url, pr_comment_url, error_message,
		       started_at, finished_at, created_at
		  FROM build_runs
		 WHERE id = $1
	`, buildID).Scan(
		&out.ID, &out.ProjectID, &out.DeploymentID, &out.RepoURL, &out.Branch, &out.CommitSHA, &out.PRNumber,
		&out.TriggerSource, &out.Framework, &out.Status, &out.InstallCommand, &out.BuildCommand,
		&out.OutputDirectory, &out.DurationMs, &out.PreviewURL, &out.PRCommentURL, &out.ErrorMessage,
		&out.StartedAt, &out.FinishedAt, &out.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BuildRun{}, ErrNotFound
	}
	return out, err
}

func (p *PostgresStore) ListBuildRuns(ctx context.Context, projectID string, limit int) ([]domain.BuildRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, deployment_id, repo_url, branch, commit_sha, pr_number,
		       trigger_source, framework, status, install_command, build_command,
		       output_directory, duration_ms, preview_url, pr_comment_url, error_message,
		       started_at, finished_at, created_at
		  FROM build_runs
		 WHERE project_id = $1
		 ORDER BY created_at DESC, id DESC
		 LIMIT $2
	`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.BuildRun, 0)
	for rows.Next() {
		var r domain.BuildRun
		if err := rows.Scan(
			&r.ID, &r.ProjectID, &r.DeploymentID, &r.RepoURL, &r.Branch, &r.CommitSHA, &r.PRNumber,
			&r.TriggerSource, &r.Framework, &r.Status, &r.InstallCommand, &r.BuildCommand,
			&r.OutputDirectory, &r.DurationMs, &r.PreviewURL, &r.PRCommentURL, &r.ErrorMessage,
			&r.StartedAt, &r.FinishedAt, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *PostgresStore) AppendBuildLog(ctx context.Context, entry domain.BuildRunLog) (domain.BuildRunLog, error) {
	if entry.Stream == "" {
		entry.Stream = "stdout"
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	var out domain.BuildRunLog
	err := p.pool.QueryRow(ctx, `
		INSERT INTO build_run_logs (build_id, seq, step, stream, line, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, build_id, seq, step, stream, line, created_at
	`, entry.BuildID, entry.Seq, entry.Step, entry.Stream, entry.Line, entry.CreatedAt).Scan(
		&out.ID, &out.BuildID, &out.Seq, &out.Step, &out.Stream, &out.Line, &out.CreatedAt,
	)
	return out, err
}

func (p *PostgresStore) ListBuildLogs(ctx context.Context, buildID string, limit int) ([]domain.BuildRunLog, error) {
	if limit <= 0 || limit > 5000 {
		limit = 2000
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, build_id, seq, step, stream, line, created_at
		  FROM build_run_logs
		 WHERE build_id = $1
		 ORDER BY seq ASC, id ASC
		 LIMIT $2
	`, buildID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.BuildRunLog, 0)
	for rows.Next() {
		var l domain.BuildRunLog
		if err := rows.Scan(&l.ID, &l.BuildID, &l.Seq, &l.Step, &l.Stream, &l.Line, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
