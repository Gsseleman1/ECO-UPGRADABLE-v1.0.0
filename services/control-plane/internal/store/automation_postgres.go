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

func scanCronJob(row pgx.Row) (domain.CronJob, error) {
	var j domain.CronJob
	var headersRaw []byte
	err := row.Scan(
		&j.ID, &j.ProjectID, &j.Name, &j.ScheduleCron, &j.Timezone,
		&j.TargetURL, &j.HTTPMethod, &headersRaw, &j.PayloadJSON, &j.SigningSecret,
		&j.Enabled, &j.LastRunAt, &j.LastStatus, &j.NextRunAt, &j.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.CronJob{}, ErrNotFound
		}
		return domain.CronJob{}, err
	}
	j.Headers = map[string]string{}
	if len(headersRaw) > 0 {
		_ = json.Unmarshal(headersRaw, &j.Headers)
	}
	return j, nil
}

func (p *PostgresStore) ListCronJobs(ctx context.Context, projectID string) ([]domain.CronJob, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, name, schedule_cron, timezone, target_url, http_method,
		       headers_json, payload_json, signing_secret, enabled, last_run_at, last_status, next_run_at, created_at
		FROM cron_jobs
		WHERE project_id = $1
		ORDER BY created_at DESC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.CronJob, 0)
	for rows.Next() {
		j, err := scanCronJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (p *PostgresStore) ListDueCronJobs(ctx context.Context, now time.Time) ([]domain.CronJob, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, name, schedule_cron, timezone, target_url, http_method,
		       headers_json, payload_json, signing_secret, enabled, last_run_at, last_status, next_run_at, created_at
		FROM cron_jobs
		WHERE enabled = TRUE AND next_run_at IS NOT NULL AND next_run_at <= $1
		ORDER BY next_run_at ASC
		LIMIT 100
	`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.CronJob, 0)
	for rows.Next() {
		j, err := scanCronJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetCronJob(ctx context.Context, projectID, cronID string) (domain.CronJob, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, name, schedule_cron, timezone, target_url, http_method,
		       headers_json, payload_json, signing_secret, enabled, last_run_at, last_status, next_run_at, created_at
		FROM cron_jobs
		WHERE project_id = $1 AND id = $2
	`, projectID, cronID)
	return scanCronJob(row)
}

func (p *PostgresStore) CreateCronJob(ctx context.Context, job domain.CronJob) (domain.CronJob, error) {
	if job.ID == "" {
		job.ID = NewID("cron")
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = time.Now().UTC()
	}
	if job.Timezone == "" {
		job.Timezone = "UTC"
	}
	if job.HTTPMethod == "" {
		job.HTTPMethod = "POST"
	}
	if job.PayloadJSON == "" {
		job.PayloadJSON = "{}"
	}
	if job.LastStatus == "" {
		job.LastStatus = "idle"
	}
	if job.Headers == nil {
		job.Headers = map[string]string{}
	}
	headersRaw, err := json.Marshal(job.Headers)
	if err != nil {
		return domain.CronJob{}, err
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO cron_jobs
			(id, project_id, name, schedule_cron, timezone, target_url, http_method,
			 headers_json, payload_json, signing_secret, enabled, last_run_at, last_status, next_run_at, created_at)
		VALUES
			($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11, $12, $13, $14, $15)
	`, job.ID, job.ProjectID, job.Name, job.ScheduleCron, job.Timezone, job.TargetURL, job.HTTPMethod,
		string(headersRaw), job.PayloadJSON, job.SigningSecret, job.Enabled, job.LastRunAt, job.LastStatus, job.NextRunAt, job.CreatedAt)
	if err != nil {
		return domain.CronJob{}, err
	}
	return job, nil
}

func (p *PostgresStore) UpdateCronJob(ctx context.Context, job domain.CronJob) (domain.CronJob, error) {
	if job.Headers == nil {
		job.Headers = map[string]string{}
	}
	headersRaw, err := json.Marshal(job.Headers)
	if err != nil {
		return domain.CronJob{}, err
	}
	tag, err := p.pool.Exec(ctx, `
		UPDATE cron_jobs
		SET name = $3, schedule_cron = $4, timezone = $5, target_url = $6, http_method = $7,
		    headers_json = $8::jsonb, payload_json = $9, signing_secret = $10, enabled = $11,
		    last_run_at = $12, last_status = $13, next_run_at = $14
		WHERE project_id = $1 AND id = $2
	`, job.ProjectID, job.ID, job.Name, job.ScheduleCron, job.Timezone, job.TargetURL, job.HTTPMethod,
		string(headersRaw), job.PayloadJSON, job.SigningSecret, job.Enabled, job.LastRunAt, job.LastStatus, job.NextRunAt)
	if err != nil {
		return domain.CronJob{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.CronJob{}, ErrNotFound
	}
	return job, nil
}

func (p *PostgresStore) DeleteCronJob(ctx context.Context, projectID, cronID string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM cron_jobs WHERE project_id = $1 AND id = $2`, projectID, cronID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) InsertCronJobRun(ctx context.Context, run domain.CronJobRun) (domain.CronJobRun, error) {
	if run.ID == "" {
		run.ID = NewID("crun")
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	if run.TriggerSource == "" {
		run.TriggerSource = "schedule"
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO cron_job_runs
			(id, cron_job_id, project_id, trigger_source, status, http_status, duration_ms, response_snippet, error_message, started_at, finished_at)
		VALUES
			($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, run.ID, run.CronJobID, run.ProjectID, run.TriggerSource, run.Status, run.HTTPStatus, run.DurationMS,
		run.ResponseSnippet, run.ErrorMessage, run.StartedAt, run.FinishedAt)
	if err != nil {
		return domain.CronJobRun{}, err
	}
	return run, nil
}

func (p *PostgresStore) ListCronJobRuns(ctx context.Context, projectID, cronID string, limit int) ([]domain.CronJobRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, cron_job_id, project_id, trigger_source, status, http_status, duration_ms,
		       response_snippet, error_message, started_at, finished_at
		FROM cron_job_runs
		WHERE project_id = $1 AND cron_job_id = $2
		ORDER BY started_at DESC
		LIMIT $3
	`, projectID, cronID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.CronJobRun, 0)
	for rows.Next() {
		var r domain.CronJobRun
		if err := rows.Scan(&r.ID, &r.CronJobID, &r.ProjectID, &r.TriggerSource, &r.Status,
			&r.HTTPStatus, &r.DurationMS, &r.ResponseSnippet, &r.ErrorMessage, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanDBWebhook(row pgx.Row) (domain.DBEventWebhook, error) {
	var w domain.DBEventWebhook
	err := row.Scan(
		&w.ID, &w.ProjectID, &w.Name, &w.TableName, &w.Events, &w.TargetURL,
		&w.SigningSecret, &w.Enabled, &w.LastTriggeredAt, &w.LastStatus, &w.TotalDeliveries, &w.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.DBEventWebhook{}, ErrNotFound
		}
		return domain.DBEventWebhook{}, err
	}
	if w.Events == nil {
		w.Events = []string{}
	}
	return w, nil
}

func (p *PostgresStore) ListDBEventWebhooks(ctx context.Context, projectID string) ([]domain.DBEventWebhook, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, name, table_name, events, target_url, signing_secret,
		       enabled, last_triggered_at, last_status, total_deliveries, created_at
		FROM db_event_webhooks
		WHERE project_id = $1
		ORDER BY created_at DESC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.DBEventWebhook, 0)
	for rows.Next() {
		w, err := scanDBWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (p *PostgresStore) ListMatchingDBEventWebhooks(ctx context.Context, projectID, tableName, eventType string) ([]domain.DBEventWebhook, error) {
	evUpper := strings.ToUpper(strings.TrimSpace(eventType))
	tbl := strings.TrimSpace(tableName)
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, name, table_name, events, target_url, signing_secret,
		       enabled, last_triggered_at, last_status, total_deliveries, created_at
		FROM db_event_webhooks
		WHERE project_id = $1
		  AND enabled = TRUE
		  AND (table_name = '*' OR LOWER(table_name) = LOWER($2))
		  AND $3 = ANY(events)
		ORDER BY created_at ASC
	`, projectID, tbl, evUpper)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.DBEventWebhook, 0)
	for rows.Next() {
		w, err := scanDBWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetDBEventWebhook(ctx context.Context, projectID, webhookID string) (domain.DBEventWebhook, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, name, table_name, events, target_url, signing_secret,
		       enabled, last_triggered_at, last_status, total_deliveries, created_at
		FROM db_event_webhooks
		WHERE project_id = $1 AND id = $2
	`, projectID, webhookID)
	return scanDBWebhook(row)
}

func (p *PostgresStore) CreateDBEventWebhook(ctx context.Context, wh domain.DBEventWebhook) (domain.DBEventWebhook, error) {
	if wh.ID == "" {
		wh.ID = NewID("dbwh")
	}
	if wh.CreatedAt.IsZero() {
		wh.CreatedAt = time.Now().UTC()
	}
	if wh.LastStatus == "" {
		wh.LastStatus = "idle"
	}
	if len(wh.Events) == 0 {
		wh.Events = []string{"INSERT", "UPDATE", "DELETE"}
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO db_event_webhooks
			(id, project_id, name, table_name, events, target_url, signing_secret,
			 enabled, last_triggered_at, last_status, total_deliveries, created_at)
		VALUES
			($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, wh.ID, wh.ProjectID, wh.Name, wh.TableName, wh.Events, wh.TargetURL, wh.SigningSecret,
		wh.Enabled, wh.LastTriggeredAt, wh.LastStatus, wh.TotalDeliveries, wh.CreatedAt)
	if err != nil {
		return domain.DBEventWebhook{}, err
	}
	return wh, nil
}

func (p *PostgresStore) UpdateDBEventWebhook(ctx context.Context, wh domain.DBEventWebhook) (domain.DBEventWebhook, error) {
	tag, err := p.pool.Exec(ctx, `
		UPDATE db_event_webhooks
		SET name = $3, table_name = $4, events = $5, target_url = $6, signing_secret = $7,
		    enabled = $8, last_triggered_at = $9, last_status = $10, total_deliveries = $11
		WHERE project_id = $1 AND id = $2
	`, wh.ProjectID, wh.ID, wh.Name, wh.TableName, wh.Events, wh.TargetURL, wh.SigningSecret,
		wh.Enabled, wh.LastTriggeredAt, wh.LastStatus, wh.TotalDeliveries)
	if err != nil {
		return domain.DBEventWebhook{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.DBEventWebhook{}, ErrNotFound
	}
	return wh, nil
}

func (p *PostgresStore) DeleteDBEventWebhook(ctx context.Context, projectID, webhookID string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM db_event_webhooks WHERE project_id = $1 AND id = $2`, projectID, webhookID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
