package storage

import (
	"context"
	"errors"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// liveMode reports whether the configured R2 client talks to real Cloudflare R2.
func (h *Handler) liveMode() bool { return h.client().Mode() == "live" }

// storeJurisdiction maps a Cloudflare jurisdiction ("default", "eu", "fedramp", ...)
// onto the values allowed by the r2_buckets.jurisdiction CHECK constraint.
func storeJurisdiction(j string) string {
	switch strings.ToLower(strings.TrimSpace(j)) {
	case "eu":
		return "eu"
	case "fedramp", "fedramp-high":
		return "fedramp"
	default:
		return "auto"
	}
}

// importLiveBucket records a bucket that exists in Cloudflare R2 but not in the
// control-plane store, so it gets a stable Postgres bucket id.
func (h *Handler) importLiveBucket(ctx context.Context, projectID string, info BucketInfo) (domain.R2Bucket, error) {
	b, err := h.Store.CreateBucket(ctx, domain.R2Bucket{
		ProjectID: projectID, Name: info.Name, Jurisdiction: storeJurisdiction(info.Jurisdiction),
		PlacementReason: "synced from Cloudflare R2",
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			// Created concurrently; find it by name.
			if existing, ok := h.findBucketByName(ctx, projectID, info.Name); ok {
				return existing, nil
			}
		}
		return domain.R2Bucket{}, err
	}
	_, _ = h.Store.UpsertR2BucketConfig(ctx, domain.R2BucketConfig{
		BucketID: b.ID, StorageClass: "Standard", Jurisdiction: b.Jurisdiction, CORSRules: []domain.R2CORSRule{},
	})
	return b, nil
}

func (h *Handler) findBucketByName(ctx context.Context, projectID, name string) (domain.R2Bucket, bool) {
	buckets, err := h.Store.ListBuckets(ctx, projectID)
	if err != nil {
		return domain.R2Bucket{}, false
	}
	for _, b := range buckets {
		if b.Name == name {
			return b, true
		}
	}
	return domain.R2Bucket{}, false
}

// syncLiveBuckets imports Cloudflare R2 buckets (e.g. created in the Cloudflare
// Dashboard) that are missing from the project's store. Failures talking to
// Cloudflare never fail the listing; the stored buckets are still returned.
func (h *Handler) syncLiveBuckets(ctx context.Context, projectID string, buckets []domain.R2Bucket) []domain.R2Bucket {
	if !h.liveMode() {
		return buckets
	}
	live, err := h.client().ListBuckets(ctx)
	if err != nil {
		return buckets
	}
	have := map[string]bool{}
	for _, b := range buckets {
		have[b.Name] = true
	}
	for _, lb := range live {
		if lb.Name == "" || have[lb.Name] {
			continue
		}
		// Upgrade 42: never import buckets claimed by another project, and only
		// auto-import unclaimed buckets inside this project's namespace.
		if !h.canImportLiveBucket(ctx, projectID, lb.Name) {
			continue
		}
		imported, err := h.importLiveBucket(ctx, projectID, lb)
		if err != nil {
			continue
		}
		buckets = append(buckets, imported)
		have[lb.Name] = true
	}
	return buckets
}

// resolveBucket finds a project bucket by its store id or, failing that, by its
// bucket name. In live mode a bucket that exists only in Cloudflare R2 is
// imported on demand.
func (h *Handler) resolveBucket(ctx context.Context, projectID, idOrName string) (domain.R2Bucket, error) {
	b, err := h.Store.GetBucket(ctx, projectID, idOrName)
	if err == nil {
		if h.bucketClaimHidden(ctx, b) {
			return domain.R2Bucket{}, store.ErrNotFound
		}
		return b, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return domain.R2Bucket{}, err
	}
	if b, ok := h.findBucketByName(ctx, projectID, idOrName); ok {
		if h.bucketClaimHidden(ctx, b) {
			return domain.R2Bucket{}, store.ErrNotFound
		}
		return b, nil
	}
	if h.liveMode() && bucketNameRe.MatchString(idOrName) {
		if info, gerr := h.client().GetBucket(ctx, idOrName); gerr == nil && info.Name != "" {
			// Upgrade 42: on-demand import obeys the same tenant-isolation rules,
			// so another project's bucket cannot be adopted by name.
			if !h.canImportLiveBucket(ctx, projectID, info.Name) {
				return domain.R2Bucket{}, store.ErrNotFound
			}
			if imported, ierr := h.importLiveBucket(ctx, projectID, info); ierr == nil {
				return imported, nil
			}
		}
	}
	return domain.R2Bucket{}, store.ErrNotFound
}

// syncLiveObjects mirrors objects that exist in Cloudflare R2 (bounded to 20
// pages of 1000) into the control-plane store so listings and usage include
// objects uploaded outside PopDeploy. Errors are ignored: the stored view is
// still served.
func (h *Handler) syncLiveObjects(ctx context.Context, bucket domain.R2Bucket) {
	if !h.liveMode() {
		return
	}
	token := ""
	for page := 0; page < 20; page++ {
		out, err := h.client().ListObjectsV2(ctx, bucket.Name, ListObjectsInput{ContinuationToken: token, MaxKeys: 1000})
		if err != nil {
			return
		}
		for _, o := range out.Contents {
			_, _ = h.Store.UpsertObject(ctx, domain.R2Object{
				BucketID: bucket.ID, ObjectKey: o.Key, ContentType: "application/octet-stream",
				SizeBytes: o.Size, ETag: o.ETag, UploadedAt: o.LastModified,
			})
		}
		if !out.IsTruncated || out.NextContinuationToken == "" {
			return
		}
		token = out.NextContinuationToken
	}
}

// remoteBucketState reports whether the bucket exists in Cloudflare R2.
// known is false when the answer cannot be determined (stub mode, credentials or network errors).
func (h *Handler) remoteBucketState(ctx context.Context, name string) (exists, known bool) {
	if !h.liveMode() {
		return false, false
	}
	_, err := h.client().GetBucket(ctx, name)
	switch {
	case err == nil:
		return true, true
	case errors.Is(err, ErrR2BucketNotFound):
		return false, true
	default:
		return false, false
	}
}
