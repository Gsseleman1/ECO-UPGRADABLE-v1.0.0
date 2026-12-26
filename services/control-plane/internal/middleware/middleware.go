package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/httputil"
)

const (
	DefaultMaxBodyBytes int64 = 2 << 20  // 2 MB default for standard JSON API routes
	UploadMaxBodyBytes  int64 = 25 << 20 // 25 MB for deployment bundle / storage upload routes
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			buf := make([]byte, 8)
			_, _ = rand.Read(buf)
			id = "req_" + hex.EncodeToString(buf)
		}
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), httputil.RequestIDKey, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// isPublicSDKPath reports whether a request targets a public edge/SDK endpoint
// designed to be called directly from customer-hosted web apps on any origin.
func isPublicSDKPath(path string) bool {
	if strings.Contains(path, "/analytics/collect") || strings.Contains(path, "/analytics/beacon.js") {
		return true
	}
	for _, prefix := range []string{
		"/api/v1/baas/",
		"/api/v1/flags/",
		"/api/v1/waf/",
		"/api/v1/ai/",
		"/api/v1/messaging/",
		"/api/v1/storage/",
		"/api/v1/img/",
	} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func CORS(allowedOrigins []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			isPublicSDK := isPublicSDKPath(r.URL.Path)
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if isPublicSDK {
				w.Header().Set("Access-Control-Allow-Origin", "*")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-Id, apikey, X-API-Key, X-PopDeploy-Key, CF-IPCountry, x-popdeploy-simulate-fail")
				w.Header().Set("Access-Control-Expose-Headers", "ETag, Cache-Control, X-PopDeploy-Manifest-Cache, X-PopDeploy-Cache, X-PopDeploy-Provider, X-PopDeploy-Fallback, X-PopDeploy-Cost-USD, X-PopDeploy-Image-Cache, X-PopDeploy-Original-Bytes, X-PopDeploy-Transformed-Bytes, X-PopDeploy-Width, X-PopDeploy-Height")
			} else {
				if origin != "" {
					w.Header().Set("Vary", "Origin")
					if slices.Contains(allowedOrigins, origin) {
						w.Header().Set("Access-Control-Allow-Origin", origin)
					} else if slices.Contains(allowedOrigins, "*") {
						// Never combine wildcard with Allow-Credentials.
						w.Header().Set("Access-Control-Allow-Origin", "*")
					}
				}
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-Id, apikey, X-API-Key")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "86400")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// MaxBodySize enforces global request body caps to defend against memory-exhaustion DoS.
func MaxBodySize(defaultMax, uploadMax int64) func(http.Handler) http.Handler {
	if defaultMax <= 0 {
		defaultMax = DefaultMaxBodyBytes
	}
	if uploadMax <= 0 {
		uploadMax = UploadMaxBodyBytes
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body == nil || r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			limit := defaultMax
			p := r.URL.Path
			if strings.Contains(p, "/bundles") || strings.Contains(p, "/objects") || strings.Contains(p, "/signed-upload/") {
				limit = uploadMax
			}
			cl := r.ContentLength
			if cl < 0 {
				if raw := strings.TrimSpace(r.Header.Get("Content-Length")); raw != "" {
					if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
						cl = parsed
					}
				}
			}
			if cl > limit {
				httputil.WriteError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds maximum allowed size", map[string]any{
					"max_bytes": limit,
				})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}

func Logger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			logger.Info("http_request",
				"request_id", httputil.RequestID(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}

func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error("panic_recovered",
						"request_id", httputil.RequestID(r.Context()),
						"panic", rec,
						"stack", string(debug.Stack()),
					)
					httputil.WriteError(w, r, http.StatusInternalServerError, "internal_error", "an unexpected error occurred", nil)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets strict HTTP hardening headers on every API response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}
