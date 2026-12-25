package upgrades

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// JobEnqueuer publishes background jobs (implemented by jobs.Manager).
type JobEnqueuer interface {
	Enqueue(ctx context.Context, projectID, subject, jobType, resourceID string, payload map[string]any) (string, error)
}

type Handler struct {
	Store   store.Store
	Engine  *Engine
	Jobs    JobEnqueuer
	Subject string
}

func (h *Handler) ListReleases(w http.ResponseWriter, r *http.Request) {
	releases, err := h.Store.ListUpgradeReleases(r.Context())
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list releases", nil)
		return
	}
	enriched := EnrichReleases(releases)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"releases": enriched, "count": len(enriched)})
}

func (h *Handler) ListProjectUpgrades(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	runs, err := h.Store.ListUpgradeRuns(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list upgrade runs", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID, "current_version": project.PlatformVersion, "runs": runs,
	})
}

func loadRelease(h *Handler, w http.ResponseWriter, r *http.Request, version string) (domain.UpgradeRelease, bool) {
	release, err := h.Store.GetUpgradeRelease(r.Context(), version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "release_not_found", "upgrade release not found", nil)
			return release, false
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load release", nil)
		return release, false
	}
	return release, true
}

type preflightRequest struct {
	TargetVersion string `json:"target_version"`
}

func (h *Handler) Preflight(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var req preflightRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	version := strings.TrimSpace(req.TargetVersion)
	if version == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "target_version is required", nil)
		return
	}
	release, ok := loadRelease(h, w, r, version)
	if !ok {
		return
	}
	result, err := h.Engine.Preflight(r.Context(), project, release)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "preflight_error", "failed to run upgrade preflight check", nil)
		return
	}
	// Batch 9: record the preflight in the audit trail so onboarding / compliance
	// views can see that an upgrade preflight was actually executed.
	actor, _ := identity.CurrentUser(r.Context())
	failed := 0
	for _, c := range result.Checks {
		if c.Status == "failed" || c.Status == "blocked" {
			failed++
		}
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: "upgrade.preflight", ResourceType: "upgrade_preflight", ResourceID: project.ID,
		Metadata: map[string]any{"from": result.CurrentVersion, "to": result.TargetVersion, "compatible": result.Compatible, "checks": len(result.Checks), "failed_checks": failed},
	})
	httputil.WriteJSON(w, http.StatusOK, result)
}

type applyRequest struct {
	TargetVersion string `json:"target_version"`
	Strategy      string `json:"strategy"`
	AutoAdvance   *bool  `json:"auto_advance"`
}

func (h *Handler) Apply(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req applyRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	version := strings.TrimSpace(req.TargetVersion)
	if version == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "target_version is required", nil)
		return
	}
	strategy := strings.ToLower(strings.TrimSpace(req.Strategy))
	if strategy == "" {
		strategy = "blue-green"
	}
	if strategy != "blue-green" && strategy != "canary" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_strategy", "strategy must be blue-green or canary", nil)
		return
	}
	release, ok := loadRelease(h, w, r, version)
	if !ok {
		return
	}
	autoAdvance := true
	if req.AutoAdvance != nil {
		autoAdvance = *req.AutoAdvance
	}
	run, err := h.Engine.Start(r.Context(), project, release, strategy, actor.ID, autoAdvance)
	if err != nil {
		switch {
		case errors.Is(err, ErrRunActive):
			httputil.WriteError(w, r, http.StatusConflict, "upgrade_run_active", err.Error(), nil)
		case errors.Is(err, ErrIncompatible):
			httputil.WriteError(w, r, http.StatusConflict, "upgrade_incompatible", err.Error(), nil)
		default:
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to start upgrade run", nil)
		}
		return
	}
	if h.Jobs != nil {
		jobID, err := h.Jobs.Enqueue(r.Context(), project.ID, h.Subject, "upgrade.apply", run.ID, map[string]any{"strategy": strategy})
		if err == nil {
			run.JobID = jobID
			run, _ = h.Store.UpdateUpgradeRun(r.Context(), run)
		}
	} else {
		go func() { _ = h.Engine.Execute(context.Background(), project.ID, run.ID) }()
	}
	httputil.WriteJSON(w, http.StatusAccepted, run)
}

func (h *Handler) GetRun(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	run, err := h.Store.GetUpgradeRun(r.Context(), project.ID, r.PathValue("runId"))
	if err != nil {
		writeRunErr(w, r, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func writeRunErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		httputil.WriteError(w, r, http.StatusNotFound, "upgrade_run_not_found", "upgrade run not found", nil)
	case errors.Is(err, ErrAlreadyRolled):
		httputil.WriteError(w, r, http.StatusConflict, "already_rolled_back", err.Error(), nil)
	case errors.Is(err, ErrInvalidState):
		httputil.WriteError(w, r, http.StatusConflict, "invalid_run_state", err.Error(), nil)
	default:
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "upgrade run operation failed", nil)
	}
}

func (h *Handler) Pause(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	run, err := h.Engine.Pause(r.Context(), project.ID, r.PathValue("runId"))
	if err != nil {
		writeRunErr(w, r, err)
		return
	}
	h.auditRun(r, project, "upgrade.pause_requested", run)
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) Advance(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	run, err := h.Engine.Advance(r.Context(), project.ID, r.PathValue("runId"))
	if err != nil {
		writeRunErr(w, r, err)
		return
	}
	h.auditRun(r, project, "upgrade.advance_requested", run)
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) Rollback(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	run, err := h.Engine.Rollback(r.Context(), project.ID, r.PathValue("runId"), actor.ID)
	if err != nil {
		writeRunErr(w, r, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) auditRun(r *http.Request, project domain.Project, action string, run domain.UpgradeRun) {
	actor, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: action, ResourceType: "upgrade_run", ResourceID: run.ID,
		Metadata: map[string]any{"status": run.Status, "stage": run.CurrentStage, "traffic_percent": run.TrafficPercent, "to": run.ToVersion},
	})
}
