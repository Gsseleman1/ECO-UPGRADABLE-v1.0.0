package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneCronJob(j domain.CronJob) domain.CronJob {
	j.Headers = cloneStringMap(j.Headers)
	if j.LastRunAt != nil {
		t := *j.LastRunAt
		j.LastRunAt = &t
	}
	if j.NextRunAt != nil {
		t := *j.NextRunAt
		j.NextRunAt = &t
	}
	return j
}

func cloneDBWebhook(w domain.DBEventWebhook) domain.DBEventWebhook {
	w.Events = append([]string(nil), w.Events...)
	if w.LastTriggeredAt != nil {
		t := *w.LastTriggeredAt
		w.LastTriggeredAt = &t
	}
	return w
}

func (m *MemoryStore) ListCronJobs(_ context.Context, projectID string) ([]domain.CronJob, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.CronJob, 0)
	for _, j := range m.cronJobs {
		if j.ProjectID == projectID {
			out = append(out, cloneCronJob(j))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *MemoryStore) ListDueCronJobs(_ context.Context, now time.Time) ([]domain.CronJob, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.CronJob, 0)
	for _, j := range m.cronJobs {
		if !j.Enabled || j.NextRunAt == nil {
			continue
		}
		if !j.NextRunAt.After(now) {
			out = append(out, cloneCronJob(j))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NextRunAt.Before(*out[j].NextRunAt) })
	return out, nil
}

func (m *MemoryStore) GetCronJob(_ context.Context, projectID, cronID string) (domain.CronJob, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	j, ok := m.cronJobs[cronID]
	if !ok || j.ProjectID != projectID {
		return domain.CronJob{}, ErrNotFound
	}
	return cloneCronJob(j), nil
}

func (m *MemoryStore) CreateCronJob(_ context.Context, job domain.CronJob) (domain.CronJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	job = cloneCronJob(job)
	m.cronJobs[job.ID] = job
	return cloneCronJob(job), nil
}

func (m *MemoryStore) UpdateCronJob(_ context.Context, job domain.CronJob) (domain.CronJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.cronJobs[job.ID]
	if !ok || existing.ProjectID != job.ProjectID {
		return domain.CronJob{}, ErrNotFound
	}
	job = cloneCronJob(job)
	m.cronJobs[job.ID] = job
	return cloneCronJob(job), nil
}

func (m *MemoryStore) DeleteCronJob(_ context.Context, projectID, cronID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.cronJobs[cronID]
	if !ok || j.ProjectID != projectID {
		return ErrNotFound
	}
	delete(m.cronJobs, cronID)
	delete(m.cronJobRuns, cronID)
	return nil
}

func (m *MemoryStore) InsertCronJobRun(_ context.Context, run domain.CronJobRun) (domain.CronJobRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run.ID == "" {
		run.ID = NewID("crun")
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	if run.TriggerSource == "" {
		run.TriggerSource = "schedule"
	}
	m.cronJobRuns[run.CronJobID] = append([]domain.CronJobRun{run}, m.cronJobRuns[run.CronJobID]...)
	if len(m.cronJobRuns[run.CronJobID]) > 200 {
		m.cronJobRuns[run.CronJobID] = m.cronJobRuns[run.CronJobID][:200]
	}
	return run, nil
}

func (m *MemoryStore) ListCronJobRuns(_ context.Context, projectID, cronID string, limit int) ([]domain.CronJobRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	runs := m.cronJobRuns[cronID]
	out := make([]domain.CronJobRun, 0, len(runs))
	for _, r := range runs {
		if r.ProjectID != projectID {
			continue
		}
		out = append(out, r)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) ListDBEventWebhooks(_ context.Context, projectID string) ([]domain.DBEventWebhook, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.DBEventWebhook, 0)
	for _, w := range m.dbEventWebhooks {
		if w.ProjectID == projectID {
			out = append(out, cloneDBWebhook(w))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *MemoryStore) ListMatchingDBEventWebhooks(_ context.Context, projectID, tableName, eventType string) ([]domain.DBEventWebhook, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	evUpper := strings.ToUpper(strings.TrimSpace(eventType))
	tbl := strings.TrimSpace(tableName)
	out := make([]domain.DBEventWebhook, 0)
	for _, w := range m.dbEventWebhooks {
		if w.ProjectID != projectID || !w.Enabled {
			continue
		}
		if w.TableName != "*" && !strings.EqualFold(w.TableName, tbl) {
			continue
		}
		matched := false
		for _, e := range w.Events {
			if strings.EqualFold(e, evUpper) {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, cloneDBWebhook(w))
		}
	}
	return out, nil
}

func (m *MemoryStore) GetDBEventWebhook(_ context.Context, projectID, webhookID string) (domain.DBEventWebhook, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	w, ok := m.dbEventWebhooks[webhookID]
	if !ok || w.ProjectID != projectID {
		return domain.DBEventWebhook{}, ErrNotFound
	}
	return cloneDBWebhook(w), nil
}

func (m *MemoryStore) CreateDBEventWebhook(_ context.Context, wh domain.DBEventWebhook) (domain.DBEventWebhook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	wh = cloneDBWebhook(wh)
	m.dbEventWebhooks[wh.ID] = wh
	return cloneDBWebhook(wh), nil
}

func (m *MemoryStore) UpdateDBEventWebhook(_ context.Context, wh domain.DBEventWebhook) (domain.DBEventWebhook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.dbEventWebhooks[wh.ID]
	if !ok || existing.ProjectID != wh.ProjectID {
		return domain.DBEventWebhook{}, ErrNotFound
	}
	wh = cloneDBWebhook(wh)
	m.dbEventWebhooks[wh.ID] = wh
	return cloneDBWebhook(wh), nil
}

func (m *MemoryStore) DeleteDBEventWebhook(_ context.Context, projectID, webhookID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.dbEventWebhooks[webhookID]
	if !ok || w.ProjectID != projectID {
		return ErrNotFound
	}
	delete(m.dbEventWebhooks, webhookID)
	return nil
}
