package builds

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var allowedFrameworks = map[string]bool{
	"auto":              true,
	"nextjs":            true,
	"vite":              true,
	"astro":             true,
	"hono":              true,
	"cloudflare-worker": true,
	"node-api":          true,
	"static":            true,
}

type Handler struct {
	Store  store.Store
	Runner *Runner
	Quotas *billing.QuotaGuard
}

// GetConfig handles GET /api/v1/projects/{projectId}/build-config (RoleViewer+).
func (h *Handler) GetConfig(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	cfg, err := h.Store.GetBuildConfig(r.Context(), project.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			cfg = domain.DefaultBuildConfig(project.ID)
		} else {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load build config", nil)
			return
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"config": cfg})
}

type updateConfigRequest struct {
	Framework         string `json:"framework"`
	RootDirectory     string `json:"root_directory"`
	InstallCommand    string `json:"install_command"`
	BuildCommand      string `json:"build_command"`
	OutputDirectory   string `json:"output_directory"`
	EntryFile         string `json:"entry_file"`
	NodeVersion       string `json:"node_version"`
	AutoDetect        *bool  `json:"auto_detect"`
	PRCommentsEnabled *bool  `json:"pr_comments_enabled"`
}

// UpdateConfig handles PUT /api/v1/projects/{projectId}/build-config (RoleDeveloper+).
func (h *Handler) UpdateConfig(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())

	var req updateConfigRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}

	fw := strings.ToLower(strings.TrimSpace(req.Framework))
	if fw == "" {
		fw = "auto"
	}
	if !allowedFrameworks[fw] {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_framework", "unsupported framework: "+fw, nil)
		return
	}

	cleanRoot, err := ValidateRootDirectory(req.RootDirectory)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_root_directory", err.Error(), nil)
		return
	}

	autoDetect := true
	if req.AutoDetect != nil {
		autoDetect = *req.AutoDetect
	}
	prComments := true
	if req.PRCommentsEnabled != nil {
		prComments = *req.PRCommentsEnabled
	}
	nodeVer := strings.TrimSpace(req.NodeVersion)
	if nodeVer == "" {
		nodeVer = "20"
	}

	saved, err := h.Store.UpsertBuildConfig(r.Context(), domain.ProjectBuildConfig{
		ProjectID:         project.ID,
		Framework:         fw,
		RootDirectory:     cleanRoot,
		InstallCommand:    strings.TrimSpace(req.InstallCommand),
		BuildCommand:      strings.TrimSpace(req.BuildCommand),
		OutputDirectory:   strings.TrimSpace(req.OutputDirectory),
		EntryFile:         strings.TrimSpace(req.EntryFile),
		NodeVersion:       nodeVer,
		AutoDetect:        autoDetect,
		PRCommentsEnabled: prComments,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save build config", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "build.config_updated", ResourceType: "project_build_config", ResourceID: project.ID,
		Summary: fmt.Sprintf("updated build config (framework=%s, root=%q)", saved.Framework, saved.RootDirectory),
	})

	httputil.WriteJSON(w, http.StatusOK, map[string]any{"config": saved})
}

// ListBuilds handles GET /api/v1/projects/{projectId}/builds (RoleViewer+).
func (h *Handler) ListBuilds(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	limit := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	runs, err := h.Store.ListBuildRuns(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list build runs", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"builds": runs, "count": len(runs)})
}

type triggerBuildRequest struct {
	RepoURL       string `json:"repo_url"`
	Branch        string `json:"branch"`
	CommitSHA     string `json:"commit_sha"`
	PRNumber      int    `json:"pr_number"`
	TriggerSource string `json:"trigger_source"`
	InlineStarter bool   `json:"inline_starter"`
}

// TriggerBuild handles POST /api/v1/projects/{projectId}/builds (RoleDeveloper+).
func (h *Handler) TriggerBuild(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())

	if h.Quotas != nil && !h.Quotas.CheckProject(w, r, project, "deployments_today") {
		return
	}

	var req triggerBuildRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := httputil.DecodeJSON(r, &req); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
			return
		}
	}
	if req.PRNumber < 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_pr_number", "pr_number must be >= 0", nil)
		return
	}

	run, err := h.Runner.Trigger(r.Context(), TriggerRequest{
		Project:       project,
		ActorID:       actor.ID,
		ActorEmail:    actor.Email,
		RepoURL:       req.RepoURL,
		Branch:        req.Branch,
		CommitSHA:     req.CommitSHA,
		PRNumber:      req.PRNumber,
		TriggerSource: firstNonEmpty(req.TriggerSource, "manual"),
		InlineStarter: req.InlineStarter,
	})
	if err != nil {
		if errors.Is(err, ErrInvalidBuildInput) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_build_input", err.Error(), nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "build_trigger_failed", err.Error(), nil)
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"build": run})
}

// GetBuild handles GET /api/v1/projects/{projectId}/builds/{buildId} (RoleViewer+).
func (h *Handler) GetBuild(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	buildID := r.PathValue("buildId")
	run, err := h.Store.GetBuildRun(r.Context(), buildID)
	if err != nil || run.ProjectID != project.ID {
		httputil.WriteError(w, r, http.StatusNotFound, "build_not_found", "build run not found", nil)
		return
	}
	logs, err := h.Store.ListBuildLogs(r.Context(), run.ID, 2000)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load build logs", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"build": run, "logs": logs})
}

func isTerminalStatus(status string) bool {
	return status == "succeeded" || status == "failed" || status == "cancelled"
}

func writeBuildSSE(w http.ResponseWriter, flusher http.Flusher, eventName string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, raw); err != nil {
		return err
	}
	if flusher != nil {
		flusher.Flush()
	}
	return nil
}

// StreamBuildLogs handles GET /api/v1/projects/{projectId}/builds/{buildId}/logs/stream (SSE, RoleViewer+).
func (h *Handler) StreamBuildLogs(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	buildID := r.PathValue("buildId")
	run, err := h.Store.GetBuildRun(r.Context(), buildID)
	if err != nil || run.ProjectID != project.ID {
		httputil.WriteError(w, r, http.StatusNotFound, "build_not_found", "build run not found", nil)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	httputil.ClearStreamDeadlines(w)
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}

	// Subscribe BEFORE loading historical logs so no line is missed between history and live stream.
	subCh, unsub := h.Runner.Broker.Subscribe(run.ID)
	defer unsub()

	_ = writeBuildSSE(w, flusher, "connected", map[string]any{
		"build_id":     run.ID,
		"project_id":   project.ID,
		"connected_at": time.Now().UTC(),
	})

	lastSeq := 0
	if hist, err := h.Store.ListBuildLogs(r.Context(), run.ID, 2000); err == nil {
		for _, entry := range hist {
			if err := writeBuildSSE(w, flusher, "log", entry); err != nil {
				return
			}
			if entry.Seq > lastSeq {
				lastSeq = entry.Seq
			}
		}
	}

	// Reload build status after loading history in case it finished while subscribing.
	if latest, err := h.Store.GetBuildRun(r.Context(), run.ID); err == nil {
		run = latest
	}
	_ = writeBuildSSE(w, flusher, "status", run)
	if isTerminalStatus(run.Status) {
		_ = writeBuildSSE(w, flusher, "done", run)
		return
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprintf(w, ": heartbeat %d\n\n", time.Now().UTC().Unix()); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		case ev := <-subCh:
			switch ev.Type {
			case "log":
				if ev.Log != nil && ev.Log.Seq > lastSeq {
					lastSeq = ev.Log.Seq
					if err := writeBuildSSE(w, flusher, "log", ev.Log); err != nil {
						return
					}
				}
			case "status":
				if ev.Build != nil {
					if err := writeBuildSSE(w, flusher, "status", ev.Build); err != nil {
						return
					}
				}
			case "done":
				if ev.Build != nil {
					_ = writeBuildSSE(w, flusher, "done", ev.Build)
				}
				return
			}
		}
	}
}
