package projects

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/billing"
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
	// Upgrade 1: optional per-plan quota guardrails (nil = disabled)
	Quotas *billing.QuotaGuard
}

func (h *Handler) ListByOrg(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListProjectsByOrg(r.Context(), r.PathValue("orgId"))
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list projects", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"projects": list})
}

type createProjectRequest struct {
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Region string `json:"region"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := identity.CurrentUser(r.Context())
	var req createProjectRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "project name is required", nil)
		return
	}
	slug := slugify(req.Slug)
	if slug == "" {
		slug = slugify(name)
	}
	if !h.Quotas.CheckOrg(w, r, orgID, billing.ResourceProjects) {
		return
	}
	project, err := h.Store.CreateProject(r.Context(), domain.Project{OrgID: orgID, Name: name, Slug: slug, Region: strings.TrimSpace(req.Region)})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "project_slug_exists", "a project with that slug already exists in this organization", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create project", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, Action: "project.created", ResourceType: "project", ResourceID: project.ID,
	})
	httputil.WriteJSON(w, http.StatusCreated, project)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	httputil.WriteJSON(w, http.StatusOK, project)
}

type updateProjectRequest struct {
	Name     string         `json:"name"`
	Slug     string         `json:"slug"`
	Region   string         `json:"region"`
	Status   string         `json:"status"`
	Metadata map[string]any `json:"metadata"`
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var req updateProjectRequest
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
	if req.Metadata != nil && len(req.Metadata) > 64 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_metadata", "metadata supports at most 64 keys", nil)
		return
	}
	updated, err := h.Store.UpdateProject(r.Context(), domain.Project{
		ID: project.ID, Name: strings.TrimSpace(req.Name), Slug: slug, Region: strings.TrimSpace(req.Region), Status: strings.TrimSpace(req.Status), Metadata: req.Metadata,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "project_slug_exists", "a project with that slug already exists in this organization", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update project", nil)
		return
	}
	actor, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: "project.updated", ResourceType: "project", ResourceID: project.ID,
		Metadata: map[string]any{"name": updated.Name, "slug": updated.Slug, "region": updated.Region, "status": updated.Status},
	})
	httputil.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	if err := h.Store.DeleteProject(r.Context(), project.ID); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete project", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: "project.deleted", ResourceType: "project", ResourceID: project.ID,
		Metadata: map[string]any{"name": project.Name, "slug": project.Slug},
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "project_id": project.ID})
}
