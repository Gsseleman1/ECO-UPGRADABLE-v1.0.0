package store

import (
	"context"
	"sort"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (m *MemoryStore) ListJobQueues(_ context.Context, projectID string) ([]domain.JobQueue, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.JobQueue, 0)
	for _, q := range m.jobQueues {
		if q.ProjectID == projectID {
			out = append(out, q)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].Name < out[j].Name
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (m *MemoryStore) GetJobQueue(_ context.Context, projectID, queueID string) (domain.JobQueue, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	q, ok := m.jobQueues[queueID]
	if !ok || (projectID != "" && q.ProjectID != projectID) {
		return domain.JobQueue{}, ErrNotFound
	}
	return q, nil
}

func (m *MemoryStore) GetJobQueueByName(_ context.Context, projectID, name string) (domain.JobQueue, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, q := range m.jobQueues {
		if q.ProjectID == projectID && q.Name == name {
			return q, nil
		}
	}
	return domain.JobQueue{}, ErrNotFound
}

func (m *MemoryStore) CreateJobQueue(_ context.Context, q domain.JobQueue) (domain.JobQueue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ex := range m.jobQueues {
		if ex.ProjectID == q.ProjectID && ex.Name == q.Name {
			return domain.JobQueue{}, ErrConflict
		}
	}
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
	m.jobQueues[q.ID] = q
	return q, nil
}

func (m *MemoryStore) UpdateJobQueue(_ context.Context, q domain.JobQueue) (domain.JobQueue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ex, ok := m.jobQueues[q.ID]
	if !ok || ex.ProjectID != q.ProjectID {
		return domain.JobQueue{}, ErrNotFound
	}
	q.CreatedAt = ex.CreatedAt
	q.UpdatedAt = time.Now().UTC()
	m.jobQueues[q.ID] = q
	return q, nil
}

func (m *MemoryStore) DeleteJobQueue(_ context.Context, projectID, queueID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.jobQueues[queueID]
	if !ok || q.ProjectID != projectID {
		return ErrNotFound
	}
	delete(m.jobQueues, queueID)
	for id, msg := range m.queueMessages {
		if msg.QueueID == queueID {
			delete(m.queueMessages, id)
		}
	}
	return nil
}

func (m *MemoryStore) CreateQueueMessage(_ context.Context, msg domain.QueueMessage) (domain.QueueMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	m.queueMessages[msg.ID] = msg
	return msg, nil
}

func (m *MemoryStore) GetQueueMessage(_ context.Context, projectID, queueID, messageID string) (domain.QueueMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	msg, ok := m.queueMessages[messageID]
	if !ok || (projectID != "" && msg.ProjectID != projectID) || (queueID != "" && msg.QueueID != queueID) {
		return domain.QueueMessage{}, ErrNotFound
	}
	return msg, nil
}

func (m *MemoryStore) ListQueueMessages(_ context.Context, projectID, queueID, status string, limit int) ([]domain.QueueMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.QueueMessage, 0)
	for _, msg := range m.queueMessages {
		if msg.ProjectID != projectID {
			continue
		}
		if queueID != "" && msg.QueueID != queueID {
			continue
		}
		if status != "" && string(msg.Status) != status {
			continue
		}
		out = append(out, msg)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) ListDueQueueMessages(_ context.Context, queueID string, now time.Time, limit int) ([]domain.QueueMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	out := make([]domain.QueueMessage, 0)
	for _, msg := range m.queueMessages {
		if queueID != "" && msg.QueueID != queueID {
			continue
		}
		if msg.Status != domain.QueueStatusQueued && msg.Status != domain.QueueStatusRetrying {
			continue
		}
		if msg.NextRunAt.After(now) {
			continue
		}
		q, ok := m.jobQueues[msg.QueueID]
		if !ok || q.Paused {
			continue
		}
		out = append(out, msg)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].NextRunAt.Before(out[j].NextRunAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) UpdateQueueMessage(_ context.Context, msg domain.QueueMessage) (domain.QueueMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ex, ok := m.queueMessages[msg.ID]
	if !ok || ex.ProjectID != msg.ProjectID {
		return domain.QueueMessage{}, ErrNotFound
	}
	msg.CreatedAt = ex.CreatedAt
	m.queueMessages[msg.ID] = msg
	return msg, nil
}

func (m *MemoryStore) ListEmailTemplates(_ context.Context, projectID string) ([]domain.EmailTemplate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.EmailTemplate, 0)
	for _, t := range m.emailTemplates {
		if t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].Slug < out[j].Slug
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func (m *MemoryStore) GetEmailTemplate(_ context.Context, projectID, templateID string) (domain.EmailTemplate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.emailTemplates[templateID]
	if !ok || (projectID != "" && t.ProjectID != projectID) {
		return domain.EmailTemplate{}, ErrNotFound
	}
	return t, nil
}

func (m *MemoryStore) GetEmailTemplateBySlug(_ context.Context, projectID, slug string) (domain.EmailTemplate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.emailTemplates {
		if t.ProjectID == projectID && t.Slug == slug {
			return t, nil
		}
	}
	return domain.EmailTemplate{}, ErrNotFound
}

func (m *MemoryStore) CreateEmailTemplate(_ context.Context, tpl domain.EmailTemplate) (domain.EmailTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ex := range m.emailTemplates {
		if ex.ProjectID == tpl.ProjectID && ex.Slug == tpl.Slug {
			return domain.EmailTemplate{}, ErrConflict
		}
	}
	if tpl.ID == "" {
		tpl.ID = NewID("etpl")
	}
	now := time.Now().UTC()
	if tpl.CreatedAt.IsZero() {
		tpl.CreatedAt = now
	}
	if tpl.UpdatedAt.IsZero() {
		tpl.UpdatedAt = now
	}
	m.emailTemplates[tpl.ID] = tpl
	return tpl, nil
}

func (m *MemoryStore) UpdateEmailTemplate(_ context.Context, tpl domain.EmailTemplate) (domain.EmailTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ex, ok := m.emailTemplates[tpl.ID]
	if !ok || ex.ProjectID != tpl.ProjectID {
		return domain.EmailTemplate{}, ErrNotFound
	}
	for _, other := range m.emailTemplates {
		if other.ID != tpl.ID && other.ProjectID == tpl.ProjectID && other.Slug == tpl.Slug {
			return domain.EmailTemplate{}, ErrConflict
		}
	}
	tpl.CreatedAt = ex.CreatedAt
	tpl.UpdatedAt = time.Now().UTC()
	m.emailTemplates[tpl.ID] = tpl
	return tpl, nil
}

func (m *MemoryStore) DeleteEmailTemplate(_ context.Context, projectID, templateID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.emailTemplates[templateID]
	if !ok || t.ProjectID != projectID {
		return ErrNotFound
	}
	delete(m.emailTemplates, templateID)
	return nil
}

func (m *MemoryStore) CreateEmailDelivery(_ context.Context, d domain.EmailDelivery) (domain.EmailDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d.ID == "" {
		d.ID = NewID("edlv")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	m.emailDeliveries = append(m.emailDeliveries, d)
	return d, nil
}

func (m *MemoryStore) ListEmailDeliveries(_ context.Context, projectID string, limit int) ([]domain.EmailDelivery, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.EmailDelivery, 0)
	for _, d := range m.emailDeliveries {
		if d.ProjectID == projectID {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
