package previewbranches

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Handler exposes RBAC-protected REST endpoints for Full-Stack PR Preview Branches.
type Handler struct {
	Store   store.Store
	Service *Service
}

type createBranchRequest struct {
	DatabaseID        string `json:"database_id"`
	PRNumber          int    `json:"pr_number"`
	GitBranch         string `json:"git_branch"`
	ParentBranch      string `json:"parent_branch"`
	PreviewURL        string `json:"preview_url"`
	AutoDeleteOnClose *bool  `json:"auto_delete_on_close"`
}

// List handles GET /api/v1/projects/{projectId}/preview-branches.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	branches, err := h.Store.ListPreviewDBBranches(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "list_failed", "failed to list preview database branches", nil)
		return
	}
	activeCount := 0
	for _, b := range branches {
		if b.Status == "ready" || b.Status == "provisioning" {
			activeCount++
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"branches":     branches,
		"total":        len(branches),
		"active_count": activeCount,
	})
}

// Create handles POST /api/v1/projects/{projectId}/preview-branches.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	project, err := h.Store.GetProject(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
		return
	}
	var req createBranchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	if req.PRNumber <= 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_pr_number", "pr_number must be a positive integer", nil)
		return
	}
	autoDelete := true
	if req.AutoDeleteOnClose != nil {
		autoDelete = *req.AutoDeleteOnClose
	}
	actorID := ""
	if u, ok := identity.CurrentUser(r.Context()); ok {
		actorID = u.ID
	}

	branch, err := h.Service.Create(r.Context(), CreateInput{
		Project:           project,
		DatabaseID:        strings.TrimSpace(req.DatabaseID),
		PRNumber:          req.PRNumber,
		GitBranch:         strings.TrimSpace(req.GitBranch),
		ParentBranch:      strings.TrimSpace(req.ParentBranch),
		PreviewURL:        strings.TrimSpace(req.PreviewURL),
		AutoDeleteOnClose: autoDelete,
		ActorID:           actorID,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "create_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"branch": branch,
	})
}

// Diff handles GET /api/v1/projects/{projectId}/preview-branches/{branchId}/diff.
func (h *Handler) Diff(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	branchID := r.PathValue("branchId")
	diff, err := h.Service.Diff(r.Context(), projectID, branchID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "preview branch not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "diff_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"diff": diff,
	})
}

// Reseed handles POST /api/v1/projects/{projectId}/preview-branches/{branchId}/reseed.
func (h *Handler) Reseed(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	branchID := r.PathValue("branchId")
	branch, err := h.Service.Reseed(r.Context(), projectID, branchID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "preview branch not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusBadRequest, "reseed_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"branch": branch,
	})
}

// Destroy handles DELETE /api/v1/projects/{projectId}/preview-branches/{branchId}.
func (h *Handler) Destroy(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	branchID := r.PathValue("branchId")
	branch, err := h.Service.Destroy(r.Context(), projectID, branchID, "Destroyed manually via PopDeploy API")
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "preview branch not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "destroy_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"branch": branch,
	})
}

// Events handles GET /api/v1/projects/{projectId}/preview-branches/{branchId}/events.
func (h *Handler) Events(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	branchID := r.PathValue("branchId")
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	if _, err := h.Store.GetPreviewDBBranch(r.Context(), projectID, branchID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "preview branch not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "lookup_failed", "failed to fetch preview branch", nil)
		return
	}
	events, err := h.Store.ListPreviewBranchEvents(r.Context(), projectID, branchID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "events_failed", "failed to list preview branch events", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"events": events,
	})
}
