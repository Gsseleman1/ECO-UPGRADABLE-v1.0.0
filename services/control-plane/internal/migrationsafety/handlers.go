package migrationsafety

import (
	"errors"
	"net/http"

	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store   store.Store
	Service *Service
}

func (h *Handler) svc() *Service {
	if h.Service == nil {
		h.Service = &Service{Store: h.Store}
	}
	return h.Service
}

func (h *Handler) ListRuns(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	runs, err := h.Store.ListMigrationSafetyRuns(r.Context(), project.ID, 50)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "list_migrations_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"runs":  runs,
		"count": len(runs),
	})
}

func (h *Handler) StartRun(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req StartRunInput
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	req.OrgID = project.OrgID
	req.ProjectID = project.ID
	req.CreatedBy = actor.Email
	run, err := h.svc().StartAndDiscover(r.Context(), req)
	if err != nil {
		if errors.Is(err, ErrInvalidSourceMode) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_source_mode", err.Error(), nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "migration_discover_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, run)
}

func (h *Handler) PlanRun(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	runID := r.PathValue("runId")
	run, err := h.svc().GeneratePlan(r.Context(), project.ID, runID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "migration_run_not_found", "migration run not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "migration_plan_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) RehearseRun(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	runID := r.PathValue("runId")
	var req RehearseInput
	if r.ContentLength > 0 {
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
			return
		}
	}
	run, err := h.svc().Rehearse(r.Context(), project.ID, runID, req)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "migration_run_not_found", "migration run not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "migration_rehearse_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) ApproveCutover(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	runID := r.PathValue("runId")
	run, err := h.svc().ApproveCutover(r.Context(), project.ID, runID, actor.Email)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			httputil.WriteError(w, r, http.StatusNotFound, "migration_run_not_found", "migration run not found", nil)
		case errors.Is(err, ErrParityNotPassed):
			httputil.WriteError(w, r, http.StatusConflict, "parity_not_passed", err.Error(), nil)
		default:
			httputil.WriteError(w, r, http.StatusInternalServerError, "approve_cutover_failed", err.Error(), nil)
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) Cutover(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	runID := r.PathValue("runId")
	run, err := h.svc().ExecuteCutover(r.Context(), project.ID, runID)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			httputil.WriteError(w, r, http.StatusNotFound, "migration_run_not_found", "migration run not found", nil)
		case errors.Is(err, ErrCutoverNotApproved):
			httputil.WriteError(w, r, http.StatusConflict, "cutover_not_approved", err.Error(), nil)
		case errors.Is(err, ErrCutoverExecutionFailed):
			httputil.WriteError(w, r, http.StatusUnprocessableEntity, "cutover_execution_failed", err.Error(), map[string]any{"run": run})
		default:
			httputil.WriteError(w, r, http.StatusInternalServerError, "cutover_failed", err.Error(), nil)
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) Rollback(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	runID := r.PathValue("runId")
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		_ = httputil.DecodeJSON(r, &req)
	}
	run, err := h.svc().Rollback(r.Context(), project.ID, runID, req.Reason)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "migration_run_not_found", "migration run not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "rollback_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) ExportBundle(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	runID := r.PathValue("runId")
	bundle, err := h.svc().ExportBundle(r.Context(), project.ID, runID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "migration_run_not_found", "migration run not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "export_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, bundle)
}
