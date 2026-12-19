package deployments

import (
	"context"

	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/regions"
	"net/http"
	"strings"
	"time"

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
	Store  store.Store
	Jobs   JobEnqueuer
	Obs    *observability.Hub
	Events EventEmitter
	// Batch 6: Cloudflare Workers/Pages adapter (stub by default).
	Adapter DeployAdapter
}

func (h *Handler) adapterMode() string {
	if h.Adapter == nil {
		return "none"
	}
	return h.Adapter.Mode()
}

// EventEmitter receives deployment status-change events (implemented by webhooks.Dispatcher).
type EventEmitter interface {
	Emit(projectID, eventType string, data map[string]any)
}

func deploymentData(d domain.Deployment) map[string]any {
	return map[string]any{
		"deployment_id": d.ID, "status": d.Status, "target": d.Target, "environment": d.Environment,
		"branch": d.Branch, "commit_sha": d.CommitSHA, "preview_url": d.PreviewURL,
	}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	list, err := h.Store.ListDeployments(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list deployments", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deployments": list})
}

type createDeploymentRequest struct {
	Target        string `json:"target"`
	Environment   string `json:"environment"`
	Branch        string `json:"branch"`
	CommitSHA     string `json:"commit_sha"`
	CommitMessage string `json:"commit_message"`
}

func randomSHA() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:7]
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req createDeploymentRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		target = "cloudflare-workers"
	}
	if target != "cloudflare-workers" && target != "cloudflare-pages" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target", "target must be cloudflare-workers or cloudflare-pages", nil)
		return
	}
	env := strings.TrimSpace(req.Environment)
	if env == "" {
		env = "production"
	}
	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		branch = "main"
	}
	sha := strings.TrimSpace(req.CommitSHA)
	if sha == "" {
		sha = randomSHA()
	}
	msg := strings.TrimSpace(req.CommitMessage)
	if msg == "" {
		msg = "Manual deployment triggered from ECO Console"
	}

	var previewURL string
	if target == "cloudflare-pages" {
		previewURL = fmt.Sprintf("https://%s.%s.pages.dev", strings.ReplaceAll(branch, "/", "-"), project.Slug)
	} else if env == "production" {
		previewURL = fmt.Sprintf("https://%s.eco.workers.dev", project.Slug)
	} else {
		previewURL = fmt.Sprintf("https://%s-%s.eco.workers.dev", sha, project.Slug)
	}

	now := time.Now().UTC()
	decision, _ := regions.RecommendPlacement(r.Context(), h.Store, project, "workers", "")
	dep, err := h.Store.CreateDeployment(r.Context(), domain.Deployment{
		ProjectID: project.ID, Target: target, Environment: env, Branch: branch,
		CommitSHA: sha, CommitMessage: msg, PreviewURL: previewURL, Status: "queued",
		CreatedBy: actor.ID, CreatedAt: now,
		PlacedRegion: decision.SelectedRegion, PlacementReason: decision.Reason,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create deployment", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "deployment.created", ResourceType: "deployment", ResourceID: dep.ID,
		Metadata: map[string]any{"target": target, "branch": branch, "commit_sha": sha},
	})
	h.Obs.Log("info", "deployments", project.ID, httputil.RequestID(r.Context()), "deployment "+dep.ID+" queued ("+dep.Target+", "+dep.Branch+")", map[string]any{"deployment_id": dep.ID})
	if h.Events != nil {
		h.Events.Emit(project.ID, "deployment.queued", deploymentData(dep))
	}
	if h.Jobs != nil {
		jobID, _ := h.Jobs.Enqueue(r.Context(), project.ID, "eco.jobs.deployments", "deployment.build", dep.ID, map[string]any{"target": target, "branch": branch, "adapter_mode": h.adapterMode()})
		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{
			"adapter_mode": h.adapterMode(),
			"id":           dep.ID, "project_id": dep.ProjectID, "target": dep.Target, "environment": dep.Environment,
			"branch": dep.Branch, "commit_sha": dep.CommitSHA, "commit_message": dep.CommitMessage,
			"preview_url": dep.PreviewURL, "status": dep.Status, "created_by": dep.CreatedBy,
			"created_at": dep.CreatedAt, "job_id": jobID,
		})
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, dep)
}

func (h *Handler) Rollback(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	dep, err := h.Store.GetDeployment(r.Context(), project.ID, r.PathValue("deploymentId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "deployment_not_found", "deployment not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load deployment", nil)
		return
	}
	var rollback *DeployResult
	if h.Adapter != nil {
		res, rerr := h.Adapter.Rollback(r.Context(), RollbackRequest{ProjectSlug: project.Slug, DeploymentID: dep.ID, Target: dep.Target})
		if rerr != nil {
			status := http.StatusBadGateway
			code := "cloudflare_rollback_failed"
			if errors.Is(rerr, ErrDeployCredentialsMissing) {
				status = http.StatusServiceUnavailable
				code = "cloudflare_credentials_missing"
			}
			httputil.WriteError(w, r, status, code, "rollback via Cloudflare adapter failed: "+rerr.Error(), nil)
			return
		}
		rollback = &res
	}
	now := time.Now().UTC()
	dep.Status = "rolled_back"
	dep.FinishedAt = &now
	updated, err := h.Store.UpdateDeployment(r.Context(), dep)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to rollback deployment", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ActorID: actor.ID, Action: "deployment.rolled_back", ResourceType: "deployment", ResourceID: dep.ID,
	})
	h.Obs.Log("warn", "deployments", project.ID, httputil.RequestID(r.Context()), "deployment "+dep.ID+" rolled back", map[string]any{"deployment_id": dep.ID})
	if h.Events != nil {
		h.Events.Emit(project.ID, "deployment.rolled_back", deploymentData(updated))
	}
	if rollback != nil {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"id": updated.ID, "project_id": updated.ProjectID, "target": updated.Target, "environment": updated.Environment,
			"branch": updated.Branch, "commit_sha": updated.CommitSHA, "commit_message": updated.CommitMessage,
			"preview_url": updated.PreviewURL, "status": updated.Status, "created_by": updated.CreatedBy,
			"created_at": updated.CreatedAt, "finished_at": updated.FinishedAt,
			"adapter_mode": h.adapterMode(), "cloudflare_rollback": rollback,
		})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, updated)
}
