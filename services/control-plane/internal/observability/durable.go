package observability

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	defaultPersistQueueSize = 1024
	defaultRollupWindowMins = 60
	defaultRetentionDays    = 30
)

// AttachStore enables asynchronous durable log persistence and periodic metric rollups.
// Safe to call multiple times; subsequent calls after attachment are no-ops.
func (h *Hub) AttachStore(st store.Store, rollupInterval time.Duration) {
	if h == nil || st == nil {
		return
	}
	h.persistMu.Lock()
	if h.persistStore != nil || h.persistClosed {
		h.persistMu.Unlock()
		return
	}
	h.persistStore = st
	h.persistCh = make(chan domain.ObservabilityLog, defaultPersistQueueSize)
	h.flushCh = make(chan chan struct{}, 16)
	h.stopCh = make(chan struct{})
	h.wg.Add(1)
	h.persistMu.Unlock()

	go h.persistLoop(st, rollupInterval)
}

func (h *Hub) persistLoop(st store.Store, rollupInterval time.Duration) {
	defer h.wg.Done()

	var ticker *time.Ticker
	var tickCh <-chan time.Time
	if rollupInterval > 0 {
		ticker = time.NewTicker(rollupInterval)
		tickCh = ticker.C
		defer ticker.Stop()
	}
	telemetryTicker := time.NewTicker(5 * time.Second)
	defer telemetryTicker.Stop()

	writeOne := func(entry domain.ObservabilityLog) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = st.InsertObservabilityLog(ctx, entry)
		cancel()
	}

	drainPending := func() {
		for {
			select {
			case entry, ok := <-h.persistCh:
				if !ok {
					return
				}
				writeOne(entry)
			default:
				return
			}
		}
	}

	for {
		select {
		case entry, ok := <-h.persistCh:
			if !ok {
				return
			}
			writeOne(entry)
		case done := <-h.flushCh:
			drainPending()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = h.FlushTelemetry(ctx)
			cancel()
			close(done)
		case <-telemetryTicker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = h.FlushTelemetry(ctx)
			cancel()
		case <-tickCh:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_, _ = h.FlushMetricsRollup(ctx)
			_ = h.FlushTelemetry(ctx)
			cancel()
		case <-h.stopCh:
			drainPending()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = h.FlushTelemetry(ctx)
			cancel()
			return
		}
	}
}

func (h *Hub) enqueuePersist(e LogEntry) {
	if h == nil {
		return
	}
	h.persistMu.RLock()
	if h.persistStore == nil || h.persistClosed || h.persistCh == nil {
		h.persistMu.RUnlock()
		return
	}
	rec := domain.ObservabilityLog{
		ID:        e.ID,
		OrgID:     e.OrgID,
		ProjectID: e.ProjectID,
		Level:     e.Level,
		Component: e.Component,
		Message:   e.Message,
		RequestID: e.RequestID,
		Fields:    e.Fields,
		CreatedAt: e.Timestamp.UTC(),
	}
	// Non-blocking send so HTTP hot paths never stall on slow storage.
	select {
	case h.persistCh <- rec:
	default:
	}
	h.persistMu.RUnlock()
}

// Flush waits until all previously enqueued log entries have been persisted.
func (h *Hub) Flush(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.persistMu.RLock()
	if h.persistStore == nil || h.persistClosed || h.flushCh == nil {
		h.persistMu.RUnlock()
		return nil
	}
	done := make(chan struct{})
	select {
	case h.flushCh <- done:
	case <-ctx.Done():
		h.persistMu.RUnlock()
		return ctx.Err()
	}
	h.persistMu.RUnlock()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// FlushMetricsRollup upserts the current hourly metrics snapshot into the durable store.
func (h *Hub) FlushMetricsRollup(ctx context.Context) (domain.ObservabilityMetricRollup, error) {
	if h == nil || h.Metrics == nil {
		return domain.ObservabilityMetricRollup{}, errors.New("observability hub is not initialized")
	}
	h.persistMu.RLock()
	st := h.persistStore
	h.persistMu.RUnlock()
	if st == nil {
		return domain.ObservabilityMetricRollup{}, errors.New("durable observability store is not attached")
	}

	snap := h.Metrics.Snapshot()
	var completed, failed, deadLettered int64
	for _, byStatus := range snap.Jobs {
		completed += byStatus["completed"]
		failed += byStatus["failed"]
		deadLettered += byStatus["dead_lettered"] + byStatus["dlq"]
	}

	bucketStart := time.Now().UTC().Truncate(time.Hour)
	rollup := domain.ObservabilityMetricRollup{
		BucketStart:      bucketStart,
		WindowMinutes:    defaultRollupWindowMins,
		TotalRequests:    int64(snap.HTTP.Total),
		Status2xx:        int64(snap.HTTP.ByStatusClass["2xx"]),
		Status4xx:        int64(snap.HTTP.ByStatusClass["4xx"]),
		Status5xx:        int64(snap.HTTP.ByStatusClass["5xx"]),
		P95LatencyMs:     snap.Latency.P95Ms,
		JobsCompleted:    completed,
		JobsFailed:       failed,
		JobsDeadLettered: deadLettered,
	}
	return st.UpsertObservabilityMetricRollup(ctx, rollup)
}

// Close drains pending log writes, flushes a final metrics rollup, and stops the background worker.
func (h *Hub) Close(ctx context.Context) {
	if h == nil {
		return
	}
	_ = h.Flush(ctx)
	_, _ = h.FlushMetricsRollup(ctx)

	h.persistMu.Lock()
	if h.persistClosed || h.persistStore == nil {
		h.persistMu.Unlock()
		return
	}
	h.persistClosed = true
	close(h.stopCh)
	h.persistMu.Unlock()

	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// LogsHistory handles GET /api/v1/observability/logs/history (viewer+).
func (h *Handler) LogsHistory(w http.ResponseWriter, r *http.Request) {
	user, _ := identity.CurrentUser(r.Context())
	f, err := parseFilter(r)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_filter", err.Error(), nil)
		return
	}

	allowed := map[string]bool{}
	allowedList := make([]string, 0)
	orgs, _ := h.Store.ListOrgsForUser(r.Context(), user.ID)
	orgIDs := make([]string, 0, len(orgs))
	for _, o := range orgs {
		if f.OrgID != "" && o.ID != f.OrgID {
			continue
		}
		orgIDs = append(orgIDs, o.ID)
		projects, _ := h.Store.ListProjectsByOrg(r.Context(), o.ID)
		for _, p := range projects {
			if !allowed[p.ID] {
				allowed[p.ID] = true
				allowedList = append(allowedList, p.ID)
			}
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

	// Ensure recently emitted async logs are visible in durable history queries.
	if h.Hub != nil {
		_ = h.Hub.Flush(r.Context())
	}

	rawLevel := strings.ToLower(strings.TrimSpace(f.Level))
	exactLevel := strings.HasPrefix(rawLevel, "=")
	cleanLevel := strings.TrimPrefix(rawLevel, "=")
	if cleanLevel != "" {
		cleanLevel = NormalizeLevel(cleanLevel)
	}

	df := domain.ObservabilityLogFilter{
		ProjectID:  f.ProjectID,
		ProjectIDs: allowedList,
		OrgID:      f.OrgID,
		Level:      cleanLevel,
		ExactLevel: exactLevel,
		Component:  f.Component,
		Query:      f.Query,
		Since:      f.Since,
		Limit:      f.Limit,
	}
	rows, err := h.Store.QueryObservabilityLogs(r.Context(), df)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "observability_query_failed", "failed to query observability logs", nil)
		return
	}

	entries := make([]LogEntry, 0, len(rows))
	counts := map[string]int{"debug": 0, "info": 0, "warn": 0, "error": 0}
	compSet := map[string]bool{}
	for _, row := range rows {
		entries = append(entries, LogEntry{
			ID:        row.ID,
			Timestamp: row.CreatedAt,
			Level:     row.Level,
			OrgID:     row.OrgID,
			Component: row.Component,
			ProjectID: row.ProjectID,
			RequestID: row.RequestID,
			Message:   row.Message,
			Fields:    row.Fields,
		})
		counts[row.Level]++
		if row.Component != "" {
			compSet[row.Component] = true
		}
	}
	components := make([]string, 0, len(compSet))
	for c := range compSet {
		components = append(components, c)
	}
	sort.Strings(components)

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"logs":       entries,
		"count":      len(entries),
		"by_level":   counts,
		"components": components,
		"source":     "durable",
		"backend":    h.Store.BackendName(),
		"org_ids":    orgIDs,
	})
}

// MetricsHistory handles GET /api/v1/observability/metrics/history (viewer+).
func (h *Handler) MetricsHistory(w http.ResponseWriter, r *http.Request) {
	limit := 24
	if l := r.URL.Query().Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n <= 0 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer", nil)
			return
		}
		limit = n
	}
	rollups, err := h.Store.ListObservabilityMetricRollups(r.Context(), limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "observability_metrics_failed", "failed to query observability metrics", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"rollups": rollups,
		"count":   len(rollups),
		"backend": h.Store.BackendName(),
	})
}

// SnapshotMetrics handles POST /api/v1/observability/metrics/snapshot (admin+).
func (h *Handler) SnapshotMetrics(w http.ResponseWriter, r *http.Request) {
	if h.Hub == nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "observability_unavailable", "observability hub is not configured", nil)
		return
	}
	h.Hub.AttachStore(h.Store, 0)
	rollup, err := h.Hub.FlushMetricsRollup(r.Context())
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "snapshot_failed", "failed to snapshot observability metrics", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"rollup":  rollup,
		"backend": h.Store.BackendName(),
	})
}

// PruneLogs handles POST /api/v1/observability/logs/prune (admin+).
func (h *Handler) PruneLogs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RetentionDays *int `json:"retention_days"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
			return
		}
	}
	days := defaultRetentionDays
	if body.RetentionDays != nil {
		if *body.RetentionDays < 0 || *body.RetentionDays > 3650 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_retention_days", "retention_days must be between 0 and 3650", nil)
			return
		}
		days = *body.RetentionDays
	}
	if h.Hub != nil {
		_ = h.Hub.Flush(r.Context())
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	deleted, err := h.Store.PruneObservabilityLogs(r.Context(), cutoff)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "prune_failed", "failed to prune observability records", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"deleted_count":  deleted,
		"retention_days": days,
		"cutoff":         cutoff,
	})
}
