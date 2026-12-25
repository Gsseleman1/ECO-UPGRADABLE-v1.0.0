package analytics

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const maxCollectBodyBytes = 16 * 1024

// Handler serves public cookieless ingestion/beacon endpoints and RBAC-protected summary/settings APIs.
type Handler struct {
	Store        store.Store
	APIPublicURL string
	Salt         string
}

type collectVitalInput struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

type collectPayload struct {
	Type       string              `json:"type"` // "pageview" | "vitals" | "both"
	Path       string              `json:"path"`
	Referrer   string              `json:"referrer"`
	Country    string              `json:"country"`
	StatusCode int                 `json:"status_code"`
	Vitals     []collectVitalInput `json:"vitals"`
}

func setPublicAnalyticsCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "86400")
}

// CollectPreflight handles OPTIONS /api/v1/projects/{projectId}/analytics/collect.
func (h *Handler) CollectPreflight(w http.ResponseWriter, _ *http.Request) {
	setPublicAnalyticsCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

// Collect handles POST /api/v1/projects/{projectId}/analytics/collect (public, CORS-enabled).
func (h *Handler) Collect(w http.ResponseWriter, r *http.Request) {
	setPublicAnalyticsCORS(w)
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_project", "projectId is required", nil)
		return
	}
	if _, err := h.Store.GetProject(r.Context(), projectID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to verify project", nil)
		return
	}

	settings, err := h.Store.GetAnalyticsSettings(r.Context(), projectID)
	if err == nil && !settings.Enabled {
		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{
			"accepted": false,
			"reason":   "analytics_disabled",
		})
		return
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, maxCollectBodyBytes+1))
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_body", "failed to read payload", nil)
		return
	}
	if len(raw) > maxCollectBodyBytes {
		httputil.WriteError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "analytics payload exceeds 16 KB limit", nil)
		return
	}

	var req collectPayload
	if err := json.Unmarshal(raw, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid analytics JSON payload", nil)
		return
	}

	now := time.Now().UTC()
	path := NormalizePath(req.Path)
	refHost := NormalizeReferrerHost(req.Referrer)
	deviceType, browser := ParseDeviceAndBrowser(r.UserAgent())
	country := extractCountry(r, req.Country)
	clientIP := extractClientIP(r)
	salt := h.Salt
	if salt == "" {
		salt = "popdeploy-cookieless-salt"
	}
	sessionHash := DailySessionHash(salt, projectID, clientIP, r.UserAgent(), now)

	statusCode := req.StatusCode
	if statusCode < 100 || statusCode > 599 {
		statusCode = 200
	}

	pvRecorded := false
	reqType := strings.ToLower(strings.TrimSpace(req.Type))
	if reqType == "" || reqType == "pageview" || reqType == "both" {
		pv := domain.AnalyticsPageview{
			ID:           store.NewID("apv"),
			ProjectID:    projectID,
			Path:         path,
			ReferrerHost: refHost,
			Country:      country,
			DeviceType:   deviceType,
			Browser:      browser,
			SessionHash:  sessionHash,
			StatusCode:   statusCode,
			CreatedAt:    now,
		}
		if err := h.Store.InsertAnalyticsPageview(r.Context(), pv); err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record pageview", nil)
			return
		}
		pvRecorded = true
	}

	vitalsRecorded := 0
	if len(req.Vitals) > 0 && settings.VitalsEnabled {
		if len(req.Vitals) > 10 {
			req.Vitals = req.Vitals[:10]
		}
		batch := make([]domain.AnalyticsVital, 0, len(req.Vitals))
		for _, item := range req.Vitals {
			if math.IsNaN(item.Value) || math.IsInf(item.Value, 0) || item.Value < 0 || item.Value > 600000 {
				continue
			}
			metric := strings.ToUpper(strings.TrimSpace(item.Name))
			rating, ok := RateVital(metric, item.Value)
			if !ok {
				continue
			}
			batch = append(batch, domain.AnalyticsVital{
				ID:          store.NewID("avit"),
				ProjectID:   projectID,
				Path:        path,
				MetricName:  metric,
				MetricValue: item.Value,
				Rating:      rating,
				DeviceType:  deviceType,
				Country:     country,
				CreatedAt:   now,
			})
		}
		if len(batch) > 0 {
			if err := h.Store.InsertAnalyticsVitals(r.Context(), batch); err != nil {
				httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to record web vitals", nil)
				return
			}
			vitalsRecorded = len(batch)
		}
	}

	httputil.WriteJSON(w, http.StatusAccepted, map[string]any{
		"accepted":          true,
		"pageview_recorded": pvRecorded,
		"vitals_recorded":   vitalsRecorded,
	})
}

// BeaconJS handles GET /api/v1/projects/{projectId}/analytics/beacon.js (public, cached).
func (h *Handler) BeaconJS(w http.ResponseWriter, r *http.Request) {
	setPublicAnalyticsCORS(w)
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_project", "projectId is required", nil)
		return
	}
	settings, err := h.Store.GetAnalyticsSettings(r.Context(), projectID)
	if err != nil {
		settings = domain.AnalyticsSettings{
			ProjectID:        projectID,
			Enabled:          true,
			VitalsEnabled:    true,
			AutoInjectBeacon: true,
			SampleRate:       1.0,
		}
	}

	baseURL := strings.TrimRight(h.APIPublicURL, "/")
	if baseURL == "" {
		scheme := "https"
		if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "http"
		}
		baseURL = scheme + "://" + r.Host
	}
	collectURL := baseURL + "/api/v1/projects/" + projectID + "/analytics/collect"

	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if !settings.Enabled {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("/* PopDeploy Analytics disabled for this project */\n"))
		return
	}
	js := RenderBeaconJS(collectURL, settings.SampleRate, settings.VitalsEnabled)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(js))
}

// GetSummary handles GET /api/v1/projects/{projectId}/analytics/summary?range=24h|7d|30d (RoleViewer+).
func (h *Handler) GetSummary(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	rangeParam := r.URL.Query().Get("range")
	normRange, dur, _, _ := RangeDuration(rangeParam)
	now := time.Now().UTC()
	since := now.Add(-dur)

	pvs, err := h.Store.ListAnalyticsPageviews(r.Context(), project.ID, since, 10000)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load pageviews", nil)
		return
	}
	vitals, err := h.Store.ListAnalyticsVitals(r.Context(), project.ID, since, 20000)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load web vitals", nil)
		return
	}

	summary := ComputeSummary(project.ID, normRange, now, pvs, vitals)
	httputil.WriteJSON(w, http.StatusOK, summary)
}

// GetSettings handles GET /api/v1/projects/{projectId}/analytics/settings (RoleViewer+).
func (h *Handler) GetSettings(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	settings, err := h.Store.GetAnalyticsSettings(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load analytics settings", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, settings)
}

// UpdateSettings handles PUT /api/v1/projects/{projectId}/analytics/settings (RoleDeveloper+).
func (h *Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var body struct {
		Enabled          *bool    `json:"enabled"`
		VitalsEnabled    *bool    `json:"vitals_enabled"`
		AutoInjectBeacon *bool    `json:"auto_inject_beacon"`
		SampleRate       *float64 `json:"sample_rate"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid settings JSON", nil)
		return
	}
	current, err := h.Store.GetAnalyticsSettings(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load current settings", nil)
		return
	}
	if body.Enabled != nil {
		current.Enabled = *body.Enabled
	}
	if body.VitalsEnabled != nil {
		current.VitalsEnabled = *body.VitalsEnabled
	}
	if body.AutoInjectBeacon != nil {
		current.AutoInjectBeacon = *body.AutoInjectBeacon
	}
	if body.SampleRate != nil {
		if math.IsNaN(*body.SampleRate) || *body.SampleRate < 0.01 || *body.SampleRate > 1.0 {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_sample_rate", "sample_rate must be between 0.01 and 1.0", nil)
			return
		}
		current.SampleRate = math.Round(*body.SampleRate*100) / 100
	}
	current.ProjectID = project.ID
	current.UpdatedAt = time.Now().UTC()

	saved, err := h.Store.UpsertAnalyticsSettings(r.Context(), current)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save analytics settings", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, saved)
}

func extractCountry(r *http.Request, fallback string) string {
	for _, hdr := range []string{"CF-IPCountry", "X-Vercel-IP-Country", "X-Country"} {
		if v := strings.ToUpper(strings.TrimSpace(r.Header.Get(hdr))); len(v) == 2 && isASCIIAlpha(v) {
			return v
		}
	}
	if v := strings.ToUpper(strings.TrimSpace(fallback)); len(v) == 2 && isASCIIAlpha(v) {
		return v
	}
	return "ZZ"
}

func isASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}

func extractClientIP(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
