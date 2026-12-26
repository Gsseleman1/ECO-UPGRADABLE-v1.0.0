package mediaopt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Handler serves Console RBAC, SDK Signed R2 Storage, and Edge Image Optimization routes.
type Handler struct {
	Store        store.Store
	Signed       *SignedService
	Blobs        *BlobStore
	Cache        *TransformCache
	Tokens       *identity.TokenSigner
	APIPublicURL string
}

func setPublicCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, apikey, X-PopDeploy-Key")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
	w.Header().Set("Access-Control-Expose-Headers", "X-PopDeploy-Image-Cache, X-PopDeploy-Original-Bytes, X-PopDeploy-Transformed-Bytes, X-PopDeploy-Width, X-PopDeploy-Height, ETag, Cache-Control")
}

// PublicPreflight handles CORS OPTIONS for signed storage and edge image endpoints.
func (h *Handler) PublicPreflight(w http.ResponseWriter, _ *http.Request) {
	setPublicCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func hashKey(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func (h *Handler) authenticateSDK(ctx context.Context, r *http.Request, projectID string) (string, error) {
	rawKey := strings.TrimSpace(r.Header.Get("X-PopDeploy-Key"))
	if rawKey == "" {
		rawKey = strings.TrimSpace(r.Header.Get("apikey"))
	}
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if rawKey == "" && strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
		rawKey = strings.TrimSpace(authHdr[7:])
	}
	if rawKey == "" {
		return "", errors.New("missing Authorization Bearer token, X-PopDeploy-Key, or apikey header")
	}
	if strings.HasPrefix(rawKey, "sk_live_") {
		key, err := h.Store.GetProjectAPIKeyByHash(ctx, projectID, hashKey(rawKey))
		if err != nil || key.RevokedAt != nil {
			return "", errors.New("invalid or revoked service API key")
		}
		_ = h.Store.TouchProjectAPIKey(ctx, key.ID, time.Now().UTC())
		return "sdk:" + key.KeyPrefix, nil
	}
	if h.Tokens != nil {
		claims, err := h.Tokens.Verify(rawKey)
		if err == nil && claims.Sub != "" {
			proj, err := h.Store.GetProject(ctx, projectID)
			if err == nil {
				if _, err := h.Store.GetOrgMemberRole(ctx, proj.OrgID, claims.Sub); err == nil {
					return claims.Email, nil
				}
			}
		}
	}
	return "", errors.New("unauthorized: sk_live_* service key or member JWT required")
}

func (h *Handler) publicBaseURL(r *http.Request) string {
	if base := strings.TrimRight(strings.TrimSpace(h.APIPublicURL), "/"); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if r.Host != "" {
		return scheme + "://" + r.Host
	}
	return "http://127.0.0.1:8080"
}

type createSignedURLRequest struct {
	BucketName     string `json:"bucket_name"`
	ObjectKey      string `json:"object_key"`
	Action         string `json:"action"`
	ContentType    string `json:"content_type"`
	MaxBytes       int64  `json:"max_bytes"`
	ExpiresSeconds int    `json:"expires_seconds"`
}

func (h *Handler) issueSignedURLResponse(w http.ResponseWriter, r *http.Request, orgID, projectID, createdBy string) {
	var req createSignedURLRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	issued, err := h.Signed.Issue(r.Context(), IssueSignedURLInput{
		OrgID:          orgID,
		ProjectID:      projectID,
		BucketName:     req.BucketName,
		ObjectKey:      req.ObjectKey,
		Action:         req.Action,
		ContentType:    req.ContentType,
		MaxBytes:       req.MaxBytes,
		ExpiresSeconds: req.ExpiresSeconds,
		CreatedBy:      createdBy,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "signed_url_invalid", err.Error(), nil)
		return
	}
	base := h.publicBaseURL(r)
	pathKind := "signed-upload"
	method := http.MethodPut
	if issued.Token.Action == "download" {
		pathKind = "signed-download"
		method = http.MethodGet
	}
	signedURL := fmt.Sprintf("%s/api/v1/storage/%s/%s/%s", base, projectID, pathKind, issued.RawTok)
	imageURL := fmt.Sprintf("%s/api/v1/img/%s/%s/%s?w=640&q=80&fmt=auto", base, projectID, issued.Token.BucketName, issued.Token.ObjectKey)
	edgeImageURL := fmt.Sprintf("/_popdeploy/img/%s/%s?w=640&q=80&fmt=auto", issued.Token.BucketName, issued.Token.ObjectKey)

	ct := issued.Token.ContentType
	if ct == "" {
		ct = "image/png"
	}
	var curlSnippet string
	if issued.Token.Action == "upload" {
		curlSnippet = fmt.Sprintf("curl -X PUT %q -H 'Content-Type: %s' --data-binary @./image.png", signedURL, ct)
	} else {
		curlSnippet = fmt.Sprintf("curl -L %q -o ./downloaded-file", signedURL)
	}
	sdkSnippet := fmt.Sprintf("const { data } = await pop.storage.%s(%q, %q);",
		map[string]string{"upload": "createSignedUploadUrl", "download": "createSignedUrl"}[issued.Token.Action],
		issued.Token.BucketName, issued.Token.ObjectKey,
	)

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"token":          issued.Token,
		"signed_token":   issued.RawTok,
		"signed_url":     signedURL,
		"method":         method,
		"expires_at":     issued.Token.ExpiresAt,
		"image_url":      imageURL,
		"edge_image_url": edgeImageURL,
		"curl_snippet":   curlSnippet,
		"sdk_snippet":    sdkSnippet,
	})
}

// ConsoleCreateSignedURL handles POST /api/v1/orgs/{orgId}/projects/{projectId}/media/signed-urls
func (h *Handler) ConsoleCreateSignedURL(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	if orgID := r.PathValue("orgId"); orgID != "" && orgID != project.OrgID {
		httputil.WriteError(w, r, http.StatusForbidden, "org_mismatch", "project does not belong to organization", nil)
		return
	}
	createdBy := actor.Email
	if createdBy == "" {
		createdBy = actor.ID
	}
	h.issueSignedURLResponse(w, r, project.OrgID, project.ID, createdBy)
}

// ConsoleListSignedTokens handles GET /api/v1/orgs/{orgId}/projects/{projectId}/media/signed-tokens
func (h *Handler) ConsoleListSignedTokens(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	if orgID := r.PathValue("orgId"); orgID != "" && orgID != project.OrgID {
		httputil.WriteError(w, r, http.StatusForbidden, "org_mismatch", "project does not belong to organization", nil)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	tokens, err := h.Store.ListStorageSignedTokens(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list signed tokens", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

// SDKCreateSignedURL handles POST /api/v1/storage/{projectId}/signed-urls
func (h *Handler) SDKCreateSignedURL(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := r.PathValue("projectId")
	createdBy, err := h.authenticateSDK(r.Context(), r, projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "unauthorized", err.Error(), nil)
		return
	}
	proj, err := h.Store.GetProject(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
		return
	}
	h.issueSignedURLResponse(w, r, proj.OrgID, proj.ID, createdBy)
}

// SignedUpload handles PUT /api/v1/storage/{projectId}/signed-upload/{token}
func (h *Handler) SignedUpload(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := r.PathValue("projectId")
	rawTok := r.PathValue("token")

	tok, err := h.Signed.Verify(r.Context(), projectID, "upload", rawTok)
	if err != nil {
		status := http.StatusUnauthorized
		code := "invalid_token"
		switch {
		case errors.Is(err, ErrTokenExpired):
			status = http.StatusGone
			code = "token_expired"
		case errors.Is(err, ErrTokenAlreadyUsed):
			status = http.StatusConflict
			code = "token_already_used"
		case errors.Is(err, ErrTokenAction):
			status = http.StatusForbidden
			code = "token_action_mismatch"
		}
		httputil.WriteError(w, r, status, code, err.Error(), nil)
		return
	}

	reqCT := strings.TrimSpace(r.Header.Get("Content-Type"))
	if reqCT == "" {
		reqCT = tok.ContentType
	}
	if !IsContentTypeAllowed(reqCT) {
		httputil.WriteError(w, r, http.StatusUnsupportedMediaType, "content_type_denied", ErrContentTypeDenied.Error(), nil)
		return
	}

	maxBytes := tok.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 25 << 20
	}
	// Upgrade 38: strict server-side object cap regardless of the token's max_bytes.
	if capBytes := MaxObjectBytes(); capBytes < maxBytes {
		maxBytes = capBytes
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "read_failed", "failed to read upload payload", nil)
		return
	}
	if int64(len(raw)) > maxBytes {
		httputil.WriteError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "upload exceeds the maximum allowed object size", map[string]any{
			"max_bytes": maxBytes,
		})
		return
	}
	if len(raw) == 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "empty_upload", "upload body must not be empty", nil)
		return
	}
	if reqCT == "" {
		reqCT = http.DetectContentType(raw)
	}

	if err := h.Blobs.Put(r.Context(), projectID, tok.BucketName, tok.ObjectKey, reqCT, raw); err != nil {
		// Upgrade 38: surface backend failures instead of pretending the write succeeded. The signed
		// token is NOT consumed so the client can retry.
		switch {
		case errors.Is(err, ErrObjectTooLarge):
			httputil.WriteError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", err.Error(), nil)
		case errors.Is(err, ErrStorageBackend):
			httputil.WriteError(w, r, http.StatusBadGateway, "storage_backend_error", "object storage backend rejected the upload", nil)
		default:
			httputil.WriteError(w, r, http.StatusInternalServerError, "storage_write_failed", "failed to persist uploaded bytes", nil)
		}
		return
	}
	if h.Cache != nil {
		h.Cache.InvalidateObject(projectID, tok.BucketName, tok.ObjectKey)
	}
	_, _ = h.Store.MarkStorageSignedTokenUsed(r.Context(), tok.ID, time.Now().UTC())

	// Sync object metadata into existing R2 bucket if one matches by name.
	if buckets, bErr := h.Store.ListBuckets(r.Context(), projectID); bErr == nil {
		for _, b := range buckets {
			if strings.EqualFold(b.Name, tok.BucketName) {
				sum := sha256.Sum256(raw)
				_, _ = h.Store.UpsertObject(r.Context(), domain.R2Object{
					BucketID:    b.ID,
					ObjectKey:   tok.ObjectKey,
					SizeBytes:   int64(len(raw)),
					ContentType: reqCT,
					ETag:        hex.EncodeToString(sum[:8]),
					UploadedBy:  tok.CreatedBy,
					UploadedAt:  time.Now().UTC(),
				})
				break
			}
		}
	}

	base := h.publicBaseURL(r)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"bucket":         tok.BucketName,
		"key":            tok.ObjectKey,
		"size_bytes":     len(raw),
		"content_type":   reqCT,
		"image_url":      fmt.Sprintf("%s/api/v1/img/%s/%s/%s?w=640&q=80&fmt=auto", base, projectID, tok.BucketName, tok.ObjectKey),
		"edge_image_url": fmt.Sprintf("/_popdeploy/img/%s/%s?w=640&q=80&fmt=auto", tok.BucketName, tok.ObjectKey),
	})
}

// SignedDownload handles GET /api/v1/storage/{projectId}/signed-download/{token}
func (h *Handler) SignedDownload(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	projectID := r.PathValue("projectId")
	rawTok := r.PathValue("token")

	tok, err := h.Signed.Verify(r.Context(), projectID, "download", rawTok)
	if err != nil {
		status := http.StatusUnauthorized
		code := "invalid_token"
		if errors.Is(err, ErrTokenExpired) {
			status = http.StatusGone
			code = "token_expired"
		} else if errors.Is(err, ErrTokenAction) {
			status = http.StatusForbidden
			code = "token_action_mismatch"
		}
		httputil.WriteError(w, r, status, code, err.Error(), nil)
		return
	}

	blob, err := h.Blobs.Get(r.Context(), projectID, tok.BucketName, tok.ObjectKey)
	if err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "object_not_found", "object not found in bucket", nil)
		return
	}
	w.Header().Set("Content-Type", blob.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(blob.Bytes)))
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(blob.Bytes)
}
