package storage

import (
	"context"
	"errors"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/regions"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// BucketProvisionError carries a status + code so callers (e.g. starter templates) can surface
// the same failures as POST /storage/buckets.
type BucketProvisionError struct {
	Status  int
	Code    string
	Message string
}

func (e *BucketProvisionError) Error() string { return e.Message }

// ProvisionBucketForTemplate creates a real R2 bucket for a project through the same path as
// POST /api/v1/projects/{projectId}/storage/buckets (store record + bucket config + the configured
// R2 client, live Cloudflare R2 when R2 mode is live). When public is true the managed r2.dev
// public access is enabled as well. Quota checks are the caller's responsibility.
func (h *Handler) ProvisionBucketForTemplate(ctx context.Context, project domain.Project, actorID, name string, public bool) (domain.R2Bucket, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !bucketNameRe.MatchString(name) {
		return domain.R2Bucket{}, &BucketProvisionError{400, "invalid_bucket_name", "bucket name must be 3-63 lowercase alphanumeric characters or hyphens"}
	}
	jurisdiction, rerr := regions.ValidateBucketJurisdiction(project.DataResidency, "", "")
	if rerr != nil {
		return domain.R2Bucket{}, &BucketProvisionError{400, "residency_violation", rerr.Error()}
	}
	decision, _ := regions.RecommendPlacement(ctx, h.Store, project, "r2", "")
	bucket, err := h.Store.CreateBucket(ctx, domain.R2Bucket{
		ProjectID: project.ID, Name: name, Jurisdiction: jurisdiction,
		PublicAccess: public, PlacedRegion: decision.SelectedRegion, PlacementReason: decision.Reason,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return domain.R2Bucket{}, &BucketProvisionError{409, "bucket_exists", "an R2 bucket with that name already exists in this project"}
		}
		return domain.R2Bucket{}, &BucketProvisionError{500, "store_error", "failed to create R2 bucket"}
	}
	_, _ = h.Store.UpsertR2BucketConfig(ctx, domain.R2BucketConfig{
		BucketID: bucket.ID, StorageClass: "Standard", Jurisdiction: bucket.Jurisdiction, CORSRules: []domain.R2CORSRule{},
		PublicAccess: bucket.PublicAccess, R2DevEnabled: bucket.PublicAccess, CustomDomain: bucket.CustomDomain,
	})
	if _, err := h.client().CreateBucket(ctx, BucketSpec{Name: bucket.Name, Jurisdiction: bucket.Jurisdiction, StorageClass: "Standard"}); err != nil && !errors.Is(err, ErrR2CredentialsMissing) {
		if _, gerr := h.client().GetBucket(ctx, bucket.Name); h.liveMode() && gerr != nil && !errors.Is(gerr, ErrR2CredentialsMissing) {
			_ = h.Store.DeleteBucket(ctx, project.ID, bucket.ID)
			return domain.R2Bucket{}, &BucketProvisionError{502, "r2_create_failed", "failed to create Cloudflare R2 bucket: " + err.Error()}
		}
	}
	if public {
		// Best effort: enabling the managed r2.dev domain should not fail the whole launch.
		_, _ = h.client().UpdateBucketPublicAccess(ctx, bucket.Name, PublicAccessConfig{R2DevEnabled: true, CustomDomains: []string{}})
	}
	bucket = h.hydrateBucket(ctx, bucket)
	_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actorID, Action: "r2.bucket_created", ResourceType: "r2_bucket", ResourceID: bucket.ID,
		Metadata: map[string]any{"name": bucket.Name, "jurisdiction": bucket.Jurisdiction, "public_access": public, "source": "starter_template"},
	})
	return bucket, nil
}

// DeprovisionBucketForTemplate removes a template-provisioned bucket during rollback.
func (h *Handler) DeprovisionBucketForTemplate(ctx context.Context, projectID string, bucket domain.R2Bucket) {
	if derr := h.client().DeleteBucket(ctx, bucket.Name); derr != nil && !errors.Is(derr, ErrR2BucketNotFound) && !errors.Is(derr, ErrR2CredentialsMissing) {
		return
	}
	_ = h.Store.DeleteBucket(ctx, projectID, bucket.ID)
}
