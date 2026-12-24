package server_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type capturedMail struct {
	To, Subject, Text string
}

type captureMailer struct {
	mu    sync.Mutex
	sent  []capturedMail
	dev   bool
	failN int
}

func (m *captureMailer) DevPreview() bool { return m.dev }
func (m *captureMailer) Send(_ context.Context, to, subject, _, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, capturedMail{To: to, Subject: subject, Text: text})
	return nil
}
func (m *captureMailer) last() capturedMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		return capturedMail{}
	}
	return m.sent[len(m.sent)-1]
}
func (m *captureMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

func tokenFromMail(t *testing.T, text, param string) string {
	t.Helper()
	i := strings.Index(text, param+"=")
	if i < 0 {
		t.Fatalf("mail does not contain %s link: %q", param, text)
	}
	rest := text[i+len(param)+1:]
	if j := strings.IndexAny(rest, " \n\r\t"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		c, _ := e["code"].(string)
		return c
	}
	return ""
}

func realAuthServer(st store.Store, allowDemo bool, demoSet bool) http.Handler {
	cfg := config.Config{
		JWTSecret:             "real-auth-secret",
		CORSAllowedOrigins:    []string{"http://localhost:3000"},
		AuthAllowDemoLogin:    allowDemo,
		AuthAllowDemoLoginSet: demoSet,
		ConsolePublicURL:      "https://console.popdeploy.test",
		EmailFrom:             "PopDeploy <noreply@popdeploy.dev>",
	}
	return server.NewHandler(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func signup(t *testing.T, h http.Handler, email, name, password string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	return doJSON(t, h, http.MethodPost, "/api/v1/auth/signup", "", map[string]string{"email": email, "name": name, "password": password})
}

func runRealAuthSuite(t *testing.T, st store.Store) {
	h := realAuthServer(st, true, false)
	email := fmt.Sprintf("New.User.%d@Example.com", time.Now().UnixNano())
	normEmail := strings.ToLower(email)

	// Validation
	if rec, _ := signup(t, h, "not-an-email", "X", "password123"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid email: want 400 got %d", rec.Code)
	}
	if rec, _ := signup(t, h, "ok@example.com", "", "password123"); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty name: want 400 got %d", rec.Code)
	}
	if rec, body := signup(t, h, "ok@example.com", "Ok", "short"); rec.Code != http.StatusBadRequest || errCode(body) != "weak_password" {
		t.Fatalf("short password: want 400 weak_password got %d %v", rec.Code, body)
	}

	rec, body := signup(t, h, email, "New User", "correct-horse-battery")
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: want 201 got %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password_hash") || strings.Contains(rec.Body.String(), "$2a$") {
		t.Fatalf("signup leaked password hash: %s", rec.Body.String())
	}
	token, _ := body["token"].(string)
	user, _ := body["user"].(map[string]any)
	org, _ := body["org"].(map[string]any)
	project, _ := body["project"].(map[string]any)
	if token == "" || user == nil || org == nil || project == nil {
		t.Fatalf("signup missing token/user/org/project: %v", body)
	}
	if user["email"] != normEmail || user["email_verified"] != false || user["has_password"] != true {
		t.Fatalf("unexpected signup user: %v", user)
	}
	if org["name"] != "New User's Workspace" || project["name"] != "My First App" || project["org_id"] != org["id"] {
		t.Fatalf("unexpected workspace: org=%v project=%v", org, project)
	}
	if body["verification_sent"] != true {
		t.Fatalf("expected verification_sent true: %v", body)
	}
	preview, _ := body["verification_preview_token"].(string)
	if preview == "" {
		t.Fatalf("expected verification_preview_token in dev (LogMailer) mode: %v", body)
	}
	userID, _ := user["id"].(string)

	// Workspace usable immediately
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/orgs/"+org["id"].(string)+"/projects", token, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "My First App") {
		t.Fatalf("starter project not listed: %d %s", rec.Code, rec.Body.String())
	}

	// Duplicate -> 409 (case-insensitive)
	if rec, body := signup(t, h, strings.ToUpper(normEmail), "Dup", "correct-horse-battery"); rec.Code != http.StatusConflict || errCode(body) != "email_exists" {
		t.Fatalf("duplicate signup: want 409 email_exists got %d %v", rec.Code, body)
	}

	// Password login
	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": normEmail, "password": "correct-horse-battery"}); rec.Code != http.StatusOK {
		t.Fatalf("password login: want 200 got %d %v", rec.Code, body)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": normEmail, "password": "wrong-password"}); rec.Code != http.StatusUnauthorized || errCode(body) != "invalid_credentials" {
		t.Fatalf("wrong password: want 401 invalid_credentials got %d %v", rec.Code, body)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": normEmail}); rec.Code != http.StatusUnauthorized || errCode(body) != "invalid_credentials" {
		t.Fatalf("missing password for password account: want 401 got %d %v", rec.Code, body)
	}

	// /auth/me includes verification fields
	rec, me := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", token, nil)
	meUser, _ := me["user"].(map[string]any)
	if rec.Code != http.StatusOK || meUser["email_verified"] != false || meUser["has_password"] != true {
		t.Fatalf("me: %d %v", rec.Code, me)
	}

	// Seeded demo accounts: passwordless + verified
	rec, demo := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	demoUser, _ := demo["user"].(map[string]any)
	if rec.Code != http.StatusOK || demoUser["email_verified"] != true {
		t.Fatalf("seeded demo login should work and be verified: %d %v", rec.Code, demo)
	}

	// Resend verification requires auth and rotates token
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/resend-verification", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("resend without auth: want 401 got %d", rec.Code)
	}
	rec, rs := doJSON(t, h, http.MethodPost, "/api/v1/auth/resend-verification", token, nil)
	resent, _ := rs["verification_preview_token"].(string)
	if rec.Code != http.StatusOK || resent == "" || resent == preview {
		t.Fatalf("resend verification: %d %v", rec.Code, rs)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/verify-email", "", map[string]string{"token": preview}); rec.Code != http.StatusBadRequest {
		t.Fatalf("superseded verification token should fail: %d %v", rec.Code, body)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/verify-email", "", map[string]string{"token": "bogus"}); rec.Code != http.StatusBadRequest || errCode(body) != "invalid_or_expired_token" {
		t.Fatalf("bogus token: want 400 got %d %v", rec.Code, body)
	}
	rec, vb := doJSON(t, h, http.MethodPost, "/api/v1/auth/verify-email", "", map[string]string{"token": resent})
	vu, _ := vb["user"].(map[string]any)
	if rec.Code != http.StatusOK || vb["verified"] != true || vu["email_verified"] != true {
		t.Fatalf("verify email: %d %v", rec.Code, vb)
	}
	rec, me = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", token, nil)
	meUser, _ = me["user"].(map[string]any)
	if meUser["email_verified"] != true || meUser["email_verified_at"] == nil {
		t.Fatalf("me after verify: %v", me)
	}
	rec, rs = doJSON(t, h, http.MethodPost, "/api/v1/auth/resend-verification", token, nil)
	if rec.Code != http.StatusOK || rs["already_verified"] != true {
		t.Fatalf("resend after verified: %d %v", rec.Code, rs)
	}

	// Forgot password: unknown email still 200 and no preview token
	rec, fp := doJSON(t, h, http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]string{"email": "nobody-" + normEmail})
	if rec.Code != http.StatusOK || fp["reset_preview_token"] != nil {
		t.Fatalf("forgot unknown: %d %v", rec.Code, fp)
	}
	rec, fp = doJSON(t, h, http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]string{"email": normEmail})
	resetTok, _ := fp["reset_preview_token"].(string)
	if rec.Code != http.StatusOK || resetTok == "" {
		t.Fatalf("forgot known: %d %v", rec.Code, fp)
	}
	// Verification token cannot be used as reset token
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]string{"token": resent, "new_password": "another-password-1"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("verify token used for reset: want 400 got %d", rec.Code)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]string{"token": resetTok, "new_password": "short"}); rec.Code != http.StatusBadRequest || errCode(body) != "weak_password" {
		t.Fatalf("reset weak: %d %v", rec.Code, body)
	}
	time.Sleep(1100 * time.Millisecond) // ensure old session iat is in an earlier second
	rec, rp := doJSON(t, h, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]string{"token": resetTok, "new_password": "brand-new-password"})
	if rec.Code != http.StatusOK || rp["password_reset"] != true {
		t.Fatalf("reset: %d %v", rec.Code, rp)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]string{"token": resetTok, "new_password": "brand-new-password2"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("reset token reuse: want 400 got %d", rec.Code)
	}
	if rec, body := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", token, nil); rec.Code != http.StatusUnauthorized || errCode(body) != "session_revoked" {
		t.Fatalf("old session after reset: want 401 session_revoked got %d %v", rec.Code, body)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": normEmail, "password": "correct-horse-battery"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old password after reset: want 401 got %d", rec.Code)
	}
	rec, lg := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": normEmail, "password": "brand-new-password"})
	newTok, _ := lg["token"].(string)
	if rec.Code != http.StatusOK || newTok == "" {
		t.Fatalf("login with new password: %d %v", rec.Code, lg)
	}
	if rec, body := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", newTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("new session after reset: %d %v", rec.Code, body)
	}

	// Demo accounts that set a password via reset must then use it
	_ = userID
}

func TestRealAuthMemory(t *testing.T) {
	runRealAuthSuite(t, store.NewMemoryStore())
}

func TestRealAuthDemoLoginDisabled(t *testing.T) {
	st := store.NewMemoryStore()
	h := realAuthServer(st, false, true)

	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"}); rec.Code != http.StatusUnauthorized || errCode(body) != "password_required" {
		t.Fatalf("demo login disabled: want 401 password_required got %d %v", rec.Code, body)
	}
	unknown := fmt.Sprintf("ghost-%d@example.com", time.Now().UnixNano())
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": unknown}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unknown email with demo disabled: want 401 got %d", rec.Code)
	}
	if _, err := st.GetUserByEmail(context.Background(), unknown); err == nil {
		t.Fatalf("unknown email must not be auto-created when demo login is disabled")
	}
	email := fmt.Sprintf("pw-%d@example.com", time.Now().UnixNano())
	if rec, _ := signup(t, h, email, "PW User", "password-12345"); rec.Code != http.StatusCreated {
		t.Fatalf("signup with demo disabled failed: %d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": "password-12345"}); rec.Code != http.StatusOK {
		t.Fatalf("password login with demo disabled failed: %d", rec.Code)
	}

	// Demo account that sets a password through reset can sign in with it.
	_, fp := doJSON(t, h, http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]string{"email": "amara@acmecloud.dev"})
	rt, _ := fp["reset_preview_token"].(string)
	if rt == "" {
		t.Fatalf("expected reset preview token for demo account")
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]string{"token": rt, "new_password": "amara-password-1"}); rec.Code != http.StatusOK {
		t.Fatalf("reset demo account: %d %v", rec.Code, body)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "amara@acmecloud.dev", "password": "amara-password-1"}); rec.Code != http.StatusOK {
		t.Fatalf("demo account password login after reset: %d", rec.Code)
	}
}

func TestRealAuthDemoLoginDefaultEnabledForZeroConfig(t *testing.T) {
	h := newTestServer(t)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "dev@acmecloud.dev"}); rec.Code != http.StatusOK {
		t.Fatalf("zero-value config should keep passwordless demo login: %d", rec.Code)
	}
}

func setupRealAuthPostgres(t *testing.T) *store.PostgresStore {
	t.Helper()
	if os.Getenv("ECO_INTEGRATION") != "1" {
		t.Skip("set ECO_INTEGRATION=1 to run Postgres persistence test")
	}
	ctx := context.Background()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		base = "postgres://eco:eco_dev_password@localhost:5432/eco_upgradable?sslmode=disable"
	}
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	dbName := fmt.Sprintf("eco_auth_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		admin.Close(ctx)
		t.Fatalf("create db: %v", err)
	}
	admin.Close(ctx)
	u, _ := url.Parse(base)
	u.Path = "/" + dbName
	dsn := u.String()
	t.Cleanup(func() {
		a, err := pgx.Connect(context.Background(), base)
		if err == nil {
			_, _ = a.Exec(context.Background(), "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
			a.Close(context.Background())
		}
	})
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	root := os.Getenv("ECO_REPO_ROOT")
	if root == "" {
		root = "../../.."
	}
	files, _ := filepath.Glob(filepath.Join(root, "migrations", "*.sql"))
	sort.Strings(files)
	if len(files) < 19 {
		t.Fatalf("expected >= 19 migrations, found %d", len(files))
	}
	seed, err := os.ReadFile(filepath.Join(root, "seeds", "demo_seed.sql"))
	if err != nil {
		t.Fatal(err)
	}
	apply := func() {
		for _, f := range files {
			sql, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Exec(ctx, string(sql)); err != nil {
				t.Fatalf("apply %s: %v", filepath.Base(f), err)
			}
		}
		if _, err := conn.Exec(ctx, string(seed)); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	apply()
	st, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	// Sign up a user, then re-apply migrations + seed (idempotency) and make sure the
	// new account is NOT silently marked verified by the backfill.
	h := realAuthServer(st, true, false)
	email := fmt.Sprintf("idem-%d@example.com", time.Now().UnixNano())
	if rec, _ := signup(t, h, email, "Idem User", "password-12345"); rec.Code != http.StatusCreated {
		t.Fatalf("signup before re-migrate failed: %d", rec.Code)
	}
	apply()
	usr, err := st.GetUserByEmail(ctx, email)
	if err != nil || usr.EmailVerified {
		t.Fatalf("re-running migration 019 must not verify later signups: %+v %v", usr, err)
	}
	demo, err := st.GetUserByEmail(ctx, "gidion@acmecloud.dev")
	if err != nil || !demo.EmailVerified {
		t.Fatalf("seeded demo user must be verified: %+v %v", demo, err)
	}
	return st
}

func TestRealAuthPostgresPersistence(t *testing.T) {
	st := setupRealAuthPostgres(t)
	runRealAuthSuite(t, st)
}

func TestSignupHidesPreviewTokenWhenResendConfigured(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "re_test_key_do_not_send")
	cfg := config.Load()
	if cfg.ResendAPIKey == "" {
		t.Fatal("expected RESEND_API_KEY to load")
	}
	h := server.NewHandler(cfg, store.NewMemoryStore(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	email := fmt.Sprintf("resend-%d@example.com", time.Now().UnixNano())
	rec, body := signup(t, h, email, "Resend User", "password-12345")
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := body["verification_preview_token"]; ok {
		t.Fatalf("preview token must never be exposed when RESEND_API_KEY is set: %v", body)
	}
	_, fp := doJSON(t, h, http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]string{"email": email})
	if _, ok := fp["reset_preview_token"]; ok {
		t.Fatalf("reset preview token must never be exposed when RESEND_API_KEY is set: %v", fp)
	}
}
