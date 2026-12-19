package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) ListEnvVars(_ context.Context, projectID, environment string) ([]domain.EnvVar, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, ErrNotFound
	}
	out := make([]domain.EnvVar, 0)
	for _, v := range s.envVars {
		if v.ProjectID == projectID && (environment == "" || v.Environment == environment) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Environment != out[j].Environment {
			return out[i].Environment < out[j].Environment
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

func (s *MemoryStore) GetEnvVar(_ context.Context, projectID, envVarID string) (domain.EnvVar, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.envVars[envVarID]
	if !ok || v.ProjectID != projectID {
		return domain.EnvVar{}, ErrNotFound
	}
	return v, nil
}

func (s *MemoryStore) FindEnvVar(_ context.Context, projectID, environment, key string) (domain.EnvVar, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, v := range s.envVars {
		if v.ProjectID == projectID && v.Environment == environment && v.Key == key {
			return v, nil
		}
	}
	return domain.EnvVar{}, ErrNotFound
}

func (s *MemoryStore) CreateEnvVar(_ context.Context, v domain.EnvVar) (domain.EnvVar, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.envVars == nil {
		s.envVars = map[string]domain.EnvVar{}
	}
	if _, ok := s.projects[v.ProjectID]; !ok {
		return v, ErrNotFound
	}
	for _, e := range s.envVars {
		if e.ProjectID == v.ProjectID && e.Environment == v.Environment && e.Key == v.Key {
			return v, ErrConflict
		}
	}
	if v.ID == "" {
		v.ID = NewID("env")
	}
	now := time.Now().UTC()
	v.CreatedAt, v.UpdatedAt = now, now
	s.envVars[v.ID] = v
	return v, nil
}

func (s *MemoryStore) UpdateEnvVar(_ context.Context, v domain.EnvVar) (domain.EnvVar, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.envVars[v.ID]
	if !ok || cur.ProjectID != v.ProjectID {
		return v, ErrNotFound
	}
	v.CreatedAt, v.CreatedBy, v.Key, v.Environment = cur.CreatedAt, cur.CreatedBy, cur.Key, cur.Environment
	v.UpdatedAt = time.Now().UTC()
	s.envVars[v.ID] = v
	return v, nil
}

func (s *MemoryStore) DeleteEnvVar(_ context.Context, projectID, envVarID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.envVars[envVarID]
	if !ok || v.ProjectID != projectID {
		return ErrNotFound
	}
	delete(s.envVars, envVarID)
	return nil
}

// enrichAuditLocked fills derived audit fields. Caller holds s.mu.
func (s *MemoryStore) enrichAuditLocked(log *domain.AuditLog) {
	if log.ActorUserID == "" {
		log.ActorUserID = log.ActorID
	}
	if log.ActorID == "" {
		log.ActorID = log.ActorUserID
	}
	if log.ActorEmail == "" {
		if u, ok := s.users[log.ActorUserID]; ok {
			log.ActorEmail = u.Email
		}
	}
	if log.ProjectID == "" {
		log.ProjectID = s.inferProjectLocked(log.ResourceType, log.ResourceID, log.Metadata)
	}
	if log.OrgID == "" && log.ProjectID != "" {
		log.OrgID = s.projects[log.ProjectID].OrgID
	}
	if log.Summary == "" {
		log.Summary = defaultAuditSummary(*log)
	}
}

func (s *MemoryStore) inferProjectLocked(resourceType, resourceID string, meta map[string]any) string {
	switch resourceType {
	case "project":
		if _, ok := s.projects[resourceID]; ok {
			return resourceID
		}
	case "deployment":
		return s.deployments[resourceID].ProjectID
	case "r2_bucket":
		return s.buckets[resourceID].ProjectID
	case "database":
		return s.databases[resourceID].ProjectID
	case "webhook":
		return s.webhooks[resourceID].ProjectID
	case "upgrade_run":
		return s.upgradeRuns[resourceID].ProjectID
	case "env_var":
		return s.envVars[resourceID].ProjectID
	}
	if meta != nil {
		if pid, ok := meta["project_id"].(string); ok {
			return pid
		}
	}
	return ""
}

func defaultAuditSummary(l domain.AuditLog) string {
	return l.Action + " on " + l.ResourceType + " " + l.ResourceID
}

func auditMatches(l domain.AuditLog, f domain.AuditFilter) bool {
	if f.Action != "" {
		if strings.HasSuffix(f.Action, "*") {
			if !strings.HasPrefix(l.Action, strings.TrimSuffix(f.Action, "*")) {
				return false
			}
		} else if l.Action != f.Action {
			return false
		}
	}
	if f.ResourceType != "" && l.ResourceType != f.ResourceType {
		return false
	}
	if f.Actor != "" {
		a := strings.ToLower(f.Actor)
		if !strings.Contains(strings.ToLower(l.ActorEmail), a) && !strings.Contains(strings.ToLower(l.ActorUserID), a) {
			return false
		}
	}
	return true
}

func normalizeAuditLimit(n int) int {
	if n <= 0 {
		return 100
	}
	if n > 500 {
		return 500
	}
	return n
}

func (s *MemoryStore) listAudit(match func(domain.AuditLog) bool, f domain.AuditFilter) []domain.AuditLog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.AuditLog, 0)
	for i := len(s.auditLogs) - 1; i >= 0; i-- {
		l := s.auditLogs[i]
		cp := l
		s.enrichAuditLocked(&cp)
		if match(cp) && auditMatches(cp, f) {
			out = append(out, cp)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if lim := normalizeAuditLimit(f.Limit); len(out) > lim {
		out = out[:lim]
	}
	return out
}

func (s *MemoryStore) ListAuditLogsByOrg(_ context.Context, orgID string, f domain.AuditFilter) ([]domain.AuditLog, error) {
	return s.listAudit(func(l domain.AuditLog) bool { return l.OrgID == orgID }, f), nil
}

func (s *MemoryStore) ListAuditLogsByProject(_ context.Context, projectID string, f domain.AuditFilter) ([]domain.AuditLog, error) {
	return s.listAudit(func(l domain.AuditLog) bool { return l.ProjectID == projectID }, f), nil
}
