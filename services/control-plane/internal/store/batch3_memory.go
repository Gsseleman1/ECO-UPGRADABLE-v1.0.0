package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func cloneJob(j domain.Job) domain.Job {
	c := j
	c.Logs = append([]domain.JobLogEntry{}, j.Logs...)
	if j.Payload != nil {
		c.Payload = make(map[string]any, len(j.Payload))
		for k, v := range j.Payload {
			c.Payload[k] = v
		}
	}
	if j.StartedAt != nil {
		t := *j.StartedAt
		c.StartedAt = &t
	}
	if j.FinishedAt != nil {
		t := *j.FinishedAt
		c.FinishedAt = &t
	}
	if j.NextRetryAt != nil {
		t := *j.NextRetryAt
		c.NextRetryAt = &t
	}
	if j.DeadLetteredAt != nil {
		t := *j.DeadLetteredAt
		c.DeadLetteredAt = &t
	}
	return c
}

func cloneR2Config(c domain.R2BucketConfig) domain.R2BucketConfig {
	out := c
	out.CORSRules = make([]domain.R2CORSRule, 0, len(c.CORSRules))
	for _, r := range c.CORSRules {
		rc := r
		rc.AllowedOrigins = append([]string{}, r.AllowedOrigins...)
		rc.AllowedMethods = append([]string{}, r.AllowedMethods...)
		rc.AllowedHeaders = append([]string{}, r.AllowedHeaders...)
		rc.ExposeHeaders = append([]string{}, r.ExposeHeaders...)
		out.CORSRules = append(out.CORSRules, rc)
	}
	return out
}

func cloneUsage(e domain.UsageEvent) domain.UsageEvent {
	c := e
	if e.Metadata != nil {
		c.Metadata = make(map[string]any, len(e.Metadata))
		for k, v := range e.Metadata {
			c.Metadata[k] = v
		}
	}
	return c
}

// ---------- jobs ----------

func (s *MemoryStore) CreateJob(_ context.Context, job domain.Job) (domain.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if job.ID == "" {
		job.ID = NewID("job")
	}
	if _, exists := s.jobs[job.ID]; exists {
		return domain.Job{}, ErrConflict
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
	if job.Logs == nil {
		job.Logs = []domain.JobLogEntry{}
	}
	s.jobs[job.ID] = cloneJob(job)
	return cloneJob(job), nil
}

func (s *MemoryStore) GetJob(_ context.Context, jobID string) (domain.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.jobs[jobID]
	if !ok {
		return domain.Job{}, ErrNotFound
	}
	return cloneJob(j), nil
}

func (s *MemoryStore) ListJobsByProject(_ context.Context, projectID string) ([]domain.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Job, 0)
	for _, j := range s.jobs {
		if j.ProjectID == projectID {
			out = append(out, cloneJob(j))
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].CreatedAt.Equal(out[b].CreatedAt) {
			return out[a].ID > out[b].ID
		}
		return out[a].CreatedAt.After(out[b].CreatedAt)
	})
	return out, nil
}

func (s *MemoryStore) UpdateJob(_ context.Context, job domain.Job) (domain.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.jobs[job.ID]; !ok {
		return domain.Job{}, ErrNotFound
	}
	if job.Logs == nil {
		job.Logs = []domain.JobLogEntry{}
	}
	s.jobs[job.ID] = cloneJob(job)
	return cloneJob(job), nil
}

// ---------- R2 bucket configs ----------

func (s *MemoryStore) GetR2BucketConfig(_ context.Context, bucketID string) (domain.R2BucketConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.r2Configs[bucketID]
	if !ok {
		return domain.R2BucketConfig{}, ErrNotFound
	}
	return cloneR2Config(c), nil
}

func (s *MemoryStore) UpsertR2BucketConfig(_ context.Context, cfg domain.R2BucketConfig) (domain.R2BucketConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.buckets[cfg.BucketID]; !ok {
		return domain.R2BucketConfig{}, ErrNotFound
	}
	if cfg.StorageClass == "" {
		cfg.StorageClass = "Standard"
	}
	if cfg.CORSRules == nil {
		cfg.CORSRules = []domain.R2CORSRule{}
	}
	cfg.UpdatedAt = time.Now().UTC()
	s.r2Configs[cfg.BucketID] = cloneR2Config(cfg)
	b := s.buckets[cfg.BucketID]
	b.PublicAccess = cfg.PublicAccess
	b.CustomDomain = cfg.CustomDomain
	s.buckets[cfg.BucketID] = b
	return cloneR2Config(cfg), nil
}

func (s *MemoryStore) DeleteR2BucketConfig(_ context.Context, bucketID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.r2Configs, bucketID)
	return nil
}

// ---------- usage metering ----------

func (s *MemoryStore) RecordUsageEvent(_ context.Context, ev domain.UsageEvent) (domain.UsageEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev = normalizeUsage(ev)
	if ev.OrgID == "" {
		if p, ok := s.projects[ev.ProjectID]; ok {
			ev.OrgID = p.OrgID
		}
	}
	s.usageEvents = append(s.usageEvents, cloneUsage(ev))
	return cloneUsage(ev), nil
}

func (s *MemoryStore) ListUsageEventsByProject(_ context.Context, projectID string, limit int) ([]domain.UsageEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.UsageEvent, 0)
	for i := len(s.usageEvents) - 1; i >= 0 && len(out) < limit; i-- {
		if s.usageEvents[i].ProjectID == projectID {
			out = append(out, cloneUsage(s.usageEvents[i]))
		}
	}
	return out, nil
}

func (s *MemoryStore) GetUsageSummary(_ context.Context, scope, scopeID string) (domain.UsageSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	type agg struct {
		events int64
		qty    float64
		unit   string
	}
	totals := map[string]*agg{}
	for _, e := range s.usageEvents {
		if (scope == "org" && e.OrgID != scopeID) || (scope != "org" && e.ProjectID != scopeID) {
			continue
		}
		a, ok := totals[e.Meter]
		if !ok {
			a = &agg{unit: e.Unit}
			totals[e.Meter] = a
		}
		a.events++
		a.qty += e.Quantity
	}
	rows := make([]MeterRow, 0, len(totals))
	for m, a := range totals {
		rows = append(rows, MeterRow{Meter: m, Events: a.events, Quantity: a.qty, Unit: a.unit})
	}
	return BuildUsageSummary(scope, scopeID, rows), nil
}
