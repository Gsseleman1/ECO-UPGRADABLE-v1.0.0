package billing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Upgrade 1: free-tier quota guardrails.
//
// Per-plan resource limits protect the platform owner's Neon and Cloudflare accounts from
// abuse by public sign-ups. Limits are counted org-wide (across all projects of the org).

// Resource keys used in quota responses and 429 quota_exceeded details.
const (
	ResourceProjects         = "projects"
	ResourceDatabases        = "databases"
	ResourceBuckets          = "buckets"
	ResourceCustomDomains    = "custom_domains"
	ResourceDeploymentsToday = "deployments_today"
)

// PlanLimits holds the hard resource caps for a billing plan.
type PlanLimits struct {
	Projects          int `json:"projects"`
	Databases         int `json:"databases"`
	Buckets           int `json:"buckets"`
	CustomDomains     int `json:"custom_domains"`
	DeploymentsPerDay int `json:"deployments_per_day"`
}

// PlanResourceLimits returns the resource caps for a plan id. "starter" is an alias of "free";
// unknown plans fall back to the free-tier limits.
func PlanResourceLimits(plan string) PlanLimits {
	switch NormalizeQuotaPlan(plan) {
	case "pro":
		return PlanLimits{Projects: 20, Databases: 10, Buckets: 25, CustomDomains: 25, DeploymentsPerDay: 500}
	case "enterprise":
		return PlanLimits{Projects: 200, Databases: 100, Buckets: 250, CustomDomains: 250, DeploymentsPerDay: 10000}
	default:
		return PlanLimits{Projects: 3, Databases: 2, Buckets: 3, CustomDomains: 2, DeploymentsPerDay: 20}
	}
}

// NormalizeQuotaPlan maps plan aliases onto the canonical plan ids (free, pro, enterprise).
func NormalizeQuotaPlan(plan string) string {
	switch strings.ToLower(strings.TrimSpace(plan)) {
	case "pro":
		return "pro"
	case "enterprise", "team":
		return "enterprise"
	default:
		return "free"
	}
}

func (l PlanLimits) limitFor(resource string) int {
	switch resource {
	case ResourceProjects:
		return l.Projects
	case ResourceDatabases:
		return l.Databases
	case ResourceBuckets:
		return l.Buckets
	case ResourceCustomDomains:
		return l.CustomDomains
	case ResourceDeploymentsToday:
		return l.DeploymentsPerDay
	}
	return 0
}

var quotaResourceOrder = []struct{ key, label string }{
	{ResourceProjects, "Projects"},
	{ResourceDatabases, "Postgres Databases"},
	{ResourceBuckets, "R2 Buckets"},
	{ResourceCustomDomains, "Custom Domains"},
	{ResourceDeploymentsToday, "Daily Deploys"},
}

// QuotaResource is one row of GET /api/v1/orgs/{orgId}/quotas.
type QuotaResource struct {
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	Used     int     `json:"used"`
	Limit    int     `json:"limit"`
	Percent  float64 `json:"percent"`
	Exceeded bool    `json:"exceeded"`
}

// QuotaReport is the response of GET /api/v1/orgs/{orgId}/quotas.
type QuotaReport struct {
	OrgID              string          `json:"org_id"`
	Plan               string          `json:"plan"`
	EnforcementEnabled bool            `json:"enforcement_enabled"`
	Resources          []QuotaResource `json:"resources"`
	Limits             PlanLimits      `json:"limits"`
	UpgradePath        string          `json:"upgrade_path"`
}

// QuotaGuard evaluates and enforces per-plan resource limits.
type QuotaGuard struct {
	Store   store.Store
	Enabled bool
	Now     func() time.Time
}

// NewQuotaGuard builds a guard; enabled mirrors QUOTA_ENFORCEMENT_ENABLED.
func NewQuotaGuard(st store.Store, enabled bool) *QuotaGuard {
	return &QuotaGuard{Store: st, Enabled: enabled, Now: func() time.Time { return time.Now().UTC() }}
}

// OrgPlan resolves the org's current plan: the org_subscriptions plan when present, otherwise
// organizations.plan when it names a known billing plan, otherwise "free" (same rules as billing).
func (g *QuotaGuard) OrgPlan(ctx context.Context, orgID string) (string, error) {
	if sub, err := g.Store.GetOrgSubscription(ctx, orgID); err == nil {
		if strings.TrimSpace(sub.Status) == "" || sub.Status == "active" || sub.Status == "past_due" {
			return NormalizeQuotaPlan(sub.PlanID), nil
		}
		// canceled subscriptions fall back to the free tier
		return "free", nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	org, err := g.Store.GetOrg(ctx, orgID)
	if err != nil {
		return "", err
	}
	candidate := strings.ToLower(strings.TrimSpace(org.Plan))
	if candidate == "" || candidate == "free" || candidate == "starter" {
		return "free", nil
	}
	if _, err := g.Store.GetBillingPlan(ctx, candidate); err == nil {
		return NormalizeQuotaPlan(candidate), nil
	}
	if candidate == "team" {
		return "enterprise", nil
	}
	return "free", nil
}

// Usage counts current org-wide resource usage.
func (g *QuotaGuard) Usage(ctx context.Context, orgID string) (map[string]int, error) {
	projects, err := g.Store.ListProjectsByOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if g.Now != nil {
		now = g.Now().UTC()
	}
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	used := map[string]int{ResourceProjects: len(projects)}
	for _, p := range projects {
		dbs, err := g.Store.ListDatabases(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		used[ResourceDatabases] += len(dbs)
		bkts, err := g.Store.ListBuckets(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		used[ResourceBuckets] += len(bkts)
		doms, err := g.Store.ListCustomDomains(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		used[ResourceCustomDomains] += len(doms)
		deps, err := g.Store.ListDeployments(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range deps {
			if !d.CreatedAt.UTC().Before(dayStart) {
				used[ResourceDeploymentsToday]++
			}
		}
	}
	return used, nil
}

func percent(used, limit int) float64 {
	if limit <= 0 {
		if used > 0 {
			return 100
		}
		return 0
	}
	return math.Round((float64(used)/float64(limit))*1000) / 10
}

// Report builds the quota report for an org.
func (g *QuotaGuard) Report(ctx context.Context, orgID string) (QuotaReport, error) {
	plan, err := g.OrgPlan(ctx, orgID)
	if err != nil {
		return QuotaReport{}, err
	}
	used, err := g.Usage(ctx, orgID)
	if err != nil {
		return QuotaReport{}, err
	}
	limits := PlanResourceLimits(plan)
	res := make([]QuotaResource, 0, len(quotaResourceOrder))
	for _, r := range quotaResourceOrder {
		limit := limits.limitFor(r.key)
		u := used[r.key]
		res = append(res, QuotaResource{
			Key: r.key, Label: r.label, Used: u, Limit: limit,
			Percent: percent(u, limit), Exceeded: limit > 0 && u >= limit,
		})
	}
	return QuotaReport{
		OrgID: orgID, Plan: plan, EnforcementEnabled: g.Enabled, Resources: res,
		Limits: limits, UpgradePath: "/billing",
	}, nil
}

// GetQuotas handles GET /api/v1/orgs/{orgId}/quotas.
func (g *QuotaGuard) GetQuotas(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	rep, err := g.Report(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to compute organization quotas", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}

func (g *QuotaGuard) check(w http.ResponseWriter, r *http.Request, orgID, resource string) bool {
	if g == nil || !g.Enabled || orgID == "" {
		return true
	}
	plan, err := g.OrgPlan(r.Context(), orgID)
	if err != nil {
		// Never block legitimate traffic on quota bookkeeping errors.
		return true
	}
	limit := PlanResourceLimits(plan).limitFor(resource)
	if limit <= 0 {
		return true
	}
	used, err := g.Usage(r.Context(), orgID)
	if err != nil {
		return true
	}
	u := used[resource]
	if u < limit {
		return true
	}
	label := resource
	for _, q := range quotaResourceOrder {
		if q.key == resource {
			label = q.label
		}
	}
	actor, _ := identity.CurrentUser(r.Context())
	_ = g.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "quota.exceeded", ResourceType: resource, ResourceID: orgID,
		Summary: fmt.Sprintf("%s quota reached for the %s plan (%d/%d)", label, plan, u, limit),
		Metadata: map[string]any{
			"resource": resource, "used": u, "limit": limit, "plan": plan,
			"method": r.Method, "path": r.URL.Path,
		},
	})
	// Best-effort security alert when org policy enables quota notifications
	if pol, ok, pErr := g.Store.GetOrgSecurityPolicy(r.Context(), orgID); pErr == nil && (!ok || pol.NotifyOnQuotaExceeded) {
		_, _ = g.Store.CreateSecurityAlert(r.Context(), domain.SecurityAlert{
			OrgID: orgID, Severity: "warning", Category: "quota",
			Title:   fmt.Sprintf("%s quota exceeded (%s plan)", label, plan),
			Message: fmt.Sprintf("%s reached %d/%d on %s %s.", label, u, limit, r.Method, r.URL.Path),
			Metadata: map[string]any{
				"resource": resource, "used": u, "limit": limit, "plan": plan,
			},
		})
	}
	httputil.WriteError(w, r, http.StatusTooManyRequests, "quota_exceeded",
		fmt.Sprintf("%s limit reached for the %s plan (%d of %d used). Upgrade your plan to add more.", label, plan, u, limit),
		map[string]any{"resource": resource, "used": u, "limit": limit, "plan": plan, "upgrade_path": "/billing"})
	return false
}

// CheckOrg reports whether the org may create one more of resource; when denied it writes the
// HTTP 429 quota_exceeded response (and an audit event) and returns false.
func (g *QuotaGuard) CheckOrg(w http.ResponseWriter, r *http.Request, orgID, resource string) bool {
	return g.check(w, r, orgID, resource)
}

// CheckProject is CheckOrg for project-scoped routes (resolves the project's organization).
func (g *QuotaGuard) CheckProject(w http.ResponseWriter, r *http.Request, project domain.Project, resource string) bool {
	if g == nil || !g.Enabled {
		return true
	}
	orgID := project.OrgID
	if orgID == "" && project.ID != "" {
		if p, err := g.Store.GetProject(r.Context(), project.ID); err == nil {
			orgID = p.OrgID
		}
	}
	if orgID == "" {
		if p, err := g.Store.GetProject(r.Context(), r.PathValue("projectId")); err == nil {
			orgID = p.OrgID
		}
	}
	return g.check(w, r, orgID, resource)
}
