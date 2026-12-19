package orgs

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var slugRe = regexp.MustCompile("[^a-z0-9-]+")

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	return strings.Trim(slugRe.ReplaceAllString(s, ""), "-")
}

type Handler struct {
	Store store.Store
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	user, _ := identity.CurrentUser(r.Context())
	orgs, err := h.Store.ListOrgsForUser(r.Context(), user.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list organizations", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"organizations": orgs})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	role, _ := identity.CurrentOrgRole(r.Context())
	org, err := h.Store.GetOrg(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load organization", nil)
		return
	}
	org.Role = role
	httputil.WriteJSON(w, http.StatusOK, org)
}

type createOrgRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	Plan string `json:"plan"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	user, _ := identity.CurrentUser(r.Context())
	var req createOrgRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "organization name is required", nil)
		return
	}
	slug := slugify(req.Slug)
	if slug == "" {
		slug = slugify(name)
	}
	org, err := h.Store.CreateOrg(r.Context(), domain.Organization{Name: name, Slug: slug, Plan: strings.TrimSpace(req.Plan)}, user.ID)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "org_slug_exists", "an organization with that slug already exists", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create organization", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, org)
}

type updateOrgRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	Plan string `json:"plan"`
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	var req updateOrgRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	slug := ""
	if strings.TrimSpace(req.Slug) != "" {
		slug = slugify(req.Slug)
		if slug == "" {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_slug", "slug must contain lowercase letters, digits or hyphens", nil)
			return
		}
	}
	org, err := h.Store.UpdateOrg(r.Context(), domain.Organization{ID: orgID, Name: strings.TrimSpace(req.Name), Slug: slug, Plan: strings.TrimSpace(req.Plan)})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "org_slug_exists", "an organization with that slug already exists", nil)
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update organization", nil)
		return
	}
	actor, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, Action: "org.updated", ResourceType: "organization", ResourceID: orgID,
		Metadata: map[string]any{"name": org.Name, "slug": org.Slug, "plan": org.Plan},
	})
	httputil.WriteJSON(w, http.StatusOK, org)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	orgBefore, _ := h.Store.GetOrg(r.Context(), orgID)
	if err := h.Store.DeleteOrg(r.Context(), orgID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete organization", nil)
		return
	}
	// The org row is gone (audit_logs.org_id cascades), so record the deletion in structured logs.
	actor, _ := identity.CurrentUser(r.Context())
	slog.Info("audit_org_deleted", "org_id", orgID, "org_name", orgBefore.Name, "actor_id", actor.ID, "actor_email", actor.Email, "request_id", httputil.RequestID(r.Context()))
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "org_id": orgID})
}
