package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/eco-upgradable/control-plane/internal/store"
)

func newTestOAuthMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/config", h.AuthConfig)
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/start", h.OAuthStart)
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/callback", h.OAuthCallback)
	mux.HandleFunc("POST /api/v1/auth/oauth/exchange", h.OAuthExchange)
	return mux
}

func TestAuthConfigOAuthProviders(t *testing.T) {
	st := store.NewMemoryStore()
	signer := NewTokenSigner("test-oauth-secret-0123456789", time.Hour)
	h := &Handler{Store: st, Signer: signer}
	h.SetAuthOptions(NewLogMailer("", nil), true, "https://popdeploy.dev", nil)
	mux := newTestOAuthMux(h)

	// Unconfigured: both false
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("auth/config status=%d", rec.Code)
	}
	var body struct {
		OAuthProviders map[string]bool `json:"oauth_providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.OAuthProviders["github"] || body.OAuthProviders["google"] {
		t.Fatalf("expected both oauth providers false, got %+v", body.OAuthProviders)
	}

	// Configured: GitHub true, Google false
	h.SetOAuthConfig(OAuthConfig{
		GitHubClientID:     "gh-id",
		GitHubClientSecret: "gh-secret",
	})
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil))
	if err := json.Unmarshal(rec2.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.OAuthProviders["github"] || body.OAuthProviders["google"] {
		t.Fatalf("expected github=true google=false, got %+v", body.OAuthProviders)
	}

	// Start on unconfigured Google returns 503
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/start", nil))
	if rec3.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for unconfigured google, got %d", rec3.Code)
	}

	// Unsupported provider returns 400
	rec4 := httptest.NewRecorder()
	mux.ServeHTTP(rec4, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/gitlab/start", nil))
	if rec4.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported provider, got %d", rec4.Code)
	}
}

func TestGitHubOAuthFullFlowAndReplayProtection(t *testing.T) {
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			if r.Form.Get("code") != "gh-auth-code-123" {
				http.Error(w, "bad code", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"gho_mock_token_xyz","token_type":"bearer"}`))
		case "/user":
			if r.Header.Get("Authorization") != "Bearer gho_mock_token_xyz" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":987654,"login":"octodev","name":"Octo Developer","avatar_url":"https://avatars.example/octo.png"}`))
		case "/user/emails":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"email":"octo-unverified@example.com","primary":false,"verified":false},{"email":"octo@popdeploy.test","primary":true,"verified":true}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghMock.Close()

	st := store.NewMemoryStore()
	signer := NewTokenSigner("test-oauth-secret-0123456789", time.Hour)
	h := &Handler{Store: st, Signer: signer}
	h.SetAuthOptions(NewLogMailer("", nil), true, "https://popdeploy.dev", nil)
	h.SetOAuthConfig(OAuthConfig{
		GitHubClientID:     "gh-client-1",
		GitHubClientSecret: "gh-secret-1",
		APIPublicURL:       "https://api.popdeploy.dev",
		GitHubAuthorizeURL: ghMock.URL + "/login/oauth/authorize",
		GitHubTokenURL:     ghMock.URL + "/login/oauth/access_token",
		GitHubUserURL:      ghMock.URL + "/user",
		GitHubEmailsURL:    ghMock.URL + "/user/emails",
		HTTPClient:         ghMock.Client(),
	})
	mux := newTestOAuthMux(h)

	// 1. Start OAuth
	startRec := httptest.NewRecorder()
	startReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/start", nil)
	mux.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusFound {
		t.Fatalf("start status=%d, body=%s", startRec.Code, startRec.Body.String())
	}
	loc, err := url.Parse(startRec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := loc.Query().Get("state")
	if state == "" {
		t.Fatal("missing state query parameter")
	}
	if got := loc.Query().Get("redirect_uri"); got != "https://api.popdeploy.dev/api/v1/auth/oauth/github/callback" {
		t.Fatalf("unexpected redirect_uri: %q", got)
	}
	var stateCookie *http.Cookie
	for _, c := range startRec.Result().Cookies() {
		if c.Name == oauthStateCookieName {
			stateCookie = c
		}
	}
	if stateCookie == nil || stateCookie.Value != state || !stateCookie.HttpOnly {
		t.Fatalf("expected HttpOnly state cookie matching state, got %+v", stateCookie)
	}

	// 2. Callback creates new user + starter workspace and redirects with single-use exchange code
	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/callback?code=gh-auth-code-123&state="+url.QueryEscape(state), nil)
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	mux.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("callback status=%d", cbRec.Code)
	}
	cbLoc, err := url.Parse(cbRec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if cbLoc.Scheme+"://"+cbLoc.Host+cbLoc.Path != "https://popdeploy.dev/auth/callback" {
		t.Fatalf("unexpected callback redirect: %s", cbLoc.String())
	}
	if cbLoc.Query().Get("provider") != "github" || cbLoc.Query().Get("is_new") != "true" {
		t.Fatalf("unexpected callback query: %s", cbLoc.RawQuery)
	}
	exchangeCode := cbLoc.Query().Get("code")
	if exchangeCode == "" {
		t.Fatal("missing exchange code")
	}
	// Ensure raw JWT is NOT in redirect URL
	if strings.Count(exchangeCode, ".") >= 2 {
		t.Fatalf("exchange code must not be a JWT: %s", exchangeCode)
	}

	// 3. Exchange code for JWT session
	exBody, _ := json.Marshal(map[string]any{"code": exchangeCode, "is_new": true})
	exRec := httptest.NewRecorder()
	mux.ServeHTTP(exRec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/exchange", bytes.NewReader(exBody)))
	if exRec.Code != http.StatusOK {
		t.Fatalf("exchange status=%d body=%s", exRec.Code, exRec.Body.String())
	}
	var exResp struct {
		Token string `json:"token"`
		IsNew bool   `json:"is_new"`
		User  struct {
			ID            string `json:"id"`
			Email         string `json:"email"`
			Name          string `json:"name"`
			EmailVerified bool   `json:"email_verified"`
		} `json:"user"`
		Org struct {
			ID   string `json:"id"`
			Plan string `json:"plan"`
		} `json:"org"`
		Project struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"project"`
	}
	if err := json.Unmarshal(exRec.Body.Bytes(), &exResp); err != nil {
		t.Fatal(err)
	}
	if exResp.Token == "" || !exResp.IsNew || !exResp.User.EmailVerified || exResp.User.Email != "octo@popdeploy.test" {
		t.Fatalf("unexpected exchange response: %+v", exResp)
	}
	if exResp.Org.ID == "" || exResp.Org.Plan != "free" || exResp.Project.ID == "" {
		t.Fatalf("expected starter free org + project, got org=%+v project=%+v", exResp.Org, exResp.Project)
	}
	if claims, verr := signer.Verify(exResp.Token); verr != nil || claims.Sub != exResp.User.ID {
		t.Fatalf("returned JWT invalid: claims=%+v err=%v", claims, verr)
	}

	// 4. Replay of same exchange code is rejected with 400
	replayRec := httptest.NewRecorder()
	mux.ServeHTTP(replayRec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/exchange", bytes.NewReader(exBody)))
	if replayRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on replay, got %d body=%s", replayRec.Code, replayRec.Body.String())
	}

	// 5. Second login with same GitHub user returns is_new=false and same user ID
	startRec2 := httptest.NewRecorder()
	mux.ServeHTTP(startRec2, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/start", nil))
	loc2, _ := url.Parse(startRec2.Header().Get("Location"))
	state2 := loc2.Query().Get("state")
	cbReq2 := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/callback?code=gh-auth-code-123&state="+url.QueryEscape(state2), nil)
	for _, c := range startRec2.Result().Cookies() {
		if c.Name == oauthStateCookieName {
			cbReq2.AddCookie(c)
		}
	}
	cbRec2 := httptest.NewRecorder()
	mux.ServeHTTP(cbRec2, cbReq2)
	cbLoc2, _ := url.Parse(cbRec2.Header().Get("Location"))
	if cbLoc2.Query().Get("is_new") != "false" {
		t.Fatalf("expected is_new=false on returning user, got %s", cbLoc2.RawQuery)
	}
}

func TestGoogleOAuthLinksExistingUserByVerifiedEmail(t *testing.T) {
	googleMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"ya29.mock_google_token","token_type":"Bearer"}`))
		case "/userinfo":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sub":"google-sub-4242","email":"existing@popdeploy.test","email_verified":true,"name":"Existing Dev","picture":"https://lh3.example/p.png"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer googleMock.Close()

	st := store.NewMemoryStore()
	existing, err := st.CreateUserWithPassword(context.Background(), "existing@popdeploy.test", "Existing Dev", "hashed-pw")
	if err != nil {
		t.Fatal(err)
	}
	if existing.EmailVerified {
		t.Fatal("expected newly created password user to start unverified")
	}

	signer := NewTokenSigner("test-oauth-secret-0123456789", time.Hour)
	h := &Handler{Store: st, Signer: signer}
	h.SetAuthOptions(NewLogMailer("", nil), true, "https://popdeploy.dev", nil)
	h.SetOAuthConfig(OAuthConfig{
		GoogleClientID:     "google-client-1",
		GoogleClientSecret: "google-secret-1",
		GoogleAuthorizeURL: googleMock.URL + "/auth",
		GoogleTokenURL:     googleMock.URL + "/token",
		GoogleUserInfoURL:  googleMock.URL + "/userinfo",
		HTTPClient:         googleMock.Client(),
	})
	mux := newTestOAuthMux(h)

	startRec := httptest.NewRecorder()
	mux.ServeHTTP(startRec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/start", nil))
	loc, _ := url.Parse(startRec.Header().Get("Location"))
	state := loc.Query().Get("state")

	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/callback?code=g-code-99&state="+url.QueryEscape(state), nil)
	for _, c := range startRec.Result().Cookies() {
		if c.Name == oauthStateCookieName {
			cbReq.AddCookie(c)
		}
	}
	cbRec := httptest.NewRecorder()
	mux.ServeHTTP(cbRec, cbReq)
	cbLoc, _ := url.Parse(cbRec.Header().Get("Location"))
	if cbLoc.Query().Get("is_new") != "false" || cbLoc.Query().Get("provider") != "google" {
		t.Fatalf("unexpected google callback redirect: %s", cbLoc.String())
	}

	exBody, _ := json.Marshal(map[string]any{"code": cbLoc.Query().Get("code")})
	exRec := httptest.NewRecorder()
	mux.ServeHTTP(exRec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/exchange", bytes.NewReader(exBody)))
	if exRec.Code != http.StatusOK {
		t.Fatalf("google exchange status=%d body=%s", exRec.Code, exRec.Body.String())
	}
	var exResp struct {
		User struct {
			ID            string `json:"id"`
			EmailVerified bool   `json:"email_verified"`
		} `json:"user"`
	}
	_ = json.Unmarshal(exRec.Body.Bytes(), &exResp)
	if exResp.User.ID != existing.ID {
		t.Fatalf("expected linked user ID %s, got %s", existing.ID, exResp.User.ID)
	}
	if !exResp.User.EmailVerified {
		t.Fatal("expected email_verified=true after Google OAuth link")
	}
	idents, err := st.ListUserOAuthIdentities(context.Background(), existing.ID)
	if err != nil || len(idents) != 1 || idents[0].Provider != "google" || idents[0].ProviderUserID != "google-sub-4242" {
		t.Fatalf("unexpected oauth identities: %+v err=%v", idents, err)
	}
}

func TestOAuthCallbackRejectsInvalidOrMissingState(t *testing.T) {
	st := store.NewMemoryStore()
	signer := NewTokenSigner("test-oauth-secret-0123456789", time.Hour)
	h := &Handler{Store: st, Signer: signer}
	h.SetAuthOptions(NewLogMailer("", nil), true, "https://popdeploy.dev", nil)
	h.SetOAuthConfig(OAuthConfig{
		GitHubClientID:     "gh-id",
		GitHubClientSecret: "gh-secret",
	})
	mux := newTestOAuthMux(h)

	// Missing cookie
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/callback?code=abc&state=forged", nil))
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "oauth_error=invalid_state") {
		t.Fatalf("expected redirect with invalid_state, got %d %s", rec.Code, rec.Header().Get("Location"))
	}

	// Provider denied error
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/github/callback?error=access_denied", nil))
	if rec2.Code != http.StatusFound || !strings.Contains(rec2.Header().Get("Location"), "oauth_error=access_denied") {
		t.Fatalf("expected redirect with access_denied, got %d %s", rec2.Code, rec2.Header().Get("Location"))
	}
}
