package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Hub bundles the log buffer and metrics collector and is shared across modules.
type Hub struct {
	Logs    *LogBuffer
	Metrics *Metrics
	Broker  *LogBroker
	Region  string

	telemetryMu        sync.Mutex
	telemetryPending   map[string]*pendingRouteBucket
	telemetryFlushHook func(ctx context.Context, buckets []domain.TelemetryRouteBucket) error

	persistMu     sync.RWMutex
	persistStore  store.Store
	persistCh     chan domain.ObservabilityLog
	flushCh       chan chan struct{}
	stopCh        chan struct{}
	persistClosed bool
	wg            sync.WaitGroup
}

func NewHub() *Hub {
	return &Hub{Logs: NewLogBuffer(DefaultLogCapacity), Metrics: NewMetrics(), Broker: NewLogBroker()}
}

// Log records a structured platform log entry. Safe on a nil hub.
func (h *Hub) Log(level, component, projectID, requestID, message string, fields map[string]any) {
	if h == nil || h.Logs == nil {
		return
	}
	orgID := ""
	if fields != nil {
		if v, ok := fields["org_id"].(string); ok {
			orgID = v
		}
	}
	e := h.Logs.Append(LogEntry{
		Level:     level,
		OrgID:     orgID,
		Component: component,
		ProjectID: projectID,
		RequestID: requestID,
		Message:   message,
		Fields:    fields,
	})
	h.enqueuePersist(e)
	if projectID != "" && h.Broker != nil {
		h.Broker.Publish(projectID, logEntryToLiveEvent(e))
	}
}

// SetJob updates job metrics. Safe on a nil hub.
func (h *Hub) SetJob(jobID, jobType, status string) {
	if h == nil {
		return
	}
	h.Metrics.SetJob(jobID, jobType, status)
}

// SetUpgradeRun updates upgrade run metrics. Safe on a nil hub.
func (h *Hub) SetUpgradeRun(runID, status string) {
	if h == nil {
		return
	}
	h.Metrics.SetUpgradeRun(runID, status)
}

// IncWebhookDelivery counts webhook delivery outcomes. Safe on a nil hub.
func (h *Hub) IncWebhookDelivery(status string) {
	if h == nil {
		return
	}
	h.Metrics.IncWebhookDelivery(status)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

// projectFromPath extracts {projectId} from /api/v1/projects/{projectId}/...
func projectFromPath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "projects" {
		return parts[3]
	}
	return ""
}

// Middleware records request metrics and a structured http log entry per request.
func (h *Hub) Middleware(next http.Handler) http.Handler {
	if h == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		dur := time.Since(start)
		route := r.Pattern
		if route == "" {
			route = NormalizeShortCircuitRoute(r.URL.Path)
		} else if i := strings.IndexByte(route, ' '); i >= 0 {
			route = route[i+1:]
		}
		if r.URL.Path == "/metrics" || strings.HasSuffix(r.URL.Path, "/logs/stream") {
			return // do not let scrapes or SSE streams pollute request logs
		}
		h.Metrics.ObserveHTTP(r.Method, route, rec.status, dur)
		cacheHdr := w.Header().Get("X-Cache")
		if cacheHdr == "" {
			cacheHdr = w.Header().Get("CF-Cache-Status")
		}
		h.RecordRouteTelemetry(r.Method, route, rec.status, dur, cacheHdr)
		if r.Method == http.MethodOptions {
			return
		}
		level := "info"
		if rec.status >= 500 {
			level = "error"
		} else if rec.status >= 400 {
			level = "warn"
		}
		h.Log(level, "http", projectFromPath(r.URL.Path), httputil.RequestID(r.Context()),
			fmt.Sprintf("%s %s -> %d", r.Method, r.URL.Path, rec.status),
			map[string]any{
				"method":      r.Method,
				"path":        r.URL.Path,
				"route":       route,
				"status":      rec.status,
				"duration_ms": float64(dur.Microseconds()) / 1000,
			})
	})
}

// Handler serves the observability read endpoints.
type Handler struct {
	Hub               *Hub
	Store             store.Store
	RetentionDefaults *RetentionDefaults
	Monitors          *MonitorService
}

func parseFilter(r *http.Request) (LogFilter, error) {
	q := r.URL.Query()
	f := LogFilter{
		Level:     q.Get("level"),
		Component: q.Get("component"),
		Query:     q.Get("q"),
		ProjectID: q.Get("project_id"),
		OrgID:     q.Get("org_id"),
	}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 0 {
			return f, fmt.Errorf("limit must be a non-negative integer")
		}
		f.Limit = n
	}
	if s := q.Get("since"); s != "" {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			f.Since = t
		} else if secs, err := strconv.ParseInt(s, 10, 64); err == nil {
			if secs > 1e12 { // unix millis
				f.Since = time.UnixMilli(secs)
			} else {
				f.Since = time.Unix(secs, 0)
			}
		} else if d, err := time.ParseDuration(s); err == nil {
			f.Since = time.Now().Add(-d)
		} else {
			return f, fmt.Errorf("since must be RFC3339, unix seconds, or a duration like 15m")
		}
	}
	return f, nil
}

func (h *Handler) writeLogs(w http.ResponseWriter, r *http.Request, f LogFilter, scope map[string]any) {
	entries := h.Hub.Logs.Query(f)
	counts := map[string]int{"info": 0, "warn": 0, "error": 0}
	for _, e := range entries {
		counts[e.Level]++
	}
	resp := map[string]any{
		"logs":       entries,
		"count":      len(entries),
		"by_level":   counts,
		"components": h.Hub.Logs.Components(),
		"buffered":   h.Hub.Logs.Len(),
		"capacity":   h.Hub.Logs.Capacity(),
	}
	for k, v := range scope {
		resp[k] = v
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// ProjectLogs handles GET /api/v1/projects/{projectId}/logs (viewer+).
func (h *Handler) ProjectLogs(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	f, err := parseFilter(r)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_filter", err.Error(), nil)
		return
	}
	f.ProjectID = project.ID
	f.OrgID = ""
	h.writeLogs(w, r, f, map[string]any{"project_id": project.ID})
}

// GlobalLogs handles GET /api/v1/observability/logs (authenticated; limited to projects in the caller's orgs).
func (h *Handler) GlobalLogs(w http.ResponseWriter, r *http.Request) {
	user, _ := identity.CurrentUser(r.Context())
	f, err := parseFilter(r)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_filter", err.Error(), nil)
		return
	}
	allowed := map[string]bool{}
	orgs, _ := h.Store.ListOrgsForUser(r.Context(), user.ID)
	orgIDs := make([]string, 0, len(orgs))
	for _, o := range orgs {
		if f.OrgID != "" && o.ID != f.OrgID {
			continue
		}
		orgIDs = append(orgIDs, o.ID)
		projects, _ := h.Store.ListProjectsByOrg(r.Context(), o.ID)
		for _, p := range projects {
			allowed[p.ID] = true
		}
	}
	if f.OrgID != "" && len(orgIDs) == 0 {
		httputil.WriteError(w, r, http.StatusForbidden, "forbidden", "you are not a member of this organization", nil)
		return
	}
	if f.ProjectID != "" && !allowed[f.ProjectID] {
		httputil.WriteError(w, r, http.StatusForbidden, "forbidden", "you do not have access to this project", nil)
		return
	}
	f.ProjectIDs = allowed
	if f.OrgID != "" {
		// org filter is expressed through the allowed project set; global entries are excluded for org views
		f.OrgID = ""
		f.ProjectIDs = allowed
	}
	h.writeLogs(w, r, f, map[string]any{"scope": "orgs", "org_ids": orgIDs})
}

// MetricsJSON handles GET /api/v1/observability/metrics.
func (h *Handler) MetricsJSON(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, http.StatusOK, h.Hub.Metrics.Snapshot())
}

// SLOJSON handles GET /api/v1/observability/slo.
func (h *Handler) SLOJSON(w http.ResponseWriter, r *http.Request) {
	if h.Hub != nil {
		flushCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		_ = h.Hub.FlushTelemetry(flushCtx)
		cancel()
	}
	rep := h.Hub.Metrics.SLOReport(99.9)
	rolling := QueryAllRollingWindows(r.Context(), h.Store)
	perRoute, err := h.Store.ListPerRouteTelemetry(r.Context(), 24, 20)
	if err != nil {
		perRoute = []domain.RouteLatencySummary{}
	}
	probes, err := h.Store.ListSyntheticJourneyProbes(r.Context(), "", 50)
	if err != nil {
		probes = []domain.SyntheticJourneyProbe{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"generated_at":               rep.GeneratedAt,
		"slo_target_pct":             rep.SLOTargetPct,
		"availability_pct":           rep.AvailabilityPct,
		"total_requests":             rep.TotalRequests,
		"error_5xx_requests":         rep.Error5xxRequests,
		"error_budget_total_pct":     rep.ErrorBudgetTotalPct,
		"error_budget_remaining_pct": rep.ErrorBudgetRemainingPct,
		"burn_rate":                  rep.BurnRate,
		"burn_status":                rep.BurnStatus,
		"p50_ms":                     rep.P50Ms,
		"p95_ms":                     rep.P95Ms,
		"p99_ms":                     rep.P99Ms,
		"uptime_seconds":             rep.UptimeSeconds,
		"rolling_windows":            rolling,
		"per_route_latency":          perRoute,
		"journey_probes": map[string]any{
			"summary": SummarizeJourneyProbes(probes),
			"recent":  probes,
		},
	})
}

// Prometheus handles GET /metrics.
func (h *Handler) Prometheus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	out := h.Hub.Metrics.Prometheus()
	fmt.Fprintf(w, "%seco_log_buffer_entries %d\n", out, h.Hub.Logs.Len())
}

var _ = context.Background
var _ = json.Marshal
