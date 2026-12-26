package storage

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/regions"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var bucketNameRe = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$")

type Handler struct {
	Store     store.Store
	R2        R2Adapter
	Client    R2Client
	pendingMu sync.Mutex
	pending   map[string]pendingUpload
	// Upgrade 43: objects whose R2 HeadObject confirmed generic binary content.
	genericTypes     sync.Map
	genericTypeCount atomic.Int64
	// Upgrade 1: optional per-plan quota guardrails (nil = disabled)
	Quotas *billing.QuotaGuard
}

func (h *Handler) ListBuckets(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	buckets, err := h.Store.ListBuckets(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list R2 buckets", nil)
		return
	}
	// Upgrade 42: hide bucket rows leaked into this project by the pre-Upgrade 42 sync.
	buckets = h.visibleProjectBuckets(r.Context(), buckets)
	buckets = h.syncLiveBuckets(r.Context(), project.ID, buckets)
	for i := range buckets {
		buckets[i] = h.hydrateBucket(r.Context(), buckets[i])
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"buckets": buckets})
}

type createBucketRequest struct {
	Name         string `json:"name"`
	Jurisdiction string `json:"jurisdiction"`
	LocationHint string `json:"location_hint"`
	Region       string `json:"region"`
	PublicAccess bool   `json:"public_access"`
	CustomDomain string `json:"custom_domain"`
}

func (h *Handler) CreateBucket(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())

	var req createBucketRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	name := strings.ToLower(strings.TrimSpace(req.Name))
	if !bucketNameRe.MatchString(name) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_bucket_name", "bucket name must be 3-63 lowercase alphanumeric characters or hyphens", nil)
		return
	}
	locHint := strings.TrimSpace(req.LocationHint)
	if locHint == "" {
		locHint = strings.TrimSpace(req.Region)
	}
	jurisdiction, rerr := regions.ValidateBucketJurisdiction(project.DataResidency, req.Jurisdiction, locHint)
	if rerr != nil {
		var resErr *regions.ResidencyError
		if errors.As(rerr, &resErr) {
			httputil.WriteError(w, r, http.StatusBadRequest, "residency_violation", resErr.Error(), map[string]any{
				"data_residency": project.DataResidency,
				"location":       resErr.Location,
			})
			return
		}
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_jurisdiction", "jurisdiction must be auto, eu, or fedramp", nil)
		return
	}
	decision, _ := regions.RecommendPlacement(r.Context(), h.Store, project, "r2", "")
	if !h.Quotas.CheckProject(w, r, project, billing.ResourceBuckets) {
		return
	}
	bucket, err := h.Store.CreateBucket(r.Context(), domain.R2Bucket{
		ProjectID: project.ID, Name: name, Jurisdiction: jurisdiction,
		PublicAccess: req.PublicAccess, CustomDomain: strings.TrimSpace(req.CustomDomain),
		PlacedRegion: decision.SelectedRegion, PlacementReason: decision.Reason,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "bucket_exists", "an R2 bucket with that name already exists in this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create R2 bucket", nil)
		return
	}
	_, _ = h.Store.UpsertR2BucketConfig(r.Context(), domain.R2BucketConfig{
		BucketID: bucket.ID, StorageClass: "Standard", Jurisdiction: bucket.Jurisdiction, CORSRules: []domain.R2CORSRule{},
		PublicAccess: bucket.PublicAccess, R2DevEnabled: bucket.PublicAccess, CustomDomain: bucket.CustomDomain,
	})
	if _, err := h.client().CreateBucket(r.Context(), BucketSpec{Name: bucket.Name, Jurisdiction: bucket.Jurisdiction, StorageClass: "Standard"}); err != nil && !errors.Is(err, ErrR2CredentialsMissing) {
		// A bucket that already exists in Cloudflare (e.g. created in the dashboard) is fine to adopt.
		if _, gerr := h.client().GetBucket(r.Context(), bucket.Name); h.liveMode() && gerr != nil && !errors.Is(gerr, ErrR2CredentialsMissing) {
			_ = h.Store.DeleteBucket(r.Context(), project.ID, bucket.ID)
			writeR2Err(w, r, err)
			return
		}
	}
	bucket = h.hydrateBucket(r.Context(), bucket)
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "r2.bucket_created", ResourceType: "r2_bucket", ResourceID: bucket.ID,
		Metadata: map[string]any{"name": bucket.Name, "jurisdiction": bucket.Jurisdiction},
	})
	httputil.WriteJSON(w, http.StatusCreated, bucket)
}

func (h *Handler) DeleteBucket(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	found, err := h.resolveBucket(r.Context(), project.ID, r.PathValue("bucketId"))
	bucketID := found.ID
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bucket_not_found", "R2 bucket not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load R2 bucket", nil)
		return
	}
	if h.liveMode() {
		// Remove from Cloudflare too so live bucket sync does not re-import it.
		if derr := h.client().DeleteBucket(r.Context(), found.Name); derr != nil && !errors.Is(derr, ErrR2BucketNotFound) && !errors.Is(derr, ErrR2CredentialsMissing) {
			writeR2Err(w, r, derr)
			return
		}
	}

	_ = h.Store.DeleteR2BucketConfig(r.Context(), bucketID) // Postgres also cascades via FK
	if err := h.Store.DeleteBucket(r.Context(), project.ID, bucketID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bucket_not_found", "R2 bucket not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete R2 bucket", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "r2.bucket_deleted", ResourceType: "r2_bucket", ResourceID: bucketID,
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "bucket_id": bucketID})
}

func (h *Handler) ListObjects(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	bucket, err := h.resolveBucket(r.Context(), project.ID, r.PathValue("bucketId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bucket_not_found", "R2 bucket not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load R2 bucket", nil)
		return
	}
	h.syncLiveObjects(r.Context(), bucket)
	objects, err := h.Store.ListObjects(r.Context(), bucket.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list objects", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"bucket": h.hydrateBucket(r.Context(), bucket), "objects": objects})
}

type presignRequest struct {
	ObjectKey   string `json:"object_key"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

func (h *Handler) PresignObject(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	bucket, err := h.resolveBucket(r.Context(), project.ID, r.PathValue("bucketId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bucket_not_found", "R2 bucket not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load R2 bucket", nil)
		return
	}
	var req presignRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	key := strings.TrimLeft(strings.TrimSpace(req.ObjectKey), "/")
	if key == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_object_key", "object_key is required", nil)
		return
	}
	ct := strings.TrimSpace(req.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	size := req.SizeBytes
	if size <= 0 {
		size = 4096
	}
	signed, perr := h.client().PresignPutObject(r.Context(), bucket.Name, key, ct, 15*time.Minute)
	if perr != nil {
		writeR2Err(w, r, perr)
		return
	}
	uploadURL, expiresAt, etag := signed.URL, signed.ExpiresAt, etagFor(bucket.Name, key, ct)
	// Upgrade 40: issuing a presigned PUT must not create a phantom object row.
	// The row is recorded only after the upload is confirmed (POST .../objects/confirm)
	// or, in live mode, when ListObjects syncs bytes that actually landed in R2.
	h.rememberPendingUpload(bucket.ID, key, pendingUpload{ContentType: ct, SizeBytes: size, UploadedBy: actor.ID})
	pending := domain.R2Object{
		BucketID: bucket.ID, ObjectKey: key, ContentType: ct, SizeBytes: size, ETag: etag, UploadedBy: actor.ID,
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"upload_url": uploadURL, "method": "PUT", "expires_at": expiresAt, "object": pending,
		"recorded": false, "confirm_required": true,
	})
}

func (h *Handler) DeleteObject(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	bucket, err := h.resolveBucket(r.Context(), project.ID, r.PathValue("bucketId"))
	bucketID := bucket.ID
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bucket_not_found", "R2 bucket not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load R2 bucket", nil)
		return
	}
	decodedKey, err := url.PathUnescape(r.PathValue("objectKey"))
	if err != nil {
		decodedKey = r.PathValue("objectKey")
	}
	// Upgrade 38: in live mode delete from R2 first and surface backend failures (502) instead of
	// dropping only the metadata and reporting success.
	if c := h.client(); c != nil && strings.EqualFold(c.Mode(), "live") && bucket.Name != "" {
		if err := c.DeleteObject(r.Context(), bucket.Name, decodedKey); err != nil {
			httputil.WriteError(w, r, http.StatusBadGateway, "storage_backend_error", "object storage backend failed to delete the object", nil)
			return
		}
	}
	if err := h.Store.DeleteObject(r.Context(), bucketID, decodedKey); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "object_not_found", "R2 object not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete R2 object", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "object_key": decodedKey})
}

// ---- Batch 2: R2 CORS, usage, public access, presigned GET ----

func (h *Handler) client() R2Client {
	if h.Client != nil {
		return h.Client
	}
	return NewStubR2Client("", "", "", "")
}

func writeR2Err(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrR2CredentialsMissing) {
		httputil.WriteError(w, r, http.StatusServiceUnavailable, "r2_credentials_missing", err.Error(), nil)
		return
	}
	if errors.Is(err, ErrR2BucketNotFound) || errors.Is(err, ErrR2ObjectNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "r2_not_found", err.Error(), nil)
		return
	}
	httputil.WriteError(w, r, http.StatusBadGateway, "r2_error", "Cloudflare R2 request failed: "+err.Error(), nil)
}

func (h *Handler) bucketFromPath(w http.ResponseWriter, r *http.Request) (domain.R2Bucket, bool) {
	project, _ := identity.CurrentProject(r.Context())
	bucket, err := h.resolveBucket(r.Context(), project.ID, r.PathValue("bucketId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "bucket_not_found", "R2 bucket not found", nil)
		} else {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load R2 bucket", nil)
		}
		return bucket, false
	}
	h.syncStub(r.Context(), bucket)
	return bucket, true
}

// syncStub mirrors store state into the stub client so R2 responses reflect persisted data.
func (h *Handler) syncStub(ctx context.Context, bucket domain.R2Bucket) {
	stub, ok := h.client().(*StubR2Client)
	if !ok {
		return
	}
	if _, err := stub.GetBucket(ctx, bucket.Name); errors.Is(err, ErrR2BucketNotFound) {
		stub.SeedBucket(bucket.Name, bucket.Jurisdiction, "Standard", bucket.PublicAccess, bucket.CustomDomain, bucket.CreatedAt)
		objs, _ := h.Store.ListObjects(ctx, bucket.ID)
		for _, o := range objs {
			stub.SeedObject(bucket.Name, o.ObjectKey, o.ContentType, o.ETag, o.SizeBytes, o.UploadedAt)
		}
	}
}

func (h *Handler) GetCORS(w http.ResponseWriter, r *http.Request) {
	bucket, ok := h.bucketFromPath(w, r)
	if !ok {
		return
	}
	cfg := h.loadConfig(r.Context(), bucket)
	h.syncClientFromConfig(r.Context(), bucket, cfg)
	rules := fromDomainRules(cfg.CORSRules)
	source := "store"
	if h.liveMode() {
		// Cloudflare is authoritative for live buckets. A bucket without a CORS
		// policy yields an empty rule list, never an error.
		if live, err := h.client().GetBucketCORS(r.Context(), bucket.Name); err == nil {
			rules = live
			source = "cloudflare"
			cfg.CORSRules = toDomainRules(live)
			_, _ = h.Store.UpsertR2BucketConfig(r.Context(), cfg)
		}
	}
	if rules == nil {
		rules = []CORSRule{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"bucket_id": bucket.ID, "bucket": bucket.Name, "rules": rules, "r2_mode": h.client().Mode(), "persisted": true, "source": source})
}

type corsRequest struct {
	Rules []CORSRule `json:"rules"`
}

var allowedCORSMethods = map[string]bool{"GET": true, "PUT": true, "POST": true, "DELETE": true, "HEAD": true}

func (h *Handler) PutCORS(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	bucket, ok := h.bucketFromPath(w, r)
	if !ok {
		return
	}
	var req corsRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if len(req.Rules) > 100 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_cors", "at most 100 CORS rules are allowed", nil)
		return
	}
	for i := range req.Rules {
		rule := &req.Rules[i]
		if len(rule.AllowedOrigins) == 0 || len(rule.AllowedMethods) == 0 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_cors", "each CORS rule requires allowed_origins and allowed_methods", nil)
			return
		}
		for j, m := range rule.AllowedMethods {
			rule.AllowedMethods[j] = strings.ToUpper(strings.TrimSpace(m))
			if !allowedCORSMethods[rule.AllowedMethods[j]] {
				httputil.WriteError(w, r, http.StatusBadRequest, "invalid_cors", "allowed_methods must be GET, PUT, POST, DELETE or HEAD", nil)
				return
			}
		}
	}
	rules, err := h.client().UpdateBucketCORS(r.Context(), bucket.Name, req.Rules)
	if err != nil {
		writeR2Err(w, r, err)
		return
	}
	cfg := h.loadConfig(r.Context(), bucket)
	cfg.CORSRules = toDomainRules(rules)
	if _, err := h.Store.UpsertR2BucketConfig(r.Context(), cfg); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to persist CORS rules", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "r2.cors_updated", ResourceType: "r2_bucket", ResourceID: bucket.ID,
		Metadata: map[string]any{"rule_count": len(rules)},
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"bucket_id": bucket.ID, "bucket": bucket.Name, "rules": rules, "r2_mode": h.client().Mode()})
}

func (h *Handler) GetUsage(w http.ResponseWriter, r *http.Request) {
	bucket, ok := h.bucketFromPath(w, r)
	if !ok {
		return
	}
	usage, err := h.client().GetBucketUsage(r.Context(), bucket.Name)
	remoteMissing := false
	if err != nil {
		if errors.Is(err, ErrR2CredentialsMissing) || !h.liveMode() {
			writeR2Err(w, r, err)
			return
		}
		// Seeded or Postgres-only buckets may not exist in Cloudflare R2 yet, and
		// usage lookups can fail transiently. Serve the stored usage instead of
		// failing the console's usage panel.
		usage = BucketUsage{BucketName: bucket.Name, StorageClass: "Standard", MeasuredAt: time.Now().UTC()}
		if exists, known := h.remoteBucketState(r.Context(), bucket.Name); known && !exists {
			remoteMissing = true
		}
	}
	if !remoteMissing {
		h.syncLiveObjects(r.Context(), bucket)
	}
	// The control-plane store is the source of truth for object metadata.
	objs, _ := h.Store.ListObjects(r.Context(), bucket.ID)
	var payload, meta int64
	for _, o := range objs {
		payload += o.SizeBytes
		meta += int64(len(o.ObjectKey)) + 64
	}
	usage.ObjectCount = int64(len(objs))
	usage.PayloadBytes = payload
	usage.MetadataBytes = meta
	var pub PublicAccessConfig
	if !remoteMissing {
		pub, _ = h.client().GetBucketPublicAccess(r.Context(), bucket.Name)
	}
	if pub.CustomDomains == nil {
		pub.CustomDomains = []string{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"bucket_id": bucket.ID, "usage": usage, "public_access": pub, "jurisdiction": bucket.Jurisdiction, "r2_mode": h.client().Mode(),
		"remote_missing": remoteMissing,
	})
}

type presignGetRequest struct {
	ObjectKey string `json:"object_key"`
	ExpiresIn int    `json:"expires_in_seconds"`
}

func (h *Handler) PresignGetObject(w http.ResponseWriter, r *http.Request) {
	bucket, ok := h.bucketFromPath(w, r)
	if !ok {
		return
	}
	var req presignGetRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	key := strings.TrimLeft(strings.TrimSpace(req.ObjectKey), "/")
	if key == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_object_key", "object_key is required", nil)
		return
	}
	objs, _ := h.Store.ListObjects(r.Context(), bucket.ID)
	found := false
	for _, o := range objs {
		if o.ObjectKey == key {
			found = true
			break
		}
	}
	if !found {
		// Upgrade 40: a presigned PUT no longer inserts a row. In stub mode a just-issued
		// presign is still downloadable-presignable so existing flows keep working, without
		// listing a phantom object.
		if _, pending := h.lookupPendingUpload(bucket.ID, key); pending && !h.liveMode() {
			found = true
		}
	}
	if !found {
		httputil.WriteError(w, r, http.StatusNotFound, "object_not_found", "R2 object not found", nil)
		return
	}
	ttl := time.Duration(req.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	signed, err := h.client().PresignGetObject(r.Context(), bucket.Name, key, ttl)
	if err != nil {
		writeR2Err(w, r, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"download_url": signed.URL, "method": "GET", "expires_at": signed.ExpiresAt,
		"signed_headers": signed.SignedHeaders, "object_key": key, "r2_mode": h.client().Mode(),
	})
}

// ---------- Batch 3: persisted bucket configuration ----------

func toDomainRules(rules []CORSRule) []domain.R2CORSRule {
	out := make([]domain.R2CORSRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, domain.R2CORSRule{ID: r.ID, AllowedOrigins: r.AllowedOrigins, AllowedMethods: r.AllowedMethods, AllowedHeaders: r.AllowedHeaders, ExposeHeaders: r.ExposeHeaders, MaxAgeSeconds: r.MaxAgeSeconds})
	}
	return out
}

func fromDomainRules(rules []domain.R2CORSRule) []CORSRule {
	out := make([]CORSRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, CORSRule{ID: r.ID, AllowedOrigins: r.AllowedOrigins, AllowedMethods: r.AllowedMethods, AllowedHeaders: r.AllowedHeaders, ExposeHeaders: r.ExposeHeaders, MaxAgeSeconds: r.MaxAgeSeconds})
	}
	return out
}

// loadConfig returns the persisted config for a bucket, creating a default one from the bucket row if missing.
func (h *Handler) loadConfig(ctx context.Context, bucket domain.R2Bucket) domain.R2BucketConfig {
	cfg, err := h.Store.GetR2BucketConfig(ctx, bucket.ID)
	if err == nil {
		return cfg
	}
	cfg = domain.R2BucketConfig{
		BucketID: bucket.ID, StorageClass: "Standard", Jurisdiction: bucket.Jurisdiction,
		CORSRules: []domain.R2CORSRule{}, PublicAccess: bucket.PublicAccess, R2DevEnabled: bucket.PublicAccess, CustomDomain: bucket.CustomDomain,
	}
	if stub, ok := h.client().(*StubR2Client); ok {
		h.syncStub(ctx, bucket)
		if rules, err := stub.GetBucketCORS(ctx, bucket.Name); err == nil {
			cfg.CORSRules = toDomainRules(rules)
		}
	}
	saved, err := h.Store.UpsertR2BucketConfig(ctx, cfg)
	if err != nil {
		return cfg
	}
	return saved
}

// syncClientFromConfig pushes persisted CORS / public access into the (stub) R2 client after restarts.
func (h *Handler) syncClientFromConfig(ctx context.Context, bucket domain.R2Bucket, cfg domain.R2BucketConfig) {
	if _, ok := h.client().(*StubR2Client); !ok {
		return
	}
	_, _ = h.client().UpdateBucketCORS(ctx, bucket.Name, fromDomainRules(cfg.CORSRules))
	domains := []string{}
	if cfg.CustomDomain != "" {
		domains = append(domains, cfg.CustomDomain)
	}
	_, _ = h.client().UpdateBucketPublicAccess(ctx, bucket.Name, PublicAccessConfig{R2DevEnabled: cfg.PublicAccess, CustomDomains: domains})
}

func (h *Handler) hydrateBucket(ctx context.Context, b domain.R2Bucket) domain.R2Bucket {
	cfg := h.loadConfig(ctx, b)
	b.PublicAccess = cfg.PublicAccess
	b.CustomDomain = cfg.CustomDomain
	b.CORSRules = cfg.CORSRules
	if b.CORSRules == nil {
		b.CORSRules = []domain.R2CORSRule{}
	}
	return b
}

type publicAccessRequest struct {
	PublicAccess *bool   `json:"public_access"`
	CustomDomain *string `json:"custom_domain"`
}

// PatchPublicAccess toggles public (managed r2.dev) access and optionally binds a custom domain.
func (h *Handler) PatchPublicAccess(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	bucket, ok := h.bucketFromPath(w, r)
	if !ok {
		return
	}
	var req publicAccessRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if req.PublicAccess == nil && req.CustomDomain == nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_public_access", "public_access or custom_domain is required", nil)
		return
	}
	cfg := h.loadConfig(r.Context(), bucket)
	if req.PublicAccess != nil {
		cfg.PublicAccess = *req.PublicAccess
		cfg.R2DevEnabled = *req.PublicAccess
	}
	if req.CustomDomain != nil {
		cfg.CustomDomain = strings.TrimSpace(*req.CustomDomain)
	}
	domains := []string{}
	if cfg.CustomDomain != "" {
		domains = append(domains, cfg.CustomDomain)
	}
	pub, err := h.client().UpdateBucketPublicAccess(r.Context(), bucket.Name, PublicAccessConfig{R2DevEnabled: cfg.PublicAccess, CustomDomains: domains})
	if err != nil {
		writeR2Err(w, r, err)
		return
	}
	saved, err := h.Store.UpsertR2BucketConfig(r.Context(), cfg)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to persist bucket configuration", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "r2.public_access_updated", ResourceType: "r2_bucket", ResourceID: bucket.ID,
		Metadata: map[string]any{"public_access": saved.PublicAccess, "custom_domain": saved.CustomDomain},
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"bucket_id": bucket.ID, "bucket": bucket.Name, "public_access": saved.PublicAccess, "custom_domain": saved.CustomDomain,
		"r2_public_access": pub, "config": saved, "r2_mode": h.client().Mode(),
	})
}
