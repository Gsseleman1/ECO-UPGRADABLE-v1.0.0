package storage

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type pendingUpload struct {
	ContentType string
	SizeBytes   int64
	UploadedBy  string
}

func pendingKey(bucketID, key string) string { return bucketID + "\x00" + key }

func (h *Handler) rememberPendingUpload(bucketID, key string, p pendingUpload) {
	h.pendingMu.Lock()
	defer h.pendingMu.Unlock()
	if h.pending == nil {
		h.pending = make(map[string]pendingUpload)
	}
	h.pending[pendingKey(bucketID, key)] = p
}

func (h *Handler) lookupPendingUpload(bucketID, key string) (pendingUpload, bool) {
	h.pendingMu.Lock()
	defer h.pendingMu.Unlock()
	p, ok := h.pending[pendingKey(bucketID, key)]
	return p, ok
}

func (h *Handler) forgetPendingUpload(bucketID, key string) {
	h.pendingMu.Lock()
	defer h.pendingMu.Unlock()
	delete(h.pending, pendingKey(bucketID, key))
}

type confirmUploadRequest struct {
	ObjectKey   string `json:"object_key"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// ConfirmObjectUpload handles POST /api/v1/projects/{projectId}/storage/buckets/{bucketId}/objects/confirm.
// It records the object metadata only after the client reports the upload finished.
// In live mode the object must already exist in Cloudflare R2 (HeadObject).
func (h *Handler) ConfirmObjectUpload(w http.ResponseWriter, r *http.Request) {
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
	var req confirmUploadRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	key := strings.TrimLeft(strings.TrimSpace(req.ObjectKey), "/")
	if key == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_object_key", "object_key is required", nil)
		return
	}
	pending, hasPending := h.lookupPendingUpload(bucket.ID, key)
	ct := strings.TrimSpace(req.ContentType)
	if ct == "" && hasPending {
		ct = pending.ContentType
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	size := req.SizeBytes
	if size <= 0 && hasPending {
		size = pending.SizeBytes
	}
	etag := etagFor(bucket.Name, key, ct)
	if h.liveMode() {
		head, herr := h.client().HeadObject(r.Context(), bucket.Name, key)
		if herr != nil {
			if errors.Is(herr, ErrR2ObjectNotFound) || errors.Is(herr, ErrR2BucketNotFound) {
				httputil.WriteError(w, r, http.StatusConflict, "upload_not_complete", "object bytes have not landed in R2 yet", nil)
				return
			}
			writeR2Err(w, r, herr)
			return
		}
		if head.ContentLength >= 0 {
			// Upgrade 42: trust R2's Content-Length, including 0-byte objects.
			size = head.ContentLength
		}
		if headCT := strings.TrimSpace(head.ContentType); headCT != "" {
			// R2's stored Content-Type is authoritative for live objects.
			ct = headCT
		} else if strings.TrimSpace(req.ContentType) == "" && (!hasPending || strings.TrimSpace(pending.ContentType) == "") {
			// HEAD omitted the type: keep any type already recorded for this object.
			if existing, lerr := h.Store.ListObjects(r.Context(), bucket.ID); lerr == nil {
				for _, o := range existing {
					if o.ObjectKey == key && knownContentType(o.ContentType) {
						ct = strings.TrimSpace(o.ContentType)
						break
					}
				}
			}
		}
		if head.ETag != "" {
			etag = head.ETag
		}
		if head.ETag == "" && head.ContentLength < 0 {
			// Defensive: a HEAD that carried no object metadata is not proof of upload.
			httputil.WriteError(w, r, http.StatusBadGateway, "r2_error", "Cloudflare R2 HEAD returned no object metadata", nil)
			return
		}
	}
	uploadedBy := actor.ID
	if hasPending && pending.UploadedBy != "" {
		uploadedBy = pending.UploadedBy
	}
	if size <= 0 {
		size = 0
	}
	obj, err := h.Store.UpsertObject(r.Context(), domain.R2Object{
		BucketID: bucket.ID, ObjectKey: key, ContentType: ct, SizeBytes: size, ETag: etag,
		UploadedBy: uploadedBy, UploadedAt: time.Now().UTC(),
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record uploaded object", nil)
		return
	}
	h.forgetPendingUpload(bucket.ID, key)
	// A new confirmation invalidates any cached generic-type observation.
	h.genericTypes.Delete(pendingKey(bucket.ID, key))
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"object": obj, "recorded": true, "r2_mode": h.client().Mode()})
}
