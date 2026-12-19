package envvars

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/httputil"
	"github.com/eco-upgradable/control-plane/internal/identity"
	"github.com/eco-upgradable/control-plane/internal/store"
)

// MaskedValue is returned instead of plaintext for secret variables.
const MaskedValue = "••••••••"

var keyRe = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

type Handler struct {
	Store  store.Store
	Cipher Cipher
	// Batch 6: per-(user, project) sliding-window limiter for secret reveals.
	RevealLimiter *RevealLimiter
}

func (h *Handler) ring() *KeyRing {
	if kr, ok := h.Cipher.(*KeyRing); ok {
		return kr
	}
	return WrapCipher(h.Cipher)
}

func (h *Handler) decrypt(v domain.EnvVar) (string, error) {
	return h.ring().DecryptWithVersion(v.EncryptedValue, v.KeyVersion)
}

// EnvVarView is the API representation. Secret plaintext is never included here.
type EnvVarView struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	Key         string `json:"key"`
	Value       string `json:"value"`
	HasValue    bool   `json:"has_value"`
	Masked      bool   `json:"masked"`
	KeyVersion  string `json:"key_version"`
	Environment string `json:"environment"`
	IsSecret    bool   `json:"is_secret"`
	Description string `json:"description"`
	CreatedBy   string `json:"created_by"`
	UpdatedBy   string `json:"updated_by"`
	CreatedAt   any    `json:"created_at"`
	UpdatedAt   any    `json:"updated_at"`
}

func (h *Handler) view(v domain.EnvVar) EnvVarView {
	out := EnvVarView{
		ID: v.ID, ProjectID: v.ProjectID, Key: v.Key, HasValue: v.EncryptedValue != "", KeyVersion: v.KeyVersion,
		Environment: v.Environment, IsSecret: v.IsSecret, Description: v.Description, CreatedBy: v.CreatedBy,
		UpdatedBy: v.UpdatedBy, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.IsSecret {
		out.Value = MaskedValue
		out.Masked = true
		return out
	}
	plain, err := h.decrypt(v)
	if err != nil {
		out.Value = ""
		out.Masked = true
		return out
	}
	out.Value = plain
	return out
}

func validEnvironment(env string) bool {
	return env == "production" || env == "preview" || env == "development"
}

func normalizeEnvironment(env string) string {
	env = strings.ToLower(strings.TrimSpace(env))
	if env == "" {
		return "production"
	}
	return env
}

func (h *Handler) audit(r *http.Request, project domain.Project, action string, v domain.EnvVar, extra map[string]any) {
	actor, _ := identity.CurrentUser(r.Context())
	meta := map[string]any{"key": v.Key, "environment": v.Environment, "is_secret": v.IsSecret, "project_id": project.ID}
	for k, val := range extra {
		meta[k] = val
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: action, ResourceType: "env_var", ResourceID: v.ID,
		Summary:  action + ": " + v.Key + " (" + v.Environment + ") by " + actor.Email,
		Metadata: meta,
	})
}

// List: GET /api/v1/projects/{projectId}/env-vars?environment=production|preview|development|all
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	env := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("environment")))
	if env == "all" {
		env = ""
	}
	if env != "" && !validEnvironment(env) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_environment", "environment must be production, preview, development, or all", nil)
		return
	}
	vars, err := h.Store.ListEnvVars(r.Context(), project.ID, env)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list environment variables", nil)
		return
	}
	views := make([]EnvVarView, 0, len(vars))
	for _, v := range vars {
		views = append(views, h.view(v))
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"env_vars": views, "environment": env, "encryption": map[string]any{"algorithm": "AES-256-GCM", "key_version": h.Cipher.KeyVersion()},
	})
}

type envVarRequest struct {
	Key         string  `json:"key"`
	Value       *string `json:"value"`
	Environment string  `json:"environment"`
	IsSecret    *bool   `json:"is_secret"`
	Description *string `json:"description"`
}

// Upsert: POST /api/v1/projects/{projectId}/env-vars (create or update by environment+key)
func (h *Handler) Upsert(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	var req envVarRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	key := strings.TrimSpace(req.Key)
	if !keyRe.MatchString(key) || len(key) > 128 {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_key", "key must match ^[A-Za-z_][A-Za-z0-9_]*$ and be at most 128 characters", nil)
		return
	}
	env := normalizeEnvironment(req.Environment)
	if !validEnvironment(env) {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_environment", "environment must be production, preview, or development", nil)
		return
	}
	if req.Value == nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "missing_value", "value is required", nil)
		return
	}
	if len(*req.Value) > 64*1024 {
		httputil.WriteError(w, r, http.StatusBadRequest, "value_too_large", "value must be at most 64 KiB", nil)
		return
	}
	enc, err := h.Cipher.Encrypt(*req.Value)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "encryption_error", "failed to encrypt value", nil)
		return
	}
	isSecret := true
	if req.IsSecret != nil {
		isSecret = *req.IsSecret
	}
	desc := ""
	if req.Description != nil {
		desc = strings.TrimSpace(*req.Description)
	}

	existing, err := h.Store.FindEnvVar(r.Context(), project.ID, env, key)
	if err == nil {
		existing.EncryptedValue = enc
		existing.KeyVersion = h.Cipher.KeyVersion()
		existing.UpdatedBy = actor.ID
		if req.IsSecret != nil {
			existing.IsSecret = isSecret
		}
		if req.Description != nil {
			existing.Description = desc
		}
		saved, err := h.Store.UpdateEnvVar(r.Context(), existing)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update environment variable", nil)
			return
		}
		h.audit(r, project, "env_var.updated", saved, map[string]any{"upsert": true})
		httputil.WriteJSON(w, http.StatusOK, h.view(saved))
		return
	}
	if !errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to look up environment variable", nil)
		return
	}
	created, err := h.Store.CreateEnvVar(r.Context(), domain.EnvVar{
		ProjectID: project.ID, Key: key, EncryptedValue: enc, KeyVersion: h.Cipher.KeyVersion(), Environment: env,
		IsSecret: isSecret, Description: desc, CreatedBy: actor.ID, UpdatedBy: actor.ID,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			httputil.WriteError(w, r, http.StatusConflict, "env_var_exists", "an environment variable with that key already exists in this environment", nil)
			return
		}
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to create environment variable", nil)
		return
	}
	h.audit(r, project, "env_var.created", created, nil)
	httputil.WriteJSON(w, http.StatusCreated, h.view(created))
}

func (h *Handler) load(w http.ResponseWriter, r *http.Request, projectID string) (domain.EnvVar, bool) {
	v, err := h.Store.GetEnvVar(r.Context(), projectID, r.PathValue("envVarId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httputil.WriteError(w, r, http.StatusNotFound, "env_var_not_found", "environment variable not found", nil)
		} else {
			httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to load environment variable", nil)
		}
		return v, false
	}
	return v, true
}

// Update: PATCH /api/v1/projects/{projectId}/env-vars/{envVarId}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	v, ok := h.load(w, r, project.ID)
	if !ok {
		return
	}
	var req envVarRequest
	if err := httputil.DecodeJSON(r, &req); err != nil {
		httputil.WriteError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body: "+err.Error(), nil)
		return
	}
	changed := []string{}
	if req.Value != nil {
		if len(*req.Value) > 64*1024 {
			httputil.WriteError(w, r, http.StatusBadRequest, "value_too_large", "value must be at most 64 KiB", nil)
			return
		}
		enc, err := h.Cipher.Encrypt(*req.Value)
		if err != nil {
			httputil.WriteError(w, r, http.StatusInternalServerError, "encryption_error", "failed to encrypt value", nil)
			return
		}
		v.EncryptedValue = enc
		v.KeyVersion = h.Cipher.KeyVersion()
		changed = append(changed, "value")
	}
	if req.IsSecret != nil {
		v.IsSecret = *req.IsSecret
		changed = append(changed, "is_secret")
	}
	if req.Description != nil {
		v.Description = strings.TrimSpace(*req.Description)
		changed = append(changed, "description")
	}
	if len(changed) == 0 {
		httputil.WriteError(w, r, http.StatusBadRequest, "nothing_to_update", "provide at least one of value, is_secret, description", nil)
		return
	}
	v.UpdatedBy = actor.ID
	saved, err := h.Store.UpdateEnvVar(r.Context(), v)
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to update environment variable", nil)
		return
	}
	h.audit(r, project, "env_var.updated", saved, map[string]any{"changed": changed})
	httputil.WriteJSON(w, http.StatusOK, h.view(saved))
}

// Delete: DELETE /api/v1/projects/{projectId}/env-vars/{envVarId}
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	v, ok := h.load(w, r, project.ID)
	if !ok {
		return
	}
	if err := h.Store.DeleteEnvVar(r.Context(), project.ID, v.ID); err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to delete environment variable", nil)
		return
	}
	h.audit(r, project, "env_var.deleted", v, nil)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "env_var_id": v.ID, "key": v.Key})
}

// Reveal: POST /api/v1/projects/{projectId}/env-vars/{envVarId}/reveal (admin+)
// Every attempt is audited: allowed reveals, rate-limited attempts and failures.
func (h *Handler) Reveal(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	role, _ := identity.CurrentOrgRole(r.Context())
	if !role.AtLeast(domain.RoleAdmin) {
		h.auditRevealDenied(r, project, r.PathValue("envVarId"), "insufficient_role")
		httputil.WriteError(w, r, http.StatusForbidden, "insufficient_role",
			"this action requires at least the admin role (your role: "+string(role)+")",
			map[string]string{"required_role": string(domain.RoleAdmin), "current_role": string(role)})
		return
	}
	v, ok := h.load(w, r, project.ID)
	if !ok {
		h.auditRevealDenied(r, project, r.PathValue("envVarId"), "not_found")
		return
	}
	if allowed, retry := h.RevealLimiter.Allow(actor.ID, project.ID); !allowed {
		secs := int((retry + time.Second - 1) / time.Second)
		h.audit(r, project, "env_var.reveal_denied", v, map[string]any{"reason": "rate_limit_exceeded", "retry_after_seconds": secs, "limit_per_minute": h.RevealLimiter.Limit()})
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		httputil.WriteError(w, r, http.StatusTooManyRequests, "rate_limit_exceeded",
			fmt.Sprintf("secret reveal rate limit exceeded (%d per minute per user and project); retry in %ds", h.RevealLimiter.Limit(), secs), nil)
		return
	}
	plain, err := h.decrypt(v)
	if err != nil {
		h.audit(r, project, "env_var.reveal_denied", v, map[string]any{"reason": "decryption_error", "key_version": v.KeyVersion})
		httputil.WriteError(w, r, http.StatusInternalServerError, "decryption_error", "failed to decrypt value: "+err.Error(), nil)
		return
	}
	h.audit(r, project, "env_var.revealed", v, map[string]any{"key_version": v.KeyVersion, "outcome": "allowed"})
	w.Header().Set("Cache-Control", "no-store")
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"id": v.ID, "key": v.Key, "environment": v.Environment, "is_secret": v.IsSecret, "value": plain, "key_version": v.KeyVersion,
	})
}

func (h *Handler) auditRevealDenied(r *http.Request, project domain.Project, envVarID, reason string) {
	actor, _ := identity.CurrentUser(r.Context())
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: "env_var.reveal_denied", ResourceType: "env_var", ResourceID: envVarID,
		Summary:  "env_var.reveal_denied: " + envVarID + " (" + reason + ") by " + actor.Email,
		Metadata: map[string]any{"project_id": project.ID, "reason": reason},
	})
}

// Rotate: POST /api/v1/projects/{projectId}/env-vars/rotate (admin+)
// Re-encrypts every env var whose key_version differs from the primary key.
func (h *Handler) Rotate(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	actor, _ := identity.CurrentUser(r.Context())
	ring := h.ring()
	primary := ring.PrimaryKeyVersion()
	vars, err := h.Store.ListEnvVars(r.Context(), project.ID, "")
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list environment variables", nil)
		return
	}
	rotated, current, failed := 0, 0, []string{}
	fromVersions := map[string]int{}
	for _, v := range vars {
		if v.KeyVersion == primary {
			current++
			continue
		}
		plain, derr := ring.DecryptWithVersion(v.EncryptedValue, v.KeyVersion)
		if derr != nil {
			failed = append(failed, v.ID)
			continue
		}
		ct, version, eerr := ring.EncryptWithVersion(plain)
		if eerr != nil {
			failed = append(failed, v.ID)
			continue
		}
		fromVersions[v.KeyVersion]++
		v.EncryptedValue = ct
		v.KeyVersion = version
		v.UpdatedBy = actor.ID
		if _, uerr := h.Store.UpdateEnvVar(r.Context(), v); uerr != nil {
			failed = append(failed, v.ID)
			continue
		}
		rotated++
	}
	_ = h.Store.AppendAuditLog(r.Context(), domain.AuditLog{
		OrgID: project.OrgID, ProjectID: project.ID, ActorID: actor.ID, Action: "env_var.keys_rotated", ResourceType: "project", ResourceID: project.ID,
		Summary: fmt.Sprintf("env_var.keys_rotated: %d re-encrypted onto %s by %s", rotated, primary, actor.Email),
		Metadata: map[string]any{"project_id": project.ID, "primary_key_version": primary, "rotated_count": rotated,
			"already_current_count": current, "failed_count": len(failed), "from_versions": fromVersions},
	})
	_, _ = h.Store.RecordUsageEvent(r.Context(), domain.UsageEvent{
		OrgID: project.OrgID, ProjectID: project.ID, Meter: "env.keys_rotated", Quantity: 1, Unit: "count",
		Metadata: map[string]any{"rotated_count": rotated, "primary_key_version": primary},
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID, "rotated_count": rotated, "already_current_count": current,
		"primary_key_version": primary, "failed_ids": failed,
	})
}

// KeyStatus: GET /api/v1/projects/{projectId}/env-vars/key-status (admin+)
func (h *Handler) KeyStatus(w http.ResponseWriter, r *http.Request) {
	project, _ := identity.CurrentProject(r.Context())
	ring := h.ring()
	vars, err := h.Store.ListEnvVars(r.Context(), project.ID, "")
	if err != nil {
		httputil.WriteError(w, r, http.StatusInternalServerError, "store_error", "failed to list environment variables", nil)
		return
	}
	counts := map[string]int{}
	for _, v := range ring.AvailableKeyVersions() {
		counts[v] = 0
	}
	pending := 0
	for _, v := range vars {
		counts[v.KeyVersion]++
		if v.KeyVersion != ring.PrimaryKeyVersion() {
			pending++
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"project_id": project.ID, "primary_key_version": ring.PrimaryKeyVersion(),
		"available_key_versions": ring.AvailableKeyVersions(), "counts_by_key_version": counts,
		"total_env_vars": len(vars), "pending_rotation": pending, "algorithm": "AES-256-GCM",
	})
}
