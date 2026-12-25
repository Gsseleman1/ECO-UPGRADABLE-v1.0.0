// Package gitint implements Git repository integration, GitHub auto-deploy webhooks,
// delivery idempotency, and branch/PR preview environments.
package gitint

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/billing"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/metering"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/webhooks"
)

// SecretCipher encrypts and decrypts webhook secrets at rest (satisfied by *envvars.KeyRing).
type SecretCipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

// BuildTrigger launches an asynchronous Git-to-Build pipeline run (implemented by *builds.Runner).
type BuildTrigger interface {
	TriggerFromWebhook(ctx context.Context, project domain.Project, repoURL, branch, commitSHA string, prNumber int, triggerSource string) (domain.BuildRun, error)
}

// PreviewBranchTeardown cleans up isolated PR preview DB branches when a GitHub PR closes or merges.
type PreviewBranchTeardown interface {
	TeardownForPR(ctx context.Context, projectID string, prNumber int, merged bool) (int, error)
}

type Handler struct {
	Store            store.Store
	Obs              *observability.Hub
	Webhooks         *webhooks.Dispatcher
	Metering         *metering.Recorder
	Cipher           SecretCipher
	Quotas           *billing.QuotaGuard
	Jobs             *jobs.Manager
	Builds           BuildTrigger
	PreviewBranches  PreviewBranchTeardown
	APIPublicURL     string
	WorkersSubdomain string
	DeployMode       string
}

func generateWebhookSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return "whsec_git_" + hex.EncodeToString(b)
}

func secretPrefix(plain string) string {
	if len(plain) <= 12 {
		return plain
	}
	return plain[:12]
}

func (h *Handler) encryptSecret(plain string) (ciphertext, prefix string, err error) {
	prefix = secretPrefix(plain)
	if h.Cipher == nil || plain == "" {
		return plain, prefix, nil
	}
	ct, err := h.Cipher.Encrypt(plain)
	if err != nil {
		return "", "", err
	}
	return ct, prefix, nil
}

func (h *Handler) decryptSecret(gc domain.GitConnection) string {
	if gc.WebhookSecret == "" {
		return ""
	}
	if h.Cipher != nil {
		if plain, err := h.Cipher.Decrypt(gc.WebhookSecret); err == nil && plain != "" {
			return plain
		}
	}
	return gc.WebhookSecret
}

func (h *Handler) webhookURL(r *http.Request, projectID string) string {
	if base := strings.TrimRight(strings.TrimSpace(h.APIPublicURL), "/"); base != "" {
		return base + "/api/v1/webhooks/github/" + projectID
	}
	if r != nil && strings.TrimSpace(r.Host) != "" {
		scheme := "https"
		if proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); proto == "http" || proto == "https" {
			scheme = proto
		} else if r.TLS == nil && (strings.HasPrefix(r.Host, "localhost") || strings.HasPrefix(r.Host, "127.0.0.1")) {
			scheme = "http"
		}
		return scheme + "://" + r.Host + "/api/v1/webhooks/github/" + projectID
	}
	return "https://api.popdeploy.dev/api/v1/webhooks/github/" + projectID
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

var nonAlnumRe = regexp.MustCompile("[^a-z0-9]+")

// SanitizeBranchSlug produces a DNS-safe slug from a git branch name (e.g. "feat/new-ui" -> "feat-new-ui").
func SanitizeBranchSlug(branch string) string {
	s := strings.ToLower(strings.TrimSpace(branch))
	s = nonAlnumRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 32 {
		s = strings.Trim(s[:32], "-")
	}
	if s == "" {
		return "preview"
	}
	return s
}

func (h *Handler) productionURL(projectSlug string) string {
	sub := strings.TrimSpace(h.WorkersSubdomain)
	if sub != "" {
		return fmt.Sprintf("https://%s.%s.workers.dev", projectSlug, sub)
	}
	return fmt.Sprintf("https://%s.workers.dev", projectSlug)
}

func (h *Handler) branchPreviewURL(projectSlug, branch string) string {
	branchSlug := SanitizeBranchSlug(branch)
	sub := strings.TrimSpace(h.WorkersSubdomain)
	if sub != "" {
		return fmt.Sprintf("https://%s-pr-%s.%s.workers.dev", projectSlug, branchSlug, sub)
	}
	return fmt.Sprintf("https://%s-pr-%s.workers.dev", projectSlug, branchSlug)
}

// Get: GET /api/v1/projects/{projectId}/git (viewer+)
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	url := h.webhookURL(r, project.ID)
	gc, err := h.Store.GetGitConnection(r.Context(), project.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"connected":   false,
				"connection":  nil,
				"webhook_url": url,
			})
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load git connection", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"connected":   true,
		"connection":  gc,
		"webhook_url": url,
	})
}

type upsertGitRequest struct {
	Provider              string `json:"provider"`
	RepoOwner             string `json:"repo_owner"`
	RepoName              string `json:"repo_name"`
	DefaultBranch         string `json:"default_branch"`
	ProductionBranch      string `json:"production_branch"`
	WebhookSecret         string `json:"webhook_secret,omitempty"`
	AutoDeploy            *bool  `json:"auto_deploy,omitempty"`
	AutoDeployEnabled     *bool  `json:"auto_deploy_enabled,omitempty"`
	PRPreviews            *bool  `json:"pr_previews,omitempty"`
	PreviewDeploysEnabled *bool  `json:"preview_deploys_enabled,omitempty"`
}

// Upsert: PUT /api/v1/projects/{projectId}/git (developer+)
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
	branch := firstNonEmpty(req.ProductionBranch, req.DefaultBranch, "main")
	autoDeploy := true
	if req.AutoDeployEnabled != nil {
		autoDeploy = *req.AutoDeployEnabled
	} else if req.AutoDeploy != nil {
		autoDeploy = *req.AutoDeploy
	}
	previewDeploys := true
	if req.PreviewDeploysEnabled != nil {
		previewDeploys = *req.PreviewDeploysEnabled
	} else if req.PRPreviews != nil {
		previewDeploys = *req.PRPreviews
	}

	_, existingErr := h.Store.GetGitConnection(r.Context(), project.ID)
	isNew := errors.Is(existingErr, store.ErrNotFound)

	plainSecret := strings.TrimSpace(req.WebhookSecret)
	revealSecret := ""
	if isNew && plainSecret == "" {
		plainSecret = generateWebhookSecret()
		revealSecret = plainSecret
	} else if plainSecret != "" {
		revealSecret = plainSecret
	}

	var encryptedSecret, prefix string
	if plainSecret != "" {
		var err error
		encryptedSecret, prefix, err = h.encryptSecret(plainSecret)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "encryption_error", "failed to encrypt webhook secret", nil)
			return
		}
	}

	saved, err := h.Store.UpsertGitConnection(r.Context(), domain.GitConnection{
		ProjectID:             project.ID,
		OrgID:                 project.OrgID,
		Provider:              provider,
		RepoOwner:             owner,
		RepoName:              name,
		DefaultBranch:         branch,
		ProductionBranch:      branch,
		WebhookSecret:         encryptedSecret,
		WebhookSecretPrefix:   prefix,
		AutoDeploy:            autoDeploy,
		AutoDeployEnabled:     autoDeploy,
		PRPreviews:            previewDeploys,
		PreviewDeploysEnabled: previewDeploys,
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
		Summary: fmt.Sprintf("%s %s/%s (%s)", action, saved.RepoOwner, saved.RepoName, saved.Provider),
		Metadata: map[string]any{
			"provider":                saved.Provider,
			"repo":                    saved.RepoOwner + "/" + saved.RepoName,
			"production_branch":       saved.ProductionBranch,
			"auto_deploy_enabled":     saved.AutoDeployEnabled,
			"preview_deploys_enabled": saved.PreviewDeploysEnabled,
		},
	})
	if h.Obs != nil {
		h.Obs.Log("info", "git", project.ID, httputil.RequestID(r.Context()), action+" "+saved.RepoOwner+"/"+saved.RepoName, nil)
	}

	resp := map[string]any{
		"connected":   true,
		"connection":  saved,
		"webhook_url": h.webhookURL(r, project.ID),
	}
	if revealSecret != "" {
		resp["webhook_secret"] = revealSecret
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// RotateSecret: POST /api/v1/projects/{projectId}/git/rotate-secret (developer+)
func (h *Handler) RotateSecret(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	gc, err := h.Store.GetGitConnection(r.Context(), project.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "git_not_connected", "no git repository is connected to this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load git connection", nil)
		return
	}
	newSecret := generateWebhookSecret()
	ct, prefix, err := h.encryptSecret(newSecret)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "encryption_error", "failed to encrypt webhook secret", nil)
		return
	}
	gc.WebhookSecret = ct
	gc.WebhookSecretPrefix = prefix
	gc.WebhookSecretMasked = prefix + "••••••••"
	saved, err := h.Store.UpsertGitConnection(r.Context(), gc)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to rotate webhook secret", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "git.secret_rotated", ResourceType: "git_connection", ResourceID: saved.ID,
		Summary: fmt.Sprintf("rotated GitHub webhook secret for %s/%s", saved.RepoOwner, saved.RepoName),
	})
	if h.Obs != nil {
		h.Obs.Log("info", "git", project.ID, httputil.RequestID(r.Context()), "git.secret_rotated "+saved.RepoOwner+"/"+saved.RepoName, nil)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"connected":      true,
		"connection":     saved,
		"webhook_url":    h.webhookURL(r, project.ID),
		"webhook_secret": newSecret,
	})
}

// Delete: DELETE /api/v1/projects/{projectId}/git (developer+)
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

// ListDeliveries: GET /api/v1/projects/{projectId}/git/deliveries (viewer+)
func (h *Handler) ListDeliveries(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	limit := 25
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	deliveries, err := h.Store.ListGitHubWebhookDeliveries(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list webhook deliveries", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"deliveries": deliveries,
		"count":      len(deliveries),
	})
}

type testWebhookRequest struct {
	Branch        string `json:"branch"`
	CommitMessage string `json:"commit_message"`
	CommitSHA     string `json:"commit_sha"`
	Pusher        string `json:"pusher"`
}

// TestWebhook: POST /api/v1/projects/{projectId}/git/test-webhook (developer+)
func (h *Handler) TestWebhook(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	gc, err := h.Store.GetGitConnection(r.Context(), project.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "git_not_connected", "connect a GitHub repository before simulating a push", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load git connection", nil)
		return
	}
	var req testWebhookRequest
	if r.Body != nil {
		_ = httputil.DecodeJSON(r, &req)
	}
	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		branch = firstNonEmpty(gc.ProductionBranch, gc.DefaultBranch, "main")
	}
	sha := strings.TrimSpace(req.CommitSHA)
	if sha == "" {
		sha = fullRandHex()
	}
	msg := strings.TrimSpace(req.CommitMessage)
	if msg == "" {
		msg = "Simulated git push to " + branch
	}
	pusher := firstNonEmpty(req.Pusher, actor.Email, "popdeploy-console")
	deliveryID := "sim_" + shortRandHex() + "_" + shortRandHex()

	payload := githubPushPayload{
		Ref:   "refs/heads/" + branch,
		After: sha,
		HeadCommit: &githubCommit{
			ID:      sha,
			Message: msg,
			Author:  &githubAuthor{Name: pusher, Email: actor.Email},
		},
		Pusher: &githubAuthor{Name: pusher, Email: actor.Email},
	}
	h.processGitHubPush(w, r, project, gc, deliveryID, payload, actor.ID)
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

type githubAuthor struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type githubCommit struct {
	ID      string        `json:"id"`
	Message string        `json:"message"`
	Author  *githubAuthor `json:"author,omitempty"`
}

type githubPushPayload struct {
	Ref        string        `json:"ref"`
	Branch     string        `json:"branch"`
	After      string        `json:"after"`
	Deleted    bool          `json:"deleted"`
	CommitSHA  string        `json:"commit_sha"`
	CommitMsg  string        `json:"commit_message"`
	HeadCommit *githubCommit `json:"head_commit,omitempty"`
	Pusher     *githubAuthor `json:"pusher,omitempty"`
	Sender     *struct {
		Login string `json:"login"`
	} `json:"sender,omitempty"`
	Zen string `json:"zen,omitempty"`
}

// GitHubWebhook: POST /api/v1/webhooks/github/{projectId} (public, HMAC-SHA256 verified)
func (h *Handler) GitHubWebhook(w http.ResponseWriter, r *http.Request) {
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
	plainSecret := h.decryptSecret(gc)
	if !verifySignature(plainSecret, body, sig) {
		if h.Obs != nil {
			h.Obs.Log("warn", "git", project.ID, httputil.RequestID(r.Context()), "rejected GitHub webhook with invalid HMAC signature", nil)
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_webhook_signature", "invalid or missing X-Hub-Signature-256 signature", nil)
		return
	}

	event := strings.ToLower(strings.TrimSpace(r.Header.Get("X-GitHub-Event")))
	if event == "" {
		event = "push"
	}
	deliveryID := strings.TrimSpace(r.Header.Get("X-GitHub-Delivery"))
	if deliveryID == "" {
		deliveryID = "ghd_" + shortRandHex() + "_" + shortRandHex()
	}

	if event == "ping" {
		del, _ := h.Store.CreateGitHubWebhookDelivery(r.Context(), domain.GitHubWebhookDelivery{
			ProjectID:  project.ID,
			OrgID:      project.OrgID,
			DeliveryID: deliveryID,
			EventType:  "ping",
			Status:     "ping",
		})
		now := time.Now().UTC()
		gc.LastDeliveryID = deliveryID
		gc.LastDeliveryStatus = "ping"
		gc.LastSyncAt = &now
		_, _ = h.Store.UpsertGitConnection(r.Context(), gc)
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"event":       "ping",
			"delivery_id": deliveryID,
			"delivery":    del,
		})
		return
	}

	if event == "pull_request" {
		if existing, err := h.Store.GetGitHubWebhookDeliveryByDeliveryID(r.Context(), project.ID, deliveryID); err == nil {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"duplicate": true,
				"delivery":  existing,
			})
			return
		}
		var prPayload struct {
			Action      string `json:"action"`
			Number      int    `json:"number"`
			PullRequest *struct {
				Number int    `json:"number"`
				Title  string `json:"title"`
				Merged bool   `json:"merged"`
				Head   struct {
					Ref string `json:"ref"`
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"pull_request"`
			Sender *struct {
				Login string `json:"login"`
			} `json:"sender"`
		}
		if err := json.Unmarshal(body, &prPayload); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid GitHub pull_request payload", nil)
			return
		}
		act := strings.ToLower(strings.TrimSpace(prPayload.Action))
		prNum := prPayload.Number
		prBranch := ""
		prSHA := ""
		prTitle := ""
		if prPayload.PullRequest != nil {
			if prNum == 0 {
				prNum = prPayload.PullRequest.Number
			}
			prBranch = strings.TrimSpace(prPayload.PullRequest.Head.Ref)
			prSHA = strings.TrimSpace(prPayload.PullRequest.Head.SHA)
			prTitle = strings.TrimSpace(prPayload.PullRequest.Title)
		}
		pusher := ""
		if prPayload.Sender != nil {
			pusher = prPayload.Sender.Login
		}
		if act == "closed" && prNum > 0 && h.PreviewBranches != nil {
			merged := prPayload.PullRequest != nil && prPayload.PullRequest.Merged
			destroyedCount, _ := h.PreviewBranches.TeardownForPR(r.Context(), project.ID, prNum, merged)
			del, _ := h.Store.CreateGitHubWebhookDelivery(r.Context(), domain.GitHubWebhookDelivery{
				ProjectID: project.ID, OrgID: project.OrgID, DeliveryID: deliveryID,
				EventType: "pull_request", Branch: prBranch, CommitSHA: prSHA, CommitMessage: prTitle, Pusher: pusher,
				Status: "processed",
			})
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"ok":                    true,
				"event":                 "pull_request",
				"action":                "closed",
				"merged":                merged,
				"pr_number":             prNum,
				"status":                "teardown_complete",
				"destroyed_db_branches": destroyedCount,
				"delivery":              del,
			})
			return
		}
		if (act != "opened" && act != "synchronize" && act != "reopened") || !gc.PreviewDeploysEnabled || prNum <= 0 {
			del, _ := h.Store.CreateGitHubWebhookDelivery(r.Context(), domain.GitHubWebhookDelivery{
				ProjectID: project.ID, OrgID: project.OrgID, DeliveryID: deliveryID,
				EventType: "pull_request", Branch: prBranch, CommitSHA: prSHA, Pusher: pusher, Status: "ignored",
			})
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "event": "pull_request", "status": "ignored", "delivery": del})
			return
		}
		if h.Quotas != nil && !h.Quotas.CheckProject(w, r, project, "deployments_today") {
			return
		}
		if prBranch == "" {
			prBranch = fmt.Sprintf("pr-%d", prNum)
		}
		if prSHA == "" {
			prSHA = shortRandHex()
		}
		if prTitle == "" {
			prTitle = fmt.Sprintf("PR #%d preview", prNum)
		}
		repoURL := fmt.Sprintf("https://github.com/%s/%s.git", gc.RepoOwner, gc.RepoName)
		var bRun domain.BuildRun
		if h.Builds != nil {
			bRun, _ = h.Builds.TriggerFromWebhook(r.Context(), project, repoURL, prBranch, prSHA, prNum, "github_pr")
		}
		del, _ := h.Store.CreateGitHubWebhookDelivery(r.Context(), domain.GitHubWebhookDelivery{
			ProjectID: project.ID, OrgID: project.OrgID, DeliveryID: deliveryID,
			EventType: "pull_request", Branch: prBranch, CommitSHA: prSHA, CommitMessage: prTitle, Pusher: pusher,
			Status: "processed", PreviewURL: h.branchPreviewURL(project.Slug, fmt.Sprintf("pr-%d", prNum)),
		})
		resp := map[string]any{"ok": true, "event": "pull_request", "status": "processed", "pr_number": prNum, "delivery": del}
		if bRun.ID != "" {
			resp["build_id"] = bRun.ID
			resp["build"] = bRun
		}
		httputil.WriteJSON(w, http.StatusCreated, resp)
		return
	}

	if event != "push" {
		del, _ := h.Store.CreateGitHubWebhookDelivery(r.Context(), domain.GitHubWebhookDelivery{
			ProjectID:  project.ID,
			OrgID:      project.OrgID,
			DeliveryID: deliveryID,
			EventType:  event,
			Status:     "ignored",
		})
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"event":    event,
			"status":   "ignored",
			"delivery": del,
		})
		return
	}

	// Idempotency check by (project_id, delivery_id)
	if existing, err := h.Store.GetGitHubWebhookDeliveryByDeliveryID(r.Context(), project.ID, deliveryID); err == nil {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"duplicate": true,
			"delivery":  existing,
		})
		return
	}

	var payload githubPushPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid GitHub webhook JSON payload", nil)
		return
	}

	h.processGitHubPush(w, r, project, gc, deliveryID, payload, "git:github")
}

func (h *Handler) recordIgnoredDelivery(ctx context.Context, project domain.Project, gc domain.GitConnection, deliveryID, branch, sha, msg, pusher, reason string) domain.GitHubWebhookDelivery {
	del, _ := h.Store.CreateGitHubWebhookDelivery(ctx, domain.GitHubWebhookDelivery{
		ProjectID:     project.ID,
		OrgID:         project.OrgID,
		DeliveryID:    deliveryID,
		EventType:     "push",
		Branch:        branch,
		CommitSHA:     sha,
		CommitMessage: msg,
		Pusher:        pusher,
		Status:        "ignored",
		ErrorMessage:  reason,
	})
	gc.LastDeliveryID = deliveryID
	gc.LastDeliveryStatus = "ignored"
	_, _ = h.Store.UpsertGitConnection(ctx, gc)
	return del
}

func (h *Handler) processGitHubPush(
	w http.ResponseWriter,
	r *http.Request,
	project domain.Project,
	gc domain.GitConnection,
	deliveryID string,
	payload githubPushPayload,
	createdBy string,
) {
	ctx := r.Context()
	ref := strings.TrimSpace(payload.Ref)

	sha := strings.TrimSpace(payload.CommitSHA)
	msg := strings.TrimSpace(payload.CommitMsg)
	if payload.HeadCommit != nil {
		if payload.HeadCommit.ID != "" {
			sha = payload.HeadCommit.ID
		}
		if payload.HeadCommit.Message != "" {
			msg = payload.HeadCommit.Message
		}
	}
	if sha == "" {
		sha = strings.TrimSpace(payload.After)
	}
	if sha == "" {
		sha = shortRandHex()
	}

	pusher := ""
	if payload.Pusher != nil && payload.Pusher.Name != "" {
		pusher = payload.Pusher.Name
	} else if payload.Sender != nil && payload.Sender.Login != "" {
		pusher = payload.Sender.Login
	} else if payload.HeadCommit != nil && payload.HeadCommit.Author != nil && payload.HeadCommit.Author.Name != "" {
		pusher = payload.HeadCommit.Author.Name
	}

	// Ignore tag pushes
	if strings.HasPrefix(ref, "refs/tags/") {
		del := h.recordIgnoredDelivery(ctx, project, gc, deliveryID, ref, sha, msg, pusher, "tag push ignored")
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"status":   "ignored",
			"reason":   "tag push ignored",
			"delivery": del,
		})
		return
	}

	branch := strings.TrimSpace(payload.Branch)
	if branch == "" && strings.HasPrefix(ref, "refs/heads/") {
		branch = strings.TrimPrefix(ref, "refs/heads/")
	}

	// Ignore branch deletions
	if payload.Deleted || payload.After == "0000000000000000000000000000000000000000" {
		del := h.recordIgnoredDelivery(ctx, project, gc, deliveryID, branch, sha, msg, pusher, "branch deletion ignored")
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"status":   "ignored",
			"reason":   "branch deletion ignored",
			"delivery": del,
		})
		return
	}

	if branch == "" {
		branch = firstNonEmpty(gc.ProductionBranch, gc.DefaultBranch, "main")
	}
	if msg == "" {
		msg = "Git push to " + branch
	}

	// Check auto_deploy_enabled
	if !gc.AutoDeployEnabled {
		del := h.recordIgnoredDelivery(ctx, project, gc, deliveryID, branch, sha, msg, pusher, "auto_deploy_enabled is false")
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"status":   "ignored",
			"reason":   "auto_deploy_enabled is false",
			"delivery": del,
		})
		return
	}

	prodBranch := firstNonEmpty(gc.ProductionBranch, gc.DefaultBranch, "main")
	isProd := branch == prodBranch
	if !isProd && !gc.PreviewDeploysEnabled {
		del := h.recordIgnoredDelivery(ctx, project, gc, deliveryID, branch, sha, msg, pusher, "preview_deploys_enabled is false")
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"status":   "ignored",
			"reason":   "preview_deploys_enabled is false",
			"delivery": del,
		})
		return
	}

	// Enforce daily deployment quota (Upgrade 1)
	if h.Quotas != nil && !h.Quotas.CheckProject(w, r, project, "deployments_today") {
		_, _ = h.Store.CreateGitHubWebhookDelivery(ctx, domain.GitHubWebhookDelivery{
			ProjectID:     project.ID,
			OrgID:         project.OrgID,
			DeliveryID:    deliveryID,
			EventType:     "push",
			Branch:        branch,
			CommitSHA:     sha,
			CommitMessage: msg,
			Pusher:        pusher,
			Status:        "quota_exceeded",
			ErrorMessage:  "daily deployment quota reached for current plan",
		})
		gc.LastDeliveryID = deliveryID
		gc.LastDeliveryStatus = "quota_exceeded"
		_, _ = h.Store.UpsertGitConnection(ctx, gc)
		return
	}

	now := time.Now().UTC()
	envName := "production"
	triggerSource := "github_push"
	deployURL := h.productionURL(project.Slug)
	isPreview := false
	if !isProd {
		envName = "preview"
		triggerSource = "github_preview"
		deployURL = h.branchPreviewURL(project.Slug, branch)
		isPreview = true
	}

	status := "ready"
	var finishedAt *time.Time
	if h.Jobs != nil {
		status = "queued"
	} else {
		finishedAt = &now
	}

	dep, err := h.Store.CreateDeployment(ctx, domain.Deployment{
		ProjectID:        project.ID,
		Target:           "cloudflare-workers",
		Environment:      envName,
		Branch:           branch,
		CommitSHA:        sha,
		CommitMessage:    msg,
		GitBranch:        branch,
		GitCommitSHA:     sha,
		GitCommitMessage: msg,
		TriggerSource:    triggerSource,
		PreviewURL:       deployURL,
		Status:           status,
		CreatedBy:        createdBy,
		CreatedAt:        now,
		FinishedAt:       finishedAt,
		IsPreview:        isPreview,
	})
	if err != nil {
		_, _ = h.Store.CreateGitHubWebhookDelivery(ctx, domain.GitHubWebhookDelivery{
			ProjectID:     project.ID,
			OrgID:         project.OrgID,
			DeliveryID:    deliveryID,
			EventType:     "push",
			Branch:        branch,
			CommitSHA:     sha,
			CommitMessage: msg,
			Pusher:        pusher,
			Status:        "failed",
			ErrorMessage:  "failed to create deployment",
		})
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create deployment from webhook", nil)
		return
	}

	var jobID string
	if h.Jobs != nil {
		repoURL := fmt.Sprintf("https://github.com/%s/%s", gc.RepoOwner, gc.RepoName)
		if gc.Provider == "gitlab" {
			repoURL = fmt.Sprintf("https://gitlab.com/%s/%s", gc.RepoOwner, gc.RepoName)
		}
		mode := strings.TrimSpace(h.DeployMode)
		if mode == "" {
			mode = "stub"
		}
		jobID, _ = h.Jobs.Enqueue(ctx, project.ID, "eco.jobs.deployments", "deployment.build", dep.ID, map[string]any{
			"target":       "cloudflare-workers",
			"branch":       branch,
			"repo_url":     repoURL,
			"adapter_mode": mode,
		})
	}

	del, _ := h.Store.CreateGitHubWebhookDelivery(ctx, domain.GitHubWebhookDelivery{
		ProjectID:     project.ID,
		OrgID:         project.OrgID,
		DeliveryID:    deliveryID,
		EventType:     "push",
		Branch:        branch,
		CommitSHA:     sha,
		CommitMessage: msg,
		Pusher:        pusher,
		Status:        "processed",
		DeploymentID:  dep.ID,
		PreviewURL:    dep.PreviewURL,
	})

	gc.LastDeliveryID = deliveryID
	gc.LastDeliveryStatus = "processed"
	gc.LastCommitSHA = sha
	gc.LastCommitMessage = msg
	gc.LastBranch = branch
	gc.LastPushedAt = &now
	gc.LastSyncAt = &now
	_, _ = h.Store.UpsertGitConnection(ctx, gc)

	_ = h.Store.AppendAuditLog(ctx, domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: createdBy, ActorEmail: pusher,
		Action: "git.webhook_deployed", ResourceType: "deployment", ResourceID: dep.ID,
		Summary: fmt.Sprintf("GitHub push to %s triggered %s deployment %s", branch, envName, dep.ID),
		Metadata: map[string]any{
			"delivery_id":    deliveryID,
			"branch":         branch,
			"commit_sha":     sha,
			"is_preview":     isPreview,
			"preview_url":    dep.PreviewURL,
			"trigger_source": triggerSource,
		},
	})
	if h.Obs != nil {
		h.Obs.Log("info", "git", project.ID, httputil.RequestID(ctx), fmt.Sprintf("GitHub push to %s created %s deployment %s", branch, envName, dep.ID), map[string]any{"deployment_id": dep.ID, "branch": branch})
	}
	if h.Metering != nil {
		h.Metering.Record(ctx, project.OrgID, project.ID, "deployments", 1, "count", map[string]any{"source": triggerSource})
	}
	if h.Webhooks != nil {
		h.Webhooks.Emit(project.ID, "deployment.created", map[string]any{"deployment_id": dep.ID, "branch": branch, "is_preview": isPreview, "preview_url": dep.PreviewURL, "source": triggerSource})
	}

	var buildID string
	if h.Builds != nil && createdBy == "git:github" {
		repoURL := fmt.Sprintf("https://github.com/%s/%s.git", gc.RepoOwner, gc.RepoName)
		if gc.Provider == "gitlab" {
			repoURL = fmt.Sprintf("https://gitlab.com/%s/%s.git", gc.RepoOwner, gc.RepoName)
		}
		if bRun, bErr := h.Builds.TriggerFromWebhook(ctx, project, repoURL, branch, sha, 0, triggerSource); bErr == nil {
			buildID = bRun.ID
		}
	}

	resp := map[string]any{
		"ok":         true,
		"status":     "processed",
		"delivery":   del,
		"deployment": dep,
	}
	if jobID != "" {
		resp["job_id"] = jobID
	}
	if buildID != "" {
		resp["build_id"] = buildID
	}
	httputil.WriteJSON(w, http.StatusCreated, resp)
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

// Webhook: POST /api/v1/webhooks/git/{projectId} (legacy Batch 7 endpoint, HMAC-SHA256 authenticated)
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
	if !verifySignature(h.decryptSecret(gc), body, sig) {
		if h.Obs != nil {
			h.Obs.Log("warn", "git", project.ID, httputil.RequestID(r.Context()), "rejected git webhook with invalid HMAC signature", nil)
		}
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
	gc.LastPushedAt = &now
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
			ProjectID:        project.ID,
			Target:           "cloudflare-workers",
			Environment:      "production",
			Branch:           branch,
			CommitSHA:        sha,
			CommitMessage:    msg,
			GitBranch:        branch,
			GitCommitSHA:     sha,
			GitCommitMessage: msg,
			TriggerSource:    "github_push",
			PreviewURL:       h.productionURL(project.Slug),
			Status:           "ready",
			CreatedBy:        "git:" + gc.Provider,
			CreatedAt:        now,
			FinishedAt:       &now,
			IsPreview:        false,
		})
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create deployment from push", nil)
			return
		}
		if h.Metering != nil {
			h.Metering.Record(r.Context(), project.OrgID, project.ID, "deployments", 1, "count", map[string]any{"source": "git_push"})
		}
		if h.Webhooks != nil {
			h.Webhooks.Emit(project.ID, "deployment.created", map[string]any{"deployment_id": dep.ID, "branch": branch, "source": "git_push"})
		}
		httputil.WriteJSON(w, http.StatusCreated, map[string]any{
			"handled": true, "event": "push", "action": "deployed", "deployment": dep,
		})
		return

	case "pull_request", "merge_request":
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
		action := strings.ToLower(strings.TrimSpace(payload.Action))
		if action == "closed" || action == "merged" {
			archived, err := h.Store.ArchivePRPreviews(r.Context(), project.ID, prNum)
			if err != nil {
				httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to archive preview deployments", nil)
				return
			}
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"handled": true, "event": "pull_request", "action": "archived", "pr_number": prNum, "archived_count": archived,
			})
			return
		}
		if !gc.PRPreviews {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"handled": false, "event": "pull_request", "reason": "pr_previews disabled", "pr_number": prNum,
			})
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
		previewURL := fmt.Sprintf("https://pr-%d-%s.pages.dev", prNum, project.Slug)
		dep, err := h.Store.CreateDeployment(r.Context(), domain.Deployment{
			ProjectID:        project.ID,
			Target:           "cloudflare-pages",
			Environment:      "preview",
			Branch:           branch,
			CommitSHA:        sha,
			CommitMessage:    msg,
			GitBranch:        branch,
			GitCommitSHA:     sha,
			GitCommitMessage: msg,
			TriggerSource:    "github_pr",
			PreviewURL:       previewURL,
			Status:           "ready",
			CreatedBy:        "git:" + gc.Provider,
			CreatedAt:        now,
			FinishedAt:       &now,
			PRNumber:         &prNum,
			IsPreview:        true,
		})
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create PR preview deployment", nil)
			return
		}
		if h.Metering != nil {
			h.Metering.Record(r.Context(), project.OrgID, project.ID, "deployments", 1, "count", map[string]any{"source": "git_pr_preview", "pr_number": prNum})
		}
		if h.Webhooks != nil {
			h.Webhooks.Emit(project.ID, "deployment.preview_created", map[string]any{"deployment_id": dep.ID, "pr_number": prNum, "preview_url": previewURL})
		}
		httputil.WriteJSON(w, http.StatusCreated, map[string]any{
			"handled": true, "event": "pull_request", "action": "preview_created", "pr_number": prNum, "deployment": dep,
		})
		return

	default:
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"handled": false, "event": event, "reason": "unsupported git event",
		})
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func shortRandHex() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func fullRandHex() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
