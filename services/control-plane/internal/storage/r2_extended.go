package storage

import (
	"context"
	"time"
)

// ---------------------------------------------------------------------------
// Batch 6: lifecycle rules, custom domains, metrics, direct object I/O, UploadPart.
// ---------------------------------------------------------------------------

// LifecycleRule mirrors a Cloudflare R2 bucket lifecycle rule.
type LifecycleRule struct {
	ID                               string `json:"id"`
	Enabled                          bool   `json:"enabled"`
	Prefix                           string `json:"prefix,omitempty"`
	ExpireDays                       int    `json:"expire_days,omitempty"`                     // delete objects N days after creation
	AbortMultipartDays               int    `json:"abort_incomplete_multipart_days,omitempty"` // abort incomplete multipart uploads after N days
	TransitionToInfrequentAccessDays int    `json:"transition_to_ia_days,omitempty"`           // move objects to Infrequent Access
}

// CustomDomain mirrors POST /accounts/{account_id}/r2/buckets/{bucket_name}/domains/custom.
type CustomDomain struct {
	Domain  string `json:"domain"`
	ZoneID  string `json:"zone_id,omitempty"`
	Enabled bool   `json:"enabled"`
	Status  string `json:"status"` // initializing | pending | active | deactivated
	MinTLS  string `json:"min_tls,omitempty"`
}

// BucketMetrics mirrors the R2 analytics shape (storage by class + class A/B operations).
type BucketMetrics struct {
	BucketName string `json:"bucket_name"`
	Storage    struct {
		StandardObjects         int64 `json:"standard_objects"`
		StandardPayloadBytes    int64 `json:"standard_payload_bytes"`
		StandardMetadataBytes   int64 `json:"standard_metadata_bytes"`
		InfrequentAccessObjects int64 `json:"infrequent_access_objects"`
		InfrequentAccessBytes   int64 `json:"infrequent_access_bytes"`
	} `json:"storage"`
	Operations struct {
		ClassA map[string]int64 `json:"class_a"` // ListBuckets, PutObject, CopyObject, CompleteMultipartUpload, lifecycle...
		ClassB map[string]int64 `json:"class_b"` // HeadBucket, HeadObject, GetObject, UsageSummary...
		Free   map[string]int64 `json:"free"`    // DeleteObject, DeleteBucket, AbortMultipartUpload
	} `json:"operations"`
	IncompleteMultipartUploads int64     `json:"incomplete_multipart_uploads"`
	MeasuredAt                 time.Time `json:"measured_at"`
}

// PutObjectInput mirrors S3 PutObject.
type PutObjectInput struct {
	Key          string
	Body         []byte
	ContentType  string
	Metadata     map[string]string
	CacheControl string
	StorageClass string
}

// GetObjectOutput mirrors S3 GetObject (head + body).
type GetObjectOutput struct {
	Head ObjectHead
	Body []byte
}

// UploadPartInput mirrors S3 UploadPart.
type UploadPartInput struct {
	Bucket     string
	Key        string
	UploadID   string
	PartNumber int
	Body       []byte
}

// UploadedPart is the UploadPart result (ETag needed for CompleteMultipartUpload).
type UploadedPart struct {
	PartNumber int    `json:"part_number"`
	ETag       string `json:"etag"`
	Size       int64  `json:"size"`
}

// R2ExtendedClient is the Batch 6 expanded surface. Both StubR2Client and
// CloudflareR2Client implement it; R2Client remains the base contract.
type R2ExtendedClient interface {
	R2Client

	GetBucketLifecycle(ctx context.Context, name string) ([]LifecycleRule, error)
	PutBucketLifecycle(ctx context.Context, name string, rules []LifecycleRule) ([]LifecycleRule, error)
	AttachCustomDomain(ctx context.Context, name string, domain CustomDomain) (CustomDomain, error)
	RemoveCustomDomain(ctx context.Context, name, domain string) error
	ListCustomDomains(ctx context.Context, name string) ([]CustomDomain, error)
	GetBucketMetrics(ctx context.Context, name string) (BucketMetrics, error)

	PutObject(ctx context.Context, bucket string, in PutObjectInput) (ObjectHead, error)
	GetObject(ctx context.Context, bucket, key string) (GetObjectOutput, error)
	UploadPart(ctx context.Context, in UploadPartInput) (UploadedPart, error)
}
