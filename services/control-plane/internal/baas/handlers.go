package baas

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/databases"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/middleware"
	"github.com/eco-upgradable/control-plane/internal/observability"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	identRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

const baasJWTAudience = "popdeploy-baas"

var errTokenRevoked = errors.New("token has been revoked")

type EndUserClaims struct {
	JTI       string `json:"jti,omitempty"`
	Sub       string `json:"sub"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	ProjectID string `json:"project_id"`
	Role      string `json:"role"`
	Aud       string `json:"aud"`
	Iat       int64  `json:"iat"`
	Exp       int64  `json:"exp"`
}

type Handler struct {
	Store                     store.Store
	Broker                    *RealtimeBroker
	JWTSecret                 string
	Cipher                    databases.SecretCipher
	FallbackDatabaseURL       string
	AllowPrivateNetworkProbes bool
	Obs                       *observability.Hub
	// Upgrade 38: optional per-project tenant pool manager (defaults to the process-wide manager).
	TenantPools *TenantPoolManager

	sseOnce  sync.Once
	sseConns *sseConnLimiter
	// Upgrade 38: optional brute-force lockout for BaaS end-user login.
	LoginLockout *identity.LoginLockout
	OnDBEvent    func(ctx context.Context, projectID, tableName, eventType string, record, oldRecord map[string]any)

	memMu     sync.RWMutex
	memTables map[string]map[string][]map[string]any // projectID -> table -> rows
	memSeq    int64
}

func (h *Handler) broker() *RealtimeBroker {
	if h.Broker == nil {
		h.Broker = NewRealtimeBroker()
	}
	return h.Broker
}

func hashAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func (h *Handler) signEndUserJWT(u domain.ProjectEndUser) (string, error) {
	secret := h.JWTSecret
	if secret == "" {
		secret = "popdeploy-baas-dev-secret"
	}
	now := time.Now().UTC()
	jtiBytes := make([]byte, 12)
	_, _ = rand.Read(jtiBytes)
	claims := EndUserClaims{
		JTI:       "jwt_" + hex.EncodeToString(jtiBytes),
		Sub:       u.ID,
		Email:     u.Email,
		Name:      u.Name,
		ProjectID: u.ProjectID,
		Role:      u.Role,
		Aud:       baasJWTAudience,
		Iat:       now.Unix(),
		Exp:       now.Add(24 * time.Hour).Unix(),
	}
	hdrBytes, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	payBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payBytes)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(input))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return input + "." + sig, nil
}

func (h *Handler) verifyEndUserJWT(ctx context.Context, token, expectedProjectID string) (EndUserClaims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return EndUserClaims{}, errors.New("malformed token")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return EndUserClaims{}, errors.New("invalid token header")
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return EndUserClaims{}, errors.New("unsupported jwt alg")
	}
	secret := h.JWTSecret
	if secret == "" {
		secret = "popdeploy-baas-dev-secret"
	}
	input := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(input))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expectedSig), []byte(parts[2])) {
		return EndUserClaims{}, errors.New("invalid token signature")
	}
	payBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return EndUserClaims{}, errors.New("invalid token payload")
	}
	var c EndUserClaims
	if err := json.Unmarshal(payBytes, &c); err != nil {
		return EndUserClaims{}, errors.New("invalid claims")
	}
	if c.Aud != baasJWTAudience || c.ProjectID != expectedProjectID || c.Sub == "" {
		return EndUserClaims{}, errors.New("token project mismatch")
	}
	if time.Now().UTC().Unix() > c.Exp {
		return EndUserClaims{}, errors.New("token expired")
	}
	if c.JTI != "" && h.Store != nil {
		if revoked, err := h.Store.IsProjectTokenRevoked(ctx, expectedProjectID, c.JTI); err == nil && revoked {
			return EndUserClaims{}, errTokenRevoked
		}
	}
	return c, nil
}

func extractAPIKey(r *http.Request) string {
	if k := strings.TrimSpace(r.Header.Get("apikey")); k != "" {
		return k
	}
	if k := strings.TrimSpace(r.Header.Get("X-API-Key")); k != "" {
		return k
	}
	return strings.TrimSpace(r.URL.Query().Get("apikey"))
}

func (h *Handler) authenticateAPIKey(r *http.Request, projectID string) (domain.ProjectAPIKey, error) {
	raw := extractAPIKey(r)
	if raw == "" {
		return domain.ProjectAPIKey{}, errors.New("missing apikey header or query parameter")
	}
	key, err := h.Store.GetProjectAPIKeyByHash(r.Context(), projectID, hashAPIKey(raw))
	if err != nil {
		return domain.ProjectAPIKey{}, errors.New("invalid project api key")
	}
	if key.RevokedAt != nil {
		return domain.ProjectAPIKey{}, errors.New("api key has been revoked")
	}
	if key.ExpiresAt != nil && time.Now().UTC().After(*key.ExpiresAt) {
		return domain.ProjectAPIKey{}, errors.New("api key grace period expired")
	}
	_ = h.Store.TouchProjectAPIKey(r.Context(), key.ID, time.Now().UTC())
	return key, nil
}

func extractEndUserBearer(r *http.Request) string {
	tok, _ := extractEndUserBearerPresented(r)
	return tok
}

// extractEndUserBearerPresented returns the presented end-user token and whether the caller
// presented any credential in the Authorization header or token query parameter.
func extractEndUserBearerPresented(r *http.Request) (string, bool) {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if authz != "" {
		if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			tok := strings.TrimSpace(authz[7:])
			return tok, tok != ""
		}
		// A non-Bearer Authorization header is still a presented credential.
		return authz, true
	}
	if _, present := r.URL.Query()["token"]; present {
		tok := strings.TrimSpace(r.URL.Query().Get("token"))
		return tok, true
	}
	return "", false
}

func (h *Handler) optionalEndUserWithErr(r *http.Request, projectID string) (EndUserClaims, bool, error) {
	tok, presented := extractEndUserBearerPresented(r)
	if tok == "" {
		if presented {
			return EndUserClaims{}, false, errors.New("empty bearer token")
		}
		return EndUserClaims{}, false, nil
	}
	claims, err := h.verifyEndUserJWT(r.Context(), tok, projectID)
	if err != nil {
		return EndUserClaims{}, false, err
	}
	return claims, true, nil
}

func (h *Handler) optionalEndUser(r *http.Request, projectID string) (EndUserClaims, bool) {
	claims, ok, _ := h.optionalEndUserWithErr(r, projectID)
	return claims, ok
}

// ---------- Console Management Endpoints (Developer Auth / RBAC) ----------

func (h *Handler) ListKeys(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	keys, err := h.Store.ListProjectAPIKeys(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID,
		"keys":       keys,
	})
}

func (h *Handler) CreateKey(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	user, _ := identity.CurrentUser(r.Context())

	var req struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		req.Name = "Default Key"
	}
	role := strings.ToLower(strings.TrimSpace(req.Role))
	if role == "" {
		role = "anon"
	}
	if role != "anon" && role != "service_role" {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_role", "role must be anon or service_role", nil)
		return
	}

	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "rng_error", "failed to generate key", nil)
		return
	}
	prefix := "pk_live_"
	if role == "service_role" {
		prefix = "sk_live_"
	}
	rawKey := prefix + hex.EncodeToString(buf)
	keyPrefix := rawKey[:16] + "..."

	created, err := h.Store.CreateProjectAPIKey(r.Context(), domain.ProjectAPIKey{
		ProjectID: project.ID,
		Name:      req.Name,
		Role:      role,
		KeyPrefix: keyPrefix,
		KeyHash:   hashAPIKey(rawKey),
		CreatedBy: user.Email,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"key":     created,
		"raw_key": rawKey,
	})
}

// RotateKey creates a successor project API key and places the old key on a configurable grace window
// (default 24 hours; 0 for immediate revocation) for zero-downtime key rotation.
func (h *Handler) RotateKey(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	user, _ := identity.CurrentUser(r.Context())
	keyID := r.PathValue("keyId")

	oldKey, err := h.Store.GetProjectAPIKey(r.Context(), project.ID, keyID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "api key not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	if oldKey.RevokedAt != nil {
		httputil.WriteError(w, r, http.StatusConflict, "key_already_revoked", "cannot rotate an already-revoked api key", nil)
		return
	}

	var req struct {
		GracePeriodSeconds *int   `json:"grace_period_seconds"`
		Name               string `json:"name"`
	}
	_ = httputil.DecodeJSON(r, &req)
	graceSec := 86400 // default 24h zero-downtime grace window
	if req.GracePeriodSeconds != nil {
		graceSec = *req.GracePeriodSeconds
	}
	if graceSec < 0 || graceSec > 604800 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_grace_period", "grace_period_seconds must be between 0 and 604800 (7 days)", nil)
		return
	}

	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	prefix := "pk_anon_"
	if oldKey.Role == "service_role" {
		prefix = "pk_svc_"
	}
	rawKey := prefix + hex.EncodeToString(buf)
	keyPrefix := rawKey[:16] + "..."
	newName := strings.TrimSpace(req.Name)
	if newName == "" {
		newName = strings.TrimSuffix(oldKey.Name, " (rotated)") + " (rotated)"
	}

	now := time.Now().UTC()
	created, err := h.Store.CreateProjectAPIKey(r.Context(), domain.ProjectAPIKey{
		ProjectID:        project.ID,
		Name:             newName,
		Role:             oldKey.Role,
		KeyPrefix:        keyPrefix,
		KeyHash:          hashAPIKey(rawKey),
		RotatedFromKeyID: oldKey.ID,
		CreatedBy:        user.Email,
		CreatedAt:        now,
	})
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}

	var oldExpiresAt time.Time
	if graceSec == 0 {
		oldExpiresAt = now
		_ = h.Store.RevokeProjectAPIKey(r.Context(), project.ID, oldKey.ID, now)
	} else {
		oldExpiresAt = now.Add(time.Duration(graceSec) * time.Second)
		_ = h.Store.SetProjectAPIKeyExpiry(r.Context(), project.ID, oldKey.ID, oldExpiresAt)
	}

	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID:        project.OrgID,
		ProjectID:    project.ID,
		ActorUserID:  user.ID,
		Action:       "baas.api_key.rotated",
		ResourceType: "project_api_key",
		ResourceID:   created.ID,
		Metadata: map[string]any{
			"actor_email":          user.Email,
			"rotated_from_key_id":  oldKey.ID,
			"role":                 oldKey.Role,
			"grace_period_seconds": graceSec,
			"old_key_expires_at":   oldExpiresAt.Format(time.RFC3339),
		},
	})

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"key":                  created,
		"raw_key":              rawKey,
		"rotated_from_key_id":  oldKey.ID,
		"old_key_expires_at":   oldExpiresAt,
		"grace_period_seconds": graceSec,
	})
}

func (h *Handler) RevokeKey(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	keyID := r.PathValue("keyId")
	if err := h.Store.RevokeProjectAPIKey(r.Context(), project.ID, keyID, time.Now().UTC()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "api key not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": keyID})
}

func (h *Handler) ListEndUsers(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	users, err := h.Store.ListProjectEndUsers(r.Context(), project.ID, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID,
		"users":      users,
	})
}

func (h *Handler) ToggleBanEndUser(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	userID := r.PathValue("userId")
	u, err := h.Store.GetProjectEndUser(r.Context(), project.ID, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "end user not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	var req struct {
		Banned *bool `json:"banned"`
	}
	_ = httputil.DecodeJSON(r, &req)
	if req.Banned != nil {
		u.Banned = *req.Banned
	} else {
		u.Banned = !u.Banned
	}
	updated, err := h.Store.UpdateProjectEndUser(r.Context(), u)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (h *Handler) DeleteEndUser(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	userID := r.PathValue("userId")
	if err := h.Store.DeleteProjectEndUser(r.Context(), project.ID, userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "end user not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": userID})
}

// BuildRLSSQL generates deterministic, safe Postgres RLS SQL from validated identifiers.
func BuildRLSSQL(schemaName, tableName, policyName, command, usingExpr, checkExpr string, roles []string) (string, error) {
	if schemaName == "" {
		schemaName = "public"
	}
	if !identRe.MatchString(schemaName) {
		return "", errors.New("invalid schema_name identifier")
	}
	if !identRe.MatchString(tableName) {
		return "", errors.New("invalid table_name identifier")
	}
	if !identRe.MatchString(policyName) {
		return "", errors.New("invalid policy_name identifier (use letters, digits, underscores)")
	}
	cmd := strings.ToUpper(strings.TrimSpace(command))
	switch cmd {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "ALL":
	default:
		return "", errors.New("command must be SELECT, INSERT, UPDATE, DELETE, or ALL")
	}
	if len(roles) == 0 {
		roles = []string{"authenticated"}
	}
	validRoles := make([]string, 0, len(roles))
	for _, rl := range roles {
		rl = strings.ToLower(strings.TrimSpace(rl))
		switch rl {
		case "public", "anon", "authenticated", "service_role":
			validRoles = append(validRoles, rl)
		default:
			return "", fmt.Errorf("unsupported role %q (allowed: public, anon, authenticated, service_role)", rl)
		}
	}
	usingExpr = strings.TrimSpace(usingExpr)
	checkExpr = strings.TrimSpace(checkExpr)
	// Reject statement separators or SQL comments in expressions
	for _, expr := range []string{usingExpr, checkExpr} {
		if strings.Contains(expr, ";") || strings.Contains(expr, "--") || strings.Contains(expr, "/*") {
			return "", errors.New("policy expression must not contain semicolons or SQL comments")
		}
	}
	if usingExpr == "" && cmd != "INSERT" {
		usingExpr = "true"
	}
	if checkExpr == "" && cmd == "INSERT" {
		checkExpr = "true"
	}

	var b strings.Builder
	fmt.Fprintf(&b, `ALTER TABLE "%s"."%s" ENABLE ROW LEVEL SECURITY;
`, schemaName, tableName)
	fmt.Fprintf(&b, `DROP POLICY IF EXISTS "%s" ON "%s"."%s";
`, policyName, schemaName, tableName)
	fmt.Fprintf(&b, `CREATE POLICY "%s" ON "%s"."%s" FOR %s TO %s`, policyName, schemaName, tableName, cmd, strings.Join(validRoles, ", "))
	if usingExpr != "" && cmd != "INSERT" {
		fmt.Fprintf(&b, " USING (%s)", usingExpr)
	}
	if checkExpr != "" && (cmd == "INSERT" || cmd == "UPDATE" || cmd == "ALL") {
		fmt.Fprintf(&b, " WITH CHECK (%s)", checkExpr)
	}
	b.WriteString(";")
	return b.String(), nil
}

func (h *Handler) ListRLSPolicies(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	policies, err := h.Store.ListProjectRLSPolicies(r.Context(), project.ID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID,
		"policies":   policies,
	})
}

func (h *Handler) CreateRLSPolicy(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	var req struct {
		SchemaName string   `json:"schema_name"`
		TableName  string   `json:"table_name"`
		PolicyName string   `json:"policy_name"`
		Command    string   `json:"command"`
		UsingExpr  string   `json:"using_expr"`
		CheckExpr  string   `json:"check_expr"`
		Roles      []string `json:"roles"`
		Enabled    *bool    `json:"enabled"`
		ApplyNow   bool     `json:"apply_now"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if req.SchemaName == "" {
		req.SchemaName = "public"
	}
	if req.Command == "" {
		req.Command = "SELECT"
	}
	if len(req.Roles) == 0 {
		req.Roles = []string{"authenticated"}
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	sqlText, err := BuildRLSSQL(req.SchemaName, req.TableName, req.PolicyName, req.Command, req.UsingExpr, req.CheckExpr, req.Roles)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_policy", err.Error(), nil)
		return
	}

	appliedLive := false
	applyNote := ""
	if req.ApplyNow {
		if err := h.applyRLSSQLToLiveDB(r.Context(), project.ID, req.SchemaName, req.TableName, sqlText); err != nil {
			applyNote = err.Error()
		} else {
			appliedLive = true
		}
	}

	pol, err := h.Store.CreateProjectRLSPolicy(r.Context(), domain.ProjectRLSPolicy{
		ProjectID:  project.ID,
		SchemaName: req.SchemaName,
		TableName:  req.TableName,
		PolicyName: req.PolicyName,
		Command:    strings.ToUpper(strings.TrimSpace(req.Command)),
		UsingExpr:  strings.TrimSpace(req.UsingExpr),
		CheckExpr:  strings.TrimSpace(req.CheckExpr),
		Roles:      req.Roles,
		Enabled:    enabled,
		AppliedSQL: sqlText,
		CreatedAt:  time.Now().UTC(),
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "policy_exists", "a policy with that name already exists on this table", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"policy":       pol,
		"applied_live": appliedLive,
		"apply_note":   applyNote,
	})
}

func (h *Handler) DeleteRLSPolicy(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	policyID := r.PathValue("policyId")
	if err := h.Store.DeleteProjectRLSPolicy(r.Context(), project.ID, policyID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "not_found", "rls policy not found", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": policyID})
}

func (h *Handler) ListRealtimeEvents(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	table := strings.TrimSpace(r.URL.Query().Get("table"))
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	events, err := h.Store.ListProjectRealtimeEvents(r.Context(), project.ID, table, limit)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id":         project.ID,
		"active_subscribers": h.broker().SubscriberCount(project.ID),
		"events":             events,
	})
}

// ---------- Public Project BaaS End-User Auth Endpoints ----------

func (h *Handler) EndUserSignUp(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	if _, err := h.authenticateAPIKey(r, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_api_key", err.Error(), nil)
		return
	}
	var req struct {
		Email    string         `json:"email"`
		Password string         `json:"password"`
		Name     string         `json:"name"`
		Metadata map[string]any `json:"metadata"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if !emailRe.MatchString(email) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_email", "a valid email address is required", nil)
		return
	}
	if len(req.Password) < 6 {
		httputil.WriteError(w, r, http.StatusBadRequest, "weak_password", "password must be at least 6 characters", nil)
		return
	}
	pwHash, err := identity.HashPassword(req.Password)
	if err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_password", err.Error(), nil)
		return
	}
	now := time.Now().UTC()
	created, err := h.Store.CreateProjectEndUser(r.Context(), domain.ProjectEndUser{
		ProjectID:      projectID,
		Email:          email,
		Name:           strings.TrimSpace(req.Name),
		PasswordHash:   pwHash,
		Role:           "authenticated",
		Metadata:       req.Metadata,
		EmailConfirmed: true,
		Banned:         false,
		LastSignInAt:   &now,
		CreatedAt:      now,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "user_exists", "an account with this email already exists in this project", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", err.Error(), nil)
		return
	}
	tok, err := h.signEndUserJWT(created)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to sign session token", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"access_token": tok,
		"token_type":   "bearer",
		"expires_in":   86400,
		"user":         created,
	})
}

func (h *Handler) EndUserLogin(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	if _, err := h.authenticateAPIKey(r, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_api_key", err.Error(), nil)
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	// Upgrade 38: brute-force lockout per (project, email, trusted client IP).
	clientIP := identity.ClientIPFromRequest(r)
	lockKey := "baas:" + projectID + ":" + strings.ToLower(strings.TrimSpace(req.Email))
	if h.LoginLockout != nil {
		if locked, retryAfter := h.LoginLockout.Check(lockKey, clientIP); locked {
			retrySec := int(retryAfter.Seconds())
			if retrySec < 1 {
				retrySec = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(retrySec))
			httputil.WriteError(w, r, http.StatusTooManyRequests, "account_temporarily_locked", "too many failed login attempts; try again later", map[string]any{"retry_after_seconds": retrySec})
			return
		}
	}
	u, err := h.Store.GetProjectEndUserByEmail(r.Context(), projectID, req.Email)
	if err != nil || !identity.VerifyPassword(u.PasswordHash, req.Password) {
		if h.LoginLockout != nil {
			if locked, retryAfter := h.LoginLockout.RecordFailure(lockKey, clientIP); locked {
				retrySec := int(retryAfter.Seconds())
				if retrySec < 1 {
					retrySec = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(retrySec))
				httputil.WriteError(w, r, http.StatusTooManyRequests, "account_temporarily_locked", "too many failed login attempts; account temporarily locked", map[string]any{"retry_after_seconds": retrySec})
				return
			}
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid email or password", nil)
		return
	}
	if h.LoginLockout != nil {
		h.LoginLockout.Reset(lockKey, clientIP)
	}
	if u.Banned {
		httputil.WriteError(w, r, http.StatusForbidden, "user_banned", "this user account has been suspended", nil)
		return
	}
	now := time.Now().UTC()
	u.LastSignInAt = &now
	updated, err := h.Store.UpdateProjectEndUser(r.Context(), u)
	if err == nil {
		u = updated
	}
	tok, err := h.signEndUserJWT(u)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "token_error", "failed to sign session token", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"access_token": tok,
		"token_type":   "bearer",
		"expires_in":   86400,
		"user":         u,
	})
}

func (h *Handler) EndUserGetMe(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	if _, err := h.authenticateAPIKey(r, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_api_key", err.Error(), nil)
		return
	}
	claims, ok, err := h.optionalEndUserWithErr(r, projectID)
	if err != nil {
		code := "invalid_token"
		if errors.Is(err, errTokenRevoked) {
			code = "token_revoked"
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, code, err.Error(), nil)
		return
	}
	if !ok {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_token", "valid end-user bearer token required", nil)
		return
	}
	u, err := h.Store.GetProjectEndUser(r.Context(), projectID, claims.Sub)
	if err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "user_not_found", "user no longer exists", nil)
		return
	}
	if u.Banned {
		httputil.WriteError(w, r, http.StatusForbidden, "user_banned", "this user account has been suspended", nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (h *Handler) EndUserLogout(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	if _, err := h.authenticateAPIKey(r, projectID); err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_api_key", err.Error(), nil)
		return
	}
	claims, ok, err := h.optionalEndUserWithErr(r, projectID)
	if err != nil {
		code := "invalid_token"
		if errors.Is(err, errTokenRevoked) {
			code = "token_revoked"
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, code, err.Error(), nil)
		return
	}
	if !ok || claims.JTI == "" {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_token", "valid end-user bearer token required", nil)
		return
	}
	if err := h.Store.RevokeProjectToken(r.Context(), domain.ProjectRevokedToken{
		JTI:       claims.JTI,
		ProjectID: projectID,
		UserID:    claims.Sub,
		RevokedAt: time.Now().UTC(),
		ExpiresAt: time.Unix(claims.Exp, 0).UTC(),
	}); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "revoke_failed", err.Error(), nil)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"revoked": true,
		"jti":     claims.JTI,
	})
}

// ---------- Public Realtime SSE Stream ----------

// realtimeEventVisible decides whether an SSE subscriber may receive full row payloads.
// service_role subscribers of the same project receive all of that project's events (RLS bypass,
// matching Auto-REST). anon/authenticated subscribers receive an event only when the row passes
// the project's SELECT RLS policies. Events for another project, catalog tables, or events whose
// policy check cannot be evaluated are dropped (fail closed).
func (h *Handler) realtimeEventVisible(ctx context.Context, projectID, keyRole string, user *EndUserClaims, ev domain.ProjectRealtimeEvent) bool {
	if ev.ProjectID != "" && ev.ProjectID != projectID {
		return false
	}
	if isForbiddenRESTTable(ev.TableName) {
		return false
	}
	if keyRole == "service_role" {
		return true
	}
	if isBlockedAnonTable(ev.TableName) {
		return false
	}
	row := ev.Record
	if strings.EqualFold(ev.EventType, "DELETE") || len(row) == 0 {
		row = ev.OldRecord
	}
	if len(row) == 0 {
		row = nil
	}
	ok, _ := h.checkTableRLS(ctx, projectID, ev.TableName, "SELECT", keyRole, user, row)
	return ok
}

func (h *Handler) RealtimeStream(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	apiKey, err := h.authenticateAPIKey(r, projectID)
	if err != nil {
		httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_api_key", err.Error(), nil)
		return
	}
	var subUser *EndUserClaims
	if claims, ok, err := h.optionalEndUserWithErr(r, projectID); err != nil {
		code := "invalid_token"
		if errors.Is(err, errTokenRevoked) {
			code = "token_revoked"
		}
		httputil.WriteError(w, r, http.StatusUnauthorized, code, err.Error(), nil)
		return
	} else if ok {
		c := claims
		subUser = &c
	}
	table := strings.TrimSpace(r.URL.Query().Get("table"))
	if table != "" && table != "*" && !identRe.MatchString(table) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_table", "invalid table name", nil)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		httputil.WriteError(w, r, http.StatusInternalServerError, "streaming_unsupported", "streaming unsupported", nil)
		return
	}

	// Upgrade 38: per-project and per-IP active SSE connection caps (trusted-proxy client IP).
	clientIP := middleware.ResolveClientIP(r)
	limiter := h.sseLimiter()
	if scope, ok := limiter.acquire(projectID, clientIP, sseEnvInt("SSE_MAX_CONNS_PER_PROJECT", 100), sseEnvInt("SSE_MAX_CONNS_PER_IP", 20)); !ok {
		w.Header().Set("Retry-After", "5")
		httputil.WriteError(w, r, http.StatusTooManyRequests, "sse_connection_limit", "too many active realtime connections for this "+scope, map[string]any{"scope": scope, "retry_after_seconds": 5})
		return
	}
	defer limiter.release(projectID, clientIP)

	lastEventID, hasLastEventID := parseLastEventID(r)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	httputil.ClearStreamDeadlines(w)

	ch, unsub := h.broker().Subscribe(projectID, table)
	defer unsub()

	// Send connected event immediately
	connPayload, _ := json.Marshal(map[string]any{
		"project_id": projectID,
		"table":      table,
		"status":     "subscribed",
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
	})
	fmt.Fprintf(w, "event: connected\ndata: %s\n\n", connPayload)
	flusher.Flush()

	// Upgrade 38: replay missed events (same project + RLS visibility filter as live events).
	replayedUpTo := lastEventID
	if hasLastEventID {
		for _, ev := range h.replayEventsSince(r.Context(), projectID, lastEventID, table) {
			if ev.ID > replayedUpTo {
				replayedUpTo = ev.ID
			}
			if !h.realtimeEventVisible(r.Context(), projectID, apiKey.Role, subUser, ev) {
				continue
			}
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "id: %d\nevent: postgres_changes\ndata: %s\n\n", ev.ID, data)
		}
		flusher.Flush()
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case ev := <-ch:
			// Skip events already delivered via Last-Event-ID replay (subscribed before replay).
			if hasLastEventID && ev.ID > 0 && ev.ID <= replayedUpTo {
				continue
			}
			// Upgrade 36: enforce project membership + row-level visibility before broadcasting row payloads.
			if !h.realtimeEventVisible(ctx, projectID, apiKey.Role, subUser, ev) {
				continue
			}
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "id: %d\nevent: postgres_changes\ndata: %s\n\n", ev.ID, data)
			flusher.Flush()
		}
	}
}
