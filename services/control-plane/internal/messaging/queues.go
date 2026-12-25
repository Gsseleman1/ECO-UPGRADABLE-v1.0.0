package messaging

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	defaultQueueTimeout = 10 * time.Second
	maxQueueErrSnippet  = 512
)

// QueueService manages durable background job queues, HMAC-signed HTTP dispatch,
// exponential backoff retries, and Dead-Letter Queue (DLQ) transitions.
type QueueService struct {
	Store                     store.Store
	Obs                       *observability.Hub
	Logger                    *slog.Logger
	AllowPrivateNetworkProbes bool
	HTTPClient                *http.Client

	wg sync.WaitGroup
}

func (s *QueueService) client() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return httputil.NewSafeHTTPClient(defaultQueueTimeout, s.AllowPrivateNetworkProbes)
}

// SignPayload returns "sha256=<hex>" HMAC-SHA256 signature of body using secret.
func SignPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// GenerateSigningSecret creates a random qsec_ signing secret.
func GenerateSigningSecret() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return "qsec_" + hex.EncodeToString(buf)
}

// ComputeBackoff computes exponential backoff: baseSeconds * 2^(attempt-1), capped at 1 hour.
func ComputeBackoff(baseSeconds, attempt int) time.Duration {
	if baseSeconds < 1 {
		baseSeconds = 5
	}
	if attempt < 1 {
		attempt = 1
	}
	shift := attempt - 1
	if shift > 10 {
		shift = 10
	}
	secs := baseSeconds * (1 << shift)
	if secs > 3600 {
		secs = 3600
	}
	return time.Duration(secs) * time.Second
}

// StartWorkerLoop runs a lightweight background ticker dispatching due messages until ctx cancels.
func (s *QueueService) StartWorkerLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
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
				_, _, _ = s.DispatchQueueNow(ctx, "", now.UTC())
			}
		}
	}()
}

// Wait blocks until background worker goroutines finish.
func (s *QueueService) Wait() {
	s.wg.Wait()
}

// DispatchQueueNow dispatches all due messages for queueID (or all non-paused queues if empty).
func (s *QueueService) DispatchQueueNow(ctx context.Context, queueID string, now time.Time) (int, []domain.QueueMessage, error) {
	due, err := s.Store.ListDueQueueMessages(ctx, queueID, now, 25)
	if err != nil {
		return 0, nil, err
	}
	updated := make([]domain.QueueMessage, 0, len(due))
	for _, msg := range due {
		q, err := s.Store.GetJobQueue(ctx, msg.ProjectID, msg.QueueID)
		if err != nil || q.Paused {
			continue
		}
		res, err := s.DispatchMessage(ctx, q, msg)
		if err == nil {
			updated = append(updated, res)
		}
	}
	return len(updated), updated, nil
}

// DispatchMessage executes a single signed HTTP POST delivery attempt for a queue message.
func (s *QueueService) DispatchMessage(ctx context.Context, q domain.JobQueue, msg domain.QueueMessage) (domain.QueueMessage, error) {
	now := time.Now().UTC()
	msg.Status = domain.QueueStatusProcessing
	msg.Attempts++
	_, _ = s.Store.UpdateQueueMessage(ctx, msg)

	body := []byte(msg.PayloadJSON)
	if len(body) == 0 {
		body = []byte("{}")
	}

	start := time.Now()
	var httpStatus int
	var lastErr string

	if err := httputil.ValidatePublicURL(ctx, q.TargetURL, s.AllowPrivateNetworkProbes); err != nil {
		lastErr = "ssrf_blocked: " + err.Error()
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.TargetURL, bytes.NewReader(body))
		if err != nil {
			lastErr = err.Error()
		} else {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "PopDeploy-Queues/1.0")
			req.Header.Set("X-PopDeploy-Queue-Signature", SignPayload(q.SigningSecret, body))
			req.Header.Set("X-PopDeploy-Message-Id", msg.ID)
			req.Header.Set("X-PopDeploy-Queue-Name", q.Name)
			req.Header.Set("X-PopDeploy-Attempt", strconv.Itoa(msg.Attempts))

			resp, err := s.client().Do(req)
			if err != nil {
				lastErr = truncateStr(err.Error(), maxQueueErrSnippet)
			} else {
				defer resp.Body.Close()
				httpStatus = resp.StatusCode
				snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxQueueErrSnippet))
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					lastErr = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippetBytes)))
				}
			}
		}
	}

	msg.LastDurationMs = int(time.Since(start).Milliseconds())
	msg.LastHTTPStatus = httpStatus
	msg.LastError = truncateStr(lastErr, maxQueueErrSnippet)

	completedAt := time.Now().UTC()
	if lastErr == "" {
		msg.Status = domain.QueueStatusSucceeded
		msg.CompletedAt = &completedAt
	} else {
		maxRetries := msg.MaxRetries
		if maxRetries < 1 {
			maxRetries = q.MaxRetries
		}
		if maxRetries < 1 {
			maxRetries = 1
		}
		if msg.Attempts >= maxRetries {
			msg.Status = domain.QueueStatusDeadLetter
			msg.CompletedAt = &completedAt
		} else {
			msg.Status = domain.QueueStatusRetrying
			msg.NextRunAt = now.Add(ComputeBackoff(q.BackoffBaseSeconds, msg.Attempts))
			msg.CompletedAt = nil
		}
	}

	saved, err := s.Store.UpdateQueueMessage(ctx, msg)
	if err != nil {
		return msg, err
	}
	if s.Logger != nil {
		s.Logger.Info("queue_message_dispatched",
			"queue_id", q.ID, "message_id", saved.ID,
			"status", saved.Status, "attempt", saved.Attempts, "http_status", saved.LastHTTPStatus)
	}
	return saved, nil
}

func truncateStr(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max]
}
