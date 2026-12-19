package identity

import (
	"net/http"
	"strings"
)

// CanonicalScopes lists all supported Personal Access Token scopes.
var CanonicalScopes = []string{
	"*",
	"read:all",
	"read:projects",
	"write:deployments",
	"write:databases",
	"write:storage",
	"write:env",
	"admin:billing",
	"admin:security",
}

var canonicalScopeSet = func() map[string]bool {
	m := make(map[string]bool, len(CanonicalScopes))
	for _, s := range CanonicalScopes {
		m[s] = true
	}
	return m
}()

// NormalizeAndValidateScopes normalizes requested PAT scopes, defaulting empty to ["*"].
func NormalizeAndValidateScopes(raw []string) ([]string, string) {
	if len(raw) == 0 {
		return []string{"*"}, ""
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(strings.ToLower(item))
		if s == "" {
			continue
		}
		if !canonicalScopeSet[s] {
			return nil, s
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []string{"*"}, ""
	}
	return out, ""
}

// HasScope reports whether tokenScopes grants requiredScope.
func HasScope(tokenScopes []string, requiredScope string) bool {
	if len(tokenScopes) == 0 {
		// Backward compatibility for legacy tokens without scopes stored.
		return true
	}
	for _, s := range tokenScopes {
		if s == "*" || s == requiredScope {
			return true
		}
		if s == "read:all" && strings.HasPrefix(requiredScope, "read:") {
			return true
		}
	}
	return false
}

// RequiredScopeForRequest maps an HTTP method + API path to its required PAT scope.
func RequiredScopeForRequest(method, path string) string {
	m := strings.ToUpper(method)
	if m == http.MethodGet || m == http.MethodHead {
		if strings.Contains(path, "/sso") || strings.Contains(path, "/auth/tokens") {
			return "admin:security"
		}
		if strings.Contains(path, "/billing") {
			return "read:projects"
		}
		return "read:projects"
	}

	// Mutating methods (POST, PUT, PATCH, DELETE)
	switch {
	case strings.Contains(path, "/deployments"),
		strings.Contains(path, "/upgrades"),
		strings.Contains(path, "/git"):
		return "write:deployments"
	case strings.Contains(path, "/databases"):
		return "write:databases"
	case strings.Contains(path, "/storage"):
		return "write:storage"
	case strings.Contains(path, "/env-vars"):
		return "write:env"
	case strings.Contains(path, "/billing"):
		return "admin:billing"
	case strings.Contains(path, "/auth/tokens"),
		strings.Contains(path, "/auth/mfa"),
		strings.Contains(path, "/sso"),
		strings.Contains(path, "/members"),
		strings.Contains(path, "/webhooks"),
		strings.Contains(path, "/region-policy"),
		strings.Contains(path, "/cloudflare/verify"):
		return "admin:security"
	default:
		return "write:deployments"
	}
}
