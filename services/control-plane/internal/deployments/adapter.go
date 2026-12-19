package deployments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrDeployCredentialsMissing is returned by LiveCloudflareDeployAdapter when
// CLOUDFLARE_DEPLOY_MODE=live but CLOUDFLARE_API_TOKEN / CLOUDFLARE_ACCOUNT_ID are absent.
var ErrDeployCredentialsMissing = errors.New("cloudflare deployment credentials are not configured (set CLOUDFLARE_ACCOUNT_ID and CLOUDFLARE_API_TOKEN)")

// ErrExternalDeploymentNotFound is returned when an external Cloudflare deployment id is unknown.
var ErrExternalDeploymentNotFound = errors.New("cloudflare deployment not found")

// DeployRequest describes a Workers/Pages deployment to push to Cloudflare.
type DeployRequest struct {
	ProjectID     string `json:"project_id"`
	ProjectSlug   string `json:"project_slug"`
	DeploymentID  string `json:"deployment_id"`
	Target        string `json:"target"` // cloudflare-workers | cloudflare-pages
	Environment   string `json:"environment"`
	Branch        string `json:"branch"`
	CommitSHA     string `json:"commit_sha"`
	CommitMessage string `json:"commit_message"`
}

// RollbackRequest describes a rollback to a previous Cloudflare deployment.
type RollbackRequest struct {
	ProjectSlug  string `json:"project_slug"`
	DeploymentID string `json:"deployment_id"`
	Target       string `json:"target"`
	ExternalID   string `json:"external_id,omitempty"`
}

// BundleMetadata describes the uploaded Worker/Pages bundle.
type BundleMetadata struct {
	SizeBytes         int64    `json:"size_bytes"`
	SHA256            string   `json:"sha256"`
	Modules           []string `json:"modules"`
	CompatibilityDate string   `json:"compatibility_date"`
	MainModule        string   `json:"main_module"`
}

// DeployResult is returned by Deploy and Rollback.
type DeployResult struct {
	ExternalID  string         `json:"external_id"`
	Target      string         `json:"target"`
	Status      string         `json:"status"` // queued | building | success | failure | rolled_back
	URL         string         `json:"url"`
	Aliases     []string       `json:"aliases"`
	EdgeRegions []string       `json:"edge_regions"`
	Bundle      BundleMetadata `json:"bundle"`
	Mode        string         `json:"mode"`
	CreatedAt   time.Time      `json:"created_at"`
}

// DeployStatus is returned by GetDeploymentStatus.
type DeployStatus struct {
	ExternalID string    `json:"external_id"`
	Status     string    `json:"status"`
	URL        string    `json:"url"`
	Mode       string    `json:"mode"`
	CheckedAt  time.Time `json:"checked_at"`
}

// DeployAdapter abstracts Cloudflare Workers Scripts / Pages Deployments APIs.
type DeployAdapter interface {
	Mode() string
	Deploy(ctx context.Context, req DeployRequest) (DeployResult, error)
	GetDeploymentStatus(ctx context.Context, externalID string) (DeployStatus, error)
	Rollback(ctx context.Context, req RollbackRequest) (DeployResult, error)
}

func deterministicHex(n int, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:n]
}

func scriptName(slug string) string {
	s := strings.ToLower(strings.TrimSpace(slug))
	if s == "" {
		s = "eco-worker"
	}
	return strings.ReplaceAll(s, "_", "-")
}

func previewURL(req DeployRequest) string {
	slug := scriptName(req.ProjectSlug)
	if req.Target == "cloudflare-pages" {
		branch := strings.ReplaceAll(req.Branch, "/", "-")
		if req.Environment == "production" || branch == "main" {
			return "https://" + slug + ".pages.dev"
		}
		return "https://" + branch + "." + slug + ".pages.dev"
	}
	if req.Environment == "production" {
		return "https://" + slug + ".eco.workers.dev"
	}
	return "https://" + req.CommitSHA + "-" + slug + ".eco.workers.dev"
}

var stubEdgeRegions = []string{"JNB", "CPT", "LHR", "FRA", "IAD", "SIN"}

// StubCloudflareDeployAdapter is a safe deterministic local adapter. It never contacts Cloudflare.
type StubCloudflareDeployAdapter struct {
	mu      sync.Mutex
	records map[string]DeployStatus
}

func NewStubCloudflareDeployAdapter() *StubCloudflareDeployAdapter {
	return &StubCloudflareDeployAdapter{records: map[string]DeployStatus{}}
}

func (a *StubCloudflareDeployAdapter) Mode() string { return "stub" }

func (a *StubCloudflareDeployAdapter) Deploy(_ context.Context, req DeployRequest) (DeployResult, error) {
	kind := "cfw_"
	if req.Target == "cloudflare-pages" {
		kind = "cfp_"
	}
	ext := kind + deterministicHex(24, req.Target, req.ProjectID, req.DeploymentID, req.CommitSHA)
	u := previewURL(req)
	bundleSize := int64(48*1024) + int64(len(req.CommitMessage)*37)
	res := DeployResult{
		ExternalID: ext, Target: req.Target, Status: "success", URL: u,
		Aliases:     []string{u},
		EdgeRegions: append([]string{}, stubEdgeRegions...),
		Bundle: BundleMetadata{
			SizeBytes: bundleSize, SHA256: deterministicHex(64, "bundle", req.DeploymentID, req.CommitSHA),
			Modules: []string{"index.js"}, CompatibilityDate: "2026-12-01", MainModule: "index.js",
		},
		Mode: "stub", CreatedAt: time.Now().UTC(),
	}
	a.mu.Lock()
	a.records[ext] = DeployStatus{ExternalID: ext, Status: "success", URL: u, Mode: "stub"}
	a.mu.Unlock()
	return res, nil
}

func (a *StubCloudflareDeployAdapter) GetDeploymentStatus(_ context.Context, externalID string) (DeployStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, ok := a.records[externalID]
	if !ok {
		return DeployStatus{}, ErrExternalDeploymentNotFound
	}
	st.CheckedAt = time.Now().UTC()
	return st, nil
}

func (a *StubCloudflareDeployAdapter) Rollback(_ context.Context, req RollbackRequest) (DeployResult, error) {
	ext := req.ExternalID
	if ext == "" {
		ext = "cfr_" + deterministicHex(24, "rollback", req.DeploymentID)
	}
	a.mu.Lock()
	prev := a.records[ext]
	a.records[ext] = DeployStatus{ExternalID: ext, Status: "rolled_back", URL: prev.URL, Mode: "stub"}
	a.mu.Unlock()
	return DeployResult{ExternalID: ext, Target: req.Target, Status: "rolled_back", URL: prev.URL, Aliases: []string{}, EdgeRegions: append([]string{}, stubEdgeRegions...), Mode: "stub", CreatedAt: time.Now().UTC()}, nil
}

// LiveCloudflareDeployAdapter builds real Cloudflare API requests:
//   - Workers: PUT/GET /client/v4/accounts/{account_id}/workers/scripts/{script_name}
//   - Pages:   POST/GET /client/v4/accounts/{account_id}/pages/projects/{project_name}/deployments
//
// Without credentials every call fails fast with ErrDeployCredentialsMissing.
type LiveCloudflareDeployAdapter struct {
	AccountID  string
	APIToken   string
	APIBase    string
	HTTPClient *http.Client
}

func NewLiveCloudflareDeployAdapter(accountID, apiToken string) *LiveCloudflareDeployAdapter {
	return &LiveCloudflareDeployAdapter{
		AccountID: strings.TrimSpace(accountID), APIToken: strings.TrimSpace(apiToken),
		APIBase: "https://api.cloudflare.com/client/v4", HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

func (a *LiveCloudflareDeployAdapter) Mode() string { return "live" }

func (a *LiveCloudflareDeployAdapter) hasCreds() bool { return a.AccountID != "" && a.APIToken != "" }

func (a *LiveCloudflareDeployAdapter) accountPath() string {
	return a.APIBase + "/accounts/" + url.PathEscape(a.AccountID)
}

// BuildDeployRequest constructs the Cloudflare request for a deployment without sending it.
func (a *LiveCloudflareDeployAdapter) BuildDeployRequest(ctx context.Context, req DeployRequest) (*http.Request, error) {
	if !a.hasCreds() {
		return nil, ErrDeployCredentialsMissing
	}
	name := scriptName(req.ProjectSlug)
	if req.Target == "cloudflare-pages" {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("branch", req.Branch)
		_ = mw.WriteField("commit_hash", req.CommitSHA)
		_ = mw.WriteField("commit_message", req.CommitMessage)
		_ = mw.WriteField("commit_dirty", "false")
		_ = mw.Close()
		hr, err := http.NewRequestWithContext(ctx, http.MethodPost, a.accountPath()+"/pages/projects/"+url.PathEscape(name)+"/deployments", &buf)
		if err != nil {
			return nil, err
		}
		hr.Header.Set("Authorization", "Bearer "+a.APIToken)
		hr.Header.Set("Content-Type", mw.FormDataContentType())
		return hr, nil
	}
	metadata, _ := json.Marshal(map[string]any{
		"main_module":        "index.js",
		"compatibility_date": "2026-12-01",
		"annotations":        map[string]string{"workers/message": req.CommitMessage, "workers/tag": req.CommitSHA},
	})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreatePart(map[string][]string{"Content-Disposition": {`form-data; name="metadata"`}, "Content-Type": {"application/json"}})
	_, _ = part.Write(metadata)
	mod, _ := mw.CreatePart(map[string][]string{"Content-Disposition": {`form-data; name="index.js"; filename="index.js"`}, "Content-Type": {"application/javascript+module"}})
	_, _ = mod.Write([]byte("export default { async fetch() { return new Response('ECO UPGRADABLE placeholder bundle'); } };\n"))
	_ = mw.Close()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPut, a.accountPath()+"/workers/scripts/"+url.PathEscape(name), &buf)
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Authorization", "Bearer "+a.APIToken)
	hr.Header.Set("Content-Type", mw.FormDataContentType())
	return hr, nil
}

// BuildStatusRequest constructs the Cloudflare request to read deployment status.
func (a *LiveCloudflareDeployAdapter) BuildStatusRequest(ctx context.Context, target, projectSlug, externalID string) (*http.Request, error) {
	if !a.hasCreds() {
		return nil, ErrDeployCredentialsMissing
	}
	name := scriptName(projectSlug)
	endpoint := a.accountPath() + "/workers/scripts/" + url.PathEscape(name) + "/deployments/" + url.PathEscape(externalID)
	if target == "cloudflare-pages" {
		endpoint = a.accountPath() + "/pages/projects/" + url.PathEscape(name) + "/deployments/" + url.PathEscape(externalID)
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Authorization", "Bearer "+a.APIToken)
	return hr, nil
}

// BuildRollbackRequest constructs the Cloudflare rollback request.
func (a *LiveCloudflareDeployAdapter) BuildRollbackRequest(ctx context.Context, req RollbackRequest) (*http.Request, error) {
	if !a.hasCreds() {
		return nil, ErrDeployCredentialsMissing
	}
	name := scriptName(req.ProjectSlug)
	endpoint := a.accountPath() + "/workers/scripts/" + url.PathEscape(name) + "/deployments/" + url.PathEscape(req.ExternalID) + "/rollback"
	if req.Target == "cloudflare-pages" {
		endpoint = a.accountPath() + "/pages/projects/" + url.PathEscape(name) + "/deployments/" + url.PathEscape(req.ExternalID) + "/rollback"
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Authorization", "Bearer "+a.APIToken)
	return hr, nil
}

func (a *LiveCloudflareDeployAdapter) do(req *http.Request) (map[string]any, error) {
	resp, err := a.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cloudflare deployments api request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrExternalDeploymentNotFound
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("cloudflare deployments api returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var env struct {
		Result map[string]any `json:"result"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Result, nil
}

func (a *LiveCloudflareDeployAdapter) Deploy(ctx context.Context, req DeployRequest) (DeployResult, error) {
	hr, err := a.BuildDeployRequest(ctx, req)
	if err != nil {
		return DeployResult{}, err
	}
	result, err := a.do(hr)
	if err != nil {
		return DeployResult{}, err
	}
	ext, _ := result["id"].(string)
	u, _ := result["url"].(string)
	if u == "" {
		u = previewURL(req)
	}
	return DeployResult{ExternalID: ext, Target: req.Target, Status: "success", URL: u, Aliases: []string{}, EdgeRegions: []string{}, Mode: "live", CreatedAt: time.Now().UTC()}, nil
}

func (a *LiveCloudflareDeployAdapter) GetDeploymentStatus(ctx context.Context, externalID string) (DeployStatus, error) {
	target := "cloudflare-workers"
	slug, id := "", externalID
	if parts := strings.SplitN(externalID, ":", 3); len(parts) == 3 {
		target, slug, id = parts[0], parts[1], parts[2]
	}
	hr, err := a.BuildStatusRequest(ctx, target, slug, id)
	if err != nil {
		return DeployStatus{}, err
	}
	result, err := a.do(hr)
	if err != nil {
		return DeployStatus{}, err
	}
	st, _ := result["status"].(string)
	if st == "" {
		st = "unknown"
	}
	u, _ := result["url"].(string)
	return DeployStatus{ExternalID: id, Status: st, URL: u, Mode: "live", CheckedAt: time.Now().UTC()}, nil
}

func (a *LiveCloudflareDeployAdapter) Rollback(ctx context.Context, req RollbackRequest) (DeployResult, error) {
	hr, err := a.BuildRollbackRequest(ctx, req)
	if err != nil {
		return DeployResult{}, err
	}
	if _, err := a.do(hr); err != nil {
		return DeployResult{}, err
	}
	return DeployResult{ExternalID: req.ExternalID, Target: req.Target, Status: "rolled_back", Mode: "live", CreatedAt: time.Now().UTC()}, nil
}

// NewDeployAdapter selects stub (default) or live from CLOUDFLARE_DEPLOY_MODE.
func NewDeployAdapter(mode, accountID, apiToken string) DeployAdapter {
	if strings.EqualFold(strings.TrimSpace(mode), "live") {
		return NewLiveCloudflareDeployAdapter(accountID, apiToken)
	}
	return NewStubCloudflareDeployAdapter()
}
