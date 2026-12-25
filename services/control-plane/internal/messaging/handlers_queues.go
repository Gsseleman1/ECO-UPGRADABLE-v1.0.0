package messaging

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,62}$`)

// Handler serves Console RBAC and @popdeploy/sdk API-key endpoints for Durable Queues & Email Studio.
type Handler struct {
	Store                     store.Store
	Queues                    *QueueService
	Emails                    *EmailService
	Tokens                    *identity.TokenSigner
	AllowPrivateNetworkProbes bool
}

func setSDKCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, apikey")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
}

// PublicPreflight answers CORS OPTIONS for /api/v1/messaging/{projectId}/... SDK endpoints.
func (h *Handler) PublicPreflight(w http.ResponseWriter, _ *http.Request) {
	setSDKCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func hashAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func (h *Handler) authenticateSDK(ctx context.Context, r *http.Request, projectID string) error {
	rawKey := strings.TrimSpace(r.Header.Get("apikey"))
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if rawKey == "" && strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
		rawKey = strings.TrimSpace(authHdr[7:])
	}
	if rawKey == "" {
		return errors.New("missing Authorization Bearer token or apikey header")
	}
	if strings.HasPrefix(rawKey, "sk_live_") {
		key, err := h.Store.GetProjectAPIKeyByHash(ctx, projectID, hashAPIKey(rawKey))
		if err != nil || key.RevokedAt != nil {
			return errors.New("invalid or revoked service API key")
		}
		_ = h.Store.TouchProjectAPIKey(ctx, key.ID, time.Now().UTC())
		return nil
	}
	if h.Tokens != nil {
		claims, err := h.Tokens.Verify(rawKey)
		if err == nil && claims.Sub != "" {
			proj, err := h.Store.GetProject(ctx, projectID)
			if err == nil {
				if _, err := h.Store.GetOrgMemberRole(ctx, proj.OrgID, claims.Sub); err == nil {
					return nil
				}
			}
		}
	}
	return errors.New("unauthorized: sk_live_* service key or member JWT required")
}

func (h *Handler) ListQueues(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	queues, err := h.Store.ListJobQueues(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	msgs, _ := h.Store.ListQueueMessages(r.Context(), projectID, "", "", 200)
	var dlqCount, queuedCount, succeededCount int
	for _, m := range msgs {
		switch m.Status {
		case domain.QueueStatusDeadLetter:
			dlqCount++
		case domain.QueueStatusQueued, domain.QueueStatusRetrying:
			queuedCount++
		case domain.QueueStatusSucceeded:
			succeededCount++
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"queues": queues,
		"summary": map[string]int{
			"total_queues": len(queues),
			"queued":       queuedCount,
			"succeeded":    succeededCount,
			"dead_letter":  dlqCount,
		},
	})
}

func (h *Handler) CreateQueue(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	var req struct {
		Name               string `json:"name"`
		TargetURL          string `json:"target_url"`
		MaxRetries         int    `json:"max_retries"`
		BackoffBaseSeconds int    `json:"backoff_base_seconds"`
		RateLimitPerMin    int    `json:"rate_limit_per_min"`
		ConcurrencyLimit   int    `json:"concurrency_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	name := strings.ToLower(strings.TrimSpace(req.Name))
	if !slugRe.MatchString(name) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_name", "queue name must match ^[a-z0-9][a-z0-9_-]{1,62}$", nil)
		return
	}
	targetURL := strings.TrimSpace(req.TargetURL)
	if err := httputil.ValidatePublicURL(r.Context(), targetURL, h.AllowPrivateNetworkProbes); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target_url", err.Error(), nil)
		return
	}
	if req.MaxRetries < 1 || req.MaxRetries > 10 {
		req.MaxRetries = 5
	}
	if req.BackoffBaseSeconds < 1 || req.BackoffBaseSeconds > 300 {
		req.BackoffBaseSeconds = 5
	}
	if req.RateLimitPerMin < 1 {
		req.RateLimitPerMin = 60
	}
	if req.ConcurrencyLimit < 1 {
		req.ConcurrencyLimit = 5
	}
	q, err := h.Store.CreateJobQueue(r.Context(), domain.JobQueue{
		ProjectID:          projectID,
		Name:               name,
		TargetURL:          targetURL,
		SigningSecret:      GenerateSigningSecret(),
		MaxRetries:         req.MaxRetries,
		BackoffBaseSeconds: req.BackoffBaseSeconds,
		RateLimitPerMin:    req.RateLimitPerMin,
		ConcurrencyLimit:   req.ConcurrencyLimit,
		Paused:             false,
	})
	if errors.Is(err, store.ErrConflict) {
		httputil.WriteError(w, r, http.StatusConflict, "queue_exists", "a queue with that name already exists in this project", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"queue": q})
}

func (h *Handler) UpdateQueue(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	queueID := r.PathValue("queueId")
	existing, err := h.Store.GetJobQueue(r.Context(), projectID, queueID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "queue not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	var req struct {
		TargetURL          *string `json:"target_url"`
		MaxRetries         *int    `json:"max_retries"`
		BackoffBaseSeconds *int    `json:"backoff_base_seconds"`
		RateLimitPerMin    *int    `json:"rate_limit_per_min"`
		ConcurrencyLimit   *int    `json:"concurrency_limit"`
		Paused             *bool   `json:"paused"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if req.TargetURL != nil {
		u := strings.TrimSpace(*req.TargetURL)
		if err := httputil.ValidatePublicURL(r.Context(), u, h.AllowPrivateNetworkProbes); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target_url", err.Error(), nil)
			return
		}
		existing.TargetURL = u
	}
	if req.MaxRetries != nil && *req.MaxRetries >= 1 && *req.MaxRetries <= 10 {
		existing.MaxRetries = *req.MaxRetries
	}
	if req.BackoffBaseSeconds != nil && *req.BackoffBaseSeconds >= 1 && *req.BackoffBaseSeconds <= 300 {
		existing.BackoffBaseSeconds = *req.BackoffBaseSeconds
	}
	if req.RateLimitPerMin != nil && *req.RateLimitPerMin >= 1 {
		existing.RateLimitPerMin = *req.RateLimitPerMin
	}
	if req.ConcurrencyLimit != nil && *req.ConcurrencyLimit >= 1 {
		existing.ConcurrencyLimit = *req.ConcurrencyLimit
	}
	if req.Paused != nil {
		existing.Paused = *req.Paused
	}
	updated, err := h.Store.UpdateJobQueue(r.Context(), existing)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"queue": updated})
}

func (h *Handler) DeleteQueue(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	queueID := r.PathValue("queueId")
	if err := h.Store.DeleteJobQueue(r.Context(), projectID, queueID); errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "queue not found", nil)
		return
	} else if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": queueID})
}
