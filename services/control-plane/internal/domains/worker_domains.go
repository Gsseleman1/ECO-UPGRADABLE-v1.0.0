package domains

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// WorkerDomainBinding represents a Cloudflare Workers Custom Domain record.
type WorkerDomainBinding struct {
	ID          string `json:"id"`
	Hostname    string `json:"hostname"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
	ZoneID      string `json:"zone_id"`
}

// WorkerDomainProvider binds and unbinds verified hostnames to Cloudflare Worker scripts.
type WorkerDomainProvider interface {
	BindWorkerDomain(ctx context.Context, hostname, service, environment string) (WorkerDomainBinding, error)
	DeleteWorkerDomain(ctx context.Context, workerDomainID string) error
}

// CloudflareWorkerDomainsClient calls Cloudflare's Workers Custom Domains API:
// PUT /accounts/{account_id}/workers/domains
type CloudflareWorkerDomainsClient struct {
	APIBase    string
	AccountID  string
	ZoneID     string
	Token      string
	HTTPClient *http.Client
}

func NewCloudflareWorkerDomainsClient(accountID, zoneID, token string) *CloudflareWorkerDomainsClient {
	return &CloudflareWorkerDomainsClient{
		APIBase:    "https://api.cloudflare.com/client/v4",
		AccountID:  strings.TrimSpace(accountID),
		ZoneID:     strings.TrimSpace(zoneID),
		Token:      strings.TrimSpace(token),
		HTTPClient: &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *CloudflareWorkerDomainsClient) do(ctx context.Context, method, path string, body any) (json.RawMessage, int, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rdr = bytes.NewReader(b)
	}
	base := strings.TrimRight(c.APIBase, "/")
	if base == "" {
		base = "https://api.cloudflare.com/client/v4"
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("cloudflare workers domain request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var env cfEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		if resp.StatusCode >= 400 {
			return nil, resp.StatusCode, fmt.Errorf("cloudflare workers domain HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		return nil, resp.StatusCode, fmt.Errorf("decode cloudflare workers domain response: %w", err)
	}
	if !env.Success || resp.StatusCode >= 400 {
		msgs := make([]string, 0, len(env.Errors))
		for _, e := range env.Errors {
			if e.Message != "" {
				msgs = append(msgs, fmt.Sprintf("[%d] %s", e.Code, e.Message))
			}
		}
		if len(msgs) == 0 {
			msgs = append(msgs, fmt.Sprintf("HTTP %d", resp.StatusCode))
		}
		return nil, resp.StatusCode, fmt.Errorf("cloudflare workers domain error: %s", strings.Join(msgs, "; "))
	}
	return env.Result, resp.StatusCode, nil
}

func (c *CloudflareWorkerDomainsClient) resolveZoneID(ctx context.Context, hostname string) (string, error) {
	if c.ZoneID != "" {
		return c.ZoneID, nil
	}
	// Walk parent labels (e.g. api.shop.example.com -> shop.example.com -> example.com)
	parts := strings.Split(strings.Trim(strings.ToLower(hostname), "."), ".")
	for i := 0; i <= len(parts)-2; i++ {
		candidate := strings.Join(parts[i:], ".")
		res, _, err := c.do(ctx, http.MethodGet, "/zones?name="+url.QueryEscape(candidate), nil)
		if err != nil {
			continue
		}
		var zones []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(res, &zones); err == nil && len(zones) > 0 && zones[0].ID != "" {
			return zones[0].ID, nil
		}
	}
	return "", fmt.Errorf("could not resolve Cloudflare zone_id for %s (set CLOUDFLARE_ZONE_ID)", hostname)
}

// BindWorkerDomain binds a hostname to a Cloudflare Worker script via PUT /accounts/{account_id}/workers/domains.
func (c *CloudflareWorkerDomainsClient) BindWorkerDomain(ctx context.Context, hostname, service, environment string) (WorkerDomainBinding, error) {
	if c.AccountID == "" || c.Token == "" {
		return WorkerDomainBinding{}, fmt.Errorf("cloudflare account_id and api token are required")
	}
	if environment == "" {
		environment = "production"
	}
	zoneID, err := c.resolveZoneID(ctx, hostname)
	if err != nil {
		return WorkerDomainBinding{}, err
	}
	body := map[string]any{
		"hostname":    hostname,
		"service":     service,
		"environment": environment,
		"zone_id":     zoneID,
	}
	res, _, err := c.do(ctx, http.MethodPut, "/accounts/"+url.PathEscape(c.AccountID)+"/workers/domains", body)
	if err != nil {
		return WorkerDomainBinding{}, err
	}
	var b WorkerDomainBinding
	if err := json.Unmarshal(res, &b); err != nil {
		return WorkerDomainBinding{}, fmt.Errorf("decode worker domain binding: %w", err)
	}
	if b.Hostname == "" {
		b.Hostname = hostname
	}
	if b.Service == "" {
		b.Service = service
	}
	if b.Environment == "" {
		b.Environment = environment
	}
	if b.ZoneID == "" {
		b.ZoneID = zoneID
	}
	return b, nil
}

// DeleteWorkerDomain removes a Workers Custom Domain binding best-effort.
func (c *CloudflareWorkerDomainsClient) DeleteWorkerDomain(ctx context.Context, workerDomainID string) error {
	if c.AccountID == "" || c.Token == "" || workerDomainID == "" {
		return nil
	}
	_, status, err := c.do(ctx, http.MethodDelete, "/accounts/"+url.PathEscape(c.AccountID)+"/workers/domains/"+url.PathEscape(workerDomainID), nil)
	if status == http.StatusNotFound {
		return nil
	}
	return err
}
