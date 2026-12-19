package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const jobCols = "id, project_id, subject, type, resource_id, status, attempts, max_attempts, payload, logs, last_error, created_at, started_at, finished_at, next_retry_at, dead_lettered_at, dlq_reason"

func scanJob(row pgx.Row) (domain.Job, error) {
	var j domain.Job
	var payload, logs []byte
	err := row.Scan(&j.ID, &j.ProjectID, &j.Subject, &j.Type, &j.ResourceID, &j.Status, &j.Attempts, &j.MaxAttempts, &payload, &logs, &j.LastError, &j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.NextRetryAt, &j.DeadLetteredAt, &j.DLQReason)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return j, ErrNotFound
		}
		return j, err
	}
	j.Logs = []domain.JobLogEntry{}
	_ = json.Unmarshal(payload, &j.Payload)
	_ = json.Unmarshal(logs, &j.Logs)
	if j.Logs == nil {
		j.Logs = []domain.JobLogEntry{}
	}
	return j, nil
}

func jobJSON(j domain.Job) (payload, logs []byte) {
	if j.Payload == nil {
		payload = []byte("{}")
	} else {
		payload, _ = json.Marshal(j.Payload)
	}
	if j.Logs == nil {
		logs = []byte("[]")
	} else {
		logs, _ = json.Marshal(j.Logs)
	}
	return payload, logs
}

func (s *PostgresStore) CreateJob(ctx context.Context, job domain.Job) (domain.Job, error) {
	if job.ID == "" {
		job.ID = NewID("job")
	}
	if job.Status == "" {
		job.Status = "queued"
	}
	if job.MaxAttempts == 0 {
		job.MaxAttempts = 3
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = time.Now().UTC()
	}
	payload, logs := jobJSON(job)
	_, err := s.pool.Exec(ctx, "INSERT INTO jobs ("+jobCols+") VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)",
		job.ID, job.ProjectID, job.Subject, job.Type, job.ResourceID, job.Status, job.Attempts, job.MaxAttempts, payload, logs, job.LastError, job.CreatedAt, job.StartedAt, job.FinishedAt, job.NextRetryAt, job.DeadLetteredAt, job.DLQReason)
	if err != nil {
		return domain.Job{}, mapPGError(err)
	}
	return s.GetJob(ctx, job.ID)
}

func (s *PostgresStore) GetJob(ctx context.Context, jobID string) (domain.Job, error) {
	return scanJob(s.pool.QueryRow(ctx, "SELECT "+jobCols+" FROM jobs WHERE id=$1", jobID))
}

func (s *PostgresStore) ListJobsByProject(ctx context.Context, projectID string) ([]domain.Job, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+jobCols+" FROM jobs WHERE project_id=$1 ORDER BY created_at DESC, id DESC", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Job, 0)
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *PostgresStore) UpdateJob(ctx context.Context, job domain.Job) (domain.Job, error) {
	payload, logs := jobJSON(job)
	tag, err := s.pool.Exec(ctx, "UPDATE jobs SET status=$2, attempts=$3, max_attempts=$4, payload=$5, logs=$6, last_error=$7, started_at=$8, finished_at=$9, next_retry_at=$10, dead_lettered_at=$11, dlq_reason=$12 WHERE id=$1",
		job.ID, job.Status, job.Attempts, job.MaxAttempts, payload, logs, job.LastError, job.StartedAt, job.FinishedAt, job.NextRetryAt, job.DeadLetteredAt, job.DLQReason)
	if err != nil {
		return domain.Job{}, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.Job{}, ErrNotFound
	}
	return s.GetJob(ctx, job.ID)
}

// ---------- R2 bucket configs ----------

const r2CfgCols = "bucket_id, location_hint, storage_class, jurisdiction, cors_rules, public_access, r2_dev_enabled, custom_domain, updated_at"

func scanR2Config(row pgx.Row) (domain.R2BucketConfig, error) {
	var c domain.R2BucketConfig
	var rules []byte
	err := row.Scan(&c.BucketID, &c.LocationHint, &c.StorageClass, &c.Jurisdiction, &rules, &c.PublicAccess, &c.R2DevEnabled, &c.CustomDomain, &c.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return c, ErrNotFound
		}
		return c, err
	}
	c.CORSRules = []domain.R2CORSRule{}
	_ = json.Unmarshal(rules, &c.CORSRules)
	if c.CORSRules == nil {
		c.CORSRules = []domain.R2CORSRule{}
	}
	return c, nil
}

func (s *PostgresStore) GetR2BucketConfig(ctx context.Context, bucketID string) (domain.R2BucketConfig, error) {
	return scanR2Config(s.pool.QueryRow(ctx, "SELECT "+r2CfgCols+" FROM r2_bucket_configs WHERE bucket_id=$1", bucketID))
}

func (s *PostgresStore) UpsertR2BucketConfig(ctx context.Context, cfg domain.R2BucketConfig) (domain.R2BucketConfig, error) {
	if cfg.StorageClass == "" {
		cfg.StorageClass = "Standard"
	}
	if cfg.CORSRules == nil {
		cfg.CORSRules = []domain.R2CORSRule{}
	}
	rules, _ := json.Marshal(cfg.CORSRules)
	_, err := s.pool.Exec(ctx, "INSERT INTO r2_bucket_configs (bucket_id, location_hint, storage_class, jurisdiction, cors_rules, public_access, r2_dev_enabled, custom_domain, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW()) "+
		"ON CONFLICT (bucket_id) DO UPDATE SET location_hint=EXCLUDED.location_hint, storage_class=EXCLUDED.storage_class, jurisdiction=EXCLUDED.jurisdiction, cors_rules=EXCLUDED.cors_rules, public_access=EXCLUDED.public_access, r2_dev_enabled=EXCLUDED.r2_dev_enabled, custom_domain=EXCLUDED.custom_domain, updated_at=NOW()",
		cfg.BucketID, cfg.LocationHint, cfg.StorageClass, cfg.Jurisdiction, rules, cfg.PublicAccess, cfg.R2DevEnabled, cfg.CustomDomain)
	if err != nil {
		return domain.R2BucketConfig{}, mapPGError(err)
	}
	if _, err := s.pool.Exec(ctx, "UPDATE r2_buckets SET public_access=$2, custom_domain=$3 WHERE id=$1", cfg.BucketID, cfg.PublicAccess, cfg.CustomDomain); err != nil {
		return domain.R2BucketConfig{}, mapPGError(err)
	}
	return s.GetR2BucketConfig(ctx, cfg.BucketID)
}

func (s *PostgresStore) DeleteR2BucketConfig(ctx context.Context, bucketID string) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM r2_bucket_configs WHERE bucket_id=$1", bucketID)
	return err
}

// ---------- usage metering ----------

func (s *PostgresStore) RecordUsageEvent(ctx context.Context, ev domain.UsageEvent) (domain.UsageEvent, error) {
	ev = normalizeUsage(ev)
	if ev.OrgID == "" {
		_ = s.pool.QueryRow(ctx, "SELECT org_id FROM projects WHERE id=$1", ev.ProjectID).Scan(&ev.OrgID)
	}
	meta, _ := json.Marshal(ev.Metadata)
	_, err := s.pool.Exec(ctx, "INSERT INTO usage_events (id, org_id, project_id, meter, quantity, unit, metadata, recorded_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
		ev.ID, ev.OrgID, ev.ProjectID, ev.Meter, ev.Quantity, ev.Unit, meta, ev.RecordedAt)
	if err != nil {
		return domain.UsageEvent{}, mapPGError(err)
	}
	return ev, nil
}

func (s *PostgresStore) ListUsageEventsByProject(ctx context.Context, projectID string, limit int) ([]domain.UsageEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, "SELECT id, org_id, project_id, meter, quantity, unit, metadata, recorded_at FROM usage_events WHERE project_id=$1 ORDER BY recorded_at DESC, id DESC LIMIT $2", projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.UsageEvent, 0)
	for rows.Next() {
		var e domain.UsageEvent
		var meta []byte
		if err := rows.Scan(&e.ID, &e.OrgID, &e.ProjectID, &e.Meter, &e.Quantity, &e.Unit, &meta, &e.RecordedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(meta, &e.Metadata)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetUsageSummary(ctx context.Context, scope, scopeID string) (domain.UsageSummary, error) {
	col := "project_id"
	if scope == "org" {
		col = "org_id"
	}
	rows, err := s.pool.Query(ctx, "SELECT meter, COUNT(*), COALESCE(SUM(quantity),0), MIN(unit) FROM usage_events WHERE "+col+"=$1 GROUP BY meter ORDER BY meter", scopeID)
	if err != nil {
		return domain.UsageSummary{}, err
	}
	defer rows.Close()
	out := []MeterRow{}
	for rows.Next() {
		var r MeterRow
		if err := rows.Scan(&r.Meter, &r.Events, &r.Quantity, &r.Unit); err != nil {
			return domain.UsageSummary{}, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return domain.UsageSummary{}, err
	}
	return BuildUsageSummary(scope, scopeID, out), nil
}
