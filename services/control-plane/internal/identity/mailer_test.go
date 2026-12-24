package identity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResendMailerSendsExpectedRequest(t *testing.T) {
	var gotAuth, gotPath string
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&payload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"abc"}`))
	}))
	defer srv.Close()
	m := NewResendMailer("re_test_123", "PopDeploy <noreply@popdeploy.dev>", nil)
	m.Endpoint = srv.URL + "/emails"
	if m.DevPreview() {
		t.Fatal("ResendMailer must not be dev preview")
	}
	if err := m.Send(context.Background(), "user@example.com", "Verify", "<p>hi</p>", "hi"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if gotAuth != "Bearer re_test_123" || gotPath != "/emails" {
		t.Fatalf("unexpected request auth=%q path=%q", gotAuth, gotPath)
	}
	to, _ := payload["to"].([]any)
	if payload["from"] != "PopDeploy <noreply@popdeploy.dev>" || len(to) != 1 || to[0] != "user@example.com" || payload["subject"] != "Verify" {
		t.Fatalf("unexpected payload: %v", payload)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid key"}`)
	}))
	defer bad.Close()
	m.Endpoint = bad.URL
	if err := m.Send(context.Background(), "user@example.com", "Verify", "<p>hi</p>", "hi"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
}

func TestNewMailerSelection(t *testing.T) {
	if !NewMailer("", "from", nil).DevPreview() {
		t.Fatal("empty key should select LogMailer (dev preview)")
	}
	if NewMailer("re_x", "from", nil).DevPreview() {
		t.Fatal("configured key should select ResendMailer")
	}
}
