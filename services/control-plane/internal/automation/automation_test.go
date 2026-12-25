package automation

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestCronParserAndNextRunAfter(t *testing.T) {
	valid := []string{
		"* * * * *",
		"*/5 * * * *",
		"0 0 * * *",
		"0 9 * * 1-5",
		"0,15,30,45 8-18 * 1-12 0,6",
		"30 14 1 * *",
	}
	for _, expr := range valid {
		if err := ValidateCron(expr); err != nil {
			t.Fatalf("expected valid cron %q, got error: %v", expr, err)
		}
	}

	invalid := []string{
		"",
		"* * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * * 13 *",
		"*/0 * * * *",
		"5-2 * * * *",
		"abc * * * *",
	}
	for _, expr := range invalid {
		if err := ValidateCron(expr); err == nil {
			t.Fatalf("expected invalid cron %q to fail", expr)
		}
	}

	base := time.Date(2026, 12, 25, 10, 12, 30, 0, time.UTC)
	next5, err := NextRunAfter("*/5 * * * *", base)
	if err != nil {
		t.Fatalf("NextRunAfter(*/5): %v", err)
	}
	want5 := time.Date(2026, 12, 25, 10, 15, 0, 0, time.UTC)
	if !next5.Equal(want5) {
		t.Fatalf("*/5 next = %v, want %v", next5, want5)
	}

	// Friday Dec 25, 2026 10:12 UTC -> next weekday 09:00 UTC is Monday Dec 28, 2026 09:00 UTC
	nextWk, err := NextRunAfter("0 9 * * 1-5", base)
	if err != nil {
		t.Fatalf("NextRunAfter(weekday): %v", err)
	}
	wantWk := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	if !nextWk.Equal(wantWk) {
		t.Fatalf("weekday next = %v, want %v", nextWk, wantWk)
	}
}

func TestSSRFGuardBlocksPrivateTargets(t *testing.T) {
	mem := store.NewMemoryStore()
	svc := &Service{
		Store:                     mem,
		AllowPrivateNetworkProbes: false,
	}
	job, err := mem.CreateCronJob(context.Background(), domain.CronJob{
		ProjectID:     "proj_ssrf",
		Name:          "Blocked Metadata Probe",
		ScheduleCron:  "*/5 * * * *",
		TargetURL:     "http://169.254.169.254/latest/meta-data/",
		HTTPMethod:    "GET",
		SigningSecret: "whsec_test",
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := svc.ExecuteCronJob(context.Background(), job, "manual")
	if err != nil {
		t.Fatalf("ExecuteCronJob returned store error: %v", err)
	}
	if run.Status != "failed" || run.HTTPStatus != 0 {
		t.Fatalf("expected SSRF-blocked failed run, got status=%s http=%d err=%q", run.Status, run.HTTPStatus, run.ErrorMessage)
	}
}

func TestCronExecutionAndHMACSignature(t *testing.T) {
	var mu sync.Mutex
	var gotSig, gotEvent, gotDelivery string
	var gotBody []byte

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotSig = r.Header.Get("X-PopDeploy-Signature")
		gotEvent = r.Header.Get("X-PopDeploy-Event")
		gotDelivery = r.Header.Get("X-PopDeploy-Delivery")
		gotBody = body
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"processed":42}`))
	}))
	defer target.Close()

	mem := store.NewMemoryStore()
	obs := observability.NewHub()
	svc := &Service{
		Store:                     mem,
		Obs:                       obs,
		AllowPrivateNetworkProbes: true,
	}
	secret := GenerateSigningSecret()
	past := time.Now().UTC().Add(-2 * time.Minute)
	job, err := mem.CreateCronJob(context.Background(), domain.CronJob{
		ProjectID:     "proj_1",
		Name:          "Hourly Billing Sync",
		ScheduleCron:  "0 * * * *",
		TargetURL:     target.URL,
		HTTPMethod:    "POST",
		PayloadJSON:   `{"task":"sync_invoices"}`,
		SigningSecret: secret,
		Enabled:       true,
		NextRunAt:     &past,
	})
	if err != nil {
		t.Fatal(err)
	}

	run, err := svc.ExecuteCronJob(context.Background(), job, "manual")
	if err != nil {
		t.Fatalf("ExecuteCronJob: %v", err)
	}
	if run.Status != "succeeded" || run.HTTPStatus != 200 {
		t.Fatalf("unexpected run: %+v", run)
	}

	mu.Lock()
	wantSig := SignPayload(secret, gotBody)
	if gotSig != wantSig {
		t.Fatalf("signature mismatch: got %q, want %q", gotSig, wantSig)
	}
	if gotEvent != "cron.manual" || gotDelivery == "" {
		t.Fatalf("unexpected headers event=%q delivery=%q", gotEvent, gotDelivery)
	}
	mu.Unlock()

	runs, err := mem.ListCronJobRuns(context.Background(), "proj_1", job.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("expected 1 persisted run, got %d (err=%v)", len(runs), err)
	}

	// Test scheduler loop cleanly runs due jobs and shuts down race-free
	ctx, cancel := context.WithCancel(context.Background())
	svc.StartSchedulerLoop(ctx, 20*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	cancel()
	svc.Wait()
}

func TestDBEventWebhookFanOutAndSignature(t *testing.T) {
	receivedCh := make(chan map[string]any, 4)
	var mu sync.Mutex
	var lastSig, lastEvent string
	var lastBody []byte

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastSig = r.Header.Get("X-PopDeploy-Signature")
		lastEvent = r.Header.Get("X-PopDeploy-Event")
		lastBody = body
		mu.Unlock()
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		receivedCh <- payload
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("accepted"))
	}))
	defer target.Close()

	mem := store.NewMemoryStore()
	obs := observability.NewHub()
	svc := &Service{
		Store:                     mem,
		Obs:                       obs,
		AllowPrivateNetworkProbes: true,
	}
	secret := GenerateSigningSecret()
	wh, err := mem.CreateDBEventWebhook(context.Background(), domain.DBEventWebhook{
		ProjectID:     "proj_db",
		Name:          "Order Created Worker",
		TableName:     "orders",
		Events:        []string{"INSERT"},
		TargetURL:     target.URL,
		SigningSecret: secret,
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Should NOT fire for DELETE
	svc.DispatchDBEvent(context.Background(), "proj_db", "orders", "DELETE", nil, map[string]any{"id": 1})
	// Should fire for INSERT
	svc.DispatchDBEvent(context.Background(), "proj_db", "orders", "INSERT", map[string]any{"id": 99, "amount": 25000}, nil)
	svc.Wait()

	select {
	case ev := <-receivedCh:
		if ev["table"] != "orders" || ev["event"] != "INSERT" {
			t.Fatalf("unexpected payload: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for DB event webhook delivery")
	}

	mu.Lock()
	if lastSig != SignPayload(secret, lastBody) {
		t.Fatalf("DB webhook HMAC mismatch: got %q", lastSig)
	}
	if lastEvent != "db.insert" {
		t.Fatalf("expected X-PopDeploy-Event=db.insert, got %q", lastEvent)
	}
	mu.Unlock()

	updated, err := mem.GetDBEventWebhook(context.Background(), "proj_db", wh.ID)
	if err != nil || updated.TotalDeliveries != 1 || updated.LastStatus != "delivered" {
		t.Fatalf("unexpected webhook stats: %+v err=%v", updated, err)
	}
}
