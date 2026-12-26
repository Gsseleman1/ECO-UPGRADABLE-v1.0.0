package store

import (
	"context"
	"slices"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// Upgrade 42: global (cross-project) lookup of R2 bucket rows by bucket name,
// used by storage bucket sync to keep Cloudflare R2 buckets tenant-scoped.

// ListBucketsByName returns every r2_buckets row whose name matches
// (case-insensitively), across all projects, oldest first.
func (s *PostgresStore) ListBucketsByName(ctx context.Context, name string) ([]domain.R2Bucket, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, project_id, name, jurisdiction, public_access, custom_domain, object_count, total_size_bytes, created_at, COALESCE(placed_region,''), COALESCE(placement_reason,'') FROM r2_buckets WHERE lower(name)=lower($1) ORDER BY created_at, project_id`, strings.TrimSpace(name))
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.R2Bucket, 0)
	for rows.Next() {
		var b domain.R2Bucket
		if err := rows.Scan(&b.ID, &b.ProjectID, &b.Name, &b.Jurisdiction, &b.PublicAccess, &b.CustomDomain, &b.ObjectCount, &b.TotalSizeBytes, &b.CreatedAt, &b.PlacedRegion, &b.PlacementReason); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ListBucketsByName returns every bucket whose name matches (case-insensitively),
// across all projects, oldest first.
func (s *MemoryStore) ListBucketsByName(_ context.Context, name string) ([]domain.R2Bucket, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	name = strings.TrimSpace(name)
	out := make([]domain.R2Bucket, 0)
	for _, b := range s.buckets {
		if strings.EqualFold(b.Name, name) {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b domain.R2Bucket) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ProjectID, b.ProjectID)
	})
	return out, nil
}
