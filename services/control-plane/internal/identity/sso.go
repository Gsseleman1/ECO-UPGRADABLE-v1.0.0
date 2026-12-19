package identity

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type upsertSSORequest struct {
	Provider     string   `json:"provider"`
	IssuerURL    string   `json:"issuer_url"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret,omitempty"`
	SSODomains   []string `json:"sso_domains"`
	Enforced     bool     `json:"enforced"`
	Enabled      bool     `json:"enabled"`
}

type ssoConfigResponse struct {
	Configured             bool     `json:"configured"`
	ID                     string   `json:"id,omitempty"`
	OrgID                  string   `json:"org_id"`
	Provider               string   `json:"provider,omitempty"`
	IssuerURL              string   `json:"issuer_url,omitempty"`
	ClientID               string   `json:"client_id,omitempty"`
	ClientSecretConfigured bool     `json:"client_secret_configured"`
	SSODomains             []string `json:"sso_domains"`
	Enforced               bool     `json:"enforced"`
	Enabled                bool     `json:"enabled"`
	UpdatedAt              string   `json:"updated_at,omitempty"`
}

func toSSOResponse(orgID string, cfg domain.OrgSSOConfig, configured bool) ssoConfigResponse {
	if !configured {
		return ssoConfigResponse{
			Configured: false,
			OrgID:      orgID,
			SSODomains: []string{},
		}
	}
	domains := cfg.SSODomains
	if domains == nil {
		domains = []string{}
	}
	return ssoConfigResponse{
		Configured:             true,
		ID:                     cfg.ID,
		OrgID:                  cfg.OrgID,
		Provider:               cfg.Provider,
		IssuerURL:              cfg.IssuerURL,
		ClientID:               cfg.ClientID,
		ClientSecretConfigured: strings.TrimSpace(cfg.ClientSecretEnc) != "",
		SSODomains:             domains,
		Enforced:               cfg.Enforced,
		Enabled:                cfg.Enabled,
		UpdatedAt:              cfg.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

// GetOrgSSO: GET /api/v1/orgs/{orgId}/sso
func (h *Handler) GetOrgSSO(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	cfg, err := h.Store.GetOrgSSOConfig(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteJSON(w, http.StatusOK, toSSOResponse(orgID, domain.OrgSSOConfig{}, false))
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load org SSO config", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toSSOResponse(orgID, cfg, true))
}

// UpsertOrgSSO: PUT /api/v1/orgs/{orgId}/sso
func (h *Handler) UpsertOrgSSO(w http.ResponseWriter, r *http.Request) {
	orgID := r.PathValue("orgId")
	actor, _ := CurrentUser(r.Context())
	var req upsertSSORequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider != "oidc" && provider != "saml" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_provider", "provider must be 'oidc' or 'saml'", nil)
		return
	}
	issuerURL := strings.TrimSpace(req.IssuerURL)
	if issuerURL == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_issuer_url", "issuer_url is required", nil)
		return
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_client_id", "client_id is required", nil)
		return
	}
	// Normalize domains
	seen := map[string]bool{}
	domains := make([]string, 0, len(req.SSODomains))
	for _, d := range req.SSODomains {
		norm := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(d, "@")))
		if norm != "" && !seen[norm] {
			seen[norm] = true
			domains = append(domains, norm)
		}
	}

	var secretEnc string
	if existing, err := h.Store.GetOrgSSOConfig(r.Context(), orgID); err == nil {
		secretEnc = existing.ClientSecretEnc
	}
	if strings.TrimSpace(req.ClientSecret) != "" {
		enc, err := h.encryptSecret(strings.TrimSpace(req.ClientSecret))
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "crypto_error", "failed to encrypt SSO client secret", nil)
			return
		}
		secretEnc = enc
	}

	saved, err := h.Store.UpsertOrgSSOConfig(r.Context(), domain.OrgSSOConfig{
		OrgID:           orgID,
		Provider:        provider,
		IssuerURL:       issuerURL,
		ClientID:        clientID,
		ClientSecretEnc: secretEnc,
		SSODomains:      domains,
		Enforced:        req.Enforced,
		Enabled:         req.Enabled,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to save org SSO config", nil)
		return
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: orgID, ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "org.sso_updated", ResourceType: "org_sso", ResourceID: saved.ID,
		Summary: "updated " + strings.ToUpper(saved.Provider) + " SSO configuration",
		Metadata: map[string]any{
			"provider":    saved.Provider,
			"issuer_url":  saved.IssuerURL,
			"sso_domains": saved.SSODomains,
			"enforced":    saved.Enforced,
			"enabled":     saved.Enabled,
		},
	})
	httputil.WriteJSON(w, http.StatusOK, toSSOResponse(orgID, saved, true))
}

type ssoAuthorizeRequest struct {
	OrgID string `json:"org_id,omitempty"`
	Email string `json:"email,omitempty"`
}

// AuthorizeSSO: POST /api/v1/auth/sso/authorize (public stub)
func (h *Handler) AuthorizeSSO(w http.ResponseWriter, r *http.Request) {
	var req ssoAuthorizeRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	orgID := strings.TrimSpace(req.OrgID)
	email := strings.TrimSpace(strings.ToLower(req.Email))
	if orgID == "" && email == "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_identifier", "org_id or email is required", nil)
		return
	}

	var cfg domain.OrgSSOConfig
	var err error
	if orgID != "" {
		cfg, err = h.Store.GetOrgSSOConfig(r.Context(), orgID)
	} else {
		parts := strings.Split(email, "@")
		if len(parts) != 2 || parts[1] == "" {
			httputil.WriteError(w, r, http.StatusBadRequest, "invalid_email", "email must include a valid domain", nil)
			return
		}
		cfg, err = h.Store.FindOrgSSOByDomain(r.Context(), parts[1])
	}
	if err != nil || !cfg.Enabled {
		httputil.WriteError(w, r, http.StatusNotFound, "sso_not_enabled", "SSO is not enabled for this organization or email domain", nil)
		return
	}

	stateBytes := make([]byte, 16)
	_, _ = rand.Read(stateBytes)
	state := hex.EncodeToString(stateBytes)

	baseIssuer := strings.TrimRight(cfg.IssuerURL, "/")
	q := url.Values{}
	q.Set("client_id", cfg.ClientID)
	q.Set("response_type", "code")
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	if email != "" {
		q.Set("login_hint", email)
	}
	authPath := "/authorize"
	if cfg.Provider == "saml" {
		authPath = "/sso/saml"
	}
	redirectURL := baseIssuer + authPath + "?" + q.Encode()

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"redirect_url": redirectURL,
		"state":        state,
		"provider":     cfg.Provider,
		"org_id":       cfg.OrgID,
		"issuer_url":   cfg.IssuerURL,
		"stub_mode":    true,
	})
}
