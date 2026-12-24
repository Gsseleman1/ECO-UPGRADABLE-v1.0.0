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
	"regexp"
	"strings"
	"sync"
	"time"
)

// ErrDeployCredentialsMissing is returned by LiveCloudflareDeployAdapter when
// CLOUDFLARE_DEPLOY_MODE=live but CLOUDFLARE_API_TOKEN / CLOUDFLARE_ACCOUNT_ID are absent.
var ErrDeployCredentialsMissing = errors.New("cloudflare deployment credentials are not configured (set CLOUDFLARE_ACCOUNT_ID and CLOUDFLARE_API_TOKEN)")

// ErrExternalDeploymentNotFound is returned when an external Cloudflare deployment id is unknown.
var ErrExternalDeploymentNotFound = errors.New("cloudflare deployment not found")

// WorkerBinding represents a plaintext or secret environment variable attached to a Cloudflare Worker.
type WorkerBinding struct {
	Name     string
	Value    string
	IsSecret bool
}

// DeployRequest describes a Workers/Pages deployment to push to Cloudflare.
type DeployRequest struct {
	ProjectID     string          `json:"project_id"`
	ProjectSlug   string          `json:"project_slug"`
	DeploymentID  string          `json:"deployment_id"`
	Target        string          `json:"target"` // cloudflare-workers | cloudflare-pages
	Environment   string          `json:"environment"`
	Branch        string          `json:"branch"`
	CommitSHA     string          `json:"commit_sha"`
	CommitMessage string          `json:"commit_message"`
	RepoURL       string          `json:"repo_url,omitempty"`
	RootDir       string          `json:"root_dir,omitempty"`
	Entrypoint    string          `json:"entrypoint,omitempty"`
	EnvBindings   []WorkerBinding `json:"-"`
	BundleBytes   []byte          `json:"-"`
	MainModule    string          `json:"-"`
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
	ExternalID    string         `json:"external_id"`
	ScriptName    string         `json:"script_name,omitempty"`
	Target        string         `json:"target"`
	Status        string         `json:"status"` // queued | building | success | failure | rolled_back
	URL           string         `json:"url"`
	Aliases       []string       `json:"aliases"`
	EdgeRegions   []string       `json:"edge_regions"`
	Bundle        BundleMetadata `json:"bundle"`
	Mode          string         `json:"mode"`
	CommitSHA     string         `json:"commit_sha,omitempty"`
	CommitMessage string         `json:"commit_message,omitempty"`
	Logs          []string       `json:"logs,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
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

var (
	nonWorkerCharRe = regexp.MustCompile(`[^a-z0-9-]+`)
	multiDashRe     = regexp.MustCompile(`-{2,}`)
)

func sanitizeWorkerSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, "/", "-")
	s = nonWorkerCharRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 63 {
		s = strings.TrimRight(s[:63], "-")
	}
	return s
}

func scriptName(slug string) string {
	s := sanitizeWorkerSlug(slug)
	if s == "" {
		return "eco-worker"
	}
	return s
}

// WorkerScriptName derives a valid Cloudflare Worker script name ([a-z0-9-], max 63 chars).
func WorkerScriptName(req DeployRequest) string {
	base := scriptName(req.ProjectSlug)
	if strings.EqualFold(strings.TrimSpace(req.Environment), "preview") {
		suffix := sanitizeWorkerSlug(req.Branch)
		if suffix == "" || suffix == "main" || suffix == "master" {
			suffix = sanitizeWorkerSlug(req.CommitSHA)
		}
		if suffix == "" {
			suffix = "preview"
		}
		combined := base + "-" + suffix
		if len(combined) > 63 {
			combined = strings.TrimRight(combined[:63], "-")
		}
		return combined
	}
	return base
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
	logs := []string{}
	if req.RepoURL != "" {
		logs = append(logs, fmt.Sprintf("[clone] Simulated clone %s (%s) @ %s", req.RepoURL, req.Branch, req.CommitSHA))
	}
	if len(req.EnvBindings) > 0 {
		logs = append(logs, fmt.Sprintf("[env] Attached %d environment bindings (simulated)", len(req.EnvBindings)))
	}
	logs = append(logs, fmt.Sprintf("[live] %s (simulated)", u))
	res := DeployResult{
		ExternalID: ext, ScriptName: WorkerScriptName(req), Target: req.Target, Status: "success", URL: u,
		Aliases:     []string{u},
		EdgeRegions: append([]string{}, stubEdgeRegions...),
		Bundle: BundleMetadata{
			SizeBytes: bundleSize, SHA256: deterministicHex(64, "bundle", req.DeploymentID, req.CommitSHA),
			Modules: []string{"index.js"}, CompatibilityDate: "2026-12-01", MainModule: "index.js",
		},
		Mode: "stub", CommitSHA: req.CommitSHA, CommitMessage: req.CommitMessage, Logs: logs, CreatedAt: time.Now().UTC(),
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

// LiveCloudflareDeployAdapter builds and executes real Cloudflare API requests:
//   - Workers: PUT /client/v4/accounts/{account_id}/workers/scripts/{script_name}
//   - Workers Subdomain: POST .../workers/scripts/{script_name}/subdomain & GET .../workers/subdomain
//   - Pages:   POST/GET /client/v4/accounts/{account_id}/pages/projects/{project_name}/deployments
//
// Without credentials every call fails fast with ErrDeployCredentialsMissing.
type LiveCloudflareDeployAdapter struct {
	AccountID      string
	APIToken       string
	APIBase        string
	HTTPClient     *http.Client
	EsbuildPath    string
	AllowLocalRepo bool // Only enabled in unit tests.
	// WorkersSubdomain optionally overrides the account *.workers.dev subdomain
	// (from CLOUDFLARE_WORKERS_SUBDOMAIN). When set, /workers/subdomain is not queried.
	WorkersSubdomain string

	subdomainMu      sync.Mutex
	workersSubdomain string
}

func NewLiveCloudflareDeployAdapter(accountID, apiToken string) *LiveCloudflareDeployAdapter {
	return &LiveCloudflareDeployAdapter{
		AccountID: strings.TrimSpace(accountID), APIToken: strings.TrimSpace(apiToken),
		APIBase: "https://api.cloudflare.com/client/v4", HTTPClient: &http.Client{Timeout: 60 * time.Second},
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
	if req.Target == "cloudflare-pages" {
		name := scriptName(req.ProjectSlug)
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

	name := WorkerScriptName(req)
	mainModule := strings.TrimSpace(req.MainModule)
	if mainModule == "" {
		mainModule = "worker.mjs"
	}
	scriptBytes := req.BundleBytes
	if len(scriptBytes) == 0 {
		scriptBytes = DefaultStarterWorkerScript(req.ProjectSlug, req.Environment, req.Branch, req.CommitSHA)
	}

	metaMap := map[string]any{
		"main_module":        mainModule,
		"compatibility_date": "2026-01-01",
		"annotations":        map[string]string{"workers/message": req.CommitMessage, "workers/tag": req.CommitSHA},
	}
	if len(req.EnvBindings) > 0 {
		bindings := make([]map[string]string, 0, len(req.EnvBindings))
		for _, b := range req.EnvBindings {
			if strings.TrimSpace(b.Name) == "" {
				continue
			}
			bType := "plain_text"
			if b.IsSecret {
				bType = "secret_text"
			}
			bindings = append(bindings, map[string]string{
				"type": bType,
				"name": b.Name,
				"text": b.Value,
			})
		}
		if len(bindings) > 0 {
			metaMap["bindings"] = bindings
		}
	}

	metadata, _ := json.Marshal(metaMap)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreatePart(map[string][]string{"Content-Disposition": {`form-data; name="metadata"`}, "Content-Type": {"application/json"}})
	_, _ = part.Write(metadata)
	mod, _ := mw.CreatePart(map[string][]string{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="%s"; filename="%s"`, mainModule, mainModule)},
		"Content-Type":        {"application/javascript+module"},
	})
	_, _ = mod.Write(scriptBytes)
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

func (a *LiveCloudflareDeployAdapter) enableWorkersSubdomain(ctx context.Context, workerName string) error {
	payload := bytes.NewReader([]byte(`{"enabled":true}`))
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, a.accountPath()+"/workers/scripts/"+url.PathEscape(workerName)+"/subdomain", payload)
	if err != nil {
		return err
	}
	hr.Header.Set("Authorization", "Bearer "+a.APIToken)
	hr.Header.Set("Content-Type", "application/json")
	_, err = a.do(hr)
	return err
}

// SetWorkersSubdomain configures an explicit *.workers.dev subdomain override and
// pre-populates the cached subdomain so Cloudflare's /workers/subdomain is not queried.
func (a *LiveCloudflareDeployAdapter) SetWorkersSubdomain(sub string) {
	sub = NormalizeWorkersSubdomain(sub)
	a.WorkersSubdomain = sub
	a.subdomainMu.Lock()
	a.workersSubdomain = sub
	a.subdomainMu.Unlock()
}

// ConfiguredWorkersSubdomain returns the explicit override (normalized) or "".
func (a *LiveCloudflareDeployAdapter) ConfiguredWorkersSubdomain() string {
	if a == nil {
		return ""
	}
	return NormalizeWorkersSubdomain(a.WorkersSubdomain)
}

// NormalizeWorkersSubdomain accepts "popdeployhq", "PopDeployHQ.workers.dev" or
// "https://popdeployhq.workers.dev/" and returns the bare subdomain label.
func NormalizeWorkersSubdomain(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	v = strings.Trim(v, "/.")
	v = strings.TrimSuffix(v, ".workers.dev")
	return strings.Trim(v, "/.")
}

func (a *LiveCloudflareDeployAdapter) resolveWorkersSubdomain(ctx context.Context) (string, error) {
	a.subdomainMu.Lock()
	if a.workersSubdomain == "" {
		a.workersSubdomain = NormalizeWorkersSubdomain(a.WorkersSubdomain)
	}
	cached := a.workersSubdomain
	a.subdomainMu.Unlock()
	if cached != "" {
		return cached, nil
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, a.accountPath()+"/workers/subdomain", nil)
	if err != nil {
		return "", err
	}
	hr.Header.Set("Authorization", "Bearer "+a.APIToken)
	res, err := a.do(hr)
	if err != nil {
		return "", err
	}
	sub, _ := res["subdomain"].(string)
	sub = strings.TrimSpace(sub)
	if sub != "" {
		a.subdomainMu.Lock()
		a.workersSubdomain = sub
		a.subdomainMu.Unlock()
	}
	return sub, nil
}

func (a *LiveCloudflareDeployAdapter) Deploy(ctx context.Context, req DeployRequest) (DeployResult, error) {
	if !a.hasCreds() {
		return DeployResult{}, ErrDeployCredentialsMissing
	}

	if req.Target == "cloudflare-pages" {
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
		return DeployResult{
			ExternalID: ext, Target: req.Target, Status: "success", URL: u,
			Aliases: []string{u}, EdgeRegions: []string{"global-edge"}, Mode: "live",
			CommitSHA: req.CommitSHA, CommitMessage: req.CommitMessage,
			Logs:      []string{"[cloudflare] Deployed Cloudflare Pages project", "[live] " + u},
			CreatedAt: time.Now().UTC(),
		}, nil
	}

	// Cloudflare Workers real Git-to-Edge pipeline.
	logs := []string{}
	if len(req.BundleBytes) == 0 {
		if strings.TrimSpace(req.RepoURL) != "" {
			built, err := BuildWorkerFromGit(ctx, BuildInput{
				RepoURL:        req.RepoURL,
				Branch:         req.Branch,
				RootDir:        req.RootDir,
				Entrypoint:     req.Entrypoint,
				EsbuildPath:    a.EsbuildPath,
				AllowLocalRepo: a.AllowLocalRepo,
			})
			if err != nil {
				return DeployResult{}, err
			}
			req.BundleBytes = built.ScriptBytes
			req.MainModule = built.ModuleName
			if built.CommitSHA != "" {
				req.CommitSHA = built.CommitSHA
			}
			if built.CommitMessage != "" && (strings.TrimSpace(req.CommitMessage) == "" || strings.HasPrefix(req.CommitMessage, "Manual deployment") || strings.HasPrefix(req.CommitMessage, "Deploy from")) {
				req.CommitMessage = built.CommitMessage
			}
			logs = append(logs, built.Logs...)
		} else {
			req.BundleBytes = DefaultStarterWorkerScript(req.ProjectSlug, req.Environment, req.Branch, req.CommitSHA)
			req.MainModule = "worker.mjs"
			logs = append(logs, fmt.Sprintf("[bundle] Generated PopDeploy starter Worker (%.1f KB)", float64(len(req.BundleBytes))/1024.0))
		}
	}
	if req.MainModule == "" {
		req.MainModule = "worker.mjs"
	}

	if len(req.EnvBindings) > 0 {
		logs = append(logs, fmt.Sprintf("[env] Attached %d environment bindings", len(req.EnvBindings)))
	}

	workerName := WorkerScriptName(req)
	hr, err := a.BuildDeployRequest(ctx, req)
	if err != nil {
		return DeployResult{}, err
	}
	result, err := a.do(hr)
	if err != nil {
		return DeployResult{}, err
	}
	logs = append(logs, fmt.Sprintf("[cloudflare] Uploaded Worker script %s", workerName))

	if err := a.enableWorkersSubdomain(ctx, workerName); err != nil {
		return DeployResult{}, fmt.Errorf("failed to enable workers.dev route for %s: %w", workerName, err)
	}
	logs = append(logs, "[cloudflare] Enabled workers.dev route")

	liveURL, _ := result["url"].(string)
	sub, serr := a.resolveWorkersSubdomain(ctx)
	switch {
	case serr != nil:
		logs = append(logs, "[cloudflare] subdomain lookup failed (set CLOUDFLARE_WORKERS_SUBDOMAIN): "+serr.Error())
	case sub == "":
		logs = append(logs, "[cloudflare] subdomain lookup returned no workers.dev subdomain (set CLOUDFLARE_WORKERS_SUBDOMAIN)")
	default:
		liveURL = fmt.Sprintf("https://%s.%s.workers.dev", workerName, sub)
	}
	if liveURL == "" {
		liveURL = previewURL(req)
	}
	logs = append(logs, "[live] "+liveURL)

	ext, _ := result["id"].(string)
	if ext == "" {
		ext = workerName
	}
	sum := sha256.Sum256(req.BundleBytes)
	return DeployResult{
		ExternalID:  ext,
		ScriptName:  workerName,
		Target:      req.Target,
		Status:      "success",
		URL:         liveURL,
		Aliases:     []string{liveURL},
		EdgeRegions: []string{"global-edge"},
		Bundle: BundleMetadata{
			SizeBytes:         int64(len(req.BundleBytes)),
			SHA256:            hex.EncodeToString(sum[:]),
			Modules:           []string{req.MainModule},
			CompatibilityDate: "2026-01-01",
			MainModule:        req.MainModule,
		},
		Mode:          "live",
		CommitSHA:     req.CommitSHA,
		CommitMessage: req.CommitMessage,
		Logs:          logs,
		CreatedAt:     time.Now().UTC(),
	}, nil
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

// NewDeployAdapterWithSubdomain is NewDeployAdapter plus an optional
// CLOUDFLARE_WORKERS_SUBDOMAIN override applied to the live adapter.
func NewDeployAdapterWithSubdomain(mode, accountID, apiToken, workersSubdomain string) DeployAdapter {
	a := NewDeployAdapter(mode, accountID, apiToken)
	if live, ok := a.(*LiveCloudflareDeployAdapter); ok && NormalizeWorkersSubdomain(workersSubdomain) != "" {
		live.SetWorkersSubdomain(workersSubdomain)
	}
	return a
}

// AdapterWorkersSubdomain returns the configured workers.dev subdomain override
// when the adapter is a live Cloudflare adapter with one set, otherwise "".
func AdapterWorkersSubdomain(a DeployAdapter) string {
	if live, ok := a.(*LiveCloudflareDeployAdapter); ok {
		return live.ConfiguredWorkersSubdomain()
	}
	return ""
}
