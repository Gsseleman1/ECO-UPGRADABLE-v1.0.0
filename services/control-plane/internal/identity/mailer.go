package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Mailer sends transactional email (verification, password reset).
type Mailer interface {
	Send(ctx context.Context, to, subject, htmlBody, textBody string) error
	// DevPreview reports whether the mailer only logs messages (no real delivery),
	// in which case auth endpoints may return preview tokens for local testing.
	DevPreview() bool
}

const defaultResendEndpoint = "https://api.resend.com/emails"

// ResendMailer delivers email through the Resend HTTP API.
type ResendMailer struct {
	APIKey   string
	From     string
	Endpoint string
	Client   *http.Client
	Logger   *slog.Logger
}

func NewResendMailer(apiKey, from string, logger *slog.Logger) *ResendMailer {
	return &ResendMailer{
		APIKey:   apiKey,
		From:     from,
		Endpoint: defaultResendEndpoint,
		Client:   &http.Client{Timeout: 10 * time.Second},
		Logger:   logger,
	}
}

func (m *ResendMailer) DevPreview() bool { return false }

func (m *ResendMailer) Send(ctx context.Context, to, subject, htmlBody, textBody string) error {
	payload, err := json.Marshal(map[string]any{
		"from":    m.From,
		"to":      []string{to},
		"subject": subject,
		"html":    htmlBody,
		"text":    textBody,
	})
	if err != nil {
		return err
	}
	endpoint := m.Endpoint
	if endpoint == "" {
		endpoint = defaultResendEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("resend request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("resend api returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if m.Logger != nil {
		m.Logger.Info("email_sent", "provider", "resend", "to", maskEmail(to), "subject", subject)
	}
	return nil
}

// LogMailer is the development fallback used when RESEND_API_KEY is not configured.
// It logs a structured preview (including any action link) and never fails.
type LogMailer struct {
	From   string
	Logger *slog.Logger
}

func NewLogMailer(from string, logger *slog.Logger) *LogMailer {
	if logger == nil {
		logger = slog.Default()
	}
	return &LogMailer{From: from, Logger: logger}
}

func (m *LogMailer) DevPreview() bool { return true }

func (m *LogMailer) Send(_ context.Context, to, subject, _, textBody string) error {
	logger := m.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("email_preview_dev_mode",
		"provider", "log",
		"from", m.From,
		"to", to,
		"subject", subject,
		"body", textBody,
		"hint", "set RESEND_API_KEY to deliver real email",
	)
	return nil
}

// NewMailer picks Resend when an API key is configured, otherwise the log fallback.
func NewMailer(resendAPIKey, from string, logger *slog.Logger) Mailer {
	if strings.TrimSpace(resendAPIKey) != "" {
		return NewResendMailer(strings.TrimSpace(resendAPIKey), from, logger)
	}
	return NewLogMailer(from, logger)
}

func maskEmail(email string) string {
	at := strings.Index(email, "@")
	if at <= 1 {
		return "***" + email[max(at, 0):]
	}
	return email[:1] + "***" + email[at:]
}

var ErrMailerUnavailable = errors.New("mailer unavailable")
