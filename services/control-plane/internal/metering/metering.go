// Package metering records best-effort resource usage events for the billing stub.
package metering

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Known meter names.
const (
	MeterDeploymentTriggered = "deployment.triggered"
	MeterR2BucketCreated     = "r2.bucket_created"
	MeterR2PresignPut        = "r2.presign_put"
	MeterR2PresignGet        = "r2.presign_get"
	MeterDBProvisioned       = "db.provisioned"
	MeterDBBranched          = "db.branched"
	MeterUpgradeApplied      = "upgrade.applied"

	// Batch 6
	MeterDeploymentRolledBack  = "deployment.rolled_back"
	MeterR2CORSUpdated         = "r2.cors_updated"
	MeterR2PublicAccessUpdated = "r2.public_access_updated"
	MeterDBPaused              = "db.paused"
	MeterDBResumed             = "db.resumed"
	MeterUpgradeRolledBack     = "upgrade.rolled_back"
	MeterEnvSecretRevealed     = "env.secret_revealed"
	MeterEnvKeysRotated        = "env.keys_rotated"
	MeterWebhookDelivered      = "webhook.delivered"

	// Batch 7
	MeterDBBackupCreated          = "db.backup_created"
	MeterDeploymentPreviewCreated = "deployment.preview_created"
)

// Recorder writes usage events. A nil *Recorder is a no-op, so handlers can hold an optional recorder.
type Recorder struct {
	Store  store.Store
	Logger *slog.Logger
}

func NewRecorder(st store.Store, logger *slog.Logger) *Recorder {
	return &Recorder{Store: st, Logger: logger}
}

// Record stores a usage event synchronously but never fails the caller; errors are logged.
func (r *Recorder) Record(ctx context.Context, orgID, projectID, meter string, quantity float64, unit string, metadata map[string]any) {
	if r == nil || r.Store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := r.Store.RecordUsageEvent(ctx, domain.UsageEvent{
		OrgID: orgID, ProjectID: projectID, Meter: meter, Quantity: quantity, Unit: unit, Metadata: metadata,
	})
	if err != nil && r.Logger != nil {
		r.Logger.Warn("usage_event_record_failed", "meter", meter, "project_id", projectID, "error", err.Error())
	}
}

// routeMeters maps successful mutating requests to meters: method + path suffix pattern.
type routeMeter struct {
	method string
	suffix string // matched against the path; "{}" segments are wildcards
	meter  string
}

var routeMeters = []routeMeter{
	{http.MethodPost, "/api/v1/projects/{}/deployments", MeterDeploymentTriggered},
	{http.MethodPost, "/api/v1/projects/{}/storage/buckets", MeterR2BucketCreated},
	{http.MethodPost, "/api/v1/projects/{}/storage/buckets/{}/objects/presign", MeterR2PresignPut},
	{http.MethodPost, "/api/v1/projects/{}/storage/buckets/{}/objects/presign-get", MeterR2PresignGet},
	{http.MethodPost, "/api/v1/projects/{}/databases", MeterDBProvisioned},
	{http.MethodPost, "/api/v1/projects/{}/databases/{}/branch", MeterDBBranched},
	{http.MethodPost, "/api/v1/projects/{}/upgrades/apply", MeterUpgradeApplied},

	// Batch 6
	{http.MethodPost, "/api/v1/projects/{}/deployments/{}/rollback", MeterDeploymentRolledBack},
	{http.MethodPut, "/api/v1/projects/{}/storage/buckets/{}/cors", MeterR2CORSUpdated},
	{http.MethodPatch, "/api/v1/projects/{}/storage/buckets/{}/public-access", MeterR2PublicAccessUpdated},
	{http.MethodPost, "/api/v1/projects/{}/databases/{}/pause", MeterDBPaused},
	{http.MethodPost, "/api/v1/projects/{}/databases/{}/resume", MeterDBResumed},
	{http.MethodPost, "/api/v1/projects/{}/upgrades/{}/rollback", MeterUpgradeRolledBack},
	{http.MethodPost, "/api/v1/projects/{}/env-vars/{}/reveal", MeterEnvSecretRevealed},

	// Batch 7
	{http.MethodPost, "/api/v1/projects/{}/databases/{}/backups", MeterDBBackupCreated},
}

func matchRoute(pattern, path string) (projectID string, ok bool) {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	xs := strings.Split(strings.Trim(path, "/"), "/")
	if len(ps) != len(xs) {
		return "", false
	}
	for i := range ps {
		if ps[i] == "{}" {
			if i == 3 {
				projectID = xs[i]
			}
			continue
		}
		if ps[i] != xs[i] {
			return "", false
		}
	}
	return projectID, true
}

type statusWriter struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if len(w.body) < 4096 {
		w.body = append(w.body, b...)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Middleware records a usage event after a successful (2xx) metered request.
// Recording happens after the response is written, so it never blocks the client path materially.
func (r *Recorder) Middleware(st store.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if r == nil || (req.Method != http.MethodPost && req.Method != http.MethodPut && req.Method != http.MethodPatch) {
				next.ServeHTTP(w, req)
				return
			}
			meter := ""
			projectID := ""
			for _, rm := range routeMeters {
				if rm.method == req.Method {
					if pid, ok := matchRoute(rm.suffix, req.URL.Path); ok {
						meter, projectID = rm.meter, pid
						break
					}
				}
			}
			if meter == "" {
				next.ServeHTTP(w, req)
				return
			}
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, req)
			if sw.status < 200 || sw.status >= 300 {
				return
			}
			meta := map[string]any{"path": req.URL.Path, "status": sw.status}
			var resp map[string]any
			if json.Unmarshal(sw.body, &resp) == nil {
				for _, k := range []string{"id", "job_id", "bucket_id", "object_key"} {
					if v, ok := resp[k]; ok {
						meta[k] = v
					}
				}
			}
			orgID := ""
			if p, err := st.GetProject(req.Context(), projectID); err == nil {
				orgID = p.OrgID
			}
			r.Record(req.Context(), orgID, projectID, meter, 1, "count", meta)
		})
	}
}

// Handler serves usage summary endpoints.
type Handler struct {
	Store store.Store
}

// ProjectUsage: GET /api/v1/projects/{projectId}/usage?meter=<meter>&limit=<n>
// Returns aggregated totals (with estimated stub cost) plus recent individual events.
// With ?meter=, both the totals and the recent events are restricted to that meter.
func (h *Handler) ProjectUsage(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	meter := strings.TrimSpace(r.URL.Query().Get("meter"))
	limit := 25
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 1000 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be an integer between 1 and 1000", nil)
			return
		}
		limit = n
	}
	summary, err := h.Store.GetUsageSummary(r.Context(), "project", project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load usage summary", nil)
		return
	}
	fetch := limit
	if meter != "" {
		fetch = 100000
	}
	events, err := h.Store.ListUsageEventsByProject(r.Context(), project.ID, fetch)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load usage events", nil)
		return
	}
	if meter != "" {
		filtered := make([]domain.UsageEvent, 0)
		for _, e := range events {
			if e.Meter == meter {
				filtered = append(filtered, e)
			}
		}
		events = filtered
		meters := make([]domain.UsageMeterTotal, 0, 1)
		var totalEvents int64
		var totalCents float64
		for _, m := range summary.Meters {
			if m.Meter == meter {
				meters = append(meters, m)
				totalEvents += m.Events
				totalCents += m.EstimatedUSDCents
			}
		}
		summary.Meters = meters
		summary.TotalEvents = totalEvents
		summary.EstimatedTotalUSDCents = totalCents
		summary.EstimatedTotalUSD = totalCents / 100
	}
	if len(events) > limit {
		events = events[:limit]
	}
	activeMeters := len(summary.Meters)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID, "summary": summary, "recent_events": events, "stub_pricing_usd_cents": store.StubMeterPricesUSDCents,
		"active_meters": activeMeters, "known_meters": store.KnownMeters(), "meter_filter": meter, "limit": limit,
	})
}

func (h *Handler) OrgUsage(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	summary, err := h.Store.GetUsageSummary(r.Context(), "org", orgID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load usage summary", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"org_id": orgID, "summary": summary, "stub_pricing_usd_cents": store.StubMeterPricesUSDCents,
	})
}

type customEventRequest struct {
	Meter    string         `json:"meter"`
	Quantity float64        `json:"quantity"`
	Unit     string         `json:"unit"`
	Metadata map[string]any `json:"metadata"`
}

func (h *Handler) RecordCustom(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var req customEventRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	meter := strings.TrimSpace(req.Meter)
	if meter == "" || len(meter) > 100 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_meter", "meter is required (max 100 characters)", nil)
		return
	}
	if req.Quantity < 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_quantity", "quantity must be >= 0", nil)
		return
	}
	ev, err := h.Store.RecordUsageEvent(r.Context(), domain.UsageEvent{
		OrgID: project.OrgID, ProjectID: project.ID, Meter: meter, Quantity: req.Quantity, Unit: req.Unit, Metadata: req.Metadata,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record usage event", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, ev)
}
