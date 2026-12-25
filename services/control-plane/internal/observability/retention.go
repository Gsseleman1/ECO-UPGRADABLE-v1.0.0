package observability

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	minRetentionDays     = 1
	maxRetentionDays     = 3650
	minPruneIntervalMins = 5
	maxPruneIntervalMins = 1440
	defaultMetricDays    = 90
	defaultPruneInterval = 60
)

// RetentionDefaults configures fallback retention policy values for organizations
// that have not yet saved an explicit policy row.
type RetentionDefaults struct {
	LogRetentionDays     int
	MetricRetentionDays  int
	AutoPruneEnabled     bool
	PruneIntervalMinutes int
}

func (d RetentionDefaults) normalize(orgID string) domain.ObservabilityRetentionPolicy {
	logDays := d.LogRetentionDays
	if logDays < minRetentionDays || logDays > maxRetentionDays {
		logDays = defaultRetentionDays
	}
	metricDays := d.MetricRetentionDays
	if metricDays < minRetentionDays || metricDays > maxRetentionDays {
		metricDays = defaultMetricDays
	}
	interval := d.PruneIntervalMinutes
	if interval < minPruneIntervalMins || interval > maxPruneIntervalMins {
		interval = defaultPruneInterval
	}
	return domain.ObservabilityRetentionPolicy{
		OrgID:                orgID,
		LogRetentionDays:     logDays,
		MetricRetentionDays:  metricDays,
		AutoPruneEnabled:     d.AutoPruneEnabled,
		PruneIntervalMinutes: interval,
		UpdatedAt:            time.Now().UTC(),
	}
}

// PruneResult captures the outcome of a per-org retention prune pass.
type PruneResult struct {
	OrgID               string                              `json:"org_id"`
	PrunedLogs          int64                               `json:"pruned_logs"`
	PrunedMetrics       int64                               `json:"pruned_metrics"`
	LogRetentionDays    int                                 `json:"log_retention_days"`
	MetricRetentionDays int                                 `json:"metric_retention_days"`
	LogCutoff           time.Time                           `json:"log_cutoff"`
	MetricCutoff        time.Time                           `json:"metric_cutoff"`
	PrunedAt            time.Time                           `json:"pruned_at"`
	Policy              domain.ObservabilityRetentionPolicy `json:"policy"`
}

func (h *Handler) effectivePolicy(ctx context.Context, orgID string) (domain.ObservabilityRetentionPolicy, error) {
	p, found, err := h.Store.GetObservabilityRetentionPolicy(ctx, orgID)
	if err != nil {
		return domain.ObservabilityRetentionPolicy{}, err
	}
	if found {
		return p, nil
	}
	return h.defaults().normalize(orgID), nil
}

func (h *Handler) defaults() RetentionDefaults {
	if h.RetentionDefaults != nil {
		return *h.RetentionDefaults
	}
	return RetentionDefaults{
		LogRetentionDays:     defaultRetentionDays,
		MetricRetentionDays:  defaultMetricDays,
		AutoPruneEnabled:     true,
		PruneIntervalMinutes: defaultPruneInterval,
	}
}

// GetRetentionPolicy handles GET /api/v1/orgs/{orgId}/observability/retention (viewer+).
func (h *Handler) GetRetentionPolicy(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	policy, err := h.effectivePolicy(r.Context(), orgID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "retention_load_failed", "failed to load observability retention policy", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"policy":  policy,
		"backend": h.Store.BackendName(),
	})
}

// UpdateRetentionPolicy handles PUT /api/v1/orgs/{orgId}/observability/retention (admin+).
func (h *Handler) UpdateRetentionPolicy(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	current, err := h.effectivePolicy(r.Context(), orgID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "retention_load_failed", "failed to load observability retention policy", nil)
		return
	}

	var body struct {
		LogRetentionDays     *int  `json:"log_retention_days"`
		MetricRetentionDays  *int  `json:"metric_retention_days"`
		AutoPruneEnabled     *bool `json:"auto_prune_enabled"`
		PruneIntervalMinutes *int  `json:"prune_interval_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}

	updated := current
	updated.OrgID = orgID
	if body.LogRetentionDays != nil {
		if *body.LogRetentionDays < minRetentionDays || *body.LogRetentionDays > maxRetentionDays {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_log_retention_days",
				"log_retention_days must be between 1 and 3650", nil)
			return
		}
		updated.LogRetentionDays = *body.LogRetentionDays
	}
	if body.MetricRetentionDays != nil {
		if *body.MetricRetentionDays < minRetentionDays || *body.MetricRetentionDays > maxRetentionDays {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_metric_retention_days",
				"metric_retention_days must be between 1 and 3650", nil)
			return
		}
		updated.MetricRetentionDays = *body.MetricRetentionDays
	}
	if body.AutoPruneEnabled != nil {
		updated.AutoPruneEnabled = *body.AutoPruneEnabled
	}
	if body.PruneIntervalMinutes != nil {
		if *body.PruneIntervalMinutes < minPruneIntervalMins || *body.PruneIntervalMinutes > maxPruneIntervalMins {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_prune_interval_minutes",
				"prune_interval_minutes must be between 5 and 1440", nil)
			return
		}
		updated.PruneIntervalMinutes = *body.PruneIntervalMinutes
	}
	updated.UpdatedAt = time.Now().UTC()

	saved, err := h.Store.UpsertObservabilityRetentionPolicy(r.Context(), updated)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "retention_save_failed", "failed to save observability retention policy", nil)
		return
	}

	user, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        orgID,
		ActorUserID:  user.ID,
		ActorEmail:   user.Email,
		Action:       "observability.retention_updated",
		ResourceType: "observability_retention_policy",
		ResourceID:   orgID,
		Metadata: map[string]any{
			"log_retention_days":     saved.LogRetentionDays,
			"metric_retention_days":  saved.MetricRetentionDays,
			"auto_prune_enabled":     saved.AutoPruneEnabled,
			"prune_interval_minutes": saved.PruneIntervalMinutes,
		},
	})

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"policy":  saved,
		"backend": h.Store.BackendName(),
	})
}

// PruneOrgObservability handles POST /api/v1/orgs/{orgId}/observability/prune (admin+).
func (h *Handler) PruneOrgObservability(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	var body struct {
		LogRetentionDays    *int `json:"log_retention_days"`
		MetricRetentionDays *int `json:"metric_retention_days"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
			return
		}
	}

	policy, err := h.effectivePolicy(r.Context(), orgID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "retention_load_failed", "failed to load observability retention policy", nil)
		return
	}
	if body.LogRetentionDays != nil {
		if *body.LogRetentionDays < minRetentionDays || *body.LogRetentionDays > maxRetentionDays {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_log_retention_days",
				"log_retention_days must be between 1 and 3650", nil)
			return
		}
		policy.LogRetentionDays = *body.LogRetentionDays
	}
	if body.MetricRetentionDays != nil {
		if *body.MetricRetentionDays < minRetentionDays || *body.MetricRetentionDays > maxRetentionDays {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_metric_retention_days",
				"metric_retention_days must be between 1 and 3650", nil)
			return
		}
		policy.MetricRetentionDays = *body.MetricRetentionDays
	}

	res, err := RunOrgRetentionPrune(r.Context(), h.Store, h.Hub, policy)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "prune_failed", "failed to prune observability records", nil)
		return
	}

	user, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        orgID,
		ActorUserID:  user.ID,
		ActorEmail:   user.Email,
		Action:       "observability.pruned",
		ResourceType: "observability_retention_policy",
		ResourceID:   orgID,
		Metadata: map[string]any{
			"pruned_logs":           res.PrunedLogs,
			"pruned_metrics":        res.PrunedMetrics,
			"log_retention_days":    res.LogRetentionDays,
			"metric_retention_days": res.MetricRetentionDays,
		},
	})

	httputil.WriteJSON(w, http.StatusOK, res)
}

// RunOrgRetentionPrune executes a retention prune pass for a single organization policy
// and updates last_pruned_at in durable storage.
func RunOrgRetentionPrune(ctx context.Context, st store.Store, hub *Hub, policy domain.ObservabilityRetentionPolicy) (PruneResult, error) {
	if hub != nil {
		_ = hub.Flush(ctx)
	}
	now := time.Now().UTC()
	logCutoff := now.Add(-time.Duration(policy.LogRetentionDays) * 24 * time.Hour)
	metricCutoff := now.Add(-time.Duration(policy.MetricRetentionDays) * 24 * time.Hour)

	prunedLogs, err := st.PruneObservabilityLogsForOrg(ctx, policy.OrgID, logCutoff)
	if err != nil {
		return PruneResult{}, err
	}
	prunedMetrics, err := st.PruneObservabilityMetricRollups(ctx, metricCutoff)
	if err != nil {
		return PruneResult{}, err
	}

	policy.LastPrunedAt = &now
	policy.UpdatedAt = now
	saved, err := st.UpsertObservabilityRetentionPolicy(ctx, policy)
	if err != nil {
		return PruneResult{}, err
	}

	return PruneResult{
		OrgID:               policy.OrgID,
		PrunedLogs:          prunedLogs,
		PrunedMetrics:       prunedMetrics,
		LogRetentionDays:    saved.LogRetentionDays,
		MetricRetentionDays: saved.MetricRetentionDays,
		LogCutoff:           logCutoff,
		MetricCutoff:        metricCutoff,
		PrunedAt:            now,
		Policy:              saved,
	}, nil
}

// StartRetentionPruner runs a background goroutine that periodically evaluates all
// org retention policies with auto_prune_enabled=true and prunes expired logs and metric rollups.
// It stops cleanly when ctx is canceled.
func (h *Hub) StartRetentionPruner(ctx context.Context, st store.Store, checkInterval time.Duration) {
	if h == nil || st == nil {
		return
	}
	if checkInterval <= 0 {
		checkInterval = time.Minute
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		ticker := time.NewTicker(checkInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.runScheduledRetentionPrune(ctx, st)
			}
		}
	}()
}

func (h *Hub) runScheduledRetentionPrune(parentCtx context.Context, st store.Store) {
	ctx, cancel := context.WithTimeout(parentCtx, 15*time.Second)
	defer cancel()
	policies, err := st.ListObservabilityRetentionPolicies(ctx)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, p := range policies {
		if !p.AutoPruneEnabled {
			continue
		}
		interval := time.Duration(p.PruneIntervalMinutes) * time.Minute
		if interval < time.Duration(minPruneIntervalMins)*time.Minute {
			interval = time.Duration(defaultPruneInterval) * time.Minute
		}
		if p.LastPrunedAt != nil && now.Sub(*p.LastPrunedAt) < interval {
			continue
		}
		if res, err := RunOrgRetentionPrune(ctx, st, h, p); err == nil && (res.PrunedLogs > 0 || res.PrunedMetrics > 0) {
			h.Log("info", "observability", "", "", "auto-pruned expired observability records", map[string]any{
				"org_id":         p.OrgID,
				"pruned_logs":    res.PrunedLogs,
				"pruned_metrics": res.PrunedMetrics,
			})
		}
	}
}
