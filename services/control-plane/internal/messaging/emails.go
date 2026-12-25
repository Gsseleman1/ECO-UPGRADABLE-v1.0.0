package messaging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const defaultResendEndpoint = "https://api.resend.com/emails"

var varTokenRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}`)

// SendEmailRequest carries either a template_slug + variables or raw subject + html.
type SendEmailRequest struct {
	To           string            `json:"to"`
	TemplateSlug string            `json:"template_slug"`
	Template     string            `json:"template"` // alias used by @popdeploy/sdk
	Variables    map[string]string `json:"variables"`
	Subject      string            `json:"subject"`
	HTML         string            `json:"html"`
	Text         string            `json:"text"`
	FromName     string            `json:"from_name"`
}

// EmailService renders reusable {{variable}} email templates and sends via Resend or deterministic sandbox.
type EmailService struct {
	Store          store.Store
	ResendAPIKey   string
	EmailFrom      string
	ResendEndpoint string
	HTTPClient     *http.Client
	Logger         *slog.Logger
}

// RenderPlain replaces {{key}} tokens with plain values (for subject and text bodies).
func RenderPlain(tpl string, vars map[string]string) string {
	if len(vars) == 0 {
		return tpl
	}
	return varTokenRe.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := varTokenRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		if val, ok := vars[sub[1]]; ok {
			return val
		}
		return match
	})
}

// RenderHTML replaces {{key}} tokens with HTML-escaped values to prevent HTML/XSS injection.
func RenderHTML(tpl string, vars map[string]string) string {
	if len(vars) == 0 {
		return tpl
	}
	return varTokenRe.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := varTokenRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		if val, ok := vars[sub[1]]; ok {
			return html.EscapeString(val)
		}
		return match
	})
}

// Send renders and dispatches a transactional email, recording the outcome in email_deliveries.
func (s *EmailService) Send(ctx context.Context, projectID string, req SendEmailRequest) (domain.EmailDelivery, string, error) {
	to := strings.TrimSpace(req.To)
	if to == "" || !strings.Contains(to, "@") {
		return domain.EmailDelivery{}, "", errors.New("valid 'to' email address is required")
	}

	slug := strings.TrimSpace(req.TemplateSlug)
	if slug == "" {
		slug = strings.TrimSpace(req.Template)
	}

	subjectTpl := strings.TrimSpace(req.Subject)
	htmlTpl := strings.TrimSpace(req.HTML)
	textTpl := strings.TrimSpace(req.Text)
	fromName := strings.TrimSpace(req.FromName)

	if slug != "" {
		tpl, err := s.Store.GetEmailTemplateBySlug(ctx, projectID, slug)
		if err != nil {
			return domain.EmailDelivery{}, "", fmt.Errorf("email template %q not found", slug)
		}
		if subjectTpl == "" {
			subjectTpl = tpl.SubjectTemplate
		}
		if htmlTpl == "" {
			htmlTpl = tpl.HTMLTemplate
		}
		if textTpl == "" {
			textTpl = tpl.TextTemplate
		}
		if fromName == "" {
			fromName = tpl.FromName
		}
	}

	if subjectTpl == "" || htmlTpl == "" {
		return domain.EmailDelivery{}, "", errors.New("subject and html (or a valid template_slug) are required")
	}

	renderedSubject := RenderPlain(subjectTpl, req.Variables)
	renderedHTML := RenderHTML(htmlTpl, req.Variables)
	renderedText := RenderPlain(textTpl, req.Variables)
	if fromName == "" {
		fromName = "PopDeploy"
	}

	fromAddr := strings.TrimSpace(s.EmailFrom)
	if fromAddr == "" {
		fromAddr = "no-reply@popdeploy.dev"
	}
	if !strings.Contains(fromAddr, "<") {
		fromAddr = fmt.Sprintf("%s <%s>", fromName, fromAddr)
	}

	delivery := domain.EmailDelivery{
		ProjectID:       projectID,
		TemplateSlug:    slug,
		ToEmail:         to,
		SubjectRendered: renderedSubject,
		CreatedAt:       time.Now().UTC(),
	}

	apiKey := strings.TrimSpace(s.ResendAPIKey)
	if apiKey == "" {
		delivery.Provider = "sandbox"
		delivery.Status = "sandbox_logged"
		delivery.ProviderMessageID = store.NewID("sbx")
		if s.Logger != nil {
			s.Logger.Info("transactional_email_sandbox", "project_id", projectID, "template", slug, "subject", renderedSubject)
		}
	} else {
		delivery.Provider = "resend_live"
		msgID, err := s.sendViaResend(ctx, apiKey, fromAddr, to, renderedSubject, renderedHTML, renderedText)
		if err != nil {
			delivery.Status = "failed"
			delivery.ErrorMessage = truncateStr(err.Error(), 512)
		} else {
			delivery.Status = "sent"
			delivery.ProviderMessageID = msgID
		}
	}

	saved, err := s.Store.CreateEmailDelivery(ctx, delivery)
	if err != nil {
		return delivery, renderedHTML, err
	}
	return saved, renderedHTML, nil
}

func (s *EmailService) sendViaResend(ctx context.Context, apiKey, from, to, subject, htmlBody, textBody string) (string, error) {
	payload, err := json.Marshal(map[string]any{
		"from":    from,
		"to":      []string{to},
		"subject": subject,
		"html":    htmlBody,
		"text":    textBody,
	})
	if err != nil {
		return "", err
	}
	endpoint := strings.TrimSpace(s.ResendEndpoint)
	if endpoint == "" {
		endpoint = defaultResendEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("resend request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("resend returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if parsed.ID == "" {
		parsed.ID = store.NewID("re")
	}
	return parsed.ID, nil
}
