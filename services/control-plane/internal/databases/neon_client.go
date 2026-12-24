package databases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// DefaultNeonAPIBaseURL is the Neon REST API v2 base URL.
const DefaultNeonAPIBaseURL = "https://console.neon.tech/api/v2"

// DefaultNeonRegion is used when neither the request nor NEON_DEFAULT_REGION selects a region.
const DefaultNeonRegion = "aws-us-east-1"

// NeonRegions lists the Neon region ids offered by the Console region selector.
var NeonRegions = []string{
	"aws-us-east-1",
	"aws-us-east-2",
	"aws-us-west-2",
	"aws-eu-central-1",
	"aws-eu-west-2",
	"aws-ap-southeast-1",
	"aws-ap-southeast-2",
	"azure-eastus2",
}

// IsNeonRegion reports whether id is a syntactically valid Neon region id (aws-* / azure-* / gcp-*).
func IsNeonRegion(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" || len(id) > 64 {
		return false
	}
	if !(strings.HasPrefix(id, "aws-") || strings.HasPrefix(id, "azure-") || strings.HasPrefix(id, "gcp-")) {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// MapRegionToNeon maps a PopDeploy platform region (e.g. fra-eu-central) to the closest Neon region.
// Unknown regions fall back to fallback (NEON_DEFAULT_REGION).
func MapRegionToNeon(region, fallback string) string {
	r := strings.ToLower(strings.TrimSpace(region))
	if IsNeonRegion(r) {
		return r
	}
	switch {
	case r == "":
	case strings.Contains(r, "eu-central") || strings.HasPrefix(r, "fra"):
		return "aws-eu-central-1"
	case strings.Contains(r, "eu-") || strings.HasPrefix(r, "eu") || strings.HasPrefix(r, "ams") || strings.HasPrefix(r, "cdg") || strings.HasPrefix(r, "lhr"):
		return "aws-eu-west-2"
	case strings.Contains(r, "ap-southeast") || strings.HasPrefix(r, "sin"):
		return "aws-ap-southeast-1"
	case strings.Contains(r, "ap-") || strings.HasPrefix(r, "ap") || strings.Contains(r, "af-"):
		// Neon has no African region; Asia-Pacific is the closest option for af-south.
		return "aws-ap-southeast-1"
	case strings.Contains(r, "us-west") || strings.HasPrefix(r, "sjc") || strings.HasPrefix(r, "lax"):
		return "aws-us-west-2"
	case strings.Contains(r, "us-") || strings.HasPrefix(r, "us") || strings.HasPrefix(r, "iad") || strings.HasPrefix(r, "ord"):
		return "aws-us-east-1"
	}
	if IsNeonRegion(fallback) {
		return strings.ToLower(strings.TrimSpace(fallback))
	}
	return DefaultNeonRegion
}

// NeonDatabaseResult is the normalized outcome of creating a Neon project or branch.
type NeonDatabaseResult struct {
	ProjectID string
	BranchID  string
	Database  string
	Role      string
	Host      string
	RegionID  string
	PooledURI string
	DirectURI string
	PGVersion int
}

// NeonProbeResult reports Neon API reachability for the configured key.
type NeonProbeResult struct {
	Reachable    bool   `json:"reachable"`
	ProjectCount int    `json:"project_count"`
	LatencyMs    int64  `json:"latency_ms"`
	Error        string `json:"error,omitempty"`
}

// NeonAPI abstracts the live Neon operations used by the databases handler.
type NeonAPI interface {
	CreateDatabase(ctx context.Context, req ProvisionRequest, neonRegion string) (NeonDatabaseResult, error)
	CreateBranch(ctx context.Context, projectID, parentBranchID, branchName string) (NeonDatabaseResult, error)
	DeleteBranch(ctx context.Context, projectID, branchID string) error
	DeleteDatabase(ctx context.Context, projectID string) error
	LiveProbe(ctx context.Context) (NeonProbeResult, error)
}

// NeonAPIError is returned for non-2xx Neon API responses.
type NeonAPIError struct {
	Status  int
	Code    string
	Message string
}

func (e *NeonAPIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("neon api returned %d (%s): %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("neon api returned %d: %s", e.Status, e.Message)
}

// IsNeonNotFound reports whether err is a Neon 404.
func IsNeonNotFound(err error) bool {
	var ne *NeonAPIError
	return errors.As(err, &ne) && ne.Status == http.StatusNotFound
}

// NeonClient is a minimal Neon REST API v2 client (Authorization: Bearer <NEON_API_KEY>).
type NeonClient struct {
	BaseURL string
	APIKey  string
	OrgID   string
	HTTP    *http.Client
}

// NewNeonClient constructs a Neon API client.
func NewNeonClient(baseURL, apiKey, orgID string) *NeonClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultNeonAPIBaseURL
	}
	return &NeonClient{
		BaseURL: baseURL,
		APIKey:  strings.TrimSpace(apiKey),
		OrgID:   strings.TrimSpace(orgID),
		HTTP:    &http.Client{Timeout: 45 * time.Second},
	}
}

func (c *NeonClient) do(ctx context.Context, method, path string, body any, out any) error {
	if c.APIKey == "" {
		return errors.New("NEON_API_KEY is not configured")
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("neon api request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		ne := &NeonAPIError{Status: resp.StatusCode, Message: strings.TrimSpace(string(data))}
		var env struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &env) == nil && env.Message != "" {
			ne.Code, ne.Message = env.Code, env.Message
		}
		if len(ne.Message) > 400 {
			ne.Message = ne.Message[:400]
		}
		return ne
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode neon api response: %w", err)
		}
	}
	return nil
}

type neonProjectResp struct {
	Project struct {
		ID       string `json:"id"`
		RegionID string `json:"region_id"`
	} `json:"project"`
	Branch struct {
		ID string `json:"id"`
	} `json:"branch"`
	Branches []struct {
		ID      string `json:"id"`
		Default bool   `json:"default"`
	} `json:"branches"`
	Databases []struct {
		Name string `json:"name"`
	} `json:"databases"`
	Roles []struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	} `json:"roles"`
	Endpoints []struct {
		ID       string `json:"id"`
		Host     string `json:"host"`
		BranchID string `json:"branch_id"`
		Type     string `json:"type"`
	} `json:"endpoints"`
	ConnectionURIs []struct {
		ConnectionURI        string `json:"connection_uri"`
		ConnectionParameters struct {
			Database   string `json:"database"`
			Password   string `json:"password"`
			Role       string `json:"role"`
			Host       string `json:"host"`
			PoolerHost string `json:"pooler_host"`
		} `json:"connection_parameters"`
	} `json:"connection_uris"`
}

func pgMajor(version string) int {
	v := strings.TrimSpace(version)
	if i := strings.IndexByte(v, '.'); i > 0 {
		v = v[:i]
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 14 || n > 18 {
		return 17
	}
	return n
}

// NeonProjectName builds a unique, readable Neon project name.
func NeonProjectName(req ProvisionRequest) string {
	name := "popdeploy-" + req.Name
	if req.DatabaseID != "" {
		name += "-" + strings.TrimPrefix(req.DatabaseID, "db_")
	}
	if len(name) > 63 {
		name = name[:63]
	}
	return name
}

// CreateDatabase creates a Neon project (POST /projects) and returns its primary branch connection details.
func (c *NeonClient) CreateDatabase(ctx context.Context, req ProvisionRequest, neonRegion string) (NeonDatabaseResult, error) {
	if !IsNeonRegion(neonRegion) {
		neonRegion = DefaultNeonRegion
	}
	project := map[string]any{
		"name":       NeonProjectName(req),
		"region_id":  neonRegion,
		"pg_version": pgMajor(req.Version),
	}
	if c.OrgID != "" {
		project["org_id"] = c.OrgID
	}
	var resp neonProjectResp
	if err := c.do(ctx, http.MethodPost, "/projects", map[string]any{"project": project}, &resp); err != nil {
		return NeonDatabaseResult{}, err
	}
	res := normalizeNeonResponse(resp)
	if res.ProjectID == "" {
		return res, errors.New("neon api response did not include project.id")
	}
	if res.RegionID == "" {
		res.RegionID = neonRegion
	}
	res.PGVersion = pgMajor(req.Version)
	if res.DirectURI == "" || res.PooledURI == "" {
		return res, errors.New("neon api response did not include connection details")
	}
	return res, nil
}

// CreateBranch creates a branch (POST /projects/{project_id}/branches) with a read-write endpoint.
func (c *NeonClient) CreateBranch(ctx context.Context, projectID, parentBranchID, branchName string) (NeonDatabaseResult, error) {
	if projectID == "" {
		return NeonDatabaseResult{}, errors.New("neon project id is required to create a branch")
	}
	branch := map[string]any{"name": branchName}
	if parentBranchID != "" {
		branch["parent_id"] = parentBranchID
	}
	body := map[string]any{
		"branch":    branch,
		"endpoints": []map[string]any{{"type": "read_write"}},
	}
	var resp neonProjectResp
	if err := c.do(ctx, http.MethodPost, "/projects/"+url.PathEscape(projectID)+"/branches", body, &resp); err != nil {
		return NeonDatabaseResult{}, err
	}
	res := normalizeNeonResponse(resp)
	res.ProjectID = projectID
	if res.BranchID == "" {
		return res, errors.New("neon api response did not include branch.id")
	}
	if res.DirectURI == "" {
		// Some responses omit connection_uris; build them from the parent branch credentials.
		if uri, err := c.branchConnectionURI(ctx, projectID, res.BranchID, res.Database, res.Role); err == nil {
			res.DirectURI, res.PooledURI = SplitPooledDirect(uri)
			if u, perr := url.Parse(res.DirectURI); perr == nil {
				res.Host = u.Hostname()
			}
		}
	}
	return res, nil
}

func (c *NeonClient) branchConnectionURI(ctx context.Context, projectID, branchID, database, role string) (string, error) {
	q := url.Values{}
	q.Set("branch_id", branchID)
	if database != "" {
		q.Set("database_name", database)
	}
	if role != "" {
		q.Set("role_name", role)
	}
	var out struct {
		URI string `json:"uri"`
	}
	err := c.do(ctx, http.MethodGet, "/projects/"+url.PathEscape(projectID)+"/connection_uri?"+q.Encode(), nil, &out)
	return out.URI, err
}

// DeleteBranch deletes a Neon branch (DELETE /projects/{project_id}/branches/{branch_id}).
func (c *NeonClient) DeleteBranch(ctx context.Context, projectID, branchID string) error {
	if projectID == "" || branchID == "" {
		return nil
	}
	err := c.do(ctx, http.MethodDelete, "/projects/"+url.PathEscape(projectID)+"/branches/"+url.PathEscape(branchID), nil, nil)
	if IsNeonNotFound(err) {
		return nil
	}
	return err
}

// DeleteDatabase deletes a Neon project (DELETE /projects/{project_id}).
func (c *NeonClient) DeleteDatabase(ctx context.Context, projectID string) error {
	if projectID == "" {
		return nil
	}
	err := c.do(ctx, http.MethodDelete, "/projects/"+url.PathEscape(projectID), nil, nil)
	if IsNeonNotFound(err) {
		return nil
	}
	return err
}

// LiveProbe verifies the API key by listing projects (GET /projects).
func (c *NeonClient) LiveProbe(ctx context.Context) (NeonProbeResult, error) {
	start := time.Now()
	q := url.Values{}
	q.Set("limit", "100")
	if c.OrgID != "" {
		q.Set("org_id", c.OrgID)
	}
	var out struct {
		Projects []struct {
			ID string `json:"id"`
		} `json:"projects"`
	}
	err := c.do(ctx, http.MethodGet, "/projects?"+q.Encode(), nil, &out)
	res := NeonProbeResult{LatencyMs: time.Since(start).Milliseconds()}
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.Reachable = true
	res.ProjectCount = len(out.Projects)
	return res, nil
}

// GetProjectStatus is an alias of LiveProbe kept for the milestone naming.
func (c *NeonClient) GetProjectStatus(ctx context.Context) (NeonProbeResult, error) {
	return c.LiveProbe(ctx)
}

func normalizeNeonResponse(resp neonProjectResp) NeonDatabaseResult {
	res := NeonDatabaseResult{ProjectID: resp.Project.ID, RegionID: resp.Project.RegionID, BranchID: resp.Branch.ID}
	if res.BranchID == "" {
		for _, b := range resp.Branches {
			if b.Default {
				res.BranchID = b.ID
				break
			}
		}
		if res.BranchID == "" && len(resp.Branches) > 0 {
			res.BranchID = resp.Branches[0].ID
		}
	}
	if len(resp.Databases) > 0 {
		res.Database = resp.Databases[0].Name
	}
	if len(resp.Roles) > 0 {
		res.Role = resp.Roles[0].Name
	}
	for _, ep := range resp.Endpoints {
		if ep.Type == "" || ep.Type == "read_write" {
			res.Host = ep.Host
			if res.Host == "" && ep.ID != "" {
				res.Host = ep.ID
			}
			break
		}
	}
	if res.Host == "" && len(resp.Endpoints) > 0 {
		res.Host = resp.Endpoints[0].Host
	}
	var password string
	if len(resp.Roles) > 0 {
		password = resp.Roles[0].Password
	}
	if len(resp.ConnectionURIs) > 0 {
		cu := resp.ConnectionURIs[0]
		p := cu.ConnectionParameters
		if p.Database != "" {
			res.Database = p.Database
		}
		if p.Role != "" {
			res.Role = p.Role
		}
		if p.Password != "" {
			password = p.Password
		}
		if p.Host != "" && res.Host == "" {
			res.Host = p.Host
		}
		res.DirectURI, res.PooledURI = SplitPooledDirect(cu.ConnectionURI)
		if p.PoolerHost != "" && res.DirectURI != "" {
			res.PooledURI = replaceHost(res.DirectURI, p.PoolerHost)
		}
	}
	if res.DirectURI == "" && res.Host != "" && res.Role != "" && password != "" {
		dbName := res.Database
		if dbName == "" {
			dbName = "neondb"
		}
		u := url.URL{Scheme: "postgresql", User: url.UserPassword(res.Role, password), Host: res.Host, Path: "/" + dbName}
		q := url.Values{}
		q.Set("sslmode", "require")
		u.RawQuery = q.Encode()
		res.DirectURI = u.String()
		res.PooledURI = replaceHost(res.DirectURI, PooledHost(res.Host))
	}
	if res.DirectURI != "" && res.PooledURI == "" {
		res.DirectURI, res.PooledURI = SplitPooledDirect(res.DirectURI)
	}
	return res
}

// PooledHost converts a Neon direct endpoint host to its pooled (-pooler) host.
func PooledHost(host string) string {
	if host == "" {
		return host
	}
	first, rest, found := strings.Cut(host, ".")
	if strings.HasSuffix(first, "-pooler") {
		return host
	}
	if !found {
		return first + "-pooler"
	}
	return first + "-pooler." + rest
}

func directHost(host string) string {
	first, rest, found := strings.Cut(host, ".")
	first = strings.TrimSuffix(first, "-pooler")
	if !found {
		return first
	}
	return first + "." + rest
}

func replaceHost(uri, host string) string {
	u, err := url.Parse(uri)
	if err != nil || host == "" {
		return uri
	}
	if u.Port() != "" {
		host += ":" + u.Port()
	}
	u.Host = host
	return u.String()
}

// SplitPooledDirect returns the direct and pooled forms of a Neon connection URI.
func SplitPooledDirect(uri string) (direct, pooled string) {
	u, err := url.Parse(strings.TrimSpace(uri))
	if err != nil || u.Host == "" {
		return uri, uri
	}
	port := ""
	if u.Port() != "" {
		port = ":" + u.Port()
	}
	d := *u
	d.Host = directHost(u.Hostname()) + port
	p := *u
	p.Host = PooledHost(u.Hostname()) + port
	return d.String(), p.String()
}

// ---------- NeonProvisioner: existing Provisioner contract backed by Neon ----------

// NeonProvisioner provisions tenant databases as Neon projects. Backups and verification
// reuse the deterministic stub implementation (Neon keeps its own history/PITR).
type NeonProvisioner struct {
	StubProvisioner
	Client *NeonClient
}

// NewNeonProvisioner wraps a Neon client as a Provisioner.
func NewNeonProvisioner(client *NeonClient) *NeonProvisioner {
	return &NeonProvisioner{Client: client}
}

func (p *NeonProvisioner) Mode() string { return "neon" }

// Provision creates the Neon project. The handler calls ProvisionNeon directly when it needs
// the full metadata; this method satisfies the existing Provisioner interface.
func (p *NeonProvisioner) Provision(ctx context.Context, req ProvisionRequest) (ProvisionResult, error) {
	res, err := p.Client.CreateDatabase(ctx, req, MapRegionToNeon(req.Region, ""))
	if err != nil {
		return ProvisionResult{}, err
	}
	uri := res.PooledURI
	if !req.Pooling {
		uri = res.DirectURI
	}
	return ProvisionResult{
		ProvisionMode:  "neon",
		IsolationLevel: "database",
		TenantDB:       res.Database,
		TenantRole:     res.Role,
		ConnectionURI:  uri,
		WALLSN:         NextLSN(time.Now().UTC()),
	}, nil
}

// Deprovision deletes the Neon branch (for branches) or the whole Neon project (for roots).
func (p *NeonProvisioner) Deprovision(ctx context.Context, db domain.DatabaseInstance) error {
	if db.Provider != "neon" || db.ExternalProjectID == "" {
		return nil
	}
	if db.ParentDBID != "" || db.ParentID != "" {
		return p.Client.DeleteBranch(ctx, db.ExternalProjectID, db.ExternalBranchID)
	}
	return p.Client.DeleteDatabase(ctx, db.ExternalProjectID)
}
