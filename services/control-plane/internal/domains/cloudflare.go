package domains

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CustomHostname is the subset of a Cloudflare for SaaS custom hostname we use.
type CustomHostname struct {
	ID         string `json:"id"`
	Hostname   string `json:"hostname"`
	Status     string `json:"status"`
	SSLStatus  string `json:"ssl_status"`
	SSLMessage string `json:"ssl_message,omitempty"`
}

// HostnameProvider manages Cloudflare Custom Hostnames. Implemented by CloudflareHostnamesClient.
type HostnameProvider interface {
	Create(ctx context.Context, hostname string) (CustomHostname, error)
	Get(ctx context.Context, id string) (CustomHostname, error)
	Delete(ctx context.Context, id string) error
}

// ErrCustomHostnameNotFound is returned when Cloudflare reports the custom hostname does not exist.
var ErrCustomHostnameNotFound = errors.New("cloudflare custom hostname not found")

// CloudflareHostnamesClient calls the Cloudflare Custom Hostnames API for one zone.
type CloudflareHostnamesClient struct {
	APIBase    string
	ZoneID     string
	Token      string
	HTTPClient *http.Client
}

func NewCloudflareHostnamesClient(zoneID, token string) *CloudflareHostnamesClient {
	return &CloudflareHostnamesClient{
		APIBase: "https://api.cloudflare.com/client/v4", ZoneID: zoneID, Token: token,
		HTTPClient: &http.Client{Timeout: 20 * time.Second},
	}
}

type cfEnvelope struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result json.RawMessage `json:"result"`
}

type cfHostnameResult struct {
	ID       string `json:"id"`
	Hostname string `json:"hostname"`
	Status   string `json:"status"`
	SSL      struct {
		Status           string `json:"status"`
		ValidationErrors []struct {
			Message string `json:"message"`
		} `json:"validation_errors"`
	} `json:"ssl"`
}

func (r cfHostnameResult) toCustomHostname() CustomHostname {
	msgs := make([]string, 0, len(r.SSL.ValidationErrors))
	for _, v := range r.SSL.ValidationErrors {
		if v.Message != "" {
			msgs = append(msgs, v.Message)
		}
	}
	return CustomHostname{ID: r.ID, Hostname: r.Hostname, Status: r.Status, SSLStatus: r.SSL.Status, SSLMessage: strings.Join(msgs, "; ")}
}

func (c *CloudflareHostnamesClient) do(ctx context.Context, method, path string, body any) (json.RawMessage, int, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.APIBase, "/")+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("cloudflare custom hostname request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var env cfEnvelope
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode == http.StatusNotFound {
		return nil, resp.StatusCode, ErrCustomHostnameNotFound
	}
	if resp.StatusCode >= 300 || !env.Success {
		msg := strings.TrimSpace(string(raw))
		if len(env.Errors) > 0 {
			parts := make([]string, 0, len(env.Errors))
			for _, e := range env.Errors {
				parts = append(parts, fmt.Sprintf("%d %s", e.Code, e.Message))
			}
			msg = strings.Join(parts, "; ")
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, resp.StatusCode, fmt.Errorf("cloudflare custom hostname api returned %d: %s", resp.StatusCode, msg)
	}
	return env.Result, resp.StatusCode, nil
}

func (c *CloudflareHostnamesClient) zonePath() string {
	return "/zones/" + url.PathEscape(c.ZoneID) + "/custom_hostnames"
}

// Create registers a custom hostname with DV SSL issued over HTTP validation.
func (c *CloudflareHostnamesClient) Create(ctx context.Context, hostname string) (CustomHostname, error) {
	res, _, err := c.do(ctx, http.MethodPost, c.zonePath(), map[string]any{
		"hostname": hostname,
		"ssl":      map[string]any{"method": "http", "type": "dv", "settings": map[string]any{"min_tls_version": "1.2"}},
	})
	if err != nil {
		return CustomHostname{}, err
	}
	var r cfHostnameResult
	if err := json.Unmarshal(res, &r); err != nil {
		return CustomHostname{}, fmt.Errorf("decode cloudflare custom hostname: %w", err)
	}
	return r.toCustomHostname(), nil
}

// FindByHostname looks up an existing custom hostname (used when Create reports a duplicate).
func (c *CloudflareHostnamesClient) FindByHostname(ctx context.Context, hostname string) (CustomHostname, error) {
	res, _, err := c.do(ctx, http.MethodGet, c.zonePath()+"?hostname="+url.QueryEscape(hostname), nil)
	if err != nil {
		return CustomHostname{}, err
	}
	var list []cfHostnameResult
	if err := json.Unmarshal(res, &list); err != nil {
		return CustomHostname{}, err
	}
	for _, r := range list {
		if strings.EqualFold(r.Hostname, hostname) {
			return r.toCustomHostname(), nil
		}
	}
	return CustomHostname{}, ErrCustomHostnameNotFound
}

func (c *CloudflareHostnamesClient) Get(ctx context.Context, id string) (CustomHostname, error) {
	res, _, err := c.do(ctx, http.MethodGet, c.zonePath()+"/"+url.PathEscape(id), nil)
	if err != nil {
		return CustomHostname{}, err
	}
	var r cfHostnameResult
	if err := json.Unmarshal(res, &r); err != nil {
		return CustomHostname{}, err
	}
	return r.toCustomHostname(), nil
}

func (c *CloudflareHostnamesClient) Delete(ctx context.Context, id string) error {
	_, _, err := c.do(ctx, http.MethodDelete, c.zonePath()+"/"+url.PathEscape(id), nil)
	if errors.Is(err, ErrCustomHostnameNotFound) {
		return nil
	}
	return err
}

// MapSSLStatus converts a Cloudflare ssl.status to pending | active | failed.
func MapSSLStatus(cf string) string {
	switch strings.ToLower(strings.TrimSpace(cf)) {
	case "active":
		return "active"
	case "expired", "deleted", "validation_timed_out", "issuance_timed_out", "deployment_timed_out", "deletion_timed_out", "initializing_timed_out":
		return "failed"
	default:
		return "pending"
	}
}
