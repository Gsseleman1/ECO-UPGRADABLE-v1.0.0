package mediaopt

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
)

// ConsoleGetImageSettings handles GET /api/v1/orgs/{orgId}/projects/{projectId}/media/image-settings
func (h *Handler) ConsoleGetImageSettings(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	if orgID := r.PathValue("orgId"); orgID != "" && orgID != project.OrgID {
		httputil.WriteError(w, r, http.StatusForbidden, "org_mismatch", "project does not belong to organization", nil)
		return
	}
	cfg, err := h.Store.GetImageOptSettings(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load image optimization settings", nil)
		return
	}
	if cfg.OrgID == "" {
		cfg.OrgID = project.OrgID
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"settings": cfg})
}

type updateImageSettingsRequest struct {
	Enabled         *bool `json:"enabled"`
	AllowedWidths   []int `json:"allowed_widths"`
	DefaultQuality  *int  `json:"default_quality"`
	AutoWebP        *bool `json:"auto_webp"`
	AutoAVIF        *bool `json:"auto_avif"`
	MaxFileSizeMB   *int  `json:"max_file_size_mb"`
	CacheTTLSeconds *int  `json:"cache_ttl_seconds"`
}

// ConsoleUpdateImageSettings handles PUT /api/v1/orgs/{orgId}/projects/{projectId}/media/image-settings
func (h *Handler) ConsoleUpdateImageSettings(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	if orgID := r.PathValue("orgId"); orgID != "" && orgID != project.OrgID {
		httputil.WriteError(w, r, http.StatusForbidden, "org_mismatch", "project does not belong to organization", nil)
		return
	}
	var req updateImageSettingsRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}

	cur, err := h.Store.GetImageOptSettings(r.Context(), project.ID)
	if err != nil {
		cur = domain.DefaultImageOptSettings(project.OrgID, project.ID)
	}
	cur.OrgID = project.OrgID
	cur.ProjectID = project.ID

	if req.Enabled != nil {
		cur.Enabled = *req.Enabled
	}
	if len(req.AllowedWidths) > 0 {
		cleaned := make([]int, 0, len(req.AllowedWidths))
		for _, wVal := range req.AllowedWidths {
			if wVal >= 32 && wVal <= MaxImageDimension && !slices.Contains(cleaned, wVal) {
				cleaned = append(cleaned, wVal)
			}
		}
		if len(cleaned) == 0 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_widths", "allowed_widths must contain values between 32 and 4096", nil)
			return
		}
		slices.Sort(cleaned)
		cur.AllowedWidths = cleaned
	}
	if req.DefaultQuality != nil {
		q := *req.DefaultQuality
		if q < 1 || q > 100 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_quality", "default_quality must be between 1 and 100", nil)
			return
		}
		cur.DefaultQuality = q
	}
	if req.AutoWebP != nil {
		cur.AutoWebP = *req.AutoWebP
	}
	if req.AutoAVIF != nil {
		cur.AutoAVIF = *req.AutoAVIF
	}
	if req.MaxFileSizeMB != nil {
		m := *req.MaxFileSizeMB
		if m < 1 || m > 100 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_max_size", "max_file_size_mb must be between 1 and 100", nil)
			return
		}
		cur.MaxFileSizeMB = m
	}
	if req.CacheTTLSeconds != nil {
		ttl := *req.CacheTTLSeconds
		if ttl < 60 || ttl > 31536000 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_cache_ttl", "cache_ttl_seconds must be between 60 and 31536000", nil)
			return
		}
		cur.CacheTTLSeconds = ttl
	}
	cur.UpdatedAt = time.Now().UTC()

	saved, err := h.Store.UpsertImageOptSettings(r.Context(), cur)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save image optimization settings", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"settings": saved})
}

// ConsoleGetTransformSummary handles GET /api/v1/orgs/{orgId}/projects/{projectId}/media/image-transforms/summary
func (h *Handler) ConsoleGetTransformSummary(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	if orgID := r.PathValue("orgId"); orgID != "" && orgID != project.OrgID {
		httputil.WriteError(w, r, http.StatusForbidden, "org_mismatch", "project does not belong to organization", nil)
		return
	}
	sum, err := h.Store.GetImageTransformSummary(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load transform summary", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"summary": sum})
}

// ConsoleListTransformEvents handles GET /api/v1/orgs/{orgId}/projects/{projectId}/media/image-transforms/events
func (h *Handler) ConsoleListTransformEvents(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	if orgID := r.PathValue("orgId"); orgID != "" && orgID != project.OrgID {
		httputil.WriteError(w, r, http.StatusForbidden, "org_mismatch", "project does not belong to organization", nil)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events, err := h.Store.ListImageTransformEvents(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list transform events", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"events": events})
}

// ServeOptimizedImage handles GET /api/v1/img/{projectId}/{bucket}/{key...}
func (h *Handler) ServeOptimizedImage(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	start := time.Now()
	projectID := r.PathValue("projectId")
	bucket := strings.TrimSpace(r.PathValue("bucket"))
	key := strings.TrimSpace(r.PathValue("key"))
	if projectID == "" || bucket == "" || key == "" || unsafeImagePath(bucket) || unsafeImagePath(key) || strings.Contains(bucket, "/") {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_image_path", "valid projectId, bucket, and key are required", nil)
		return
	}
	if status, code, msg := h.authorizeImageAccess(r, projectID, bucket, key); status != 0 {
		httputil.WriteError(w, r, status, code, msg, nil)
		return
	}

	settings, err := h.Store.GetImageOptSettings(r.Context(), projectID)
	if err != nil {
		settings = domain.DefaultImageOptSettings("", projectID)
	}
	if !settings.Enabled {
		httputil.WriteError(w, r, http.StatusForbidden, "image_opt_disabled", "edge image optimization is disabled for this project", nil)
		return
	}
	orgID := settings.OrgID
	if orgID == "" {
		if p, pErr := h.Store.GetProject(r.Context(), projectID); pErr == nil {
			orgID = p.OrgID
		}
	}

	qParams := r.URL.Query()
	reqW, _ := strconv.Atoi(qParams.Get("w"))
	reqH, _ := strconv.Atoi(qParams.Get("h"))
	reqQ, _ := strconv.Atoi(qParams.Get("q"))
	reqFmt := strings.ToLower(strings.TrimSpace(qParams.Get("fmt")))
	reqFit := strings.ToLower(strings.TrimSpace(qParams.Get("fit")))

	if reqW < 0 || reqH < 0 || reqW > MaxImageDimension || reqH > MaxImageDimension {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_dimensions", "width and height must be between 0 and 4096", nil)
		return
	}
	if reqW > 0 && len(settings.AllowedWidths) > 0 && !slices.Contains(settings.AllowedWidths, reqW) {
		httputil.WriteError(w, r, http.StatusBadRequest, "width_not_allowed", fmt.Sprintf("requested width %d is not in project allowed_widths", reqW), map[string]any{
			"allowed_widths": settings.AllowedWidths,
		})
		return
	}
	if reqQ <= 0 {
		reqQ = settings.DefaultQuality
	}
	if reqQ < 1 {
		reqQ = 1
	}
	if reqQ > 100 {
		reqQ = 100
	}
	if reqFmt == "" {
		reqFmt = "auto"
	}
	if reqFit == "" {
		reqFit = "scale-down"
	}

	cacheKey := fmt.Sprintf("%s|%s|%s|%d|%d|%d|%s|%s", projectID, bucket, key, reqW, reqH, reqQ, reqFmt, reqFit)
	var res TransformResult
	hit := false
	if h.Cache != nil {
		res, hit = h.Cache.Get(cacheKey)
	}

	if !hit {
		blob, bErr := h.Blobs.Get(r.Context(), projectID, bucket, key)
		if bErr != nil {
			httputil.WriteError(w, r, http.StatusNotFound, "object_not_found", "source image not found in bucket", nil)
			return
		}
		maxBytes := int64(settings.MaxFileSizeMB) << 20
		if maxBytes > 0 && int64(len(blob.Bytes)) > maxBytes {
			httputil.WriteError(w, r, http.StatusRequestEntityTooLarge, "source_too_large", "source image exceeds project max_file_size_mb", nil)
			return
		}
		tr, tErr := TransformImage(blob.Bytes, TransformOptions{
			Width:   reqW,
			Height:  reqH,
			Quality: reqQ,
			Format:  reqFmt,
			Fit:     reqFit,
		})
		if tErr != nil {
			status := http.StatusUnprocessableEntity
			if errors.Is(tErr, ErrImageTooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			httputil.WriteError(w, r, status, "transform_failed", tErr.Error(), nil)
			return
		}
		res = tr
		if h.Cache != nil {
			h.Cache.Put(cacheKey, res, time.Duration(settings.CacheTTLSeconds)*time.Second)
		}
	}

	latencyMs := int(time.Since(start).Milliseconds())
	_, _ = h.Store.RecordImageTransformEvent(r.Context(), domain.ImageTransformEvent{
		OrgID:            orgID,
		ProjectID:        projectID,
		BucketName:       bucket,
		ObjectKey:        key,
		RequestedWidth:   res.Width,
		RequestedHeight:  res.Height,
		Quality:          reqQ,
		OutputFormat:     res.OutputFormat,
		OriginalBytes:    res.OriginalBytes,
		TransformedBytes: res.TransformedBytes,
		CacheStatus:      res.CacheStatus,
		LatencyMs:        latencyMs,
		CreatedAt:        time.Now().UTC(),
	})

	ttl := settings.CacheTTLSeconds
	if ttl <= 0 {
		ttl = 86400
	}
	w.Header().Set("Content-Type", res.ContentType)
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", ttl))
	w.Header().Set("ETag", res.ETag)
	w.Header().Set("X-PopDeploy-Image-Cache", res.CacheStatus)
	w.Header().Set("X-PopDeploy-Original-Bytes", strconv.FormatInt(res.OriginalBytes, 10))
	w.Header().Set("X-PopDeploy-Transformed-Bytes", strconv.FormatInt(res.TransformedBytes, 10))
	w.Header().Set("X-PopDeploy-Width", strconv.Itoa(res.Width))
	w.Header().Set("X-PopDeploy-Height", strconv.Itoa(res.Height))

	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == res.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(res.Bytes)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Bytes)
}
