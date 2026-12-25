package automation

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	tableIdentRe    = regexp.MustCompile(`^(\*|[a-zA-Z_][a-zA-Z0-9_]{0,62})$`)
	allowedMethods  = map[string]bool{"GET": true, "POST": true, "PUT": true}
	allowedDBEvents = map[string]bool{"INSERT": true, "UPDATE": true, "DELETE": true}
)

type Handler struct {
	Store   store.Store
	Service *Service
}

func (h *Handler) allowPrivate() bool {
	return h.Service != nil && h.Service.AllowPrivateNetworkProbes
}

func (h *Handler) validateWebhookURL(r *http.Request, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("target_url is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid target_url")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(h.allowPrivate() && scheme == "http") {
		return errors.New("target_url must use https://")
	}
	return httputil.ValidatePublicURL(r.Context(), raw, h.allowPrivate())
}

// ListCrons handles GET /api/v1/projects/{projectId}/crons (RoleViewer+).
func (h *Handler) ListCrons(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	items, err := h.Store.ListCronJobs(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_list_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"crons": items, "count": len(items)})
}

// CreateCron handles POST /api/v1/projects/{projectId}/crons (RoleDeveloper+).
func (h *Handler) CreateCron(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var req struct {
		Name          string            `json:"name"`
		ScheduleCron  string            `json:"schedule_cron"`
		Timezone      string            `json:"timezone"`
		TargetURL     string            `json:"target_url"`
		HTTPMethod    string            `json:"http_method"`
		Headers       map[string]string `json:"headers"`
		PayloadJSON   string            `json:"payload_json"`
		SigningSecret string            `json:"signing_secret"`
		Enabled       *bool             `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.ScheduleCron = strings.TrimSpace(req.ScheduleCron)
	if req.Name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "name is required", nil)
		return
	}
	if err := ValidateCron(req.ScheduleCron); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_cron", err.Error(), nil)
		return
	}
	if err := h.validateWebhookURL(r, req.TargetURL); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target_url", err.Error(), nil)
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.HTTPMethod))
	if method == "" {
		method = "POST"
	}
	if !allowedMethods[method] {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_method", "http_method must be GET, POST, or PUT", nil)
		return
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_timezone", "unknown timezone: "+tz, nil)
		return
	}
	secret := strings.TrimSpace(req.SigningSecret)
	if secret == "" {
		secret = GenerateSigningSecret()
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	nextRun, err := NextRunAfter(req.ScheduleCron, time.Now().UTC())
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_cron", err.Error(), nil)
		return
	}
	payload := strings.TrimSpace(req.PayloadJSON)
	if payload == "" {
		payload = "{}"
	}

	job := domain.CronJob{
		ProjectID:     project.ID,
		Name:          req.Name,
		ScheduleCron:  req.ScheduleCron,
		Timezone:      tz,
		TargetURL:     strings.TrimSpace(req.TargetURL),
		HTTPMethod:    method,
		Headers:       req.Headers,
		PayloadJSON:   payload,
		SigningSecret: secret,
		Enabled:       enabled,
		LastStatus:    "idle",
		NextRunAt:     &nextRun,
	}
	created, err := h.Store.CreateCronJob(r.Context(), job)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_create_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"cron": created})
}

// UpdateCron handles PATCH /api/v1/projects/{projectId}/crons/{cronId} (RoleDeveloper+).
func (h *Handler) UpdateCron(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	cronID := r.PathValue("cronId")
	job, err := h.Store.GetCronJob(r.Context(), project.ID, cronID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "cron job not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_get_failed", err.Error(), nil)
		return
	}
	var req struct {
		Name         *string           `json:"name"`
		ScheduleCron *string           `json:"schedule_cron"`
		Timezone     *string           `json:"timezone"`
		TargetURL    *string           `json:"target_url"`
		HTTPMethod   *string           `json:"http_method"`
		Headers      map[string]string `json:"headers"`
		PayloadJSON  *string           `json:"payload_json"`
		Enabled      *bool             `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		job.Name = strings.TrimSpace(*req.Name)
	}
	if req.ScheduleCron != nil {
		sc := strings.TrimSpace(*req.ScheduleCron)
		if err := ValidateCron(sc); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_cron", err.Error(), nil)
			return
		}
		job.ScheduleCron = sc
		if next, err := NextRunAfter(sc, time.Now().UTC()); err == nil {
			job.NextRunAt = &next
		}
	}
	if req.Timezone != nil && strings.TrimSpace(*req.Timezone) != "" {
		tz := strings.TrimSpace(*req.Timezone)
		if _, err := time.LoadLocation(tz); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_timezone", "unknown timezone: "+tz, nil)
			return
		}
		job.Timezone = tz
	}
	if req.TargetURL != nil {
		if err := h.validateWebhookURL(r, *req.TargetURL); err != nil {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target_url", err.Error(), nil)
			return
		}
		job.TargetURL = strings.TrimSpace(*req.TargetURL)
	}
	if req.HTTPMethod != nil {
		m := strings.ToUpper(strings.TrimSpace(*req.HTTPMethod))
		if !allowedMethods[m] {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_method", "http_method must be GET, POST, or PUT", nil)
			return
		}
		job.HTTPMethod = m
	}
	if req.Headers != nil {
		job.Headers = req.Headers
	}
	if req.PayloadJSON != nil {
		job.PayloadJSON = strings.TrimSpace(*req.PayloadJSON)
	}
	if req.Enabled != nil {
		job.Enabled = *req.Enabled
	}
	updated, err := h.Store.UpdateCronJob(r.Context(), job)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_update_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"cron": updated})
}

// DeleteCron handles DELETE /api/v1/projects/{projectId}/crons/{cronId} (RoleDeveloper+).
func (h *Handler) DeleteCron(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	cronID := r.PathValue("cronId")
	if err := h.Store.DeleteCronJob(r.Context(), project.ID, cronID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "cron job not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_delete_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": cronID})
}

// RunCronNow handles POST /api/v1/projects/{projectId}/crons/{cronId}/run (RoleDeveloper+).
func (h *Handler) RunCronNow(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	cronID := r.PathValue("cronId")
	job, err := h.Store.GetCronJob(r.Context(), project.ID, cronID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "cron job not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_get_failed", err.Error(), nil)
		return
	}
	run, err := h.Service.ExecuteCronJob(r.Context(), job, "manual")
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_run_failed", err.Error(), nil)
		return
	}
	refreshed, _ := h.Store.GetCronJob(r.Context(), project.ID, cronID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"run": run, "cron": refreshed})
}

// ListCronRuns handles GET /api/v1/projects/{projectId}/crons/{cronId}/runs (RoleViewer+).
func (h *Handler) ListCronRuns(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	cronID := r.PathValue("cronId")
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	runs, err := h.Store.ListCronJobRuns(r.Context(), project.ID, cronID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "cron_runs_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs, "count": len(runs)})
}

// ListDBWebhooks handles GET /api/v1/projects/{projectId}/db-webhooks (RoleViewer+).
func (h *Handler) ListDBWebhooks(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	items, err := h.Store.ListDBEventWebhooks(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "db_webhook_list_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"webhooks": items, "count": len(items)})
}

// CreateDBWebhook handles POST /api/v1/projects/{projectId}/db-webhooks (RoleDeveloper+).
func (h *Handler) CreateDBWebhook(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var req struct {
		Name          string   `json:"name"`
		TableName     string   `json:"table_name"`
		Events        []string `json:"events"`
		TargetURL     string   `json:"target_url"`
		SigningSecret string   `json:"signing_secret"`
		Enabled       *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.TableName = strings.TrimSpace(req.TableName)
	if req.Name == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "validation_error", "name is required", nil)
		return
	}
	if !tableIdentRe.MatchString(req.TableName) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_table", "table_name must be a valid SQL identifier or *", nil)
		return
	}
	if err := h.validateWebhookURL(r, req.TargetURL); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_target_url", err.Error(), nil)
		return
	}
	events := make([]string, 0, len(req.Events))
	seen := map[string]bool{}
	for _, ev := range req.Events {
		u := strings.ToUpper(strings.TrimSpace(ev))
		if !allowedDBEvents[u] {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_event", "events must be INSERT, UPDATE, or DELETE", nil)
			return
		}
		if !seen[u] {
			seen[u] = true
			events = append(events, u)
		}
	}
	if len(events) == 0 {
		events = []string{"INSERT", "UPDATE", "DELETE"}
	}
	secret := strings.TrimSpace(req.SigningSecret)
	if secret == "" {
		secret = GenerateSigningSecret()
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	wh := domain.DBEventWebhook{
		ProjectID:     project.ID,
		Name:          req.Name,
		TableName:     req.TableName,
		Events:        events,
		TargetURL:     strings.TrimSpace(req.TargetURL),
		SigningSecret: secret,
		Enabled:       enabled,
		LastStatus:    "idle",
	}
	created, err := h.Store.CreateDBEventWebhook(r.Context(), wh)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "db_webhook_create_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"webhook": created})
}

// DeleteDBWebhook handles DELETE /api/v1/projects/{projectId}/db-webhooks/{webhookId} (RoleDeveloper+).
func (h *Handler) DeleteDBWebhook(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	whID := r.PathValue("webhookId")
	if err := h.Store.DeleteDBEventWebhook(r.Context(), project.ID, whID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "db event webhook not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "db_webhook_delete_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": whID})
}

// TestDBWebhook handles POST /api/v1/projects/{projectId}/db-webhooks/{webhookId}/test (RoleDeveloper+).
func (h *Handler) TestDBWebhook(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	whID := r.PathValue("webhookId")
	wh, err := h.Store.GetDBEventWebhook(r.Context(), project.ID, whID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "db event webhook not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "db_webhook_get_failed", err.Error(), nil)
		return
	}
	result, err := h.Service.SendTestDBWebhook(r.Context(), wh)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "db_webhook_test_failed", err.Error(), nil)
		return
	}
	refreshed, _ := h.Store.GetDBEventWebhook(r.Context(), project.ID, whID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"delivery": result, "webhook": refreshed})
}
