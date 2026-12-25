package messaging

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func (h *Handler) ListMessages(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	queueID := r.PathValue("queueId")
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	msgs, err := h.Store.ListQueueMessages(r.Context(), projectID, queueID, status, 100)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (h *Handler) enqueueIntoQueue(w http.ResponseWriter, r *http.Request, q domain.JobQueue) {
	var req struct {
		Payload      json.RawMessage `json:"payload"`
		DelaySeconds int             `json:"delay_seconds"`
		MaxRetries   int             `json:"max_retries"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	payload := req.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	if !json.Valid(payload) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_payload", "payload must be valid JSON", nil)
		return
	}
	if req.DelaySeconds < 0 {
		req.DelaySeconds = 0
	}
	maxRetries := req.MaxRetries
	if maxRetries < 1 || maxRetries > 10 {
		maxRetries = q.MaxRetries
	}
	now := time.Now().UTC()
	msg, err := h.Store.CreateQueueMessage(r.Context(), domain.QueueMessage{
		QueueID:     q.ID,
		ProjectID:   q.ProjectID,
		PayloadJSON: payload,
		Status:      domain.QueueStatusQueued,
		Attempts:    0,
		MaxRetries:  maxRetries,
		NextRunAt:   now.Add(time.Duration(req.DelaySeconds) * time.Second),
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"message": msg})
}

func (h *Handler) EnqueueMessage(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	queueID := r.PathValue("queueId")
	q, err := h.Store.GetJobQueue(r.Context(), projectID, queueID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "queue not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	h.enqueueIntoQueue(w, r, q)
}

func (h *Handler) SDKEnqueueByName(w http.ResponseWriter, r *http.Request) {
	setSDKCORS(w)
	projectID := r.PathValue("projectId")
	queueName := strings.ToLower(strings.TrimSpace(r.PathValue("queueName")))
	if err := h.authenticateSDK(r.Context(), r, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "unauthorized", err.Error(), nil)
		return
	}
	q, err := h.Store.GetJobQueueByName(r.Context(), projectID, queueName)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "queue not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	h.enqueueIntoQueue(w, r, q)
}

func (h *Handler) DispatchNow(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	queueID := r.PathValue("queueId")
	q, err := h.Store.GetJobQueue(r.Context(), projectID, queueID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "queue not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	if q.Paused {
		httputil.WriteError(w, r, http.StatusConflict, "queue_paused", "resume the queue before dispatching", nil)
		return
	}
	count, updated, err := h.Queues.DispatchQueueNow(r.Context(), queueID, time.Now().UTC().Add(24*time.Hour))
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "dispatch_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"dispatched": count,
		"messages":   updated,
	})
}

func (h *Handler) ReplayMessage(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	queueID := r.PathValue("queueId")
	messageID := r.PathValue("messageId")
	q, err := h.Store.GetJobQueue(r.Context(), projectID, queueID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "queue not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	msg, err := h.Store.GetQueueMessage(r.Context(), projectID, queueID, messageID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "message not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	var opts struct {
		DispatchNow bool `json:"dispatch_now"`
	}
	_ = json.NewDecoder(r.Body).Decode(&opts)

	msg.Status = domain.QueueStatusQueued
	msg.Attempts = 0
	msg.NextRunAt = time.Now().UTC()
	msg.LastError = ""
	msg.LastHTTPStatus = 0
	msg.CompletedAt = nil
	replayed, err := h.Store.UpdateQueueMessage(r.Context(), msg)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	if opts.DispatchNow && !q.Paused {
		if dispatched, err := h.Queues.DispatchMessage(r.Context(), q, replayed); err == nil {
			replayed = dispatched
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"message": replayed})
}
