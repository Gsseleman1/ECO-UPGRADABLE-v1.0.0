package workers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Options configures the Worker observability handler.
type Options struct {
	DeployMode                string // stub | live
	AccountID                 string
	APIToken                  string
	WorkersSubdomain          string
	AppDomain                 string
	GraphQLURL                string // optional override (tests)
	AllowPrivateNetworkProbes bool
}

// Handler serves live Worker analytics, structured runtime logs, and live edge probes.
type Handler struct {
	Store       store.Store
	Obs         *observability.Hub
	Analytics   *CloudflareAnalyticsClient
	ProbeClient *http.Client
	Logger      *slog.Logger
	opts        Options
}

func NewHandler(st store.Store, opts Options, logger *slog.Logger) *Handler {
	opts.DeployMode = strings.ToLower(strings.TrimSpace(opts.DeployMode))
	if opts.DeployMode != "live" {
		opts.DeployMode = "stub"
	}
	opts.WorkersSubdomain = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(opts.WorkersSubdomain)), "https://"), ".workers.dev")
	h := &Handler{
		Store:       st,
		ProbeClient: httputil.NewSafeHTTPClient(10*time.Second, opts.AllowPrivateNetworkProbes),
		Logger:      logger,
		opts:        opts,
	}
	if opts.DeployMode == "live" && opts.AccountID != "" && opts.APIToken != "" {
		c := NewCloudflareAnalyticsClient(opts.AccountID, opts.APIToken)
		if opts.GraphQLURL != "" {
			c.GraphQLURL = opts.GraphQLURL
		}
		h.Analytics = c
	}
	return h
}

// Mode returns "live" only when CLOUDFLARE_DEPLOY_MODE=live and Cloudflare credentials are present.
func (h *Handler) Mode() string {
	if h.opts.DeployMode == "live" && h.Analytics != nil && h.Analytics.Configured() {
		return "live"
	}
	return "stub"
}

func (h *Handler) project(w http.ResponseWriter, r *http.Request) (domain.Project, bool) {
	p, err := h.Store.GetProject(r.Context(), r.PathValue("projectId"))
	if err != nil {
		httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
		return domain.Project{}, false
	}
	return p, true
}

func scriptSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "app"
	}
	return out
}

func (h *Handler) resolveWorker(ctx context.Context, project domain.Project) (string, string) {
	scriptName := scriptSlug(project.Slug)
	sub := h.opts.WorkersSubdomain
	if sub == "" {
		sub = "popdeploy"
	}
	workerURL := fmt.Sprintf("https://%s.%s.workers.dev", scriptName, sub)

	deps, err := h.Store.ListDeployments(ctx, project.ID)
	if err != nil {
		return scriptName, workerURL
	}
	var best *domain.Deployment
	for i := range deps {
		d := &deps[i]
		if d.IsPreview || d.ArchivedAt != nil || d.Environment != "production" || d.Status != "ready" {
			continue
		}
		if best == nil || d.CreatedAt.After(best.CreatedAt) {
			best = d
		}
	}
	if best != nil && strings.TrimSpace(best.PreviewURL) != "" {
		raw := strings.TrimSpace(best.PreviewURL)
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			workerURL = strings.TrimRight(raw, "/")
			if strings.HasSuffix(strings.ToLower(u.Hostname()), ".workers.dev") {
				if label, _, ok := strings.Cut(strings.ToLower(u.Hostname()), "."); ok && label != "" {
					scriptName = label
				}
			}
		}
	}
	return scriptName, workerURL
}

// GetMetrics handles GET /api/v1/projects/{projectId}/workers/metrics?window=1h|24h|7d.
func (h *Handler) GetMetrics(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	win, _, _ := NormalizeWindow(r.URL.Query().Get("window"))
	workerName, workerURL := h.resolveWorker(r.Context(), project)

	if h.Mode() == "live" {
		totals, series, err := h.Analytics.QueryWorkerMetrics(r.Context(), workerName, win)
		if err != nil {
			if h.Logger != nil {
				h.Logger.Warn("cloudflare worker analytics query failed", "project_id", project.ID, "worker", workerName, "error", err.Error())
			}
			httputil.WriteJSON(w, http.StatusOK, WorkerMetricsResponse{
				ProjectID:   project.ID,
				WorkerName:  workerName,
				WorkerURL:   workerURL,
				Window:      win,
				Source:      "cloudflare_live",
				Warning:     "Cloudflare Analytics API returned an error (" + err.Error() + "). Ensure your token has Account Analytics:Read permission.",
				Totals:      WorkerMetricsTotals{},
				Series:      []WorkerMetricsBucket{},
				GeneratedAt: time.Now().UTC(),
			})
			return
		}
		warning := ""
		if totals.Requests == 0 {
			warning = "No live Worker invocations recorded in Cloudflare for this window yet. Click Probe Live Worker to generate traffic."
		}
		httputil.WriteJSON(w, http.StatusOK, WorkerMetricsResponse{
			ProjectID:   project.ID,
			WorkerName:  workerName,
			WorkerURL:   workerURL,
			Window:      win,
			Source:      "cloudflare_live",
			Warning:     warning,
			Totals:      totals,
			Series:      series,
			GeneratedAt: time.Now().UTC(),
		})
		return
	}

	httputil.WriteJSON(w, http.StatusOK, BuildStubMetrics(project.ID, workerName, workerURL, win))
}

// ListLogs handles GET /api/v1/projects/{projectId}/workers/logs?level=all|info|warn|error&q=&limit=50.
func (h *Handler) ListLogs(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	level := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("level")))
	if level == "" {
		level = "all"
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}

	logs, err := h.Store.ListWorkerRuntimeLogs(r.Context(), domain.WorkerRuntimeLogFilter{
		ProjectID: project.ID,
		Level:     level,
		Query:     q,
		Limit:     limit,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not list worker logs", nil)
		return
	}

	workerName, workerURL := h.resolveWorker(r.Context(), project)
	source := "stub"
	if h.Mode() == "live" {
		source = "cloudflare_live"
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"logs":        logs,
		"total":       len(logs),
		"project_id":  project.ID,
		"worker_name": workerName,
		"worker_url":  workerURL,
		"mode":        h.Mode(),
		"source":      source,
	})
}

func randomRayID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b) + "-DAR"
}

// ProbeWorker handles POST /api/v1/projects/{projectId}/workers/logs/probe.
func (h *Handler) ProbeWorker(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		_ = httputil.DecodeJSON(r, &req)
	}
	probePath := strings.TrimSpace(req.Path)
	if probePath == "" {
		probePath = "/"
	}
	if !strings.HasPrefix(probePath, "/") {
		probePath = "/" + probePath
	}

	workerName, workerURL := h.resolveWorker(r.Context(), project)
	targetURL := strings.TrimRight(workerURL, "/") + probePath

	entry := domain.WorkerRuntimeLog{
		ProjectID:  project.ID,
		OrgID:      project.OrgID,
		WorkerName: workerName,
		Method:     http.MethodGet,
		Path:       probePath,
		CreatedAt:  time.Now().UTC(),
	}

	if h.Mode() == "live" {
		entry.Source = "cloudflare_edge"
		start := time.Now()
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := httputil.ValidatePublicURL(r.Context(), targetURL, h.opts.AllowPrivateNetworkProbes); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "probe target blocked by SSRF guard: "+err.Error(), nil)
			return
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			entry.Level = "error"
			entry.StatusCode = 0
			entry.DurationMs = round2(float64(time.Since(start).Microseconds()) / 1000.0)
			entry.Message = "Live probe request build failed: " + err.Error()
		} else {
			httpReq.Header.Set("User-Agent", "PopDeploy-EdgeProbe/1.0")
			hc := h.ProbeClient
			if hc == nil {
				hc = &http.Client{Timeout: 10 * time.Second}
			}
			resp, err := hc.Do(httpReq)
			entry.DurationMs = round2(float64(time.Since(start).Microseconds()) / 1000.0)
			if err != nil {
				entry.Level = "error"
				entry.StatusCode = 0
				entry.Message = fmt.Sprintf("GET %s failed: %s", targetURL, err.Error())
			} else {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				entry.StatusCode = resp.StatusCode
				entry.RayID = strings.TrimSpace(resp.Header.Get("cf-ray"))
				if resp.StatusCode >= 500 {
					entry.Level = "error"
				} else if resp.StatusCode >= 400 {
					entry.Level = "warn"
				} else {
					entry.Level = "info"
				}
				entry.Message = fmt.Sprintf("Live edge probe GET %s -> %d (%0.1fms)", probePath, resp.StatusCode, entry.DurationMs)
			}
		}
	} else {
		// Stub mode: deterministic simulated edge probe
		entry.Source = "runtime"
		entry.Level = "info"
		entry.StatusCode = http.StatusOK
		entry.DurationMs = round2(18.4 + float64(time.Now().UnixNano()%270)/10.0)
		entry.RayID = randomRayID("stub-")
		entry.Message = fmt.Sprintf("Simulated edge probe GET %s -> 200 OK (%0.1fms)", probePath, entry.DurationMs)
	}

	saved, err := h.Store.InsertWorkerRuntimeLog(r.Context(), entry)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not record worker probe log", nil)
		return
	}
	if h.Obs != nil && h.Obs.Broker != nil {
		h.Obs.Broker.Publish(project.ID, observability.WorkerLogToLiveEvent(saved))
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"log":        saved,
		"worker_url": workerURL,
		"target_url": targetURL,
		"mode":       h.Mode(),
	})
}
