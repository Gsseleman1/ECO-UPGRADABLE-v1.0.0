package storage

import (
	"context"
	"errors"
	"time"
)

// ErrR2CredentialsMissing is returned by CloudflareR2Client when live mode is
// selected but Cloudflare account or R2 S3 credentials are not configured.
var ErrR2CredentialsMissing = errors.New("cloudflare r2 credentials are not configured (set CLOUDFLARE_ACCOUNT_ID, R2_ACCESS_KEY_ID and R2_SECRET_ACCESS_KEY)")

// ErrR2BucketNotFound is returned by R2 clients when a bucket does not exist.
var ErrR2BucketNotFound = errors.New("r2 bucket not found")

// ErrR2ObjectNotFound is returned when an object key does not exist.
var ErrR2ObjectNotFound = errors.New("r2 object not found")

// CORSRule mirrors the S3/R2 CORS rule shape (PutBucketCors / GetBucketCors).
type CORSRule struct {
	ID             string   `json:"id,omitempty"`
	AllowedOrigins []string `json:"allowed_origins"`
	AllowedMethods []string `json:"allowed_methods"`
	AllowedHeaders []string `json:"allowed_headers,omitempty"`
	ExposeHeaders  []string `json:"expose_headers,omitempty"`
	MaxAgeSeconds  int      `json:"max_age_seconds,omitempty"`
}

// BucketSpec mirrors POST /accounts/{account_id}/r2/buckets.
type BucketSpec struct {
	Name         string `json:"name"`
	LocationHint string `json:"locationHint,omitempty"` // wnam, enam, weur, eeur, apac, oc
	StorageClass string `json:"storageClass,omitempty"` // Standard | InfrequentAccess
	Jurisdiction string `json:"jurisdiction,omitempty"` // default | eu | fedramp
}

// BucketInfo mirrors the Cloudflare R2 bucket resource.
type BucketInfo struct {
	Name         string    `json:"name"`
	Location     string    `json:"location,omitempty"`
	StorageClass string    `json:"storage_class"`
	Jurisdiction string    `json:"jurisdiction"`
	CreationDate time.Time `json:"creation_date"`
}

// PublicAccessConfig describes the managed r2.dev domain and custom domain bindings.
type PublicAccessConfig struct {
	R2DevEnabled  bool      `json:"r2_dev_enabled"`
	R2DevDomain   string    `json:"r2_dev_domain,omitempty"`
	CustomDomains []string  `json:"custom_domains"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// BucketUsage mirrors GET /accounts/{account_id}/r2/buckets/{bucket_name}/usage.
type BucketUsage struct {
	BucketName    string    `json:"bucket_name"`
	ObjectCount   int64     `json:"object_count"`
	PayloadBytes  int64     `json:"payload_bytes"`
	MetadataBytes int64     `json:"metadata_bytes"`
	StorageClass  string    `json:"storage_class"`
	ClassAOpsEst  int64     `json:"class_a_ops_estimate"`
	ClassBOpsEst  int64     `json:"class_b_ops_estimate"`
	MeasuredAt    time.Time `json:"measured_at"`
}

// ListObjectsInput mirrors S3 ListObjectsV2 parameters.
type ListObjectsInput struct {
	Prefix            string
	Delimiter         string
	ContinuationToken string
	MaxKeys           int
}

// ObjectSummary is one entry of a ListObjectsV2 response.
type ObjectSummary struct {
	Key          string    `json:"key"`
	Size         int64     `json:"size"`
	ETag         string    `json:"etag"`
	StorageClass string    `json:"storage_class"`
	LastModified time.Time `json:"last_modified"`
}

// ListObjectsOutput mirrors the S3 ListObjectsV2 response.
type ListObjectsOutput struct {
	Name                  string          `json:"name"`
	Prefix                string          `json:"prefix"`
	Delimiter             string          `json:"delimiter,omitempty"`
	KeyCount              int             `json:"key_count"`
	MaxKeys               int             `json:"max_keys"`
	IsTruncated           bool            `json:"is_truncated"`
	Contents              []ObjectSummary `json:"contents"`
	CommonPrefixes        []string        `json:"common_prefixes"`
	NextContinuationToken string          `json:"next_continuation_token,omitempty"`
}

// ObjectHead mirrors the S3 HeadObject response headers.
type ObjectHead struct {
	Key           string            `json:"key"`
	ContentLength int64             `json:"content_length"`
	ContentType   string            `json:"content_type"`
	ETag          string            `json:"etag"`
	LastModified  time.Time         `json:"last_modified"`
	Metadata      map[string]string `json:"metadata"`
}

// PresignedRequest is a SigV4 query-signed URL.
type PresignedRequest struct {
	URL           string            `json:"url"`
	Method        string            `json:"method"`
	Headers       map[string]string `json:"headers,omitempty"`
	ExpiresAt     time.Time         `json:"expires_at"`
	SignedHeaders string            `json:"signed_headers"`
}

// MultipartUpload mirrors CreateMultipartUpload.
type MultipartUpload struct {
	Bucket    string    `json:"bucket"`
	Key       string    `json:"key"`
	UploadID  string    `json:"upload_id"`
	Initiated time.Time `json:"initiated"`
}

// CompletedPart is one part in CompleteMultipartUpload.
type CompletedPart struct {
	PartNumber int    `json:"part_number"`
	ETag       string `json:"etag"`
}

// R2Client is the full Cloudflare R2 surface used by the control plane:
// account-level REST operations plus S3-compatible data-plane operations.
type R2Client interface {
	Mode() string

	// Control plane (Cloudflare REST API: /accounts/{account_id}/r2/buckets)
	CreateBucket(ctx context.Context, spec BucketSpec) (BucketInfo, error)
	GetBucket(ctx context.Context, name string) (BucketInfo, error)
	ListBuckets(ctx context.Context) ([]BucketInfo, error)
	DeleteBucket(ctx context.Context, name string) error
	GetBucketCORS(ctx context.Context, name string) ([]CORSRule, error)
	UpdateBucketCORS(ctx context.Context, name string, rules []CORSRule) ([]CORSRule, error)
	GetBucketPublicAccess(ctx context.Context, name string) (PublicAccessConfig, error)
	UpdateBucketPublicAccess(ctx context.Context, name string, cfg PublicAccessConfig) (PublicAccessConfig, error)
	GetBucketUsage(ctx context.Context, name string) (BucketUsage, error)

	// Data plane (S3-compatible API)
	ListObjectsV2(ctx context.Context, bucket string, in ListObjectsInput) (ListObjectsOutput, error)
	HeadObject(ctx context.Context, bucket, key string) (ObjectHead, error)
	DeleteObject(ctx context.Context, bucket, key string) error
	DeleteObjects(ctx context.Context, bucket string, keys []string) (deleted []string, failed []string, err error)
	PresignPutObject(ctx context.Context, bucket, key, contentType string, ttl time.Duration) (PresignedRequest, error)
	PresignGetObject(ctx context.Context, bucket, key string, ttl time.Duration) (PresignedRequest, error)
	CreateMultipartUpload(ctx context.Context, bucket, key, contentType string) (MultipartUpload, error)
	CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []CompletedPart) (ObjectHead, error)
	AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) error
}

// R2Adapter is kept for backward compatibility with Batch 1 call sites.
type R2Adapter interface {
	PresignPutObject(bucketName, objectKey, contentType string, ttl time.Duration) (uploadURL string, expiresAt time.Time, etag string)
}
