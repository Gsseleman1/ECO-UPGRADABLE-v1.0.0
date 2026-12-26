package mediaopt

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// unsafeImagePath rejects path traversal, NUL bytes, backslashes, leading slashes and
// encoded traversal sequences in bucket/object key path segments.
func unsafeImagePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.ContainsRune(p, 0) {
		return true
	}
	candidates := []string{p}
	if dec, err := url.PathUnescape(p); err == nil && dec != p {
		candidates = append(candidates, dec)
	}
	for _, c := range candidates {
		if strings.ContainsRune(c, 0) || strings.Contains(c, "\\") || strings.HasPrefix(c, "/") {
			return true
		}
		for _, seg := range strings.Split(c, "/") {
			if seg == ".." || seg == "." {
				return true
			}
		}
	}
	low := strings.ToLower(p)
	return strings.Contains(low, "%2e%2e") || strings.Contains(low, "%00") || strings.Contains(low, "%2f") || strings.Contains(low, "%5c")
}

// bucketExplicitlyPublic reports whether the project bucket is registered with public_access=true.
// Buckets that are not registered are treated as private.
func (h *Handler) bucketExplicitlyPublic(r *http.Request, projectID, bucket string) bool {
	if h.Store == nil {
		return false
	}
	buckets, err := h.Store.ListBuckets(r.Context(), projectID)
	if err != nil {
		return false
	}
	for _, b := range buckets {
		if b.Name == bucket && b.ProjectID == projectID {
			return b.PublicAccess
		}
	}
	return false
}

// authorizeImageAccess enforces Upgrade 36 image endpoint security:
//   - a presented signed token (?token= or ?sig=) must be a valid, unexpired download token
//     bound to this project, bucket and object key;
//   - without a token, the object is served only when its bucket is explicitly public.
//
// Returns status 0 when access is allowed.
func (h *Handler) authorizeImageAccess(r *http.Request, projectID, bucket, key string) (int, string, string) {
	q := r.URL.Query()
	tok := strings.TrimSpace(q.Get("token"))
	if tok == "" {
		tok = strings.TrimSpace(q.Get("sig"))
	}
	_, tokenPresented := q["token"]
	if !tokenPresented {
		_, tokenPresented = q["sig"]
	}
	if tok != "" || tokenPresented {
		if tok == "" || h.Signed == nil {
			return http.StatusUnauthorized, "invalid_signed_token", "signed image token is missing or invalid"
		}
		rec, err := h.Signed.Verify(r.Context(), projectID, "download", tok)
		if err != nil {
			if errors.Is(err, ErrTokenExpired) {
				return http.StatusUnauthorized, "signed_token_expired", "signed image token has expired"
			}
			return http.StatusUnauthorized, "invalid_signed_token", "signed image token is invalid"
		}
		if rec.BucketName != bucket || strings.TrimLeft(rec.ObjectKey, "/") != key {
			return http.StatusForbidden, "signed_token_scope_mismatch", "signed image token is not valid for this bucket/object"
		}
		return 0, "", ""
	}
	if h.bucketExplicitlyPublic(r, projectID, bucket) {
		return 0, "", ""
	}
	return http.StatusForbidden, "signed_token_required", "this object is private; a valid signed token is required"
}
