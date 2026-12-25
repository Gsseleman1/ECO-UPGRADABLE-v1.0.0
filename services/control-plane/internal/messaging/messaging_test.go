package messaging_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/messaging"
	"github.com/eco-upgradable/control-plane/internal/store"
)

func TestQueueDispatchHMACBackoffDLQAndReplay(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()

	var failMode atomic.Bool
	failMode.Store(true)
	var receivedSig string
	var receivedMsgID string
	var calls atomic.Int32

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		receivedSig = r.Header.Get("X-PopDeploy-Queue-Signature")
		receivedMsgID = r.Header.Get("X-PopDeploy-Message-Id")
		if failMode.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("downstream error"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer target.Close()

	svc := &messaging.QueueService{
		Store:                     st,
		AllowPrivateNetworkProbes: true,
		HTTPClient:                target.Client(),
	}

	q, err := st.CreateJobQueue(ctx, domain.JobQueue{
		ProjectID:          "prj_pop_01",
		Name:               "invoice-jobs",
		TargetURL:          target.URL,
		SigningSecret:      "qsec_unit_test_secret",
		MaxRetries:         2,
		BackoffBaseSeconds: 10,
		RateLimitPerMin:    60,
		ConcurrencyLimit:   5,
	})
	if err != nil {
		t.Fatalf("CreateJobQueue: %v", err)
	}

	payload := json.RawMessage(`{"invoice_id":"inv_42"}`)
	msg, err := st.CreateQueueMessage(ctx, domain.QueueMessage{
		QueueID:     q.ID,
		ProjectID:   q.ProjectID,
		PayloadJSON: payload,
		Status:      domain.QueueStatusQueued,
		MaxRetries:  2,
		NextRunAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateQueueMessage: %v", err)
	}

	// Attempt 1 -> 500 -> retrying with exponential backoff (10s)
	m1, err := svc.DispatchMessage(ctx, q, msg)
	if err != nil {
		t.Fatalf("DispatchMessage 1: %v", err)
	}
	if m1.Status != domain.QueueStatusRetrying || m1.Attempts != 1 || m1.LastHTTPStatus != 500 {
		t.Fatalf("expected retrying after attempt 1, got status=%s attempts=%d http=%d", m1.Status, m1.Attempts, m1.LastHTTPStatus)
	}
	wantSig := messaging.SignPayload("qsec_unit_test_secret", payload)
	if receivedSig != wantSig {
		t.Fatalf("HMAC mismatch: got %q want %q", receivedSig, wantSig)
	}
	if receivedMsgID != msg.ID {
		t.Fatalf("message id header mismatch: got %q want %q", receivedMsgID, msg.ID)
	}
	if messaging.ComputeBackoff(10, 1) != 10*time.Second || messaging.ComputeBackoff(10, 2) != 20*time.Second {
		t.Fatalf("exponential backoff mismatch")
	}

	// Attempt 2 -> 500 -> dead_letter (DLQ)
	m2, err := svc.DispatchMessage(ctx, q, m1)
	if err != nil {
		t.Fatalf("DispatchMessage 2: %v", err)
	}
	if m2.Status != domain.QueueStatusDeadLetter || m2.Attempts != 2 {
		t.Fatalf("expected dead_letter after attempt 2, got status=%s attempts=%d", m2.Status, m2.Attempts)
	}

	// 1-Click Replay via Handler after target recovers
	failMode.Store(false)
	h := &messaging.Handler{
		Store:                     st,
		Queues:                    svc,
		AllowPrivateNetworkProbes: true,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/projects/{projectId}/queues/{queueId}/messages/{messageId}/replay", h.ReplayMessage)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/prj_pop_01/queues/"+q.ID+"/messages/"+msg.ID+"/replay",
		bytes.NewBufferString(`{"dispatch_now":true}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("replay failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Message domain.QueueMessage `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Message.Status != domain.QueueStatusSucceeded || resp.Message.LastHTTPStatus != 200 {
		t.Fatalf("expected succeeded after replay, got status=%s http=%d", resp.Message.Status, resp.Message.LastHTTPStatus)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 HTTP calls total, got %d", calls.Load())
	}
}

func TestEmailTemplateRenderingXSSSafetyAndDeliveryLog(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()

	emailSvc := &messaging.EmailService{
		Store:     st,
		EmailFrom: "no-reply@popdeploy.dev",
	}

	_, err := st.CreateEmailTemplate(ctx, domain.EmailTemplate{
		ProjectID:       "prj_pop_01",
		Slug:            "welcome-user",
		Name:            "Welcome User",
		SubjectTemplate: "Welcome {{name}} to PopDeploy",
		HTMLTemplate:    "<h1>Hi {{name}}</h1><p>Code: {{code}}</p>",
		TextTemplate:    "Hi {{name}}, code {{code}}",
		FromName:        "PopDeploy Team",
	})
	if err != nil {
		t.Fatalf("CreateEmailTemplate: %v", err)
	}

	// Send via sandbox with potentially malicious HTML in variable
	dlv, renderedHTML, err := emailSvc.Send(ctx, "prj_pop_01", messaging.SendEmailRequest{
		To:           "alice@example.com",
		TemplateSlug: "welcome-user",
		Variables: map[string]string{
			"name": "<script>alert(1)</script>Alice",
			"code": "9942",
		},
	})
	if err != nil {
		t.Fatalf("Send sandbox: %v", err)
	}
	if dlv.Provider != "sandbox" || dlv.Status != "sandbox_logged" {
		t.Fatalf("expected sandbox_logged, got provider=%s status=%s", dlv.Provider, dlv.Status)
	}
	if strings.Contains(renderedHTML, "<script>") || !strings.Contains(renderedHTML, "&lt;script&gt;") {
		t.Fatalf("expected HTML-escaped variable in renderedHTML, got %q", renderedHTML)
	}
	if !strings.Contains(dlv.SubjectRendered, "Alice") {
		t.Fatalf("unexpected rendered subject: %q", dlv.SubjectRendered)
	}

	// Test SDK API key endpoint auth (sk_live_*)
	rawKey := "sk_live_test_messaging_key_987654"
	sum := sha256.Sum256([]byte(rawKey))
	_, err = st.CreateProjectAPIKey(ctx, domain.ProjectAPIKey{
		ProjectID: "prj_pop_01",
		Name:      "service",
		Role:      "service_role",
		KeyPrefix: "sk_live_test",
		KeyHash:   hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatalf("CreateProjectAPIKey: %v", err)
	}
	h := &messaging.Handler{Store: st, Emails: emailSvc}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/messaging/{projectId}/emails/send", h.SDKSendEmail)

	// Missing key -> 401
	req401 := httptest.NewRequest(http.MethodPost, "/api/v1/messaging/prj_pop_01/emails/send", bytes.NewBufferString(`{}`))
	rec401 := httptest.NewRecorder()
	mux.ServeHTTP(rec401, req401)
	if rec401.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without key, got %d", rec401.Code)
	}

	// Valid sk_live_ key -> 201
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/messaging/prj_pop_01/emails/send",
		bytes.NewBufferString(`{"to":"bob@example.com","template":"welcome-user","variables":{"name":"Bob","code":"1234"}}`))
	reqOK.Header.Set("apikey", rawKey)
	recOK := httptest.NewRecorder()
	mux.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusCreated {
		t.Fatalf("expected 201 with sk_live_ key, got %d: %s", recOK.Code, recOK.Body.String())
	}

	deliveries, err := st.ListEmailDeliveries(ctx, "prj_pop_01", 20)
	if err != nil || len(deliveries) != 2 {
		t.Fatalf("expected 2 deliveries, got %d (err=%v)", len(deliveries), err)
	}
}
