package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

func scanJobQueueRow(row pgx.Row) (domain.JobQueue, error) {
	var q domain.JobQueue
	err := row.Scan(
		&q.ID, &q.ProjectID, &q.Name, &q.TargetURL, &q.SigningSecret,
		&q.MaxRetries, &q.BackoffBaseSeconds, &q.RateLimitPerMin,
		&q.ConcurrencyLimit, &q.Paused, &q.CreatedAt, &q.UpdatedAt,
	)
	return q, err
}

func scanQueueMessageRow(row pgx.Row) (domain.QueueMessage, error) {
	var msg domain.QueueMessage
	var payload []byte
	var status string
	err := row.Scan(
		&msg.ID, &msg.QueueID, &msg.ProjectID, &payload, &status,
		&msg.Attempts, &msg.MaxRetries, &msg.NextRunAt, &msg.LastHTTPStatus,
		&msg.LastError, &msg.LastDurationMs, &msg.CreatedAt, &msg.CompletedAt,
	)
	if err != nil {
		return msg, err
	}
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	msg.PayloadJSON = payload
	msg.Status = domain.QueueMessageStatus(status)
	return msg, nil
}

func (p *PostgresStore) ListJobQueues(ctx context.Context, projectID string) ([]domain.JobQueue, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, name, target_url, signing_secret, max_retries,
		       backoff_base_seconds, rate_limit_per_min, concurrency_limit, paused, created_at, updated_at
		FROM job_queues WHERE project_id = $1 ORDER BY created_at DESC, name ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.JobQueue, 0)
	for rows.Next() {
		q, err := scanJobQueueRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetJobQueue(ctx context.Context, projectID, queueID string) (domain.JobQueue, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, name, target_url, signing_secret, max_retries,
		       backoff_base_seconds, rate_limit_per_min, concurrency_limit, paused, created_at, updated_at
		FROM job_queues WHERE id = $1 AND ($2 = '' OR project_id = $2)
	`, queueID, projectID)
	q, err := scanJobQueueRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.JobQueue{}, ErrNotFound
	}
	return q, err
}

func (p *PostgresStore) GetJobQueueByName(ctx context.Context, projectID, name string) (domain.JobQueue, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, name, target_url, signing_secret, max_retries,
		       backoff_base_seconds, rate_limit_per_min, concurrency_limit, paused, created_at, updated_at
		FROM job_queues WHERE project_id = $1 AND name = $2
	`, projectID, name)
	q, err := scanJobQueueRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.JobQueue{}, ErrNotFound
	}
	return q, err
}

func (p *PostgresStore) CreateJobQueue(ctx context.Context, q domain.JobQueue) (domain.JobQueue, error) {
	if q.ID == "" {
		q.ID = NewID("q")
	}
	now := time.Now().UTC()
	if q.CreatedAt.IsZero() {
		q.CreatedAt = now
	}
	if q.UpdatedAt.IsZero() {
		q.UpdatedAt = now
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO job_queues (
			id, project_id, name, target_url, signing_secret, max_retries,
			backoff_base_seconds, rate_limit_per_min, concurrency_limit, paused, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
	`, q.ID, q.ProjectID, q.Name, q.TargetURL, q.SigningSecret, q.MaxRetries,
		q.BackoffBaseSeconds, q.RateLimitPerMin, q.ConcurrencyLimit, q.Paused, q.CreatedAt, q.UpdatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505") {
			return domain.JobQueue{}, ErrConflict
		}
		return domain.JobQueue{}, err
	}
	return q, nil
}

func (p *PostgresStore) UpdateJobQueue(ctx context.Context, q domain.JobQueue) (domain.JobQueue, error) {
	q.UpdatedAt = time.Now().UTC()
	tag, err := p.pool.Exec(ctx, `
		UPDATE job_queues
		SET target_url=$1, max_retries=$2, backoff_base_seconds=$3, rate_limit_per_min=$4,
		    concurrency_limit=$5, paused=$6, updated_at=$7
		WHERE id=$8 AND project_id=$9
	`, q.TargetURL, q.MaxRetries, q.BackoffBaseSeconds, q.RateLimitPerMin,
		q.ConcurrencyLimit, q.Paused, q.UpdatedAt, q.ID, q.ProjectID)
	if err != nil {
		return domain.JobQueue{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.JobQueue{}, ErrNotFound
	}
	return q, nil
}

func (p *PostgresStore) DeleteJobQueue(ctx context.Context, projectID, queueID string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM job_queues WHERE id=$1 AND project_id=$2`, queueID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) CreateQueueMessage(ctx context.Context, msg domain.QueueMessage) (domain.QueueMessage, error) {
	if msg.ID == "" {
		msg.ID = NewID("qmsg")
	}
	now := time.Now().UTC()
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = now
	}
	if msg.NextRunAt.IsZero() {
		msg.NextRunAt = now
	}
	if msg.Status == "" {
		msg.Status = domain.QueueStatusQueued
	}
	if len(msg.PayloadJSON) == 0 {
		msg.PayloadJSON = []byte("{}")
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO queue_messages (
			id, queue_id, project_id, payload_json, status, attempts, max_retries,
			next_run_at, last_http_status, last_error, last_duration_ms, created_at, completed_at
		) VALUES ($1,$2,$3,$4::jsonb,$5,$6,$7,$8,$9,$10,$11,$12,$13)
	`, msg.ID, msg.QueueID, msg.ProjectID, string(msg.PayloadJSON), string(msg.Status),
		msg.Attempts, msg.MaxRetries, msg.NextRunAt, msg.LastHTTPStatus,
		msg.LastError, msg.LastDurationMs, msg.CreatedAt, msg.CompletedAt)
	if err != nil {
		return domain.QueueMessage{}, err
	}
	return msg, nil
}

func (p *PostgresStore) GetQueueMessage(ctx context.Context, projectID, queueID, messageID string) (domain.QueueMessage, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, queue_id, project_id, payload_json, status, attempts, max_retries,
		       next_run_at, last_http_status, last_error, last_duration_ms, created_at, completed_at
		FROM queue_messages
		WHERE id=$1 AND ($2='' OR project_id=$2) AND ($3='' OR queue_id=$3)
	`, messageID, projectID, queueID)
	msg, err := scanQueueMessageRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.QueueMessage{}, ErrNotFound
	}
	return msg, err
}

func (p *PostgresStore) ListQueueMessages(ctx context.Context, projectID, queueID, status string, limit int) ([]domain.QueueMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, queue_id, project_id, payload_json, status, attempts, max_retries,
		       next_run_at, last_http_status, last_error, last_duration_ms, created_at, completed_at
		FROM queue_messages
		WHERE project_id=$1
		  AND ($2='' OR queue_id=$2)
		  AND ($3='' OR status=$3)
		ORDER BY created_at DESC
		LIMIT $4
	`, projectID, queueID, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.QueueMessage, 0)
	for rows.Next() {
		msg, err := scanQueueMessageRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, rows.Err()
}

func (p *PostgresStore) ListDueQueueMessages(ctx context.Context, queueID string, now time.Time, limit int) ([]domain.QueueMessage, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, m.queue_id, m.project_id, m.payload_json, m.status, m.attempts, m.max_retries,
		       m.next_run_at, m.last_http_status, m.last_error, m.last_duration_ms, m.created_at, m.completed_at
		FROM queue_messages m
		JOIN job_queues q ON q.id = m.queue_id
		WHERE q.paused = FALSE
		  AND ($1='' OR m.queue_id=$1)
		  AND m.status IN ('queued', 'retrying')
		  AND m.next_run_at <= $2
		ORDER BY m.next_run_at ASC
		LIMIT $3
	`, queueID, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.QueueMessage, 0)
	for rows.Next() {
		msg, err := scanQueueMessageRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, rows.Err()
}

func (p *PostgresStore) UpdateQueueMessage(ctx context.Context, msg domain.QueueMessage) (domain.QueueMessage, error) {
	tag, err := p.pool.Exec(ctx, `
		UPDATE queue_messages
		SET status=$1, attempts=$2, next_run_at=$3, last_http_status=$4,
		    last_error=$5, last_duration_ms=$6, completed_at=$7
		WHERE id=$8 AND project_id=$9
	`, string(msg.Status), msg.Attempts, msg.NextRunAt, msg.LastHTTPStatus,
		msg.LastError, msg.LastDurationMs, msg.CompletedAt, msg.ID, msg.ProjectID)
	if err != nil {
		return domain.QueueMessage{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.QueueMessage{}, ErrNotFound
	}
	return msg, nil
}
