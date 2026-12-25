package sites

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	headerNameRe     = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	forbiddenHeaders = map[string]bool{
		"host":              true,
		"content-length":    true,
		"transfer-encoding": true,
		"connection":        true,
		"upgrade":           true,
		"te":                true,
		"trailer":           true,
	}
	validRedirectCodes = map[int]bool{
		301: true,
		302: true,
		307: true,
		308: true,
	}
)

type Handler struct {
	Store            store.Store
	Adapter          deployments.DeployAdapter
	WorkersSubdomain string
	APIPublicURL     string
	Obs              *observability.Hub
}

// ListManifests handles GET /api/v1/projects/{projectId}/sites/manifests (RoleViewer+).
func (h *Handler) ListManifests(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	limit := 25
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	items, err := h.Store.ListSiteAssetManifests(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list site asset manifests", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"manifests": items})
}

// PromoteManifest handles POST /api/v1/projects/{projectId}/sites/manifests/{manifestId}/promote (RoleDeveloper+).
// Atomically switches the active manifest and redeploys the Edge Router Worker without rebuilding.
func (h *Handler) PromoteManifest(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	manifestID := r.PathValue("manifestId")

	target, err := h.Store.GetSiteAssetManifest(r.Context(), project.ID, manifestID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "manifest_not_found", "site asset manifest not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load manifest", nil)
		return
	}

	rules, err := h.Store.ListSiteRoutingRules(r.Context(), project.ID)
	if err != nil {
		rules = nil
	}

	var routerOpts EdgeRouterOptions
	if settings, sErr := h.Store.GetAnalyticsSettings(r.Context(), project.ID); sErr == nil && settings.Enabled && settings.AutoInjectBeacon {
		apiBase := strings.TrimRight(h.APIPublicURL, "/")
		if apiBase == "" {
			apiBase = "https://api.popdeploy.dev"
		}
		routerOpts = EdgeRouterOptions{
			AnalyticsAutoInject:    true,
			AnalyticsCollectURL:    apiBase + "/api/v1/projects/" + project.ID + "/analytics/collect",
			AnalyticsVitalsEnabled: settings.VitalsEnabled,
			AnalyticsSampleRate:    settings.SampleRate,
			FlagsAPIBaseURL:        apiBase,
		}
	}
	workerScript := GenerateEdgeRouterWorkerWithOptions(target, rules, nil, routerOpts)
	adapter := h.Adapter
	if adapter == nil {
		adapter = deployments.NewDeployAdapterWithSubdomain("stub", "", "", h.WorkersSubdomain)
	}

	depID := store.NewID("dep")
	deployRes, err := adapter.Deploy(r.Context(), deployments.DeployRequest{
		ProjectID:     project.ID,
		ProjectSlug:   project.Slug,
		DeploymentID:  depID,
		Target:        "cloudflare-workers",
		Environment:   "production",
		Branch:        "main",
		CommitSHA:     target.ID,
		CommitMessage: fmt.Sprintf("Atomic rollback/promote manifest %s (%d files)", target.ID, target.FileCount),
		BundleBytes:   workerScript,
		MainModule:    "worker.mjs",
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadGateway, "deploy_failed", "failed to redeploy Edge Router Worker: "+err.Error(), nil)
		return
	}

	now := time.Now().UTC()
	dep, _ := h.Store.CreateDeployment(r.Context(), domain.Deployment{
		ID:            depID,
		ProjectID:     project.ID,
		Target:        "cloudflare-workers",
		Environment:   "production",
		Branch:        "main",
		CommitSHA:     target.ID,
		CommitMessage: fmt.Sprintf("Atomic promote manifest %s (%d files)", target.ID, target.FileCount),
		TriggerSource: "rollback",
		PreviewURL:    deployRes.URL,
		Status:        "ready",
		CreatedBy:     actor.ID,
		CreatedAt:     now,
		FinishedAt:    &now,
	})

	promoted, err := h.Store.PromoteSiteAssetManifest(r.Context(), project.ID, target.ID, dep.ID, deployRes.URL)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "promote_failed", "failed to promote manifest", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID,
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "site.manifest.promoted", ResourceType: "site_asset_manifest", ResourceID: promoted.ID,
		Summary: fmt.Sprintf("atomically promoted edge asset manifest %s (%d files, %d bytes)", promoted.ID, promoted.FileCount, promoted.TotalBytes),
		Metadata: map[string]any{
			"manifest_id":   promoted.ID,
			"deployment_id": dep.ID,
			"preview_url":   deployRes.URL,
			"file_count":    promoted.FileCount,
		},
	})

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"manifest":     promoted,
		"deployment":   dep,
		"worker_bytes": len(workerScript),
	})
}

// ListRules handles GET /api/v1/projects/{projectId}/sites/rules (RoleViewer+).
func (h *Handler) ListRules(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	rules, err := h.Store.ListSiteRoutingRules(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list site routing rules", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

type createRuleRequest struct {
	RuleType      string `json:"rule_type"`
	SourcePattern string `json:"source_pattern"`
	Destination   string `json:"destination"`
	StatusCode    int    `json:"status_code"`
	HeaderName    string `json:"header_name"`
	HeaderValue   string `json:"header_value"`
	Priority      int    `json:"priority"`
	Enabled       *bool  `json:"enabled"`
}

// CreateRule handles POST /api/v1/projects/{projectId}/sites/rules (RoleDeveloper+).
func (h *Handler) CreateRule(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())

	var req createRuleRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}

	rt := strings.ToLower(strings.TrimSpace(req.RuleType))
	if rt != "redirect" && rt != "rewrite" && rt != "header" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_rule_type", "rule_type must be redirect, rewrite, or header", nil)
		return
	}
	src := strings.TrimSpace(req.SourcePattern)
	if !strings.HasPrefix(src, "/") || len(src) > 256 || strings.ContainsAny(src, "\r\n") {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_source_pattern", "source_pattern must start with '/' and be at most 256 chars", nil)
		return
	}

	dest := strings.TrimSpace(req.Destination)
	statusCode := req.StatusCode
	hdrName := strings.TrimSpace(req.HeaderName)
	hdrVal := strings.TrimSpace(req.HeaderValue)

	switch rt {
	case "redirect":
		if statusCode == 0 {
			statusCode = 301
		}
		if !validRedirectCodes[statusCode] {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_status_code", "redirect status_code must be 301, 302, 307, or 308", nil)
			return
		}
		if dest == "" || strings.ContainsAny(dest, "\r\n") || (!strings.HasPrefix(dest, "/") && !strings.HasPrefix(dest, "https://") && !strings.HasPrefix(dest, "http://")) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_destination", "redirect destination must start with '/', 'https://', or 'http://'", nil)
			return
		}
	case "rewrite":
		statusCode = 200
		if !strings.HasPrefix(dest, "/") || strings.ContainsAny(dest, "\r\n") {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_destination", "rewrite destination must start with '/'", nil)
			return
		}
	case "header":
		statusCode = 0
		if !headerNameRe.MatchString(hdrName) || len(hdrName) > 128 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_header_name", "header_name must contain only letters, digits, and hyphens", nil)
			return
		}
		if forbiddenHeaders[strings.ToLower(hdrName)] {
			httputil.WriteError(w, r, http.StatusBadRequest, "forbidden_header_name", "header_name is a reserved hop-by-hop header", nil)
			return
		}
		if hdrVal == "" || len(hdrVal) > 1024 || strings.ContainsAny(hdrVal, "\r\n") {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_header_value", "header_value is required and cannot contain newlines", nil)
			return
		}
	}

	priority := req.Priority
	if priority <= 0 {
		priority = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	rule, err := h.Store.CreateSiteRoutingRule(r.Context(), domain.SiteRoutingRule{
		ProjectID:     project.ID,
		RuleType:      rt,
		SourcePattern: src,
		Destination:   dest,
		StatusCode:    statusCode,
		HeaderName:    hdrName,
		HeaderValue:   hdrVal,
		Priority:      priority,
		Enabled:       enabled,
		CreatedAt:     time.Now().UTC(),
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create routing rule", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID,
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "site.rule.created", ResourceType: "site_routing_rule", ResourceID: rule.ID,
		Summary: fmt.Sprintf("created edge %s rule for %s", rule.RuleType, rule.SourcePattern),
	})

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"rule": rule})
}

// DeleteRule handles DELETE /api/v1/projects/{projectId}/sites/rules/{ruleId} (RoleDeveloper+).
func (h *Handler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	ruleID := r.PathValue("ruleId")

	if err := h.Store.DeleteSiteRoutingRule(r.Context(), project.ID, ruleID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "rule_not_found", "site routing rule not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete routing rule", nil)
		return
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID,
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "site.rule.deleted", ResourceType: "site_routing_rule", ResourceID: ruleID,
		Summary: fmt.Sprintf("deleted edge routing rule %s", ruleID),
	})

	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": ruleID})
}
