package storage

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// SigV4Signer produces AWS Signature Version 4 query-signed ("presigned") URLs
// exactly as the S3-compatible R2 endpoint expects them. R2 uses region "auto".
type SigV4Signer struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Region    string
}

func NewSigV4Signer(endpoint, accessKey, secretKey string) *SigV4Signer {
	if accessKey == "" {
		accessKey = "ECOLOCALSTUBACCESSKEY"
	}
	if secretKey == "" {
		secretKey = "eco-local-stub-secret-key"
	}
	return &SigV4Signer{
		Endpoint:  strings.TrimRight(endpoint, "/"),
		AccessKey: accessKey,
		SecretKey: secretKey,
		Region:    "auto",
	}
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sha256Hex(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

// awsURIEncode encodes per RFC 3986 as required by SigV4. Slashes are preserved
// for path segments when encodeSlash is false.
func awsURIEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Presign returns a SigV4 presigned URL for method (GET or PUT).
// Presign generates a SigV4 query-presigned URL without extra query parameters.
func (s *SigV4Signer) Presign(method, bucket, key string, ttl time.Duration, now time.Time) PresignedRequest {
	return s.PresignWithQuery(method, bucket, key, nil, ttl, now)
}

// PresignWithQuery generates a SigV4 query-presigned URL that includes extraQuery
// (e.g. list-type=2, prefix=..., cors=, uploads=, uploadId=...) inside the signed
// canonical query string so Cloudflare R2 / S3 accepts the signature.
func (s *SigV4Signer) PresignWithQuery(method, bucket, key string, extraQuery url.Values, ttl time.Duration, now time.Time) PresignedRequest {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	if ttl > 7*24*time.Hour {
		ttl = 7 * 24 * time.Hour
	}
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := dateStamp + "/" + s.Region + "/s3/aws4_request"

	u, err := url.Parse(s.Endpoint)
	host := s.Endpoint
	scheme := "https"
	if err == nil && u.Host != "" {
		host = u.Host
		scheme = u.Scheme
	}
	canonicalURI := "/" + awsURIEncode(bucket, true) + "/" + awsURIEncode(strings.TrimPrefix(key, "/"), false)
	if bucket == "" {
		// Virtual-hosted-style endpoints carry the bucket in the host; avoid "//key".
		canonicalURI = "/" + awsURIEncode(strings.TrimPrefix(key, "/"), false)
	}

	params := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    s.AccessKey + "/" + scope,
		"X-Amz-Date":          amzDate,
		"X-Amz-Expires":       fmt.Sprintf("%d", int(ttl.Seconds())),
		"X-Amz-SignedHeaders": "host",
	}
	type kv struct{ k, v string }
	pairs := make([]kv, 0, len(params)+len(extraQuery))
	for k, v := range params {
		pairs = append(pairs, kv{awsURIEncode(k, true), awsURIEncode(v, true)})
	}
	for k, vals := range extraQuery {
		ek := awsURIEncode(k, true)
		if len(vals) == 0 {
			pairs = append(pairs, kv{ek, ""})
			continue
		}
		for _, v := range vals {
			pairs = append(pairs, kv{ek, awsURIEncode(v, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k == pairs[j].k {
			return pairs[i].v < pairs[j].v
		}
		return pairs[i].k < pairs[j].k
	})
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, p.k+"="+p.v)
	}
	canonicalQuery := strings.Join(parts, "&")

	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		canonicalQuery,
		"host:" + host + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex(canonicalRequest),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.Region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	return PresignedRequest{
		URL:           scheme + "://" + host + canonicalURI + "?" + canonicalQuery + "&X-Amz-Signature=" + signature,
		Method:        method,
		ExpiresAt:     now.Add(ttl),
		SignedHeaders: "host",
	}
}
