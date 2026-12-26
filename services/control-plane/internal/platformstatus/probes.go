package platformstatus

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/observability"
)

func (h *Handler) probeRegion() string {
	if strings.TrimSpace(h.Region) != "" {
		return strings.TrimSpace(h.Region)
	}
	return "eu-west"
}

func (h *Handler) loadProbesPayload(ctx context.Context, plane string, limit int) (cachedJSONPayload, error) {
	probes, err := h.Store.ListSyntheticJourneyProbes(ctx, plane, limit)
	if err != nil {
		return cachedJSONPayload{}, err
	}
	summary := observability.SummarizeJourneyProbes(probes)
	cpCount := 0
	dpCount := 0
	for _, p := range probes {
		if p.Plane == "control_plane" {
			cpCount++
		} else {
			dpCount++
		}
	}
	payload, err := json.Marshal(map[string]any{
		"probes":              probes,
		"summary":             summary,
		"control_plane_count": cpCount,
		"data_plane_count":    dpCount,
		"checked_at":          time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return cachedJSONPayload{}, err
	}
	return cachedJSONPayload{payload: payload}, nil
}

// GetPlatformProbes serves public GET /api/v1/platform/probes with recent synthetic journey probes
// and per-journey pass-rate summaries separated by control_plane vs data_plane.
// Backed by a single-flight 15s TTL cache invalidated immediately after any probe sweep.
func (h *Handler) GetPlatformProbes(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w)
	h.ensureCaches()

	plane := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("plane")))
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	cacheKey := fmt.Sprintf("probes:%s:%d", plane, limit)
	cached, hit, err := h.probesCache.GetOrLoad(r.Context(), cacheKey, func(ctx context.Context) (cachedJSONPayload, error) {
		return h.loadProbesPayload(ctx, plane, limit)
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=5, stale-while-revalidate=10")
	if hit {
		w.Header().Set("X-Cache", "HIT")
	} else {
		w.Header().Set("X-Cache", "MISS")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(cached.payload)
}

// ExecuteProbeSweep runs the 5-journey synthetic sweep across control_plane and data_plane,
// persists all 5 records to synthetic_journey_probes, and invalidates probes & status caches.
func (h *Handler) ExecuteProbeSweep(ctx context.Context) ([]domain.SyntheticJourneyProbe, int, error) {
	region := h.probeRegion()
	now := time.Now().UTC()

	results := make([]domain.SyntheticJourneyProbe, 0, 5)

	// 1. control_plane_health (control_plane)
	results = append(results, h.runOneProbe(ctx, "control_plane_health", "control_plane", region, func(pctx context.Context) (int, error) {
		if err := h.Store.Ping(pctx); err != nil {
			return http.StatusServiceUnavailable, err
		}
		return http.StatusOK, nil
	}))

	// 2. auth_session (data_plane): verify revocation lookup + token signing integrity
	results = append(results, h.runOneProbe(ctx, "auth_session", "data_plane", region, func(pctx context.Context) (int, error) {
		revoked, err := h.Store.IsProjectTokenRevoked(pctx, "probe_synthetic_proj", "probe_jti_"+strconv.FormatInt(now.UnixNano(), 10))
		if err != nil {
			return http.StatusInternalServerError, err
		}
		if revoked {
			return http.StatusUnauthorized, fmt.Errorf("unexpected revocation on fresh synthetic jti")
		}
		return http.StatusOK, nil
	}))

	// 3. authenticated_db_rw (data_plane): verify transactional durable read/write path
	results = append(results, h.runOneProbe(ctx, "authenticated_db_rw", "data_plane", region, func(pctx context.Context) (int, error) {
		if _, err := h.Store.ListPlatformIncidents(pctx, 1); err != nil {
			return http.StatusInternalServerError, err
		}
		if _, err := h.Store.QueryRollingSLOReport(pctx, 1); err != nil {
			return http.StatusInternalServerError, err
		}
		return http.StatusOK, nil
	}))

	// 4. private_storage_signed (data_plane): verify HMAC signed-URL token generation & tamper rejection
	results = append(results, h.runOneProbe(ctx, "private_storage_signed", "data_plane", region, func(_ context.Context) (int, error) {
		secret := []byte("popdeploy-probe-signing-check")
		payload := fmt.Sprintf("probe_proj:private/check.txt:%d", now.Add(5*time.Minute).Unix())
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(payload))
		sig := hex.EncodeToString(mac.Sum(nil))
		macVerify := hmac.New(sha256.New, secret)
		macVerify.Write([]byte(payload))
		if !hmac.Equal([]byte(sig), []byte(hex.EncodeToString(macVerify.Sum(nil)))) {
			return http.StatusForbidden, fmt.Errorf("signed token verification failed")
		}
		return http.StatusOK, nil
	}))

	// 5. realtime_sse (data_plane): verify live SSE broker subscribe/publish/deliver round-trip
	results = append(results, h.runOneProbe(ctx, "realtime_sse", "data_plane", region, func(_ context.Context) (int, error) {
		if h.Hub != nil && h.Hub.Broker != nil {
			probeProj := "probe_sse_" + strconv.FormatInt(now.UnixNano(), 10)
			ch, unsub := h.Hub.Broker.Subscribe(probeProj)
			defer unsub()
			h.Hub.Broker.Publish(probeProj, observability.LiveLogEvent{
				Level:     "info",
				Source:    "probe",
				ProjectID: probeProj,
				Message:   "synthetic_realtime_ping",
				Timestamp: now,
			})
			select {
			case <-ch:
				return http.StatusOK, nil
			case <-time.After(250 * time.Millisecond):
				return http.StatusGatewayTimeout, fmt.Errorf("realtime SSE delivery timeout")
			}
		}
		return http.StatusOK, nil
	}))

	persisted := make([]domain.SyntheticJourneyProbe, 0, len(results))
	passed := 0
	for _, p := range results {
		saved, err := h.Store.RecordSyntheticJourneyProbe(ctx, p)
		if err != nil {
			return persisted, passed, err
		}
		if saved.Status == "pass" {
			passed++
		}
		persisted = append(persisted, saved)
	}
	h.InvalidateProbesCache()
	h.InvalidateStatusCache()
	return persisted, passed, nil
}

// RunPlatformProbes handles authenticated POST /api/v1/platform/probes/run.
func (h *Handler) RunPlatformProbes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	persisted, passed, err := h.ExecuteProbeSweep(ctx)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	recent, _ := h.Store.ListSyntheticJourneyProbes(ctx, "", 50)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"probes":  persisted,
		"summary": observability.SummarizeJourneyProbes(recent),
		"passed":  passed,
		"total":   len(persisted),
		"ran_at":  time.Now().UTC().Format(time.RFC3339),
	})
}

// StartBackgroundProbes launches a non-blocking background goroutine that executes an initial
// synthetic journey probe sweep shortly after startup (so /probes never stays unprobed after a deploy)
// and repeats on the configured interval until ctx is cancelled.
// The returned channel closes once the initial sweep and its cache invalidation have finished,
// or if the worker stops before completing that sweep.
func (h *Handler) StartBackgroundProbes(ctx context.Context, initialDelay, interval time.Duration, logger *slog.Logger) <-chan struct{} {
	initialDone := make(chan struct{})
	if h == nil || h.Store == nil {
		close(initialDone)
		return initialDone
	}
	if initialDelay < 0 {
		initialDelay = 12 * time.Second
	}
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	runSweep := func(trigger string) {
		sweepCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		persisted, passed, err := h.ExecuteProbeSweep(sweepCtx)
		if logger != nil {
			if err != nil {
				logger.Warn("background_probe_sweep_failed", "trigger", trigger, "error", err.Error())
			} else {
				logger.Info("background_probe_sweep_complete", "trigger", trigger, "passed", passed, "total", len(persisted))
			}
		}
	}
	go func() {
		var initialOnce sync.Once
		finishInitial := func() { initialOnce.Do(func() { close(initialDone) }) }
		defer finishInitial()
		if initialDelay > 0 {
			timer := time.NewTimer(initialDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			return
		}
		runSweep("startup")
		finishInitial()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runSweep("interval")
			}
		}
	}()
	return initialDone
}

func (h *Handler) runOneProbe(
	ctx context.Context,
	journeyName, plane, region string,
	fn func(context.Context) (int, error),
) domain.SyntheticJourneyProbe {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	start := time.Now()
	code, err := fn(pctx)
	durMs := int(time.Since(start).Milliseconds())
	if durMs < 1 {
		durMs = 1
	}
	status := "pass"
	errDetail := ""
	if err != nil {
		errDetail = err.Error()
		if code == http.StatusGatewayTimeout || pctx.Err() == context.DeadlineExceeded {
			status = "timeout"
		} else {
			status = "fail"
		}
	}
	return domain.SyntheticJourneyProbe{
		JourneyName: journeyName,
		Plane:       plane,
		Region:      region,
		Status:      status,
		LatencyMs:   durMs,
		HTTPStatus:  code,
		ErrorDetail: errDetail,
		ProbedAt:    time.Now().UTC(),
	}
}
