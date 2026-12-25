package automation

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	defaultDispatchTimeout = 10 * time.Second
	maxResponseSnippet     = 512
)

// Service runs the Scheduled Cron Worker loop and dispatches signed DB Event Webhooks.
type Service struct {
	Store                     store.Store
	Obs                       *observability.Hub
	Logger                    *slog.Logger
	AllowPrivateNetworkProbes bool
	HTTPClient                *http.Client

	mu sync.Mutex
	wg sync.WaitGroup
}

func (s *Service) client() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return httputil.NewSafeHTTPClient(defaultDispatchTimeout, s.AllowPrivateNetworkProbes)
}

// SignPayload returns "sha256=<hex>" HMAC-SHA256 signature of body using secret.
func SignPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// GenerateSigningSecret creates a random whsec_ signing secret.
func GenerateSigningSecret() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return "whsec_" + hex.EncodeToString(buf)
}

// StartSchedulerLoop runs a background ticker that dispatches due cron jobs until ctx is cancelled.
func (s *Service) StartSchedulerLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				s.RunDueJobs(ctx, now.UTC())
			}
		}
	}()
}

// Wait blocks until background scheduler/webhook goroutines finish (used in tests/shutdown).
func (s *Service) Wait() {
	s.wg.Wait()
}

// RunDueJobs executes all enabled cron jobs whose next_run_at <= now.
func (s *Service) RunDueJobs(ctx context.Context, now time.Time) {
	jobs, err := s.Store.ListDueCronJobs(ctx, now)
	if err != nil {
		if s.Logger != nil {
			s.Logger.Warn("cron_list_due_failed", "error", err.Error())
		}
		return
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			return
		}
		_, _ = s.ExecuteCronJob(ctx, job, "schedule")
	}
}

// ExecuteCronJob dispatches one CronJob HTTP request, records cron_job_runs, and updates next_run_at.
func (s *Service) ExecuteCronJob(ctx context.Context, job domain.CronJob, triggerSource string) (domain.CronJobRun, error) {
	started := time.Now().UTC()
	deliveryID := store.NewID("dlv")
	if triggerSource == "" {
		triggerSource = "manual"
	}

	var bodyBytes []byte
	method := strings.ToUpper(strings.TrimSpace(job.HTTPMethod))
	if method == "" {
		method = http.MethodPost
	}
	if method != http.MethodGet {
		payload := strings.TrimSpace(job.PayloadJSON)
		if payload == "" {
			payload = "{}"
		}
		bodyBytes = []byte(payload)
	}

	reqCtx, cancel := context.WithTimeout(ctx, defaultDispatchTimeout)
	defer cancel()

	var bodyReader io.Reader
	if len(bodyBytes) > 0 {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, job.TargetURL, bodyReader)
	status := "succeeded"
	httpStatus := 0
	respSnippet := ""
	errMsg := ""

	if err != nil {
		status = "failed"
		errMsg = err.Error()
	} else {
		if err := httputil.ValidatePublicURL(reqCtx, job.TargetURL, s.AllowPrivateNetworkProbes); err != nil {
			status = "failed"
			errMsg = err.Error()
		} else {
			req.Header.Set("User-Agent", "PopDeploy-Cron/1.0")
			req.Header.Set("X-PopDeploy-Event", "cron."+triggerSource)
			req.Header.Set("X-PopDeploy-Delivery", deliveryID)
			req.Header.Set("X-PopDeploy-Cron-ID", job.ID)
			if len(bodyBytes) > 0 {
				req.Header.Set("Content-Type", "application/json")
			}
			if job.SigningSecret != "" {
				req.Header.Set("X-PopDeploy-Signature", SignPayload(job.SigningSecret, bodyBytes))
			}
			for k, v := range job.Headers {
				if strings.TrimSpace(k) != "" {
					req.Header.Set(k, v)
				}
			}
			resp, doErr := s.client().Do(req)
			if doErr != nil {
				status = "failed"
				errMsg = doErr.Error()
			} else {
				defer resp.Body.Close()
				httpStatus = resp.StatusCode
				snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseSnippet))
				respSnippet = strings.TrimSpace(string(snippetBytes))
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					status = "failed"
					errMsg = fmt.Sprintf("target returned HTTP %d", resp.StatusCode)
				}
			}
		}
	}

	finished := time.Now().UTC()
	durMS := int(finished.Sub(started).Milliseconds())
	if durMS < 0 {
		durMS = 0
	}

	run := domain.CronJobRun{
		CronJobID:       job.ID,
		ProjectID:       job.ProjectID,
		TriggerSource:   triggerSource,
		Status:          status,
		HTTPStatus:      httpStatus,
		DurationMS:      durMS,
		ResponseSnippet: respSnippet,
		ErrorMessage:    errMsg,
		StartedAt:       started,
		FinishedAt:      &finished,
	}
	savedRun, saveErr := s.Store.InsertCronJobRun(ctx, run)
	if saveErr == nil {
		run = savedRun
	}

	job.LastRunAt = &finished
	job.LastStatus = status
	if next, nErr := NextRunAfter(job.ScheduleCron, finished); nErr == nil {
		job.NextRunAt = &next
	}
	_, _ = s.Store.UpdateCronJob(ctx, job)

	if s.Obs != nil {
		level := "info"
		if status != "succeeded" {
			level = "warn"
		}
		s.Obs.Log(level, "automation.cron", job.ProjectID, deliveryID,
			fmt.Sprintf("cron %q (%s) %s (HTTP %d, %dms)", job.Name, triggerSource, status, httpStatus, durMS),
			map[string]any{"cron_id": job.ID, "http_status": httpStatus, "duration_ms": durMS, "status": status})
	}
	return run, saveErr
}

// DispatchDBEvent fans out a Postgres table mutation asynchronously to matching db_event_webhooks.
func (s *Service) DispatchDBEvent(ctx context.Context, projectID, tableName, eventType string, record, oldRecord map[string]any) {
	if s == nil || s.Store == nil {
		return
	}
	hooks, err := s.Store.ListMatchingDBEventWebhooks(ctx, projectID, tableName, eventType)
	if err != nil || len(hooks) == 0 {
		return
	}
	for _, wh := range hooks {
		hook := wh
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			dCtx, cancel := context.WithTimeout(context.Background(), defaultDispatchTimeout)
			defer cancel()
			_, _ = s.deliverDBWebhook(dCtx, hook, tableName, strings.ToUpper(eventType), record, oldRecord)
		}()
	}
}

// SendTestDBWebhook synchronously sends a signed test event to a DBEventWebhook and updates delivery stats.
func (s *Service) SendTestDBWebhook(ctx context.Context, wh domain.DBEventWebhook) (map[string]any, error) {
	sample := map[string]any{
		"id":         "test_" + store.NewID("row"),
		"table":      wh.TableName,
		"test_event": true,
		"sent_at":    time.Now().UTC().Format(time.RFC3339),
	}
	return s.deliverDBWebhook(ctx, wh, wh.TableName, "TEST", sample, map[string]any{})
}

func (s *Service) deliverDBWebhook(ctx context.Context, wh domain.DBEventWebhook, tableName, eventType string, record, oldRecord map[string]any) (map[string]any, error) {
	started := time.Now().UTC()
	deliveryID := store.NewID("dlv")
	envelope := map[string]any{
		"delivery_id": deliveryID,
		"webhook_id":  wh.ID,
		"project_id":  wh.ProjectID,
		"schema":      "public",
		"table":       tableName,
		"event":       eventType,
		"record":      record,
		"old_record":  oldRecord,
		"occurred_at": started.Format(time.RFC3339Nano),
	}
	bodyBytes, _ := json.Marshal(envelope)

	status := "delivered"
	httpStatus := 0
	respSnippet := ""
	errMsg := ""

	if err := httputil.ValidatePublicURL(ctx, wh.TargetURL, s.AllowPrivateNetworkProbes); err != nil {
		status = "failed"
		errMsg = err.Error()
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.TargetURL, bytes.NewReader(bodyBytes))
		if err != nil {
			status = "failed"
			errMsg = err.Error()
		} else {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "PopDeploy-DBWebhook/1.0")
			req.Header.Set("X-PopDeploy-Event", "db."+strings.ToLower(eventType))
			req.Header.Set("X-PopDeploy-Delivery", deliveryID)
			req.Header.Set("X-PopDeploy-Table", tableName)
			if wh.SigningSecret != "" {
				req.Header.Set("X-PopDeploy-Signature", SignPayload(wh.SigningSecret, bodyBytes))
			}
			resp, doErr := s.client().Do(req)
			if doErr != nil {
				status = "failed"
				errMsg = doErr.Error()
			} else {
				defer resp.Body.Close()
				httpStatus = resp.StatusCode
				snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseSnippet))
				respSnippet = strings.TrimSpace(string(snippetBytes))
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					status = "failed"
					errMsg = fmt.Sprintf("target returned HTTP %d", resp.StatusCode)
				}
			}
		}
	}

	finished := time.Now().UTC()
	durMS := int(finished.Sub(started).Milliseconds())
	if durMS < 0 {
		durMS = 0
	}

	s.mu.Lock()
	if latest, err := s.Store.GetDBEventWebhook(ctx, wh.ProjectID, wh.ID); err == nil {
		latest.LastTriggeredAt = &finished
		latest.LastStatus = status
		latest.TotalDeliveries++
		_, _ = s.Store.UpdateDBEventWebhook(ctx, latest)
	}
	s.mu.Unlock()

	if s.Obs != nil {
		level := "info"
		if status != "delivered" {
			level = "warn"
		}
		s.Obs.Log(level, "automation.db_webhook", wh.ProjectID, deliveryID,
			fmt.Sprintf("db webhook %q on %s.%s %s (HTTP %d, %dms)", wh.Name, tableName, eventType, status, httpStatus, durMS),
			map[string]any{"webhook_id": wh.ID, "table": tableName, "event": eventType, "http_status": httpStatus, "duration_ms": durMS})
	}

	return map[string]any{
		"delivery_id":      deliveryID,
		"webhook_id":       wh.ID,
		"event":            eventType,
		"table":            tableName,
		"status":           status,
		"http_status":      httpStatus,
		"duration_ms":      durMS,
		"response_snippet": respSnippet,
		"error_message":    errMsg,
	}, nil
}
