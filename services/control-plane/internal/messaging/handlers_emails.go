package messaging

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func (h *Handler) ListEmailTemplates(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	templates, err := h.Store.ListEmailTemplates(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"templates": templates})
}

func (h *Handler) CreateEmailTemplate(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	var req struct {
		Slug            string `json:"slug"`
		Name            string `json:"name"`
		SubjectTemplate string `json:"subject_template"`
		HTMLTemplate    string `json:"html_template"`
		TextTemplate    string `json:"text_template"`
		FromName        string `json:"from_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	if !slugRe.MatchString(slug) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_slug", "template slug must match ^[a-z0-9][a-z0-9_-]{1,62}$", nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = slug
	}
	if strings.TrimSpace(req.SubjectTemplate) == "" || strings.TrimSpace(req.HTMLTemplate) == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_template", "subject_template and html_template are required", nil)
		return
	}
	fromName := strings.TrimSpace(req.FromName)
	if fromName == "" {
		fromName = "PopDeploy"
	}
	tpl, err := h.Store.CreateEmailTemplate(r.Context(), domain.EmailTemplate{
		ProjectID:       projectID,
		Slug:            slug,
		Name:            name,
		SubjectTemplate: strings.TrimSpace(req.SubjectTemplate),
		HTMLTemplate:    req.HTMLTemplate,
		TextTemplate:    req.TextTemplate,
		FromName:        fromName,
	})
	if errors.Is(err, store.ErrConflict) {
		httputil.WriteError(w, r, http.StatusConflict, "template_exists", "an email template with that slug already exists", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"template": tpl})
}

func (h *Handler) UpdateEmailTemplate(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	templateID := r.PathValue("templateId")
	existing, err := h.Store.GetEmailTemplate(r.Context(), projectID, templateID)
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "email template not found", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	var req struct {
		Slug            *string `json:"slug"`
		Name            *string `json:"name"`
		SubjectTemplate *string `json:"subject_template"`
		HTMLTemplate    *string `json:"html_template"`
		TextTemplate    *string `json:"text_template"`
		FromName        *string `json:"from_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if req.Slug != nil {
		slug := strings.ToLower(strings.TrimSpace(*req.Slug))
		if !slugRe.MatchString(slug) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_slug", "invalid template slug", nil)
			return
		}
		existing.Slug = slug
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.SubjectTemplate != nil && strings.TrimSpace(*req.SubjectTemplate) != "" {
		existing.SubjectTemplate = strings.TrimSpace(*req.SubjectTemplate)
	}
	if req.HTMLTemplate != nil && strings.TrimSpace(*req.HTMLTemplate) != "" {
		existing.HTMLTemplate = *req.HTMLTemplate
	}
	if req.TextTemplate != nil {
		existing.TextTemplate = *req.TextTemplate
	}
	if req.FromName != nil && strings.TrimSpace(*req.FromName) != "" {
		existing.FromName = strings.TrimSpace(*req.FromName)
	}
	updated, err := h.Store.UpdateEmailTemplate(r.Context(), existing)
	if errors.Is(err, store.ErrConflict) {
		httputil.WriteError(w, r, http.StatusConflict, "template_exists", "template slug already exists", nil)
		return
	}
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"template": updated})
}

func (h *Handler) DeleteEmailTemplate(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	templateID := r.PathValue("templateId")
	if err := h.Store.DeleteEmailTemplate(r.Context(), projectID, templateID); errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusNotFound, "not_found", "email template not found", nil)
		return
	} else if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": templateID})
}

func (h *Handler) handleSendEmail(w http.ResponseWriter, r *http.Request, projectID string) {
	var req SendEmailRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	delivery, renderedHTML, err := h.Emails.Send(r.Context(), projectID, req)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "email_send_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"delivery":      delivery,
		"rendered_html": renderedHTML,
	})
}

func (h *Handler) SendEmail(w http.ResponseWriter, r *http.Request) {
	h.handleSendEmail(w, r, r.PathValue("projectId"))
}

func (h *Handler) SDKSendEmail(w http.ResponseWriter, r *http.Request) {
	setSDKCORS(w)
	projectID := r.PathValue("projectId")
	if err := h.authenticateSDK(r.Context(), r, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "unauthorized", err.Error(), nil)
		return
	}
	h.handleSendEmail(w, r, projectID)
}

func (h *Handler) ListEmailDeliveries(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	deliveries, err := h.Store.ListEmailDeliveries(r.Context(), projectID, 100)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deliveries": deliveries})
}
