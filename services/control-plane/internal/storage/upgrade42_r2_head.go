package storage

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrR2AccessDenied is returned when Cloudflare R2 rejects a signed S3 request
// with 401/403 (AccessDenied, SignatureDoesNotMatch, InvalidAccessKeyId or an
// expired presigned request). It is never treated as success or as "not found".
var ErrR2AccessDenied = errors.New("cloudflare r2 rejected the signed request (check that R2_ACCESS_KEY_ID / R2_SECRET_ACCESS_KEY are valid R2 S3 credentials with Object Read & Write permission)")

// headStatusError maps an S3 HeadObject HTTP status to an R2 client error.
// HEAD responses carry no XML body, so the status code is the only signal:
//   - 2xx: object exists
//   - 404: object (or bucket) does not exist
//   - 401/403: credentials/permission/signature problem
//   - anything else: upstream failure
func headStatusError(status int) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == http.StatusNotFound:
		return ErrR2ObjectNotFound
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%w: HeadObject returned %d", ErrR2AccessDenied, status)
	default:
		return fmt.Errorf("cloudflare r2 HeadObject returned %d", status)
	}
}
