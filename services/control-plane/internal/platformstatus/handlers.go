package platformstatus

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type Handler struct {
	Store   store.Store
	Metrics *observability.Metrics
	Hub     *observability.Hub
	Region  string
}

func setPublicCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, If-None-Match")
}

func (h *Handler) PublicPreflight(w http.ResponseWriter, _ *http.Request) {
	setPublicCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func defaultSubprocessors() []domain.SubprocessorInfo {
	return []domain.SubprocessorInfo{
		{
			Name:      "Cloudflare",
			Purpose:   "Edge compute (Workers), global CDN, R2 object storage, DNS, and edge WAF",
			DataFlow:  "HTTP requests, static/SSR artifacts, signed R2 objects, edge logs",
			StatusURL: "https://www.cloudflarestatus.com/",
		},
		{
			Name:      "Neon",
			Purpose:   "Managed PostgreSQL 17 databases, connection pooling, and preview branches",
			DataFlow:  "Control-plane metadata and tenant application PostgreSQL data",
			StatusURL: "https://neonstatus.com/",
		},
		{
			Name:      "Railway",
			Purpose:   "Control-plane Go API and durable background job worker compute",
			DataFlow:  "API orchestration, release manifests, build pipelines, audit logs",
			StatusURL: "https://status.railway.com/",
		},
		{
			Name:      "Upstash",
			Purpose:   "Edge rate-limit counters, ephemeral cache, and optional queue transport",
			DataFlow:  "Rate-limit sliding windows and ephemeral cache keys (never authoritative registry)",
			StatusURL: "https://status.upstash.com/",
		},
		{
			Name:      "Resend",
			Purpose:   "Transactional email delivery (verification, alerts, studio templates)",
			DataFlow:  "Recipient email addresses and transactional message payloads",
			StatusURL: "https://resend-status.com/",
		},
	}
}

func worstStatus(a, b string) string {
	rank := map[string]int{
		"operational":          0,
		"degraded_performance": 1,
		"partial_outage":       2,
		"major_outage":         3,
	}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// GetPlatformStatus serves public GET /api/v1/platform/status with live DB probe,
// component health, SLO error-budget burn rate, incidents, and subprocessor inventory.
func (h *Handler) GetPlatformStatus(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)

	dbStart := time.Now()
	dbErr := h.Store.Ping(r.Context())
	dbLatency := float64(time.Since(dbStart).Microseconds()) / 1000.0
	dbStatus := "operational"
	dbDetail := "PostgreSQL primary reachable (" + h.Store.BackendName() + ")"
	if dbErr != nil {
		dbStatus = "major_outage"
		dbDetail = "Primary datastore ping failed"
	}

	incidents, err := h.Store.ListPlatformIncidents(r.Context(), 25)
	if err != nil {
		incidents = []domain.PlatformIncident{}
	}

	components := []domain.ComponentHealth{
		{ID: "control-plane", Name: "Control Plane API", Status: "operational", LatencyMs: 1.0, Detail: "Go modular monolith responding"},
		{ID: "postgres", Name: "PostgreSQL Primary & BaaS RLS", Status: dbStatus, LatencyMs: dbLatency, Detail: dbDetail},
		{ID: "edge-router", Name: "Edge Router & CDN", Status: "operational", LatencyMs: 0.8, Detail: "Immutable release routing & atomic rollbacks"},
		{ID: "storage-r2", Name: "R2 Signed Storage & Media Opt", Status: "operational", LatencyMs: 1.2, Detail: "Signed upload/download tokens & transform cache"},
		{ID: "realtime-sse", Name: "Realtime SSE Broker", Status: "operational", LatencyMs: 0.5, Detail: "Authenticated change streams & jti revocation"},
		{ID: "queues-email", Name: "Durable Queues & Email Worker", Status: "operational", LatencyMs: 0.9, Detail: "Outbox dispatch, DLQ replay & transactional mail"},
	}

	// Overlay any active unresolved incidents onto affected components.
	compIdx := map[string]int{}
	for i, c := range components {
		compIdx[c.ID] = i
	}
	activeCount := 0
	for _, inc := range incidents {
		if inc.Status == "resolved" || inc.Status == "scheduled" {
			continue
		}
		activeCount++
		mapped := "degraded_performance"
		if inc.Severity == "major" {
			mapped = "partial_outage"
		} else if inc.Severity == "critical" {
			mapped = "major_outage"
		}
		for _, cid := range inc.AffectedComponents {
			if idx, ok := compIdx[cid]; ok {
				components[idx].Status = worstStatus(components[idx].Status, mapped)
				components[idx].Detail = inc.Title
			}
		}
	}

	overall := "operational"
	for _, c := range components {
		overall = worstStatus(overall, c.Status)
	}

	var slo domain.SLOReport
	if h.Metrics != nil {
		slo = h.Metrics.SLOReport(99.9)
	} else {
		slo = domain.SLOReport{
			GeneratedAt:             time.Now().UTC(),
			SLOTargetPct:            99.9,
			AvailabilityPct:         100.0,
			ErrorBudgetTotalPct:     0.1,
			ErrorBudgetRemainingPct: 100.0,
			BurnStatus:              "healthy",
		}
	}

	if h.Hub != nil {
		flushCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		_ = h.Hub.FlushTelemetry(flushCtx)
		cancel()
	}
	rollingWindows := observability.QueryAllRollingWindows(r.Context(), h.Store)
	perRouteLatency, err := h.Store.ListPerRouteTelemetry(r.Context(), 24, 20)
	if err != nil {
		perRouteLatency = []domain.RouteLatencySummary{}
	}
	recentProbes, err := h.Store.ListSyntheticJourneyProbes(r.Context(), "", 50)
	if err != nil {
		recentProbes = []domain.SyntheticJourneyProbe{}
	}
	probeSummary := observability.SummarizeJourneyProbes(recentProbes)

	resp := map[string]any{
		"status":            overall,
		"checked_at":        time.Now().UTC().Format(time.RFC3339),
		"active_incidents":  activeCount,
		"components":        components,
		"slo":               slo,
		"rolling_windows":   rollingWindows,
		"per_route_latency": perRouteLatency,
		"journey_probes": map[string]any{
			"summary": probeSummary,
			"recent":  recentProbes,
		},
		"incidents":     incidents,
		"subprocessors": defaultSubprocessors(),
		"contacts": map[string]string{
			"security": "security@popdeploy.dev",
			"incident": "incidents@popdeploy.dev",
			"runbooks": "/guide#runbooks",
		},
	}

	// Deterministic ETag over structural status (excluding wall-clock checked_at / uptime)
	etagSeed, _ := json.Marshal(map[string]any{
		"status":           overall,
		"active_incidents": activeCount,
		"incidents":        incidents,
		"burn_status":      slo.BurnStatus,
		"db_status":        dbStatus,
	})
	sum := sha256.Sum256(etagSeed)
	etag := `"popdeploy-status-` + hex.EncodeToString(sum[:10]) + `"`

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=15")
	w.Header().Set("ETag", etag)
	if match := strings.TrimSpace(r.Header.Get("If-None-Match")); match != "" && (match == etag || match == "W/"+etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	payload, _ := json.Marshal(resp)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

// CreateIncident handles POST /api/v1/platform/incidents (Admin+).
func (h *Handler) CreateIncident(w http.ResponseWriter, r *http.Request) {
	user, _ := identity.CurrentUser(r.Context())
	var req struct {
		Title              string   `json:"title"`
		Severity           string   `json:"severity"`
		Status             string   `json:"status"`
		AffectedComponents []string `json:"affected_components"`
		Summary            string   `json:"summary"`
		PostmortemURL      string   `json:"postmortem_url"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_title", "incident title is required", nil)
		return
	}
	sev := strings.ToLower(strings.TrimSpace(req.Severity))
	if sev == "" {
		sev = "minor"
	}
	switch sev {
	case "minor", "major", "critical", "maintenance":
	default:
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_severity", "severity must be minor, major, critical, or maintenance", nil)
		return
	}
	st := strings.ToLower(strings.TrimSpace(req.Status))
	if st == "" {
		if sev == "maintenance" {
			st = "scheduled"
		} else {
			st = "investigating"
		}
	}
	switch st {
	case "investigating", "identified", "monitoring", "resolved", "scheduled":
	default:
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_status", "status must be investigating, identified, monitoring, resolved, or scheduled", nil)
		return
	}

	now := time.Now().UTC()
	var resolvedAt *time.Time
	if st == "resolved" {
		resolvedAt = &now
	}
	inc, err := h.Store.CreatePlatformIncident(r.Context(), domain.PlatformIncident{
		Title:              req.Title,
		Severity:           sev,
		Status:             st,
		AffectedComponents: req.AffectedComponents,
		Summary:            strings.TrimSpace(req.Summary),
		PostmortemURL:      strings.TrimSpace(req.PostmortemURL),
		StartedAt:          now,
		ResolvedAt:         resolvedAt,
		CreatedBy:          user.Email,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"incident": inc})
}

// UpdateIncident handles PATCH /api/v1/platform/incidents/{incidentId} (Admin+).
func (h *Handler) UpdateIncident(w http.ResponseWriter, r *http.Request) {
	incID := r.PathValue("incidentId")
	existing, err := h.Store.GetPlatformIncident(r.Context(), incID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "incident not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	var req struct {
		Title              *string  `json:"title"`
		Severity           *string  `json:"severity"`
		Status             *string  `json:"status"`
		AffectedComponents []string `json:"affected_components"`
		Summary            *string  `json:"summary"`
		PostmortemURL      *string  `json:"postmortem_url"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
		existing.Title = strings.TrimSpace(*req.Title)
	}
	if req.Severity != nil && strings.TrimSpace(*req.Severity) != "" {
		existing.Severity = strings.ToLower(strings.TrimSpace(*req.Severity))
	}
	if req.Status != nil && strings.TrimSpace(*req.Status) != "" {
		existing.Status = strings.ToLower(strings.TrimSpace(*req.Status))
		if existing.Status == "resolved" && existing.ResolvedAt == nil {
			now := time.Now().UTC()
			existing.ResolvedAt = &now
		}
	}
	if req.AffectedComponents != nil {
		existing.AffectedComponents = req.AffectedComponents
	}
	if req.Summary != nil {
		existing.Summary = strings.TrimSpace(*req.Summary)
	}
	if req.PostmortemURL != nil {
		existing.PostmortemURL = strings.TrimSpace(*req.PostmortemURL)
	}
	updated, err := h.Store.UpdatePlatformIncident(r.Context(), existing)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"incident": updated})
}
