package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// MonitorService executes HTTP uptime/5xx health checks, manages incidents, and dispatches alerts.
type MonitorService struct {
	Store                     store.Store
	Hub                       *Hub
	Mailer                    identity.Mailer
	Logger                    *slog.Logger
	AllowPrivateNetworkProbes bool
	// HTTPClient is optional; when nil, an SSRF-safe client is built per check timeout.
	HTTPClient *http.Client
}

// MonitorCheckResult summarizes a single monitor probe execution.
type MonitorCheckResult struct {
	MonitorID  string    `json:"monitor_id"`
	Healthy    bool      `json:"healthy"`
	Status     string    `json:"status"` // up | down
	HTTPStatus int       `json:"http_status"`
	LatencyMs  int       `json:"latency_ms"`
	Reason     string    `json:"reason,omitempty"`
	Error      string    `json:"error,omitempty"`
	CheckedAt  time.Time `json:"checked_at"`
}

func clampInterval(sec int) int {
	if sec <= 0 {
		return 60
	}
	if sec < 15 {
		return 15
	}
	if sec > 3600 {
		return 3600
	}
	return sec
}

func clampTimeout(ms int) int {
	if ms <= 0 {
		return 5000
	}
	if ms < 1000 {
		return 1000
	}
	if ms > 15000 {
		return 15000
	}
	return ms
}

func clampThreshold(n int) int {
	if n <= 0 {
		return 2
	}
	if n > 10 {
		return 10
	}
	return n
}

func (s *MonitorService) httpClient(timeoutMs int) *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return httputil.NewSafeHTTPClient(time.Duration(clampTimeout(timeoutMs))*time.Millisecond, s.AllowPrivateNetworkProbes)
}

func isMonitorHealthy(expected, got int) bool {
	if expected == 200 {
		return got >= 200 && got < 400
	}
	return got == expected
}

func classifyFailure(err error, statusCode, expected int) (reason, msg string) {
	if err != nil {
		var netErr net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
			return "timeout", fmt.Sprintf("request timed out: %v", err)
		}
		return "network_error", fmt.Sprintf("network error: %v", err)
	}
	if statusCode >= 500 {
		return "5xx_error", fmt.Sprintf("endpoint returned HTTP %d (5xx server error)", statusCode)
	}
	return "unexpected_status", fmt.Sprintf("expected HTTP %d, got HTTP %d", expected, statusCode)
}

// RunCheck executes one live HTTP probe for m, updates monitor state, manages incidents, and dispatches alerts.
func (s *MonitorService) RunCheck(ctx context.Context, m domain.UptimeMonitor) (domain.UptimeMonitor, MonitorCheckResult, *domain.UptimeIncident, error) {
	now := time.Now().UTC()
	timeout := time.Duration(clampTimeout(m.TimeoutMs)) * time.Millisecond
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var httpStatus int
	var checkErr error
	start := time.Now()

	if err := httputil.ValidatePublicURL(reqCtx, m.TargetURL, s.AllowPrivateNetworkProbes); err != nil {
		checkErr = err
	} else {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, m.TargetURL, nil)
		if err != nil {
			checkErr = err
		} else {
			req.Header.Set("User-Agent", "PopDeploy-UptimeMonitor/1.0")
			resp, err := s.httpClient(m.TimeoutMs).Do(req)
			if err != nil {
				checkErr = err
			} else {
				httpStatus = resp.StatusCode
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
			}
		}
	}

	latencyMs := int(time.Since(start).Milliseconds())
	if latencyMs < 1 {
		latencyMs = 1
	}

	healthy := checkErr == nil && isMonitorHealthy(m.ExpectedStatus, httpStatus)
	res := MonitorCheckResult{
		MonitorID:  m.ID,
		Healthy:    healthy,
		HTTPStatus: httpStatus,
		LatencyMs:  latencyMs,
		CheckedAt:  now,
	}

	m.LastCheckedAt = &now
	m.LastHTTPStatus = httpStatus
	m.LastLatencyMs = latencyMs

	var affectedIncident *domain.UptimeIncident

	if healthy {
		res.Status = "up"
		m.LastStatus = "up"
		m.LastError = ""
		m.ConsecutiveFailures = 0

		s.publishLog(m.ProjectID, "info", fmt.Sprintf("Uptime check OK: %s (%s) -> %d (%dms)", m.Name, m.TargetURL, httpStatus, latencyMs), httpStatus, float64(latencyMs), m.TargetURL)

		if openInc, exists, err := s.Store.GetOpenUptimeIncident(ctx, m.ID); err == nil && exists {
			openInc.Status = "resolved"
			openInc.ResolvedAt = &now
			if resolved, uerr := s.Store.UpdateUptimeIncident(ctx, openInc); uerr == nil {
				resolved.MonitorName = m.Name
				resolved.TargetURL = m.TargetURL
				affectedIncident = &resolved
				s.publishLog(m.ProjectID, "info", fmt.Sprintf("Incident resolved: %s recovered with HTTP %d (%dms)", m.Name, httpStatus, latencyMs), httpStatus, float64(latencyMs), m.TargetURL)
				s.dispatchAlert(ctx, m, resolved, "resolved")
			}
		}
	} else {
		reason, errMsg := classifyFailure(checkErr, httpStatus, m.ExpectedStatus)
		res.Status = "down"
		res.Reason = reason
		res.Error = errMsg
		m.LastStatus = "down"
		m.LastError = errMsg
		m.ConsecutiveFailures++

		s.publishLog(m.ProjectID, "error", fmt.Sprintf("Uptime check FAILED (%s): %s (%s) — %s (%dms)", reason, m.Name, m.TargetURL, errMsg, latencyMs), httpStatus, float64(latencyMs), m.TargetURL)

		threshold := clampThreshold(m.ConsecutiveFailuresThreshold)
		if m.ConsecutiveFailures >= threshold {
			openInc, exists, err := s.Store.GetOpenUptimeIncident(ctx, m.ID)
			if err == nil && !exists {
				inc, cerr := s.Store.CreateUptimeIncident(ctx, domain.UptimeIncident{
					MonitorID:    m.ID,
					ProjectID:    m.ProjectID,
					Status:       "open",
					Reason:       reason,
					HTTPStatus:   httpStatus,
					ErrorMessage: errMsg,
					OpenedAt:     now,
				})
				if cerr == nil {
					emailOK, webhookOK := s.dispatchAlert(ctx, m, inc, "opened")
					inc.AlertDeliveredEmail = emailOK
					inc.AlertDeliveredWebhook = webhookOK
					if updatedInc, uerr := s.Store.UpdateUptimeIncident(ctx, inc); uerr == nil {
						inc = updatedInc
					}
					inc.MonitorName = m.Name
					inc.TargetURL = m.TargetURL
					affectedIncident = &inc
					m.LastAlertedAt = &now
					s.publishLog(m.ProjectID, "error", fmt.Sprintf("Incident opened (%s): %s reached %d consecutive failures", reason, m.Name, m.ConsecutiveFailures), httpStatus, float64(latencyMs), m.TargetURL)
					s.recordSecurityAlert(ctx, m, inc)
				}
			} else if err == nil && exists {
				openInc.MonitorName = m.Name
				openInc.TargetURL = m.TargetURL
				affectedIncident = &openInc
			}
		}
	}

	updated, err := s.Store.UpdateUptimeMonitor(ctx, m)
	if err != nil {
		return m, res, affectedIncident, err
	}
	return updated, res, affectedIncident, nil
}

func (s *MonitorService) publishLog(projectID, level, msg string, statusCode int, durationMs float64, targetURL string) {
	if s.Hub == nil {
		return
	}
	s.Hub.Log(level, "uptime-monitor", projectID, "", msg, map[string]any{
		"status_code": statusCode,
		"duration_ms": durationMs,
		"method":      http.MethodGet,
		"path":        targetURL,
	})
}

func (s *MonitorService) recordSecurityAlert(ctx context.Context, m domain.UptimeMonitor, inc domain.UptimeIncident) {
	if s.Store == nil {
		return
	}
	proj, err := s.Store.GetProject(ctx, m.ProjectID)
	if err != nil {
		return
	}
	severity := "high"
	if inc.Reason == "5xx_error" {
		severity = "critical"
	}
	_, _ = s.Store.CreateSecurityAlert(ctx, domain.SecurityAlert{
		OrgID:    proj.OrgID,
		Severity: severity,
		Category: "uptime_incident",
		Title:    fmt.Sprintf("Uptime alert: %s (%s)", m.Name, inc.Reason),
		Message:  fmt.Sprintf("%s returned %s (%s)", m.TargetURL, inc.Reason, inc.ErrorMessage),
		Metadata: map[string]any{
			"project_id":  m.ProjectID,
			"monitor_id":  m.ID,
			"incident_id": inc.ID,
			"http_status": inc.HTTPStatus,
		},
	})
}

func (s *MonitorService) dispatchAlert(ctx context.Context, m domain.UptimeMonitor, inc domain.UptimeIncident, event string) (emailOK, webhookOK bool) {
	if strings.TrimSpace(m.AlertEmail) != "" && s.Mailer != nil {
		subject := fmt.Sprintf("[PopDeploy Alert] %s is DOWN (%s)", m.Name, inc.Reason)
		textBody := fmt.Sprintf("Monitor %s (%s) triggered an uptime incident.\nReason: %s\nHTTP Status: %d\nError: %s\nOpened At: %s\n",
			m.Name, m.TargetURL, inc.Reason, inc.HTTPStatus, inc.ErrorMessage, inc.OpenedAt.Format(time.RFC3339))
		if event == "resolved" {
			subject = fmt.Sprintf("[PopDeploy Resolved] %s is back UP", m.Name)
			textBody = fmt.Sprintf("Monitor %s (%s) has recovered and is responding normally.\nResolved At: %s\n",
				m.Name, m.TargetURL, time.Now().UTC().Format(time.RFC3339))
		}
		htmlBody := "<p>" + strings.ReplaceAll(textBody, "\n", "<br/>") + "</p>"
		if err := s.Mailer.Send(ctx, strings.TrimSpace(m.AlertEmail), subject, htmlBody, textBody); err == nil {
			emailOK = true
		} else if s.Logger != nil {
			s.Logger.Warn("uptime_alert_email_failed", "monitor_id", m.ID, "error", err.Error())
		}
	}

	if strings.TrimSpace(m.AlertWebhookURL) != "" {
		if err := httputil.ValidatePublicURL(ctx, m.AlertWebhookURL, s.AllowPrivateNetworkProbes); err == nil {
			payload, _ := json.Marshal(map[string]any{
				"event":       "uptime.incident." + event,
				"project_id":  m.ProjectID,
				"monitor_id":  m.ID,
				"monitor":     m.Name,
				"target_url":  m.TargetURL,
				"incident_id": inc.ID,
				"status":      inc.Status,
				"reason":      inc.Reason,
				"http_status": inc.HTTPStatus,
				"error":       inc.ErrorMessage,
				"timestamp":   time.Now().UTC().Format(time.RFC3339),
			})
			whCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(whCtx, http.MethodPost, strings.TrimSpace(m.AlertWebhookURL), bytes.NewReader(payload))
			if err == nil {
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("User-Agent", "PopDeploy-UptimeAlert/1.0")
				resp, err := s.httpClient(5000).Do(req)
				if err == nil {
					_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
					resp.Body.Close()
					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						webhookOK = true
					}
				} else if s.Logger != nil {
					s.Logger.Warn("uptime_alert_webhook_failed", "monitor_id", m.ID, "error", err.Error())
				}
			}
		}
	}
	return emailOK, webhookOK
}

// StartMonitorLoop polls enabled uptime monitors periodically until ctx is canceled.
func (s *MonitorService) StartMonitorLoop(ctx context.Context, tickInterval time.Duration) {
	if s == nil || s.Store == nil {
		return
	}
	if tickInterval <= 0 {
		tickInterval = 30 * time.Second
	}
	go func() {
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runDueChecks(ctx)
			}
		}
	}()
}

func (s *MonitorService) runDueChecks(ctx context.Context) {
	monitors, err := s.Store.ListEnabledUptimeMonitors(ctx)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, m := range monitors {
		if ctx.Err() != nil {
			return
		}
		interval := time.Duration(clampInterval(m.CheckIntervalSec)) * time.Second
		if m.LastCheckedAt != nil && now.Sub(*m.LastCheckedAt) < interval {
			continue
		}
		_, _, _, _ = s.RunCheck(ctx, m)
	}
}

// ---------------- HTTP Handlers on observability.Handler ----------------

// ListMonitors handles GET /api/v1/projects/{projectId}/monitors (RoleViewer+).
func (h *Handler) ListMonitors(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	monitors, err := h.Store.ListUptimeMonitors(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not list uptime monitors", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"monitors":   monitors,
		"total":      len(monitors),
		"project_id": project.ID,
	})
}

// CreateMonitor handles POST /api/v1/projects/{projectId}/monitors (RoleDeveloper+).
func (h *Handler) CreateMonitor(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	user, _ := identity.CurrentUser(r.Context())

	var req struct {
		Name                         string `json:"name"`
		TargetURL                    string `json:"target_url"`
		CheckIntervalSec             int    `json:"check_interval_sec"`
		TimeoutMs                    int    `json:"timeout_ms"`
		ExpectedStatus               int    `json:"expected_status"`
		AlertEmail                   string `json:"alert_email"`
		AlertWebhookURL              string `json:"alert_webhook_url"`
		ConsecutiveFailuresThreshold int    `json:"consecutive_failures_threshold"`
		Enabled                      *bool  `json:"enabled"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.TargetURL = strings.TrimSpace(req.TargetURL)
	req.AlertEmail = strings.TrimSpace(req.AlertEmail)
	req.AlertWebhookURL = strings.TrimSpace(req.AlertWebhookURL)
	if req.Name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "monitor name is required", nil)
		return
	}
	allowPrivate := h.Monitors != nil && h.Monitors.AllowPrivateNetworkProbes
	if err := httputil.ValidatePublicURL(r.Context(), req.TargetURL, allowPrivate); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "invalid or blocked target_url: "+err.Error(), nil)
		return
	}
	if req.AlertWebhookURL != "" {
		if err := httputil.ValidatePublicURL(r.Context(), req.AlertWebhookURL, allowPrivate); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "invalid or blocked alert_webhook_url: "+err.Error(), nil)
			return
		}
	}
	expected := req.ExpectedStatus
	if expected < 100 || expected > 599 {
		expected = 200
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	m, err := h.Store.CreateUptimeMonitor(r.Context(), domain.UptimeMonitor{
		ProjectID:                    project.ID,
		Name:                         req.Name,
		TargetURL:                    req.TargetURL,
		CheckIntervalSec:             clampInterval(req.CheckIntervalSec),
		TimeoutMs:                    clampTimeout(req.TimeoutMs),
		ExpectedStatus:               expected,
		AlertEmail:                   req.AlertEmail,
		AlertWebhookURL:              req.AlertWebhookURL,
		ConsecutiveFailuresThreshold: clampThreshold(req.ConsecutiveFailuresThreshold),
		Enabled:                      enabled,
		LastStatus:                   "pending",
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not create uptime monitor", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        project.OrgID,
		ProjectID:    project.ID,
		ActorID:      user.ID,
		ActorEmail:   user.Email,
		Action:       "monitor.created",
		ResourceType: "uptime_monitor",
		ResourceID:   m.ID,
		Metadata:     map[string]any{"name": m.Name, "target_url": m.TargetURL},
	})
	httputil.WriteJSON(w, http.StatusCreated, m)
}

// UpdateMonitor handles PATCH /api/v1/projects/{projectId}/monitors/{monitorId} (RoleDeveloper+).
func (h *Handler) UpdateMonitor(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	user, _ := identity.CurrentUser(r.Context())
	monitorID := r.PathValue("monitorId")

	existing, err := h.Store.GetUptimeMonitor(r.Context(), project.ID, monitorID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "uptime monitor not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not load uptime monitor", nil)
		return
	}

	var req struct {
		Name                         *string `json:"name"`
		TargetURL                    *string `json:"target_url"`
		CheckIntervalSec             *int    `json:"check_interval_sec"`
		TimeoutMs                    *int    `json:"timeout_ms"`
		ExpectedStatus               *int    `json:"expected_status"`
		AlertEmail                   *string `json:"alert_email"`
		AlertWebhookURL              *string `json:"alert_webhook_url"`
		ConsecutiveFailuresThreshold *int    `json:"consecutive_failures_threshold"`
		Enabled                      *bool   `json:"enabled"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	allowPrivate := h.Monitors != nil && h.Monitors.AllowPrivateNetworkProbes
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" {
			httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "monitor name cannot be empty", nil)
			return
		}
		existing.Name = n
	}
	if req.TargetURL != nil {
		u := strings.TrimSpace(*req.TargetURL)
		if err := httputil.ValidatePublicURL(r.Context(), u, allowPrivate); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "invalid or blocked target_url: "+err.Error(), nil)
			return
		}
		existing.TargetURL = u
	}
	if req.CheckIntervalSec != nil {
		existing.CheckIntervalSec = clampInterval(*req.CheckIntervalSec)
	}
	if req.TimeoutMs != nil {
		existing.TimeoutMs = clampTimeout(*req.TimeoutMs)
	}
	if req.ExpectedStatus != nil && *req.ExpectedStatus >= 100 && *req.ExpectedStatus <= 599 {
		existing.ExpectedStatus = *req.ExpectedStatus
	}
	if req.AlertEmail != nil {
		existing.AlertEmail = strings.TrimSpace(*req.AlertEmail)
	}
	if req.AlertWebhookURL != nil {
		wh := strings.TrimSpace(*req.AlertWebhookURL)
		if wh != "" {
			if err := httputil.ValidatePublicURL(r.Context(), wh, allowPrivate); err != nil {
				httputil.WriteError(w, r, http.StatusBadRequest, "ssrf_blocked", "invalid or blocked alert_webhook_url: "+err.Error(), nil)
				return
			}
		}
		existing.AlertWebhookURL = wh
	}
	if req.ConsecutiveFailuresThreshold != nil {
		existing.ConsecutiveFailuresThreshold = clampThreshold(*req.ConsecutiveFailuresThreshold)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}

	updated, err := h.Store.UpdateUptimeMonitor(r.Context(), existing)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not update uptime monitor", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        project.OrgID,
		ProjectID:    project.ID,
		ActorID:      user.ID,
		ActorEmail:   user.Email,
		Action:       "monitor.updated",
		ResourceType: "uptime_monitor",
		ResourceID:   updated.ID,
		Metadata:     map[string]any{"enabled": updated.Enabled},
	})
	httputil.WriteJSON(w, http.StatusOK, updated)
}

// DeleteMonitor handles DELETE /api/v1/projects/{projectId}/monitors/{monitorId} (RoleDeveloper+).
func (h *Handler) DeleteMonitor(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	user, _ := identity.CurrentUser(r.Context())
	monitorID := r.PathValue("monitorId")

	if err := h.Store.DeleteUptimeMonitor(r.Context(), project.ID, monitorID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "uptime monitor not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not delete uptime monitor", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        project.OrgID,
		ProjectID:    project.ID,
		ActorID:      user.ID,
		ActorEmail:   user.Email,
		Action:       "monitor.deleted",
		ResourceType: "uptime_monitor",
		ResourceID:   monitorID,
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": monitorID})
}

// RunMonitorCheck handles POST /api/v1/projects/{projectId}/monitors/{monitorId}/check (RoleDeveloper+).
func (h *Handler) RunMonitorCheck(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	monitorID := r.PathValue("monitorId")

	m, err := h.Store.GetUptimeMonitor(r.Context(), project.ID, monitorID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "uptime monitor not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not load uptime monitor", nil)
		return
	}

	svc := h.Monitors
	if svc == nil {
		svc = &MonitorService{Store: h.Store, Hub: h.Hub}
	}
	updated, res, incident, err := svc.RunCheck(r.Context(), m)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not complete monitor check", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"monitor":  updated,
		"check":    res,
		"incident": incident,
	})
}

// ListMonitorIncidents handles GET /api/v1/projects/{projectId}/monitors/incidents (RoleViewer+).
func (h *Handler) ListMonitorIncidents(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	incidents, err := h.Store.ListUptimeIncidents(r.Context(), project.ID, 50)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "could not list uptime incidents", nil)
		return
	}
	openCount := 0
	for _, inc := range incidents {
		if inc.Status == "open" {
			openCount++
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"incidents":  incidents,
		"total":      len(incidents),
		"open_count": openCount,
		"project_id": project.ID,
	})
}
