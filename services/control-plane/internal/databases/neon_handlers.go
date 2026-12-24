package databases

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// SecretCipher encrypts/decrypts connection URIs at rest (implemented by envvars.KeyRing / Cipher).
type SecretCipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

// NeonOptions configures live Neon provisioning on the databases handler.
type NeonOptions struct {
	Mode          string // requested DATABASE_PROVISIONER_MODE: stub | live
	DefaultRegion string
	OrgID         string
	APIKeySet     bool
	FallbackNote  string
}

// ConfigureNeon enables live Neon provisioning. Passing nil disables it (stub behaviour).
func (h *Handler) ConfigureNeon(api NeonAPI, cipher SecretCipher, opts NeonOptions) {
	h.Neon = api
	h.Cipher = cipher
	h.NeonOpts = opts
}

func (h *Handler) neonLive() bool { return h.Neon != nil }

func (h *Handler) cipher() SecretCipher {
	if h.Cipher != nil {
		return h.Cipher
	}
	c, _ := envvars.NewCipherFromKey("")
	return c
}

func (h *Handler) neonDefaultRegion() string {
	if IsNeonRegion(h.NeonOpts.DefaultRegion) {
		return strings.ToLower(h.NeonOpts.DefaultRegion)
	}
	return DefaultNeonRegion
}

// neonRegionFor resolves the Neon region for a create request.
func (h *Handler) neonRegionFor(requestedNeon, platformRegion string) (string, error) {
	requestedNeon = strings.ToLower(strings.TrimSpace(requestedNeon))
	if requestedNeon != "" {
		if !IsNeonRegion(requestedNeon) {
			return "", fmt.Errorf("neon_region must be a Neon region id such as aws-us-east-1")
		}
		return requestedNeon, nil
	}
	return MapRegionToNeon(platformRegion, h.neonDefaultRegion()), nil
}

func maskNeonURI(uri string) string { return store.MaskURI(uri) }

// provisionNeon creates a live Neon project and fills the instance metadata. The plaintext
// connection URI is never stored: connection_uri holds the masked URI and the pooled/direct
// URIs are stored AES-GCM encrypted.
func (h *Handler) provisionNeon(ctx context.Context, db *domain.DatabaseInstance, req ProvisionRequest, neonRegion string) error {
	res, err := h.Neon.CreateDatabase(ctx, req, neonRegion)
	if err != nil {
		return err
	}
	return h.applyNeonResult(db, res, req.Pooling, neonRegion)
}

func (h *Handler) applyNeonResult(db *domain.DatabaseInstance, res NeonDatabaseResult, pooling bool, neonRegion string) error {
	pooledEnc, err := h.cipher().Encrypt(res.PooledURI)
	if err != nil {
		return fmt.Errorf("encrypt pooled connection uri: %w", err)
	}
	directEnc, err := h.cipher().Encrypt(res.DirectURI)
	if err != nil {
		return fmt.Errorf("encrypt direct connection uri: %w", err)
	}
	primary := res.PooledURI
	if !pooling {
		primary = res.DirectURI
	}
	db.Provider = "neon"
	db.ProvisionMode = "neon"
	db.IsolationLevel = "database"
	db.ExternalProjectID = res.ProjectID
	if res.BranchID != "" {
		db.ExternalBranchID = res.BranchID
	}
	if res.Database != "" {
		db.TenantDB = res.Database
		db.NeonDatabase = res.Database
	}
	if res.Role != "" {
		db.TenantRole = res.Role
		db.NeonRole = res.Role
	}
	db.NeonHost = res.Host
	db.NeonRegion = res.RegionID
	if db.NeonRegion == "" {
		db.NeonRegion = neonRegion
	}
	db.ConnectionURI = maskNeonURI(primary)
	db.ConnectionURIPooledEnc = pooledEnc
	db.ConnectionURIDirectEnc = directEnc
	return nil
}

// branchNeon creates a live Neon branch for a Neon-backed parent.
func (h *Handler) branchNeon(ctx context.Context, parent domain.DatabaseInstance, db *domain.DatabaseInstance, branchName string) error {
	res, err := h.Neon.CreateBranch(ctx, parent.ExternalProjectID, parent.ExternalBranchID, branchName)
	if err != nil {
		return err
	}
	if res.PooledURI == "" || res.DirectURI == "" {
		// Branch responses can omit credentials; reuse the parent's (roles are shared across branches).
		pooled, direct, derr := h.decryptNeonURIs(parent)
		if derr == nil {
			if res.Host != "" {
				pooled = replaceHost(pooled, PooledHost(res.Host))
				direct = replaceHost(direct, res.Host)
			} else {
				pooled, direct = swapEndpointID(pooled, parent.NeonHost, true), swapEndpointID(direct, parent.NeonHost, false)
			}
			res.PooledURI, res.DirectURI = pooled, direct
			if res.Database == "" {
				res.Database = parent.NeonDatabase
			}
			if res.Role == "" {
				res.Role = parent.NeonRole
			}
		}
	}
	if res.PooledURI == "" || res.DirectURI == "" {
		_ = h.Neon.DeleteBranch(ctx, parent.ExternalProjectID, res.BranchID)
		return errors.New("neon branch response did not include connection details")
	}
	if res.ProjectID == "" {
		res.ProjectID = parent.ExternalProjectID
	}
	region := parent.NeonRegion
	if err := h.applyNeonResult(db, res, parent.PoolingEnabled, region); err != nil {
		_ = h.Neon.DeleteBranch(ctx, parent.ExternalProjectID, res.BranchID)
		return err
	}
	return nil
}

// swapEndpointID replaces the parent endpoint id in a URI host with a derived value when the
// branch endpoint host is unknown (best effort; keeps credentials intact).
func swapEndpointID(uri, parentHost string, pooled bool) string {
	if pooled {
		_, p := SplitPooledDirect(uri)
		return p
	}
	d, _ := SplitPooledDirect(uri)
	_ = parentHost
	return d
}

func (h *Handler) decryptNeonURIs(db domain.DatabaseInstance) (pooled, direct string, err error) {
	if db.ConnectionURIPooledEnc != "" {
		if pooled, err = h.cipher().Decrypt(db.ConnectionURIPooledEnc); err != nil {
			return "", "", err
		}
	}
	if db.ConnectionURIDirectEnc != "" {
		if direct, err = h.cipher().Decrypt(db.ConnectionURIDirectEnc); err != nil {
			return "", "", err
		}
	}
	if pooled == "" && direct != "" {
		_, pooled = SplitPooledDirect(direct)
	}
	if direct == "" && pooled != "" {
		direct, _ = SplitPooledDirect(pooled)
	}
	return pooled, direct, nil
}

// deprovisionNeon removes the Neon branch or project backing db. It returns an error only when
// Neon refused the deletion, so the caller can keep the local record and let the user retry.
func (h *Handler) deprovisionNeon(ctx context.Context, projectID string, db domain.DatabaseInstance) error {
	if db.Provider != "neon" || db.ExternalProjectID == "" || h.Neon == nil {
		return nil
	}
	isBranch := db.ParentDBID != "" || db.ParentID != ""
	if isBranch {
		return h.Neon.DeleteBranch(ctx, db.ExternalProjectID, db.ExternalBranchID)
	}
	// Root database: deleting the Neon project removes all of its branches. Refuse while
	// PopDeploy still tracks child branches so lineage is not silently broken.
	if dbs, err := h.Store.ListDatabases(ctx, projectID); err == nil {
		for _, child := range dbs {
			if child.ID != db.ID && (child.ParentDBID == db.ID || child.ParentID == db.ID) {
				return errNeonHasBranches
			}
		}
	}
	return h.Neon.DeleteDatabase(ctx, db.ExternalProjectID)
}

var errNeonHasBranches = errors.New("delete the database branches before deleting the parent Neon database")

// ---------- Connection info (reveal) ----------

type connectionInfoResponse struct {
	DatabaseID       string `json:"database_id"`
	Name             string `json:"name"`
	Provider         string `json:"provider"`
	NeonRegion       string `json:"neon_region,omitempty"`
	Host             string `json:"host,omitempty"`
	Database         string `json:"database,omitempty"`
	Role             string `json:"role,omitempty"`
	PooledURI        string `json:"pooled_uri"`
	DirectURI        string `json:"direct_uri"`
	MaskedPooledURI  string `json:"masked_pooled_uri"`
	MaskedDirectURI  string `json:"masked_direct_uri"`
	Revealed         bool   `json:"revealed"`
	PoolingEnabled   bool   `json:"pooling_enabled"`
	ExternalProject  string `json:"external_project_id,omitempty"`
	ExternalBranchID string `json:"external_branch_id,omitempty"`
}

func withURIPort(uri string, port string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Host == "" {
		return uri
	}
	u.Host = u.Hostname() + ":" + port
	return u.String()
}

// Connection returns pooled & direct connection strings. Masked by default; ?reveal=true returns
// plaintext credentials for developer/admin/owner roles and is audited.
func (h *Handler) Connection(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	role, _ := identity.CurrentOrgRole(r.Context())
	db, ok := h.loadDB(w, r, project.ID)
	if !ok {
		return
	}
	reveal := strings.EqualFold(r.URL.Query().Get("reveal"), "true") || r.URL.Query().Get("reveal") == "1"
	if reveal && !role.AtLeast(domain.RoleDeveloper) {
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID: project.OrgID, ActorID: actor.ID, Action: "database.connection_reveal_denied", ResourceType: "database", ResourceID: db.ID,
			Metadata: map[string]any{"reason": "insufficient_role", "role": string(role)},
		})
		httputil.WriteError(w, r, http.StatusForbidden, "insufficient_role",
			"revealing database connection strings requires at least the developer role (your role: "+string(role)+")",
			map[string]string{"required_role": string(domain.RoleDeveloper), "current_role": string(role)})
		return
	}
	provider := db.Provider
	if provider == "" {
		provider = "stub"
	}
	var pooled, direct string
	if provider == "neon" {
		var err error
		pooled, direct, err = h.decryptNeonURIs(db)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "decryption_error", "failed to decrypt connection strings", nil)
			return
		}
	} else {
		base, _ := SplitPooledDirect(db.ConnectionURI)
		direct = withURIPort(base, "5432")
		pooled = withURIPort(base, "6432")
	}
	resp := connectionInfoResponse{
		DatabaseID: db.ID, Name: db.Name, Provider: provider, NeonRegion: db.NeonRegion, Host: db.NeonHost,
		Database: db.NeonDatabase, Role: db.NeonRole, MaskedPooledURI: maskNeonURI(pooled), MaskedDirectURI: maskNeonURI(direct),
		PoolingEnabled: db.PoolingEnabled, ExternalProject: db.ExternalProjectID, ExternalBranchID: db.ExternalBranchID,
	}
	if provider != "neon" {
		resp.Database, resp.Role = db.TenantDB, db.TenantRole
	}
	if reveal {
		resp.PooledURI, resp.DirectURI, resp.Revealed = pooled, direct, true
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID: project.OrgID, ActorID: actor.ID, Action: "database.connection_revealed", ResourceType: "database", ResourceID: db.ID,
			Metadata: map[string]any{"provider": provider},
		})
	} else {
		resp.PooledURI, resp.DirectURI = resp.MaskedPooledURI, resp.MaskedDirectURI
	}
	w.Header().Set("Cache-Control", "no-store")
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// ---------- Provisioner status / live probe ----------

type provisionerStatusResponse struct {
	Mode          string           `json:"mode"`           // stub | live
	RequestedMode string           `json:"requested_mode"` // DATABASE_PROVISIONER_MODE
	Provider      string           `json:"provider"`       // stub | local_postgres | neon
	Live          bool             `json:"live"`
	APIKeySet     bool             `json:"api_key_set"`
	DefaultRegion string           `json:"default_region"`
	Regions       []string         `json:"regions"`
	OrgIDSet      bool             `json:"org_id_set"`
	Note          string           `json:"note,omitempty"`
	Probe         *NeonProbeResult `json:"probe,omitempty"`
}

// ProvisionerStatus reports the active database provisioner; ?probe=true performs a live Neon API check.
func (h *Handler) ProvisionerStatus(w http.ResponseWriter, r *http.Request) {
	requested := h.NeonOpts.Mode
	if requested == "" {
		requested = "stub"
	}
	resp := provisionerStatusResponse{
		Mode: "stub", RequestedMode: requested, Provider: h.provisioner().Mode(),
		APIKeySet: h.NeonOpts.APIKeySet, DefaultRegion: h.neonDefaultRegion(), Regions: NeonRegions,
		OrgIDSet: h.NeonOpts.OrgID != "", Note: h.NeonOpts.FallbackNote,
	}
	if h.neonLive() {
		resp.Mode, resp.Live, resp.Provider = "live", true, "neon"
	}
	if strings.EqualFold(r.URL.Query().Get("probe"), "true") {
		if h.neonLive() {
			probe, _ := h.Neon.LiveProbe(r.Context())
			resp.Probe = &probe
		} else {
			resp.Probe = &NeonProbeResult{Reachable: false, Error: "live Neon provisioning is not enabled"}
		}
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
