package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/store"
)

type stubMailer struct {
	err        error
	devPreview bool
	sentCount  int
}

func (m *stubMailer) Send(_ context.Context, _, _, _, _ string) error {
	m.sentCount++
	return m.err
}

func (m *stubMailer) DevPreview() bool {
	return m.devPreview
}

func TestSignupHonestVerificationDeliveryReporting(t *testing.T) {
	t.Run("mailer succeeds", func(t *testing.T) {
		st := store.NewMemoryStore()
		m := &stubMailer{devPreview: false}
		h := &Handler{Store: st, Signer: NewTokenSigner("test-secret-0123456789", 24*time.Hour)}
		h.SetAuthOptions(m, true, "https://popdeploy.dev", nil)

		body := bytes.NewBufferString(`{"email":"alice@example.com","name":"Alice","password":"Password123!","org_name":"Alice Cloud"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", body)
		rec := httptest.NewRecorder()

		h.Signup(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if sent, _ := resp["verification_sent"].(bool); !sent {
			t.Fatalf("expected verification_sent=true, got %v", resp["verification_sent"])
		}
		if _, hasErr := resp["verification_error"]; hasErr {
			t.Fatalf("expected no verification_error on success, got %v", resp["verification_error"])
		}
		if m.sentCount != 1 {
			t.Fatalf("expected mailer.Send called once, got %d", m.sentCount)
		}
	})

	t.Run("mailer fails reports honestly without leaking secrets", func(t *testing.T) {
		st := store.NewMemoryStore()
		m := &stubMailer{
			err:        errors.New("resend API 403 with secret re_live_SUPERSECRETKEY: domain not verified"),
			devPreview: false,
		}
		h := &Handler{Store: st, Signer: NewTokenSigner("test-secret-0123456789", 24*time.Hour)}
		h.SetAuthOptions(m, true, "https://popdeploy.dev", nil)

		body := bytes.NewBufferString(`{"email":"bob@example.com","name":"Bob","password":"Password123!"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", body)
		rec := httptest.NewRecorder()

		h.Signup(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
		}
		rawBody := rec.Body.String()
		if strings.Contains(rawBody, "re_live_SUPERSECRETKEY") {
			t.Fatalf("response must never leak mailer secrets: %s", rawBody)
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if sent, _ := resp["verification_sent"].(bool); sent {
			t.Fatalf("expected verification_sent=false when mailer fails, got true")
		}
		verr, _ := resp["verification_error"].(string)
		if !strings.Contains(verr, "verification email could not be delivered") {
			t.Fatalf("expected descriptive verification_error, got %q", verr)
		}
	})
}
