// Package gitint implements Git repository integration and PR preview environments.
package gitint

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/metering"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/webhooks"
)

type Handler struct {
	Store    store.Store
	Obs      *observability.Hub
	Webhooks *webhooks.Dispatcher
	Metering *metering.Recorder
}

func generateWebhookSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return "whsec_git_" + hex.EncodeToString(b)
}

func ComputeSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func verifySignature(secret string, body []byte, header string) bool {
	header = strings.TrimSpace(header)
	if header == "" || secret == "" {
		return false
	}
	expected := ComputeSignature(secret, body)
	if !strings.HasPrefix(strings.ToLower(header), "sha256=") {
		header = "sha256=" + header
	}
	return hmac.Equal([]byte(strings.ToLower(header)), []byte(strings.ToLower(expected)))
}

// Get: GET /api/v1/projects/{projectId}/git (viewer+)
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	gc, err := h.Store.GetGitConnection(r.Context(), project.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"connected":   false,
				"connection":  nil,
				"webhook_url": "/api/v1/webhooks/git/" + project.ID,
			})
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load git connection", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"connected":   true,
		"connection":  gc,
		"webhook_url": "/api/v1/webhooks/git/" + project.ID,
	})
}

type upsertGitRequest struct {
	Provider      string `json:"provider"`
	RepoOwner     string `json:"repo_owner"`
	RepoName      string `json:"repo_name"`
	DefaultBranch string `json:"default_branch"`
	WebhookSecret string `json:"webhook_secret,omitempty"`
	AutoDeploy    *bool  `json:"auto_deploy,omitempty"`
	PRPreviews    *bool  `json:"pr_previews,omitempty"`
}

// Upsert: PUT /api/v1/projects/{projectId}/git (admin+)
func (h *Handler) Upsert(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req upsertGitRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = "github"
	}
	if provider != "github" && provider != "gitlab" && provider != "origin" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_provider", "provider must be github, gitlab, or origin", nil)
		return
	}
	owner := strings.TrimSpace(req.RepoOwner)
	name := strings.TrimSpace(req.RepoName)
	if owner == "" || name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_repo", "repo_owner and repo_name are required", nil)
		return
	}
	branch := strings.TrimSpace(req.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	autoDeploy := true
	if req.AutoDeploy != nil {
		autoDeploy = *req.AutoDeploy
	}
	prPreviews := true
	if req.PRPreviews != nil {
		prPreviews = *req.PRPreviews
	}

	_, existingErr := h.Store.GetGitConnection(r.Context(), project.ID)
	isNew := errors.Is(existingErr, store.ErrNotFound)

	secret := strings.TrimSpace(req.WebhookSecret)
	revealSecret := ""
	if isNew && secret == "" {
		secret = generateWebhookSecret()
		revealSecret = secret
	} else if secret != "" {
		revealSecret = secret
	}

	saved, err := h.Store.UpsertGitConnection(r.Context(), domain.GitConnection{
		ProjectID:     project.ID,
		Provider:      provider,
		RepoOwner:     owner,
		RepoName:      name,
		DefaultBranch: branch,
		WebhookSecret: secret,
		AutoDeploy:    autoDeploy,
		PRPreviews:    prPreviews,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save git connection", nil)
		return
	}

	action := "git.updated"
	if isNew {
		action = "git.connected"
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: action, ResourceType: "git_connection", ResourceID: saved.ID,
		Summary:  fmt.Sprintf("%s %s/%s (%s)", action, saved.RepoOwner, saved.RepoName, saved.Provider),
		Metadata: map[string]any{"provider": saved.Provider, "repo": saved.RepoOwner + "/" + saved.RepoName, "default_branch": saved.DefaultBranch, "auto_deploy": saved.AutoDeploy, "pr_previews": saved.PRPreviews},
	})
	h.Obs.Log("info", "git", project.ID, httputil.RequestID(r.Context()), action+" "+saved.RepoOwner+"/"+saved.RepoName, nil)

	resp := map[string]any{
		"connected":   true,
		"connection":  saved,
		"webhook_url": "/api/v1/webhooks/git/" + project.ID,
	}
	if revealSecret != "" {
		resp["webhook_secret"] = revealSecret
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// Delete: DELETE /api/v1/projects/{projectId}/git (admin+)
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	if err := h.Store.DeleteGitConnection(r.Context(), project.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "git_not_connected", "no git repository is connected to this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to disconnect git repository", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "git.disconnected", ResourceType: "git_connection", ResourceID: project.ID,
		Summary: "disconnected git repository from project " + project.Slug,
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"disconnected": true, "project_id": project.ID})
}

// ListPreviews: GET /api/v1/projects/{projectId}/previews (viewer+)
func (h *Handler) ListPreviews(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	previews, err := h.Store.ListPreviewDeployments(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list preview deployments", nil)
		return
	}
	active, archived := 0, 0
	for _, p := range previews {
		if p.Status == "archived" {
			archived++
		} else {
			active++
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"previews":       previews,
		"count":          len(previews),
		"active_count":   active,
		"archived_count": archived,
	})
}

type gitWebhookPayload struct {
	Event         string `json:"event"`
	Ref           string `json:"ref"`
	Branch        string `json:"branch"`
	Action        string `json:"action"`
	CommitSHA     string `json:"commit_sha"`
	After         string `json:"after"`
	CommitMessage string `json:"commit_message"`
	Sender        string `json:"sender"`
	PRNumber      int    `json:"pr_number"`
	Number        int    `json:"number"`
	PullRequest   *struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Head   struct {
			Ref string `json:"ref"`
			SHA string `json:"sha"`
		} `json:"head"`
	} `json:"pull_request,omitempty"`
}

// Webhook: POST /api/v1/webhooks/git/{projectId} (public, HMAC-SHA256 authenticated)
func (h *Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	project, err := h.Store.GetProject(r.Context(), projectID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load project", nil)
		return
	}
	gc, err := h.Store.GetGitConnection(r.Context(), project.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "git_not_connected", "no git repository is connected to this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load git connection", nil)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "read_error", "failed to read webhook payload", nil)
		return
	}
	sig := r.Header.Get("X-Hub-Signature-256")
	if sig == "" {
		sig = r.Header.Get("X-Eco-Git-Signature")
	}
	if !verifySignature(gc.WebhookSecret, body, sig) {
		h.Obs.Log("warn", "git", project.ID, httputil.RequestID(r.Context()), "rejected git webhook with invalid HMAC signature", nil)
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_signature", "invalid or missing webhook HMAC-SHA256 signature", nil)
		return
	}

	var payload gitWebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid webhook JSON payload", nil)
		return
	}
	event := strings.ToLower(strings.TrimSpace(r.Header.Get("X-GitHub-Event")))
	if event == "" {
		event = strings.ToLower(strings.TrimSpace(r.Header.Get("X-Eco-Git-Event")))
	}
	if event == "" {
		event = strings.ToLower(strings.TrimSpace(payload.Event))
	}

	now := time.Now().UTC()
	gc.LastSyncAt = &now
	_, _ = h.Store.UpsertGitConnection(r.Context(), gc)

	switch event {
	case "push":
		branch := strings.TrimSpace(payload.Branch)
		if branch == "" && payload.Ref != "" {
			branch = strings.TrimPrefix(payload.Ref, "refs/heads/")
		}
		if branch == "" {
			branch = gc.DefaultBranch
		}
		if !gc.AutoDeploy || branch != gc.DefaultBranch {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"handled": false, "event": "push", "reason": "branch does not match default_branch or auto_deploy is disabled",
				"branch": branch, "default_branch": gc.DefaultBranch,
			})
			return
		}
		sha := firstNonEmpty(payload.CommitSHA, payload.After, shortRandHex())
		msg := firstNonEmpty(payload.CommitMessage, "Git push to "+branch)
		dep, err := h.Store.CreateDeployment(r.Context(), domain.Deployment{
			ProjectID:     project.ID,
			Target:        "cloudflare-workers",
			Environment:   "production",
			Branch:        branch,
			CommitSHA:     sha,
			CommitMessage: msg,
			PreviewURL:    fmt.Sprintf("https://%s.workers.dev", project.Slug),
			Status:        "ready",
			CreatedBy:     "git:" + gc.Provider,
			CreatedAt:     now,
			FinishedAt:    &now,
			IsPreview:     false,
		})
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create push deployment", nil)
			return
		}
		h.Metering.Record(r.Context(), project.OrgID, project.ID, metering.MeterDeploymentTriggered, 1, "count", map[string]any{"source": "git_push", "deployment_id": dep.ID})
		if h.Webhooks != nil {
			h.Webhooks.Emit(project.ID, "deployment.created", map[string]any{"deployment_id": dep.ID, "environment": dep.Environment, "branch": dep.Branch, "source": "git_push"})
		}
		httputil.WriteJSON(w, http.StatusCreated, map[string]any{"handled": true, "event": "push", "action": "deployed", "deployment": dep})

	case "pull_request":
		action := strings.ToLower(strings.TrimSpace(payload.Action))
		prNum := payload.PRNumber
		if prNum == 0 {
			prNum = payload.Number
		}
		if prNum == 0 && payload.PullRequest != nil {
			prNum = payload.PullRequest.Number
		}
		if prNum <= 0 {
			httputil.WriteError(w, r, http.StatusBadRequest, "missing_pr_number", "pull_request event requires pr_number", nil)
			return
		}
		switch action {
		case "opened", "synchronize", "reopened":
			if !gc.PRPreviews {
				httputil.WriteJSON(w, http.StatusOK, map[string]any{"handled": false, "event": "pull_request", "reason": "pr_previews disabled"})
				return
			}
			branch := payload.Branch
			sha := payload.CommitSHA
			msg := payload.CommitMessage
			if payload.PullRequest != nil {
				if branch == "" {
					branch = payload.PullRequest.Head.Ref
				}
				if sha == "" {
					sha = payload.PullRequest.Head.SHA
				}
				if msg == "" {
					msg = payload.PullRequest.Title
				}
			}
			branch = firstNonEmpty(branch, fmt.Sprintf("pr-%d", prNum))
			sha = firstNonEmpty(sha, shortRandHex())
			msg = firstNonEmpty(msg, fmt.Sprintf("PR #%d preview", prNum))
			numCopy := prNum
			dep, err := h.Store.CreateDeployment(r.Context(), domain.Deployment{
				ProjectID:     project.ID,
				Target:        "cloudflare-pages",
				Environment:   "preview",
				Branch:        branch,
				CommitSHA:     sha,
				CommitMessage: msg,
				PreviewURL:    fmt.Sprintf("https://pr-%d-%s.pages.dev", prNum, project.Slug),
				Status:        "ready",
				CreatedBy:     "git:" + gc.Provider,
				CreatedAt:     now,
				FinishedAt:    &now,
				PRNumber:      &numCopy,
				IsPreview:     true,
			})
			if err != nil {
				httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create preview deployment", nil)
				return
			}
			h.Metering.Record(r.Context(), project.OrgID, project.ID, metering.MeterDeploymentPreviewCreated, 1, "count", map[string]any{"pr_number": prNum, "deployment_id": dep.ID})
			if h.Webhooks != nil {
				h.Webhooks.Emit(project.ID, "deployment.created", map[string]any{"deployment_id": dep.ID, "environment": "preview", "is_preview": true, "pr_number": prNum, "preview_url": dep.PreviewURL})
			}
			h.Obs.Log("info", "git", project.ID, httputil.RequestID(r.Context()), fmt.Sprintf("created PR #%d preview %s", prNum, dep.PreviewURL), map[string]any{"deployment_id": dep.ID, "pr_number": prNum})
			httputil.WriteJSON(w, http.StatusCreated, map[string]any{"handled": true, "event": "pull_request", "action": "preview_created", "deployment": dep})

		case "closed":
			archived, err := h.Store.ArchivePRPreviews(r.Context(), project.ID, prNum)
			if err != nil {
				httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to archive preview deployments", nil)
				return
			}
			h.Obs.Log("info", "git", project.ID, httputil.RequestID(r.Context()), fmt.Sprintf("archived %d preview(s) for PR #%d", archived, prNum), map[string]any{"pr_number": prNum, "archived_count": archived})
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"handled": true, "event": "pull_request", "action": "archived", "pr_number": prNum, "archived_count": archived})

		default:
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"handled": false, "event": "pull_request", "action": action, "reason": "ignored action"})
		}

	default:
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"handled": false, "event": event, "reason": "unsupported git webhook event"})
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func shortRandHex() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
