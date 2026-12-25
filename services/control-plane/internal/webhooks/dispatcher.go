// Package webhooks implements a webhook / event notification stub with HMAC-SHA256 signed deliveries.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// Supported event types.
const (
	EventDeploymentQueued     = "deployment.queued"
	EventDeploymentReady      = "deployment.ready"
	EventDeploymentRolledBack = "deployment.rolled_back"
	EventUpgradeStarted       = "upgrade.started"
	EventUpgradePaused        = "upgrade.paused"
	EventUpgradeCompleted     = "upgrade.completed"
	EventUpgradeRolledBack    = "upgrade.rolled_back"
	EventWebhookTest          = "webhook.test"
)

// EventCatalog lists subscribable patterns.
var EventCatalog = []string{"deployment.*", "upgrade.*", EventDeploymentQueued, EventDeploymentReady, EventDeploymentRolledBack, EventUpgradeStarted, EventUpgradePaused, EventUpgradeCompleted, EventUpgradeRolledBack}

// ValidEventPattern reports whether a subscription pattern is supported.
func ValidEventPattern(p string) bool {
	for _, e := range EventCatalog {
		if e == p {
			return true
		}
	}
	return p == "*"
}

// Matches reports whether a subscription list matches an event type.
func Matches(subs []string, event string) bool {
	for _, s := range subs {
		s = strings.TrimSpace(s)
		if s == "*" || s == event {
			return true
		}
		if strings.HasSuffix(s, ".*") && strings.HasPrefix(event, strings.TrimSuffix(s, "*")) {
			return true
		}
	}
	return false
}

// Sign computes the X-Eco-Signature value: "sha256=" + hex(HMAC-SHA256(secret, body)).
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Verify checks a signature in constant time.
func Verify(secret string, body []byte, signature string) bool {
	return hmac.Equal([]byte(Sign(secret, body)), []byte(signature))
}

// NewSecret generates a random webhook signing secret.
func NewSecret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return "whsec_" + hex.EncodeToString(b)
}

// IsLocalURL reports whether the URL targets localhost / loopback (allowed to receive real POSTs in stub mode).
func IsLocalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// Dispatcher delivers events to subscribed webhooks.
type Dispatcher struct {
	AllowPrivateNetworkProbes bool
	Store                     store.Store
	Obs                       *observability.Hub
	Mode                      string // stub | live
	Client                    *http.Client
	Logger                    *slog.Logger
	Retries                   int
	Backoff                   time.Duration

	wg sync.WaitGroup
}

func NewDispatcher(st store.Store, obs *observability.Hub, mode string, logger *slog.Logger) *Dispatcher {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "live" {
		mode = "stub"
	}
	return &Dispatcher{
		Store: st, Obs: obs, Mode: mode, Logger: logger, Retries: 2, Backoff: 200 * time.Millisecond,
		Client: httputil.NewSafeHTTPClient(5*time.Second, false),
	}
}

// Wait blocks until in-flight deliveries finish (used by tests and shutdown).
func (d *Dispatcher) Wait() {
	if d != nil {
		d.wg.Wait()
	}
}

// Emit fans an event out to all enabled, matching webhooks of a project asynchronously.
func (d *Dispatcher) Emit(projectID, eventType string, data map[string]any) {
	if d == nil || d.Store == nil {
		return
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		hooks, err := d.Store.ListWebhooks(ctx, projectID)
		if err != nil {
			return
		}
		for _, wh := range hooks {
			if !wh.Enabled || !Matches(wh.Events, eventType) {
				continue
			}
			d.deliver(ctx, wh, eventType, data)
		}
	}()
}

// SendTest delivers a webhook.test ping synchronously and returns the delivery record.
func (d *Dispatcher) SendTest(ctx context.Context, wh domain.Webhook) (domain.WebhookDelivery, error) {
	return d.deliver(ctx, wh, EventWebhookTest, map[string]any{
		"message":    "PopDeploy test delivery",
		"webhook_id": wh.ID,
	})
}

func (d *Dispatcher) deliver(ctx context.Context, wh domain.Webhook, eventType string, data map[string]any) (domain.WebhookDelivery, error) {
	deliveryID := store.NewID("whd")
	now := time.Now().UTC()
	envelope := map[string]any{
		"id":          deliveryID,
		"type":        eventType,
		"project_id":  wh.ProjectID,
		"webhook_id":  wh.ID,
		"created_at":  now.Format(time.RFC3339Nano),
		"api_version": "2026-12-01",
		"data":        data,
	}
	body, _ := json.Marshal(envelope)
	sig := Sign(wh.Secret, body)
	rec := domain.WebhookDelivery{
		ID: deliveryID, WebhookID: wh.ID, ProjectID: wh.ProjectID, EventType: eventType, Payload: envelope,
		Status: "pending", Signature: sig, CreatedAt: now,
	}

	local := IsLocalURL(wh.URL)
	if local && !d.AllowPrivateNetworkProbes {
		rec.Attempts = 0
		rec.Status = "failed"
		rec.Mode = "blocked"
		rec.Error = "webhook URL blocked by SSRF guard (private or loopback address)"
		_, _ = d.Store.CreateWebhookDelivery(ctx, rec)
		return rec, fmt.Errorf("%s", rec.Error)
	}
	if d.Mode == "live" || (local && d.AllowPrivateNetworkProbes) {
		if err := httputil.ValidatePublicURL(ctx, wh.URL, d.AllowPrivateNetworkProbes); err != nil {
			rec.Attempts = 0
			rec.Status = "failed"
			rec.Mode = "blocked"
			rec.Error = "webhook URL blocked by SSRF guard: " + err.Error()
			_, _ = d.Store.CreateWebhookDelivery(ctx, rec)
			return rec, err
		}
	}
	start := time.Now()
	switch {
	case d.Mode != "live" && !local:
		// Safe stub: simulate a successful receiver without any outbound call.
		rec.Attempts = 1
		rec.Status = "stubbed"
		rec.ResponseCode = http.StatusOK
		rec.Mode = "stub"
	default:
		if local {
			rec.Mode = "local"
		} else {
			rec.Mode = "live"
		}
		maxAttempts := d.Retries + 1
		var lastErr string
		for attempt := 1; attempt <= maxAttempts; attempt++ {
			rec.Attempts = attempt
			code, err := d.post(ctx, wh, deliveryID, eventType, sig, body)
			rec.ResponseCode = code
			if err == nil && code >= 200 && code < 300 {
				rec.Status = "delivered"
				lastErr = ""
				break
			}
			if err != nil {
				lastErr = err.Error()
			} else {
				lastErr = fmt.Sprintf("receiver responded with HTTP %d", code)
			}
			rec.Status = "failed"
			if attempt < maxAttempts {
				select {
				case <-ctx.Done():
				case <-time.After(d.Backoff * time.Duration(attempt)):
				}
			}
		}
		rec.Error = lastErr
	}
	rec.DurationMs = time.Since(start).Milliseconds()
	if rec.Status != "failed" {
		t := time.Now().UTC()
		rec.DeliveredAt = &t
	}
	saved, err := d.Store.CreateWebhookDelivery(ctx, rec)
	if rec.Status == "delivered" || rec.Status == "stubbed" {
		orgID := ""
		if p, perr := d.Store.GetProject(ctx, wh.ProjectID); perr == nil {
			orgID = p.OrgID
		}
		_, _ = d.Store.RecordUsageEvent(ctx, domain.UsageEvent{
			OrgID: orgID, ProjectID: wh.ProjectID, Meter: "webhook.delivered", Quantity: 1, Unit: "count",
			Metadata: map[string]any{"webhook_id": wh.ID, "delivery_id": deliveryID, "event": eventType, "status": rec.Status},
		})
	}
	d.Obs.IncWebhookDelivery(rec.Status)
	level := "info"
	if rec.Status == "failed" {
		level = "warn"
	}
	d.Obs.Log(level, "webhooks", wh.ProjectID, "", fmt.Sprintf("webhook delivery %s for %s -> %s", eventType, wh.URL, rec.Status), map[string]any{
		"webhook_id": wh.ID, "delivery_id": deliveryID, "event": eventType, "status": rec.Status,
		"response_code": rec.ResponseCode, "attempts": rec.Attempts, "mode": rec.Mode,
	})
	return saved, err
}

func (d *Dispatcher) post(ctx context.Context, wh domain.Webhook, deliveryID, eventType, sig string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ECO-Upgradable-Webhooks/1.0")
	req.Header.Set("X-Eco-Signature", sig)
	req.Header.Set("X-Eco-Event", eventType)
	req.Header.Set("X-Eco-Delivery-Id", deliveryID)
	resp, err := d.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}
