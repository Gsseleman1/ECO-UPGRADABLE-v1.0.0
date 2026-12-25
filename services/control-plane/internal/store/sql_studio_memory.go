package store

import (
	"context"
	"slices"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *MemoryStore) ListSQLSavedQueries(_ context.Context, projectID, databaseID string) ([]domain.SQLSavedQuery, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if db, ok := s.databases[databaseID]; !ok || db.ProjectID != projectID {
		return nil, ErrNotFound
	}
	out := make([]domain.SQLSavedQuery, 0)
	for _, q := range s.sqlSavedQueries {
		if q.ProjectID == projectID && q.DatabaseID == databaseID {
			out = append(out, q)
		}
	}
	slices.SortFunc(out, func(a, b domain.SQLSavedQuery) int {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return out, nil
}

func (s *MemoryStore) UpsertSQLSavedQuery(_ context.Context, q domain.SQLSavedQuery) (domain.SQLSavedQuery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if db, ok := s.databases[q.DatabaseID]; !ok || db.ProjectID != q.ProjectID {
		return domain.SQLSavedQuery{}, ErrNotFound
	}
	now := time.Now().UTC()
	if q.ID == "" {
		q.ID = NewID("sqlq")
	}
	if existing, ok := s.sqlSavedQueries[q.ID]; ok {
		if existing.ProjectID != q.ProjectID || existing.DatabaseID != q.DatabaseID {
			return domain.SQLSavedQuery{}, ErrNotFound
		}
		q.CreatedAt = existing.CreatedAt
		if q.CreatedBy == "" {
			q.CreatedBy = existing.CreatedBy
		}
	} else if q.CreatedAt.IsZero() {
		q.CreatedAt = now
	}
	q.UpdatedAt = now
	if s.sqlSavedQueries == nil {
		s.sqlSavedQueries = make(map[string]domain.SQLSavedQuery)
	}
	s.sqlSavedQueries[q.ID] = q
	return q, nil
}

func (s *MemoryStore) DeleteSQLSavedQuery(_ context.Context, projectID, databaseID, queryID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	q, ok := s.sqlSavedQueries[queryID]
	if !ok || q.ProjectID != projectID || q.DatabaseID != databaseID {
		return ErrNotFound
	}
	delete(s.sqlSavedQueries, queryID)
	return nil
}

func (s *MemoryStore) InsertSQLQueryHistory(_ context.Context, entry domain.SQLQueryHistoryEntry) (domain.SQLQueryHistoryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if db, ok := s.databases[entry.DatabaseID]; !ok || db.ProjectID != entry.ProjectID {
		return domain.SQLQueryHistoryEntry{}, ErrNotFound
	}
	if entry.ID == "" {
		entry.ID = NewID("sqlh")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if entry.Status == "" {
		entry.Status = "ok"
	}
	s.sqlQueryHistory = append(s.sqlQueryHistory, entry)
	// Keep memory bounded per process
	if len(s.sqlQueryHistory) > 2000 {
		s.sqlQueryHistory = s.sqlQueryHistory[len(s.sqlQueryHistory)-2000:]
	}
	return entry, nil
}

func (s *MemoryStore) ListSQLQueryHistory(_ context.Context, projectID, databaseID string, limit int) ([]domain.SQLQueryHistoryEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if db, ok := s.databases[databaseID]; !ok || db.ProjectID != projectID {
		return nil, ErrNotFound
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]domain.SQLQueryHistoryEntry, 0)
	for i := len(s.sqlQueryHistory) - 1; i >= 0; i-- {
		e := s.sqlQueryHistory[i]
		if e.ProjectID == projectID && e.DatabaseID == databaseID {
			out = append(out, e)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
