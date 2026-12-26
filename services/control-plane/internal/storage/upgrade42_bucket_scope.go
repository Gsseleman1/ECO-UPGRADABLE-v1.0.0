package storage

import (
	"context"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// Upgrade 42: tenant isolation for Cloudflare R2 bucket sync.
//
// All PopDeploy projects share one Cloudflare account, so ListBuckets returns
// every bucket in the account. Previously syncLiveBuckets imported every account
// bucket that was missing from the *current* project, which leaked buckets owned
// by other projects (e.g. "e2e-bucket") into brand-new projects.
//
// Rules now:
//  1. A bucket name recorded for ANY other project is never imported or exposed
//     to this project (unless this project created it explicitly itself).
//  2. An unclaimed account bucket (created e.g. in the Cloudflare Dashboard) is
//     auto-imported only into an established project, i.e. one that already owns
//     at least one visible bucket, or when its name carries this project's
//     namespace prefix ("<projectID>-" / "<projectID without prj_>-").
//     A brand-new project (zero buckets) therefore starts with zero buckets.
//  3. Rows that were leaked by the old sync (placement_reason "synced from
//     Cloudflare R2") into a project while another project holds an earlier or
//     explicit claim on the same name are hidden from listings and lookups.

const syncedPlacementReason = "synced from Cloudflare R2"

// bucketOwnershipIndex is implemented by the Postgres and memory stores
// (see internal/store/upgrade42_bucket_owners.go). Stores without it fall back
// to project-local checks only.
type bucketOwnershipIndex interface {
	ListBucketsByName(ctx context.Context, name string) ([]domain.R2Bucket, error)
}

func (h *Handler) bucketClaims(ctx context.Context, name string) ([]domain.R2Bucket, bool) {
	idx, ok := h.Store.(bucketOwnershipIndex)
	if !ok {
		return nil, false
	}
	claims, err := idx.ListBucketsByName(ctx, name)
	if err != nil {
		return nil, false
	}
	return claims, true
}

func isSyncedBucket(b domain.R2Bucket) bool {
	return strings.TrimSpace(b.PlacementReason) == syncedPlacementReason
}

// bucketNamespacePrefixes returns the accepted project-scoped R2 name prefixes.
func bucketNamespacePrefixes(projectID string) []string {
	id := strings.ToLower(strings.TrimSpace(projectID))
	if id == "" {
		return nil
	}
	out := []string{id + "-"}
	if short := strings.TrimPrefix(id, "prj_"); short != id && short != "" {
		out = append(out, short+"-")
	}
	return out
}

func bucketInProjectNamespace(projectID, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, p := range bucketNamespacePrefixes(projectID) {
		if strings.HasPrefix(name, p) && len(name) > len(p) {
			return true
		}
	}
	return false
}

// canImportLiveBucket reports whether an account-level R2 bucket that is not yet
// recorded for projectID may be imported into it.
func (h *Handler) canImportLiveBucket(ctx context.Context, projectID, name string) bool {
	claims, ok := h.bucketClaims(ctx, name)
	if !ok {
		// Ownership cannot be verified globally: never auto-import.
		return false
	}
	for _, c := range claims {
		if c.ProjectID != projectID {
			return false
		}
	}
	if bucketInProjectNamespace(projectID, name) {
		return true
	}
	return h.projectHasVisibleBuckets(ctx, projectID)
}

// projectHasVisibleBuckets reports whether the project already owns at least one
// bucket that is not a leaked sync import.
func (h *Handler) projectHasVisibleBuckets(ctx context.Context, projectID string) bool {
	buckets, err := h.Store.ListBuckets(ctx, projectID)
	if err != nil {
		return false
	}
	return len(h.visibleProjectBuckets(ctx, buckets)) > 0
}

// bucketClaimHidden reports whether a stored bucket row is a leaked sync import.
func (h *Handler) bucketClaimHidden(ctx context.Context, b domain.R2Bucket) bool {
	if !isSyncedBucket(b) {
		return false
	}
	claims, ok := h.bucketClaims(ctx, b.Name)
	if !ok {
		return false
	}
	for _, c := range claims {
		if c.ProjectID == b.ProjectID || c.ID == b.ID {
			continue
		}
		if !isSyncedBucket(c) || c.CreatedAt.Before(b.CreatedAt) ||
			(c.CreatedAt.Equal(b.CreatedAt) && c.ProjectID < b.ProjectID) {
			return true
		}
	}
	return false
}

// visibleProjectBuckets drops leaked sync imports from a project's bucket list.
func (h *Handler) visibleProjectBuckets(ctx context.Context, buckets []domain.R2Bucket) []domain.R2Bucket {
	out := make([]domain.R2Bucket, 0, len(buckets))
	for _, b := range buckets {
		if h.bucketClaimHidden(ctx, b) {
			continue
		}
		out = append(out, b)
	}
	return out
}
