package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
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
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

const (
	oauthStateCookieName = "popdeploy_oauth_state"
	oauthStateTTL        = 10 * time.Minute
	oauthExchangeTTL     = 2 * time.Minute

	defaultGitHubAuthorizeURL = "https://github.com/login/oauth/authorize"
	defaultGitHubTokenURL     = "https://github.com/login/oauth/access_token"
	defaultGitHubUserURL      = "https://api.github.com/user"
	defaultGitHubEmailsURL    = "https://api.github.com/user/emails"

	defaultGoogleAuthorizeURL = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultGoogleTokenURL     = "https://oauth2.googleapis.com/token"
	defaultGoogleUserInfoURL  = "https://openidconnect.googleapis.com/v1/userinfo"
)

// OAuthConfig configures GitHub and Google OAuth 2.0 sign-in.
// Endpoint URLs and HTTPClient are injectable so unit tests can use httptest.NewServer.
type OAuthConfig struct {
	GitHubClientID     string
	GitHubClientSecret string
	GoogleClientID     string
	GoogleClientSecret string
	APIPublicURL       string

	GitHubAuthorizeURL string
	GitHubTokenURL     string
	GitHubUserURL      string
	GitHubEmailsURL    string

	GoogleAuthorizeURL string
	GoogleTokenURL     string
	GoogleUserInfoURL  string

	HTTPClient *http.Client
}

func (c OAuthConfig) GitHubEnabled() bool {
	return strings.TrimSpace(c.GitHubClientID) != "" && strings.TrimSpace(c.GitHubClientSecret) != ""
}

func (c OAuthConfig) GoogleEnabled() bool {
	return strings.TrimSpace(c.GoogleClientID) != "" && strings.TrimSpace(c.GoogleClientSecret) != ""
}

func (c OAuthConfig) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 12 * time.Second}
}

func (c OAuthConfig) githubAuthorizeURL() string {
	if c.GitHubAuthorizeURL != "" {
		return c.GitHubAuthorizeURL
	}
	return defaultGitHubAuthorizeURL
}

func (c OAuthConfig) githubTokenURL() string {
	if c.GitHubTokenURL != "" {
		return c.GitHubTokenURL
	}
	return defaultGitHubTokenURL
}

func (c OAuthConfig) githubUserURL() string {
	if c.GitHubUserURL != "" {
		return c.GitHubUserURL
	}
	return defaultGitHubUserURL
}

func (c OAuthConfig) githubEmailsURL() string {
	if c.GitHubEmailsURL != "" {
		return c.GitHubEmailsURL
	}
	return defaultGitHubEmailsURL
}

func (c OAuthConfig) googleAuthorizeURL() string {
	if c.GoogleAuthorizeURL != "" {
		return c.GoogleAuthorizeURL
	}
	return defaultGoogleAuthorizeURL
}

func (c OAuthConfig) googleTokenURL() string {
	if c.GoogleTokenURL != "" {
		return c.GoogleTokenURL
	}
	return defaultGoogleTokenURL
}

func (c OAuthConfig) googleUserInfoURL() string {
	if c.GoogleUserInfoURL != "" {
		return c.GoogleUserInfoURL
	}
	return defaultGoogleUserInfoURL
}

// SetOAuthConfig configures OAuth 2.0 providers on the identity handler.
func (h *Handler) SetOAuthConfig(cfg OAuthConfig) {
	cfg.APIPublicURL = strings.TrimRight(strings.TrimSpace(cfg.APIPublicURL), "/")
	h.OAuth = cfg
}

// provisionStarterWorkspace creates a free starter org and starter project for a newly registered user.
func (h *Handler) provisionStarterWorkspace(ctx context.Context, user domain.User, requestedOrgName string) (domain.Organization, domain.Project, error) {
	orgName := strings.TrimSpace(requestedOrgName)
	if orgName == "" {
		display := strings.TrimSpace(user.Name)
		if display == "" {
			display = strings.Split(user.Email, "@")[0]
		}
		orgName = display + "'s Workspace"
	}
	base := slugifyAuth(orgName)
	if base == "" {
		base = "workspace"
	}
	var org domain.Organization
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		slug := base
		if attempt > 0 {
			slug = base + "-" + randomSuffix()
		}
		org, err = h.Store.CreateOrg(ctx, domain.Organization{Name: orgName, Slug: slug, Plan: "free"}, user.ID)
		if err == nil || !errors.Is(err, store.ErrConflict) {
			break
		}
	}
	if err != nil {
		return domain.Organization{}, domain.Project{}, err
	}
	project, err := h.Store.CreateProject(ctx, domain.Project{OrgID: org.ID, Name: "My First App", Slug: "my-first-app", Region: "auto"})
	if err != nil {
		return domain.Organization{}, domain.Project{}, err
	}
	org.Role = domain.RoleOwner
	return org, project, nil
}

func oauthRequestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")))
	return proto == "https"
}

func (h *Handler) oauthAPIBaseURL(r *http.Request) string {
	if h.OAuth.APIPublicURL != "" {
		return h.OAuth.APIPublicURL
	}
	scheme := "http"
	if oauthRequestIsHTTPS(r) {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		host = "localhost:8080"
	}
	return scheme + "://" + host
}

func (h *Handler) oauthRedirectURI(r *http.Request, provider string) string {
	return h.oauthAPIBaseURL(r) + "/api/v1/auth/oauth/" + provider + "/callback"
}

func (h *Handler) redirectLoginError(w http.ResponseWriter, r *http.Request, code string) {
	u := h.consoleURL() + "/login?oauth_error=" + url.QueryEscape(code)
	http.Redirect(w, r, u, http.StatusFound)
}

func (h *Handler) clearOAuthStateCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth/oauth",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   oauthRequestIsHTTPS(r),
	})
}

func (h *Handler) newOAuthState(provider string) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	nonce := base64.RawURLEncoding.EncodeToString(b)
	exp := time.Now().UTC().Add(oauthStateTTL).Unix()
	payload := provider + "|" + nonce + "|" + strconv.FormatInt(exp, 10)
	return h.Signer.SignState(payload), nil
}

func (h *Handler) verifyOAuthState(provider, queryState, cookieState string) bool {
	if queryState == "" || cookieState == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(queryState), []byte(cookieState)) != 1 {
		return false
	}
	payload, ok := h.Signer.VerifyState(queryState)
	if !ok {
		return false
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 3 || parts[0] != provider || parts[1] == "" {
		return false
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || time.Now().UTC().Unix() > exp {
		return false
	}
	return true
}

// OAuthStart handles GET /api/v1/auth/oauth/{provider}/start.
func (h *Handler) OAuthStart(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if provider != "github" && provider != "google" {
		httputil.WriteError(w, r, http.StatusBadRequest, "unsupported_oauth_provider", "supported OAuth providers are github and google", nil)
		return
	}
	if (provider == "github" && !h.OAuth.GitHubEnabled()) || (provider == "google" && !h.OAuth.GoogleEnabled()) {
		httputil.WriteError(w, r, http.StatusServiceUnavailable, "oauth_not_configured", provider+" OAuth is not configured on this server", nil)
		return
	}

	state, err := h.newOAuthState(provider)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "oauth_state_error", "failed to generate OAuth state", nil)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    state,
		Path:     "/api/v1/auth/oauth",
		MaxAge:   int(oauthStateTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   oauthRequestIsHTTPS(r),
	})

	redirectURI := h.oauthRedirectURI(r, provider)
	q := url.Values{}
	var targetBase string
	if provider == "github" {
		targetBase = h.OAuth.githubAuthorizeURL()
		q.Set("client_id", h.OAuth.GitHubClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", "read:user user:email")
		q.Set("state", state)
		// Upgrade 38: PKCE (S256)
		q.Set("code_challenge", PKCEChallengeS256(h.pkceVerifierForState(state)))
		q.Set("code_challenge_method", "S256")
	} else {
		targetBase = h.OAuth.googleAuthorizeURL()
		q.Set("client_id", h.OAuth.GoogleClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("response_type", "code")
		q.Set("scope", "openid email profile")
		q.Set("access_type", "online")
		q.Set("prompt", "select_account")
		q.Set("state", state)
		// Upgrade 38: PKCE (S256)
		q.Set("code_challenge", PKCEChallengeS256(h.pkceVerifierForState(state)))
		q.Set("code_challenge_method", "S256")
	}

	sep := "?"
	if strings.Contains(targetBase, "?") {
		sep = "&"
	}
	http.Redirect(w, r, targetBase+sep+q.Encode(), http.StatusFound)
}

type oauthProfile struct {
	Provider       string
	ProviderUserID string
	Email          string
	EmailVerified  bool
	Name           string
	AvatarURL      string
}

func (h *Handler) exchangeGitHub(ctx context.Context, code, redirectURI, codeVerifier string) (oauthProfile, error) {
	form := url.Values{}
	form.Set("client_id", h.OAuth.GitHubClientID)
	form.Set("client_secret", h.OAuth.GitHubClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.OAuth.githubTokenURL(), strings.NewReader(form.Encode()))
	if err != nil {
		return oauthProfile{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "PopDeploy-OAuth")

	client := h.OAuth.httpClient()
	resp, err := client.Do(req)
	if err != nil {
		return oauthProfile{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return oauthProfile{}, fmt.Errorf("github token exchange HTTP %d", resp.StatusCode)
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &tokResp); err != nil || tokResp.AccessToken == "" {
		return oauthProfile{}, fmt.Errorf("github token exchange failed: %s", tokResp.Error)
	}

	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, h.OAuth.githubUserURL(), nil)
	if err != nil {
		return oauthProfile{}, err
	}
	uReq.Header.Set("Authorization", "Bearer "+tokResp.AccessToken)
	uReq.Header.Set("Accept", "application/vnd.github+json")
	uReq.Header.Set("User-Agent", "PopDeploy-OAuth")
	uResp, err := client.Do(uReq)
	if err != nil {
		return oauthProfile{}, err
	}
	defer uResp.Body.Close()
	uBody, _ := io.ReadAll(io.LimitReader(uResp.Body, 1<<20))
	if uResp.StatusCode < 200 || uResp.StatusCode >= 300 {
		return oauthProfile{}, fmt.Errorf("github /user HTTP %d", uResp.StatusCode)
	}
	var ghUser struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := json.Unmarshal(uBody, &ghUser); err != nil || ghUser.ID == 0 {
		return oauthProfile{}, errors.New("invalid github user profile")
	}

	eReq, err := http.NewRequestWithContext(ctx, http.MethodGet, h.OAuth.githubEmailsURL(), nil)
	if err != nil {
		return oauthProfile{}, err
	}
	eReq.Header.Set("Authorization", "Bearer "+tokResp.AccessToken)
	eReq.Header.Set("Accept", "application/vnd.github+json")
	eReq.Header.Set("User-Agent", "PopDeploy-OAuth")
	eResp, err := client.Do(eReq)
	if err != nil {
		return oauthProfile{}, err
	}
	defer eResp.Body.Close()
	eBody, _ := io.ReadAll(io.LimitReader(eResp.Body, 1<<20))
	if eResp.StatusCode < 200 || eResp.StatusCode >= 300 {
		return oauthProfile{}, fmt.Errorf("github /user/emails HTTP %d", eResp.StatusCode)
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.Unmarshal(eBody, &emails); err != nil {
		return oauthProfile{}, errors.New("invalid github emails response")
	}

	selectedEmail := ""
	for _, e := range emails {
		if e.Primary && e.Verified && strings.TrimSpace(e.Email) != "" {
			selectedEmail = strings.ToLower(strings.TrimSpace(e.Email))
			break
		}
	}
	if selectedEmail == "" {
		for _, e := range emails {
			if e.Verified && strings.TrimSpace(e.Email) != "" {
				selectedEmail = strings.ToLower(strings.TrimSpace(e.Email))
				break
			}
		}
	}

	name := strings.TrimSpace(ghUser.Name)
	if name == "" {
		name = strings.TrimSpace(ghUser.Login)
	}
	return oauthProfile{
		Provider:       "github",
		ProviderUserID: strconv.FormatInt(ghUser.ID, 10),
		Email:          selectedEmail,
		EmailVerified:  selectedEmail != "",
		Name:           name,
		AvatarURL:      strings.TrimSpace(ghUser.AvatarURL),
	}, nil
}

func (h *Handler) exchangeGoogle(ctx context.Context, code, redirectURI, codeVerifier string) (oauthProfile, error) {
	form := url.Values{}
	form.Set("client_id", h.OAuth.GoogleClientID)
	form.Set("client_secret", h.OAuth.GoogleClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("grant_type", "authorization_code")
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.OAuth.googleTokenURL(), strings.NewReader(form.Encode()))
	if err != nil {
		return oauthProfile{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	client := h.OAuth.httpClient()
	resp, err := client.Do(req)
	if err != nil {
		return oauthProfile{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return oauthProfile{}, fmt.Errorf("google token exchange HTTP %d", resp.StatusCode)
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &tokResp); err != nil || tokResp.AccessToken == "" {
		return oauthProfile{}, fmt.Errorf("google token exchange failed: %s", tokResp.Error)
	}

	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, h.OAuth.googleUserInfoURL(), nil)
	if err != nil {
		return oauthProfile{}, err
	}
	uReq.Header.Set("Authorization", "Bearer "+tokResp.AccessToken)
	uReq.Header.Set("Accept", "application/json")
	uResp, err := client.Do(uReq)
	if err != nil {
		return oauthProfile{}, err
	}
	defer uResp.Body.Close()
	uBody, _ := io.ReadAll(io.LimitReader(uResp.Body, 1<<20))
	if uResp.StatusCode < 200 || uResp.StatusCode >= 300 {
		return oauthProfile{}, fmt.Errorf("google userinfo HTTP %d", uResp.StatusCode)
	}
	var gUser struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := json.Unmarshal(uBody, &gUser); err != nil || strings.TrimSpace(gUser.Sub) == "" {
		return oauthProfile{}, errors.New("invalid google userinfo profile")
	}
	return oauthProfile{
		Provider:       "google",
		ProviderUserID: strings.TrimSpace(gUser.Sub),
		Email:          strings.ToLower(strings.TrimSpace(gUser.Email)),
		EmailVerified:  gUser.EmailVerified,
		Name:           strings.TrimSpace(gUser.Name),
		AvatarURL:      strings.TrimSpace(gUser.Picture),
	}, nil
}

// OAuthCallback handles GET /api/v1/auth/oauth/{provider}/callback.
func (h *Handler) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	h.clearOAuthStateCookie(w, r)

	if provider != "github" && provider != "google" {
		h.redirectLoginError(w, r, "unsupported_provider")
		return
	}
	if (provider == "github" && !h.OAuth.GitHubEnabled()) || (provider == "google" && !h.OAuth.GoogleEnabled()) {
		h.redirectLoginError(w, r, "oauth_not_configured")
		return
	}

	if providerErr := strings.TrimSpace(r.URL.Query().Get("error")); providerErr != "" {
		h.redirectLoginError(w, r, providerErr)
		return
	}

	cookieVal := ""
	if c, err := r.Cookie(oauthStateCookieName); err == nil {
		cookieVal = c.Value
	}
	queryState := strings.TrimSpace(r.URL.Query().Get("state"))
	if !h.verifyOAuthState(provider, queryState, cookieVal) {
		h.redirectLoginError(w, r, "invalid_state")
		return
	}
	// Upgrade 38: one-time state consumption (replay protection) + recover the PKCE verifier.
	if !consumeOAuthStateOnce(queryState, oauthStateTTL) {
		h.redirectLoginError(w, r, "invalid_state")
		return
	}
	codeVerifier := h.pkceVerifierForState(queryState)

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		h.redirectLoginError(w, r, "missing_code")
		return
	}

	redirectURI := h.oauthRedirectURI(r, provider)
	var profile oauthProfile
	var err error
	if provider == "github" {
		profile, err = h.exchangeGitHub(r.Context(), code, redirectURI, codeVerifier)
	} else {
		profile, err = h.exchangeGoogle(r.Context(), code, redirectURI, codeVerifier)
	}
	if err != nil {
		h.log().Warn("oauth exchange failed", "provider", provider, "error", err.Error())
		h.redirectLoginError(w, r, "provider_exchange_failed")
		return
	}
	if !profile.EmailVerified || !validEmail(profile.Email) {
		h.redirectLoginError(w, r, "unverified_email")
		return
	}

	now := time.Now().UTC()
	var user domain.User
	isNew := false
	var primaryOrgID string

	if ident, ierr := h.Store.GetOAuthIdentity(r.Context(), provider, profile.ProviderUserID); ierr == nil {
		u, uerr := h.Store.GetUserByID(r.Context(), ident.UserID)
		if uerr != nil {
			h.redirectLoginError(w, r, "account_lookup_failed")
			return
		}
		user = u
		_, _ = h.Store.UpsertOAuthIdentity(r.Context(), domain.OAuthIdentity{
			UserID:         user.ID,
			Provider:       provider,
			ProviderUserID: profile.ProviderUserID,
			Email:          profile.Email,
			AvatarURL:      profile.AvatarURL,
		})
	} else if !errors.Is(ierr, store.ErrNotFound) {
		h.redirectLoginError(w, r, "account_lookup_failed")
		return
	} else {
		if existing, eerr := h.Store.GetUserByEmail(r.Context(), profile.Email); eerr == nil {
			user = existing
			if !user.EmailVerified {
				if verified, verr := h.Store.MarkUserEmailVerified(r.Context(), user.ID, now); verr == nil {
					user = verified
				}
			}
			if _, uerr := h.Store.UpsertOAuthIdentity(r.Context(), domain.OAuthIdentity{
				UserID:         user.ID,
				Provider:       provider,
				ProviderUserID: profile.ProviderUserID,
				Email:          profile.Email,
				AvatarURL:      profile.AvatarURL,
			}); uerr != nil {
				h.redirectLoginError(w, r, "account_link_failed")
				return
			}
		} else if !errors.Is(eerr, store.ErrNotFound) {
			h.redirectLoginError(w, r, "account_lookup_failed")
			return
		} else {
			displayName := profile.Name
			if displayName == "" {
				displayName = strings.Split(profile.Email, "@")[0]
			}
			if len(displayName) > 120 {
				displayName = displayName[:120]
			}
			created, cerr := h.Store.CreateUserWithPassword(r.Context(), profile.Email, displayName, "")
			if cerr != nil {
				h.redirectLoginError(w, r, "account_create_failed")
				return
			}
			if verified, verr := h.Store.MarkUserEmailVerified(r.Context(), created.ID, now); verr == nil {
				created = verified
			}
			org, _, werr := h.provisionStarterWorkspace(r.Context(), created, "")
			if werr != nil {
				h.redirectLoginError(w, r, "workspace_create_failed")
				return
			}
			primaryOrgID = org.ID
			if _, uerr := h.Store.UpsertOAuthIdentity(r.Context(), domain.OAuthIdentity{
				UserID:         created.ID,
				Provider:       provider,
				ProviderUserID: profile.ProviderUserID,
				Email:          profile.Email,
				AvatarURL:      profile.AvatarURL,
			}); uerr != nil {
				h.redirectLoginError(w, r, "account_link_failed")
				return
			}
			user = created
			isNew = true
		}
	}

	if primaryOrgID == "" {
		primaryOrgID = h.userPrimaryOrgIDNoReq(r.Context(), user.ID)
	}
	if primaryOrgID != "" {
		action := "auth.oauth_login"
		summary := fmt.Sprintf("user signed in via %s OAuth: %s", provider, user.Email)
		if isNew {
			action = "auth.oauth_signup"
			summary = fmt.Sprintf("new account signed up via %s OAuth: %s", provider, user.Email)
		}
		_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
			OrgID:        primaryOrgID,
			ActorID:      user.ID,
			ActorEmail:   user.Email,
			Action:       action,
			ResourceType: "user",
			ResourceID:   user.ID,
			Summary:      summary,
			Metadata:     map[string]any{"provider": provider, "is_new": isNew},
		})
	}

	rawCode, err := h.issueAuthToken(r.Context(), user.ID, domain.AuthTokenOAuthExchange, oauthExchangeTTL)
	if err != nil {
		h.redirectLoginError(w, r, "exchange_token_failed")
		return
	}

	q := url.Values{}
	q.Set("code", rawCode)
	q.Set("provider", provider)
	if isNew {
		q.Set("is_new", "true")
	} else {
		q.Set("is_new", "false")
	}
	http.Redirect(w, r, h.consoleURL()+"/auth/callback?"+q.Encode(), http.StatusFound)
}

type oauthExchangeRequest struct {
	Code  string `json:"code"`
	IsNew bool   `json:"is_new,omitempty"`
}

// OAuthExchange handles POST /api/v1/auth/oauth/exchange.
// Exchanges a short-lived single-use oauth_exchange code for a PopDeploy JWT session.
func (h *Handler) OAuthExchange(w http.ResponseWriter, r *http.Request) {
	var req oauthExchangeRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	tok, reason := h.consumeAuthToken(r.Context(), req.Code, domain.AuthTokenOAuthExchange)
	if reason != "" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_or_expired_token", "OAuth sign-in code is invalid, already used, or expired", map[string]any{"reason": reason})
		return
	}
	if err := h.Store.MarkAuthTokenUsed(r.Context(), tok.ID, time.Now().UTC()); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to consume OAuth exchange code", nil)
		return
	}
	user, err := h.Store.GetUserByID(r.Context(), tok.UserID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "user_not_found", "user account not found", nil)
		return
	}
	token, err := h.Signer.Sign(user.ID, user.Email, user.Name)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to sign session token", nil)
		return
	}
	memberships, err := h.Store.ListUserMemberships(r.Context(), user.ID)
	if err != nil {
		memberships = []domain.OrgMembership{}
	}

	resp := map[string]any{
		"token":       token,
		"user":        user,
		"memberships": memberships,
		"is_new":      req.IsNew,
	}
	if len(memberships) > 0 {
		if org, oerr := h.Store.GetOrg(r.Context(), memberships[0].OrgID); oerr == nil {
			org.Role = memberships[0].Role
			resp["org"] = org
			if projects, perr := h.Store.ListProjectsByOrg(r.Context(), org.ID); perr == nil && len(projects) > 0 {
				resp["project"] = projects[0]
			}
		}
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
