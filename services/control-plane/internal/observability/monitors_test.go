package observability

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type fakeMailer struct {
	mu       sync.Mutex
	sent     []string
	subjects []string
}

func (f *fakeMailer) DevPreview() bool { return false }
func (f *fakeMailer) Send(_ context.Context, to, subject, _, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, to)
	f.subjects = append(f.subjects, subject)
	return nil
}

func TestLogBroker_PubSubAndSlowConsumer(t *testing.T) {
	b := NewLogBroker()
	ch1, unsub1 := b.Subscribe("prj_1")
	defer unsub1()
	_, unsubSlow := b.Subscribe("prj_1")
	defer unsubSlow()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			b.Publish("prj_1", LiveLogEvent{
				Level:   "info",
				Source:  "runtime",
				Message: "burst event",
			})
		}
	}()
	wg.Wait()

	select {
	case ev := <-ch1:
		if ev.ProjectID != "prj_1" || ev.Source != "runtime" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for live log event")
	}

	unsub1()
	unsubSlow()
	if got := b.SubscriberCount("prj_1"); got != 0 {
		t.Fatalf("expected 0 subscribers after unsub, got %d", got)
	}
}

func TestMonitorService_5xxOpensIncidentAlertsAndResolves(t *testing.T) {
	st := store.NewMemoryStore()
	hub := NewHub()
	mailer := &fakeMailer{}

	var statusCode atomic.Int32
	statusCode.Store(http.StatusInternalServerError)
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(statusCode.Load()))
		_, _ = w.Write([]byte("status response"))
	}))
	defer targetSrv.Close()

	var webhookMu sync.Mutex
	var webhookPayloads []map[string]any
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		webhookMu.Lock()
		webhookPayloads = append(webhookPayloads, p)
		webhookMu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	ctx := context.Background()
	m, err := st.CreateUptimeMonitor(ctx, domain.UptimeMonitor{
		ProjectID:                    "prj_1",
		Name:                         "API Health",
		TargetURL:                    targetSrv.URL + "/healthz",
		CheckIntervalSec:             60,
		TimeoutMs:                    3000,
		ExpectedStatus:               200,
		AlertEmail:                   "ops@popdeploy.dev",
		AlertWebhookURL:              whSrv.URL,
		ConsecutiveFailuresThreshold: 2,
		Enabled:                      true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	svc := &MonitorService{
		Store:                     st,
		Hub:                       hub,
		Mailer:                    mailer,
		AllowPrivateNetworkProbes: true,
	}

	// Failure 1: below threshold (2), no incident opened yet
	m, res1, inc1, err := svc.RunCheck(ctx, m)
	if err != nil {
		t.Fatalf("check 1: %v", err)
	}
	if res1.Healthy || res1.Reason != "5xx_error" || m.ConsecutiveFailures != 1 {
		t.Fatalf("check 1 unexpected: res=%+v m=%+v", res1, m)
	}
	if inc1 != nil {
		t.Fatalf("expected no incident on 1st failure, got %+v", inc1)
	}

	// Failure 2: reaches threshold -> opens incident + sends email & webhook
	m, res2, inc2, err := svc.RunCheck(ctx, m)
	if err != nil {
		t.Fatalf("check 2: %v", err)
	}
	if res2.Healthy || m.ConsecutiveFailures != 2 || inc2 == nil {
		t.Fatalf("check 2 unexpected: res=%+v m=%+v inc=%+v", res2, m, inc2)
	}
	if inc2.Status != "open" || inc2.Reason != "5xx_error" || !inc2.AlertDeliveredEmail || !inc2.AlertDeliveredWebhook {
		t.Fatalf("expected open 5xx incident with email & webhook delivered, got %+v", inc2)
	}

	// Recovery: 200 OK -> resolves incident
	statusCode.Store(http.StatusOK)
	m, res3, inc3, err := svc.RunCheck(ctx, m)
	if err != nil {
		t.Fatalf("check 3: %v", err)
	}
	if !res3.Healthy || m.ConsecutiveFailures != 0 || m.LastStatus != "up" {
		t.Fatalf("check 3 unexpected: res=%+v m=%+v", res3, m)
	}
	if inc3 == nil || inc3.Status != "resolved" || inc3.ResolvedAt == nil {
		t.Fatalf("expected resolved incident, got %+v", inc3)
	}

	mailer.mu.Lock()
	emailCount := len(mailer.sent)
	mailer.mu.Unlock()
	if emailCount != 2 { // opened + resolved
		t.Fatalf("expected 2 emails (open + resolve), got %d", emailCount)
	}

	webhookMu.Lock()
	whCount := len(webhookPayloads)
	firstEvent, _ := webhookPayloads[0]["event"].(string)
	webhookMu.Unlock()
	if whCount != 2 || firstEvent != "uptime.incident.opened" {
		t.Fatalf("expected 2 webhook calls starting with uptime.incident.opened, got %d (%q)", whCount, firstEvent)
	}
}

func TestMonitorService_SSRFBlocksMetadata(t *testing.T) {
	st := store.NewMemoryStore()
	hub := NewHub()
	ctx := context.Background()
	m, _ := st.CreateUptimeMonitor(ctx, domain.UptimeMonitor{
		ProjectID:                    "prj_1",
		Name:                         "Metadata SSRF",
		TargetURL:                    "http://169.254.169.254/latest/meta-data/",
		CheckIntervalSec:             60,
		TimeoutMs:                    2000,
		ExpectedStatus:               200,
		ConsecutiveFailuresThreshold: 1,
		Enabled:                      true,
	})
	svc := &MonitorService{
		Store:                     st,
		Hub:                       hub,
		AllowPrivateNetworkProbes: false,
	}
	_, res, _, err := svc.RunCheck(ctx, m)
	if err != nil {
		t.Fatalf("RunCheck err: %v", err)
	}
	if res.Healthy || !strings.Contains(strings.ToLower(res.Error), "private") {
		t.Fatalf("expected SSRF block error, got %+v", res)
	}
}
