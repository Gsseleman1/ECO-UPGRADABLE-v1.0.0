package identity

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/store"
)

type ctxKey string

const (
	userCtxKey        ctxKey = "auth_user"
	roleCtxKey        ctxKey = "org_role"
	projectCtxKey     ctxKey = "scoped_project"
	tokenScopesCtxKey ctxKey = "token_scopes"
)

type Guard struct {
	Store  store.Store
	Signer *TokenSigner
}

func CurrentUser(ctx context.Context) (domain.User, bool) {
	u, ok := ctx.Value(userCtxKey).(domain.User)
	return u, ok
}

func CurrentOrgRole(ctx context.Context) (domain.OrgRole, bool) {
	r, ok := ctx.Value(roleCtxKey).(domain.OrgRole)
	return r, ok
}

func CurrentProject(ctx context.Context) (domain.Project, bool) {
	p, ok := ctx.Value(projectCtxKey).(domain.Project)
	return p, ok
}

// CurrentTokenScopes returns the scopes attached to a PAT-authenticated request.
// ok is false for JWT-authenticated sessions (which retain full role-based access).
func CurrentTokenScopes(ctx context.Context) ([]string, bool) {
	s, ok := ctx.Value(tokenScopesCtxKey).([]string)
	return s, ok
}

// RequireScope explicitly checks that a PAT-authenticated request grants the required scope.
// JWT sessions bypass PAT scope restrictions and rely on RBAC roles.
func (g *Guard) RequireScope(requiredScope string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if scopes, isPAT := CurrentTokenScopes(r.Context()); isPAT {
			if !HasScope(scopes, requiredScope) {
				httputil.WriteError(w, r, http.StatusForbidden, "insufficient_token_scope",
					"personal access token lacks required scope: "+requiredScope,
					map[string]any{"required_scope": requiredScope, "token_scopes": scopes},
				)
				return
			}
		}
		next(w, r)
	}
}

func (g *Guard) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		var rawToken string
		if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			rawToken = strings.TrimSpace(authHeader[7:])
		} else if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/logs/stream") {
			rawToken = strings.TrimSpace(r.URL.Query().Get("token"))
		}
		if rawToken == "" {
			httputil.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "missing or invalid Authorization bearer token", nil)
			return
		}
		var userID string
		var patScopes []string
		var claimsIssuedAt int64
		isPAT := false
		if IsPAT(rawToken) {
			tok, err := g.Store.GetAPITokenByHash(r.Context(), HashPAT(rawToken))
			if err != nil {
				httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_token", "personal access token is invalid", nil)
				return
			}
			if tok.RevokedAt != nil {
				httputil.WriteError(w, r, http.StatusUnauthorized, "token_revoked", "personal access token has been revoked", nil)
				return
			}
			if tok.ExpiresAt != nil && time.Now().UTC().After(*tok.ExpiresAt) {
				httputil.WriteError(w, r, http.StatusUnauthorized, "token_expired", "personal access token has expired", nil)
				return
			}
			_ = g.Store.TouchAPIToken(r.Context(), tok.ID, time.Now().UTC())
			userID = tok.UserID
			patScopes = tok.Scopes
			isPAT = true
		} else {
			claims, err := g.Signer.Verify(rawToken)
			if err != nil {
				httputil.WriteError(w, r, http.StatusUnauthorized, "invalid_token", "bearer token is invalid or expired", nil)
				return
			}
			userID = claims.Sub
			claimsIssuedAt = claims.Iat
		}
		user, err := g.Store.GetUserByID(r.Context(), userID)
		if err != nil {
			httputil.WriteError(w, r, http.StatusUnauthorized, "user_not_found", "authenticated user no longer exists", nil)
			return
		}
		if !isPAT && user.SessionsValidAfter != nil && claimsIssuedAt > 0 && claimsIssuedAt < user.SessionsValidAfter.Unix() {
			httputil.WriteError(w, r, http.StatusUnauthorized, "session_revoked", "session was revoked; please sign in again", nil)
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, user)
		if isPAT {
			ctx = context.WithValue(ctx, tokenScopesCtxKey, patScopes)
			reqScope := RequiredScopeForRequest(r.Method, r.URL.Path)
			if !HasScope(patScopes, reqScope) {
				httputil.WriteError(w, r, http.StatusForbidden, "insufficient_token_scope",
					"personal access token lacks required scope: "+reqScope,
					map[string]any{"required_scope": reqScope, "token_scopes": patScopes},
				)
				return
			}
		}
		next(w, r.WithContext(ctx))
	}
}

func (g *Guard) RequireOrgRole(minRole domain.OrgRole, next http.HandlerFunc) http.HandlerFunc {
	return g.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		orgID := r.PathValue("orgId")
		if orgID == "" {
			httputil.WriteError(w, r, http.StatusBadRequest, "missing_org_id", "orgId path parameter is required", nil)
			return
		}
		user, _ := CurrentUser(r.Context())
		role, err := g.Store.GetOrgMemberRole(r.Context(), orgID, user.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				if _, orgErr := g.Store.GetOrg(r.Context(), orgID); errors.Is(orgErr, store.ErrNotFound) {
					httputil.WriteError(w, r, http.StatusNotFound, "org_not_found", "organization not found", nil)
					return
				}
				httputil.WriteError(w, r, http.StatusForbidden, "forbidden", "you are not a member of this organization", nil)
				return
			}
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to check organization membership", nil)
			return
		}
		if !role.AtLeast(minRole) {
			httputil.WriteError(w, r, http.StatusForbidden, "insufficient_role",
				"this action requires at least the "+string(minRole)+" role (your role: "+string(role)+")",
				map[string]string{"required_role": string(minRole), "current_role": string(role)},
			)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), roleCtxKey, role)))
	})
}

func (g *Guard) RequireProjectRole(minRole domain.OrgRole, next http.HandlerFunc) http.HandlerFunc {
	return g.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		projectID := r.PathValue("projectId")
		if projectID == "" {
			httputil.WriteError(w, r, http.StatusBadRequest, "missing_project_id", "projectId path parameter is required", nil)
			return
		}
		project, err := g.Store.GetProject(r.Context(), projectID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found", nil)
				return
			}
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load project", nil)
			return
		}
		if pathOrgID := r.PathValue("orgId"); pathOrgID != "" && project.OrgID != pathOrgID {
			httputil.WriteError(w, r, http.StatusNotFound, "project_not_found", "project not found in this organization", nil)
			return
		}
		user, _ := CurrentUser(r.Context())
		role, err := g.Store.GetOrgMemberRole(r.Context(), project.OrgID, user.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				httputil.WriteError(w, r, http.StatusForbidden, "forbidden", "you do not have access to this project's organization", nil)
				return
			}
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to check project membership", nil)
			return
		}
		if !role.AtLeast(minRole) {
			httputil.WriteError(w, r, http.StatusForbidden, "insufficient_role",
				"this action requires at least the "+string(minRole)+" role (your role: "+string(role)+")",
				map[string]string{"required_role": string(minRole), "current_role": string(role)},
			)
			return
		}
		ctx := context.WithValue(r.Context(), roleCtxKey, role)
		ctx = context.WithValue(ctx, projectCtxKey, project)
		next(w, r.WithContext(ctx))
	})
}

// RequireAnyOrgRole ensures the authenticated user holds at least minRole in at least one organization.
func (g *Guard) RequireAnyOrgRole(minRole domain.OrgRole, next http.HandlerFunc) http.HandlerFunc {
	return g.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		user, _ := CurrentUser(r.Context())
		orgs, err := g.Store.ListOrgsForUser(r.Context(), user.ID)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to check organization memberships", nil)
			return
		}
		var best domain.OrgRole
		for _, org := range orgs {
			role, rerr := g.Store.GetOrgMemberRole(r.Context(), org.ID, user.ID)
			if rerr != nil {
				continue
			}
			if role.AtLeast(minRole) {
				next(w, r.WithContext(context.WithValue(r.Context(), roleCtxKey, role)))
				return
			}
			if best == "" || role.AtLeast(best) {
				best = role
			}
		}
		httputil.WriteError(w, r, http.StatusForbidden, "insufficient_role",
			"this action requires at least the "+string(minRole)+" role",
			map[string]string{"required_role": string(minRole), "current_role": string(best)},
		)
	})
}
