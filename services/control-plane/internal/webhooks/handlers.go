package webhooks

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store                     store.Store
	Dispatcher                *Dispatcher
	Obs                       *observability.Hub
	AllowPrivateNetworkProbes bool
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http"
}

func normalizeEvents(in []string) ([]string, string) {
	if len(in) == 0 {
		return []string{"deployment.*", "upgrade.*"}, ""
	}
	out := []string{}
	seen := map[string]bool{}
	for _, e := range in {
		e = strings.ToLower(strings.TrimSpace(e))
		if !ValidEventPattern(e) {
			return nil, e
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out, ""
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	hooks, err := h.Store.ListWebhooks(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list webhooks", nil)
		return
	}
	recent, _ := h.Store.ListProjectWebhookDeliveries(r.Context(), project.ID, 25)
	if recent == nil {
		recent = []domain.WebhookDelivery{}
	}
	mode := "stub"
	if h.Dispatcher != nil {
		mode = h.Dispatcher.Mode
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID, "webhooks": hooks, "event_catalog": EventCatalog,
		"delivery_mode": mode, "recent_deliveries": recent,
	})
}

type createRequest struct {
	URL         string   `json:"url"`
	Secret      string   `json:"secret"`
	Events      []string `json:"events"`
	Enabled     *bool    `json:"enabled"`
	Description string   `json:"description"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req createRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if !validURL(req.URL) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_webhook_url", "url must be an absolute http(s) URL", nil)
		return
	}
	if err := httputil.ValidatePublicURL(r.Context(), req.URL, h.AllowPrivateNetworkProbes); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "webhook url blocked by SSRF guard: "+err.Error(), nil)
		return
	}
	events, bad := normalizeEvents(req.Events)
	if bad != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_event", "unsupported event pattern: "+bad, EventCatalog)
		return
	}
	secret := strings.TrimSpace(req.Secret)
	generated := false
	if secret == "" {
		secret = NewSecret()
		generated = true
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	wh, err := h.Store.CreateWebhook(r.Context(), domain.Webhook{
		ProjectID: project.ID, URL: req.URL, Secret: secret, Events: events, Enabled: enabled, Description: strings.TrimSpace(req.Description),
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "webhook_exists", "a webhook with that URL already exists in this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create webhook", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "webhook.created", ResourceType: "webhook", ResourceID: wh.ID,
		Metadata: map[string]any{"url": wh.URL, "events": wh.Events},
	})
	h.Obs.Log("info", "webhooks", project.ID, httputil.RequestID(r.Context()), "webhook created for "+wh.URL, map[string]any{"webhook_id": wh.ID, "events": wh.Events})
	resp := map[string]any{
		"id": wh.ID, "project_id": wh.ProjectID, "url": wh.URL, "events": wh.Events, "enabled": wh.Enabled,
		"description": wh.Description, "secret_hint": wh.SecretHint, "created_at": wh.CreatedAt, "updated_at": wh.UpdatedAt,
	}
	if generated {
		resp["secret"] = secret // shown once
	}
	httputil.WriteJSON(w, http.StatusCreated, resp)
}

type updateRequest struct {
	URL         *string   `json:"url"`
	Secret      *string   `json:"secret"`
	Events      *[]string `json:"events"`
	Enabled     *bool     `json:"enabled"`
	Description *string   `json:"description"`
}

func (h *Handler) load(w http.ResponseWriter, r *http.Request) (domain.Webhook, bool) {
	project, _ := identity.CurrentProject(r.Context())
	wh, err := h.Store.GetWebhook(r.Context(), project.ID, r.PathValue("webhookId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "webhook_not_found", "webhook not found", nil)
		} else {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load webhook", nil)
		}
		return wh, false
	}
	return wh, true
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	wh, ok := h.load(w, r)
	if !ok {
		return
	}
	var req updateRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	if req.URL != nil {
		u := strings.TrimSpace(*req.URL)
		if !validURL(u) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_webhook_url", "url must be an absolute http(s) URL", nil)
			return
		}
		if err := httputil.ValidatePublicURL(r.Context(), u, h.AllowPrivateNetworkProbes); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "webhook url blocked by SSRF guard: "+err.Error(), nil)
			return
		}
		wh.URL = u
	}
	if req.Events != nil {
		events, bad := normalizeEvents(*req.Events)
		if bad != "" {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_event", "unsupported event pattern: "+bad, EventCatalog)
			return
		}
		wh.Events = events
	}
	if req.Enabled != nil {
		wh.Enabled = *req.Enabled
	}
	if req.Description != nil {
		wh.Description = strings.TrimSpace(*req.Description)
	}
	if req.Secret != nil && strings.TrimSpace(*req.Secret) != "" {
		wh.Secret = strings.TrimSpace(*req.Secret)
	} else {
		wh.Secret = "" // keep existing
	}
	updated, err := h.Store.UpdateWebhook(r.Context(), wh)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update webhook", nil)
		return
	}
	project, _ := identity.CurrentProject(r.Context())
	h.Obs.Log("info", "webhooks", project.ID, httputil.RequestID(r.Context()), "webhook updated", map[string]any{"webhook_id": wh.ID, "enabled": updated.Enabled})
	actor, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: "webhook.updated", ResourceType: "webhook", ResourceID: wh.ID,
		Metadata: map[string]any{"url": updated.URL, "events": updated.Events, "enabled": updated.Enabled},
	})
	httputil.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	id := r.PathValue("webhookId")
	if err := h.Store.DeleteWebhook(r.Context(), project.ID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "webhook_not_found", "webhook not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete webhook", nil)
		return
	}
	h.Obs.Log("info", "webhooks", project.ID, httputil.RequestID(r.Context()), "webhook deleted", map[string]any{"webhook_id": id})
	actor, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: "webhook.deleted", ResourceType: "webhook", ResourceID: id,
		Metadata: map[string]any{"project_id": project.ID},
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "webhook_id": id})
}

func (h *Handler) Deliveries(w http.ResponseWriter, r *http.Request) {
	wh, ok := h.load(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := h.Store.ListWebhookDeliveries(r.Context(), wh.ProjectID, wh.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list deliveries", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"webhook_id": wh.ID, "deliveries": list})
}

func (h *Handler) ProjectDeliveries(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := h.Store.ListProjectWebhookDeliveries(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list deliveries", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"project_id": project.ID, "deliveries": list})
}

func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	wh, ok := h.load(w, r)
	if !ok {
		return
	}
	if h.Dispatcher == nil {
		httputil.WriteError(w, r, http.StatusServiceUnavailable, "webhooks_disabled", "webhook dispatcher unavailable", nil)
		return
	}
	d, err := h.Dispatcher.SendTest(r.Context(), wh)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record test delivery", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}
