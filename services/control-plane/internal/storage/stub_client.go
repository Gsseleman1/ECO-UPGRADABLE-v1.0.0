package storage

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type stubObject struct {
	head ObjectHead
}

type stubBucket struct {
	info    BucketInfo
	cors    []CORSRule
	public  PublicAccessConfig
	objects map[string]stubObject
	uploads map[string]MultipartUpload
	classA  int64
	classB  int64
}

// StubR2Client is a safe, stateful, in-process R2 implementation returning
// realistic Cloudflare R2 / S3 response shapes. It never contacts Cloudflare.
type StubR2Client struct {
	mu       sync.RWMutex
	buckets  map[string]*stubBucket
	signer   *SigV4Signer
	accountI string

	// Batch 6 extended state (lifecycle, custom domains, object bodies, parts)
	extMu sync.Mutex
	exts  map[string]*stubBucketExt
}

func NewStubR2Client(endpoint, accountID, accessKey, secretKey string) *StubR2Client {
	if endpoint == "" {
		endpoint = "https://demo-cf-account-001.r2.cloudflarestorage.com"
	}
	if accountID == "" {
		accountID = "demo-cf-account-001"
	}
	return &StubR2Client{
		buckets:  make(map[string]*stubBucket),
		signer:   NewSigV4Signer(endpoint, accessKey, secretKey),
		accountI: accountID,
	}
}

func (c *StubR2Client) Mode() string { return "stub" }

func etagFor(parts ...string) string {
	sum := md5.Sum([]byte(strings.Join(parts, ":")))
	return "\"" + hex.EncodeToString(sum[:]) + "\""
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func normalizeJurisdiction(j string) string {
	j = strings.ToLower(strings.TrimSpace(j))
	if j == "" || j == "auto" {
		return "default"
	}
	return j
}

func (c *StubR2Client) ensureLocked(name string) *stubBucket {
	if b, ok := c.buckets[name]; ok {
		return b
	}
	b := &stubBucket{
		info:    BucketInfo{Name: name, StorageClass: "Standard", Jurisdiction: "default", CreationDate: time.Now().UTC()},
		objects: make(map[string]stubObject),
		uploads: make(map[string]MultipartUpload),
		public:  PublicAccessConfig{CustomDomains: []string{}, UpdatedAt: time.Now().UTC()},
	}
	c.buckets[name] = b
	return b
}

// SeedBucket registers bucket metadata known to the control-plane store so the
// stub mirrors persisted demo data.
func (c *StubR2Client) SeedBucket(name, jurisdiction, storageClass string, public bool, customDomain string, created time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(name)
	b.info.Jurisdiction = normalizeJurisdiction(jurisdiction)
	if storageClass != "" {
		b.info.StorageClass = storageClass
	}
	if !created.IsZero() {
		b.info.CreationDate = created
	}
	b.public.R2DevEnabled = public
	if public {
		b.public.R2DevDomain = "https://pub-" + randomHex(16) + ".r2.dev"
	}
	if customDomain != "" {
		b.public.CustomDomains = []string{customDomain}
	}
}

// SeedObject registers an object known to the control-plane store.
func (c *StubR2Client) SeedObject(bucket, key, contentType, etag string, size int64, modified time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	b.objects[key] = stubObject{head: ObjectHead{
		Key: key, ContentLength: size, ContentType: contentType, ETag: etag, LastModified: modified, Metadata: map[string]string{},
	}}
}

func (c *StubR2Client) CreateBucket(_ context.Context, spec BucketSpec) (BucketInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.buckets[spec.Name]; exists {
		return BucketInfo{}, fmt.Errorf("bucket %s already exists", spec.Name)
	}
	b := c.ensureLocked(spec.Name)
	b.info.Location = strings.ToUpper(spec.LocationHint)
	if spec.StorageClass != "" {
		b.info.StorageClass = spec.StorageClass
	}
	b.info.Jurisdiction = normalizeJurisdiction(spec.Jurisdiction)
	b.classA++
	return b.info, nil
}

func (c *StubR2Client) GetBucket(_ context.Context, name string) (BucketInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.buckets[name]
	if !ok {
		return BucketInfo{}, ErrR2BucketNotFound
	}
	b.classB++
	return b.info, nil
}

func (c *StubR2Client) ListBuckets(_ context.Context) ([]BucketInfo, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]BucketInfo, 0, len(c.buckets))
	for _, b := range c.buckets {
		out = append(out, b.info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (c *StubR2Client) DeleteBucket(_ context.Context, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.buckets[name]; !ok {
		return ErrR2BucketNotFound
	}
	delete(c.buckets, name)
	return nil
}

func (c *StubR2Client) GetBucketCORS(_ context.Context, name string) ([]CORSRule, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(name)
	b.classB++
	return append([]CORSRule{}, b.cors...), nil
}

func (c *StubR2Client) UpdateBucketCORS(_ context.Context, name string, rules []CORSRule) ([]CORSRule, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(name)
	b.cors = append([]CORSRule{}, rules...)
	b.classA++
	return append([]CORSRule{}, b.cors...), nil
}

func (c *StubR2Client) GetBucketPublicAccess(_ context.Context, name string) (PublicAccessConfig, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(name)
	return b.public, nil
}

func (c *StubR2Client) UpdateBucketPublicAccess(_ context.Context, name string, cfg PublicAccessConfig) (PublicAccessConfig, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(name)
	b.public.R2DevEnabled = cfg.R2DevEnabled
	if cfg.R2DevEnabled && b.public.R2DevDomain == "" {
		b.public.R2DevDomain = "https://pub-" + randomHex(16) + ".r2.dev"
	}
	if !cfg.R2DevEnabled {
		b.public.R2DevDomain = ""
	}
	if cfg.CustomDomains != nil {
		b.public.CustomDomains = append([]string{}, cfg.CustomDomains...)
	}
	b.public.UpdatedAt = time.Now().UTC()
	b.classA++
	return b.public, nil
}

func (c *StubR2Client) GetBucketUsage(_ context.Context, name string) (BucketUsage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(name)
	var payload, metadata int64
	for k, o := range b.objects {
		payload += o.head.ContentLength
		metadata += int64(len(k)) + 64
	}
	b.classB++
	return BucketUsage{
		BucketName: name, ObjectCount: int64(len(b.objects)), PayloadBytes: payload, MetadataBytes: metadata,
		StorageClass: b.info.StorageClass, ClassAOpsEst: b.classA, ClassBOpsEst: b.classB, MeasuredAt: time.Now().UTC(),
	}, nil
}

func (c *StubR2Client) ListObjectsV2(_ context.Context, bucket string, in ListObjectsInput) (ListObjectsOutput, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	b.classB++
	maxKeys := in.MaxKeys
	if maxKeys <= 0 || maxKeys > 1000 {
		maxKeys = 1000
	}
	keys := make([]string, 0, len(b.objects))
	for k := range b.objects {
		if strings.HasPrefix(k, in.Prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	start := 0
	if in.ContinuationToken != "" {
		if raw, err := base64.RawURLEncoding.DecodeString(in.ContinuationToken); err == nil {
			after := string(raw)
			for i, k := range keys {
				if k > after {
					start = i
					break
				}
				start = i + 1
			}
		}
	}

	out := ListObjectsOutput{
		Name: bucket, Prefix: in.Prefix, Delimiter: in.Delimiter, MaxKeys: maxKeys,
		Contents: []ObjectSummary{}, CommonPrefixes: []string{},
	}
	seenPrefix := map[string]bool{}
	last := ""
	count := 0
	i := start
	for ; i < len(keys); i++ {
		k := keys[i]
		if count >= maxKeys {
			out.IsTruncated = true
			out.NextContinuationToken = base64.RawURLEncoding.EncodeToString([]byte(last))
			break
		}
		if in.Delimiter != "" {
			rest := strings.TrimPrefix(k, in.Prefix)
			if idx := strings.Index(rest, in.Delimiter); idx >= 0 {
				cp := in.Prefix + rest[:idx+len(in.Delimiter)]
				if !seenPrefix[cp] {
					seenPrefix[cp] = true
					out.CommonPrefixes = append(out.CommonPrefixes, cp)
					count++
				}
				last = k
				continue
			}
		}
		o := b.objects[k].head
		out.Contents = append(out.Contents, ObjectSummary{
			Key: k, Size: o.ContentLength, ETag: o.ETag, StorageClass: b.info.StorageClass, LastModified: o.LastModified,
		})
		count++
		last = k
	}
	out.KeyCount = len(out.Contents) + len(out.CommonPrefixes)
	return out, nil
}

func (c *StubR2Client) HeadObject(_ context.Context, bucket, key string) (ObjectHead, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	b.classB++
	o, ok := b.objects[key]
	if !ok {
		return ObjectHead{}, ErrR2ObjectNotFound
	}
	return o.head, nil
}

func (c *StubR2Client) DeleteObject(_ context.Context, bucket, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	delete(b.objects, key)
	return nil
}

func (c *StubR2Client) DeleteObjects(_ context.Context, bucket string, keys []string) ([]string, []string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	deleted := []string{}
	for _, k := range keys {
		delete(b.objects, k)
		deleted = append(deleted, k)
	}
	b.classA++
	return deleted, []string{}, nil
}

func (c *StubR2Client) PresignPutObject(_ context.Context, bucket, key, contentType string, ttl time.Duration) (PresignedRequest, error) {
	c.mu.Lock()
	b := c.ensureLocked(bucket)
	if _, exists := b.objects[key]; !exists {
		// Presigned uploads are recorded lazily by the HTTP handler via the store;
		// the stub only tracks ops counters here.
	}
	b.classA++
	c.mu.Unlock()
	p := c.signer.Presign("PUT", bucket, key, ttl, time.Now())
	if contentType != "" {
		p.Headers = map[string]string{"Content-Type": contentType}
	}
	return p, nil
}

func (c *StubR2Client) PresignGetObject(_ context.Context, bucket, key string, ttl time.Duration) (PresignedRequest, error) {
	c.mu.Lock()
	c.ensureLocked(bucket).classB++
	c.mu.Unlock()
	return c.signer.Presign("GET", bucket, key, ttl, time.Now()), nil
}

func (c *StubR2Client) CreateMultipartUpload(_ context.Context, bucket, key, _ string) (MultipartUpload, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	up := MultipartUpload{Bucket: bucket, Key: key, UploadID: randomHex(24), Initiated: time.Now().UTC()}
	b.uploads[up.UploadID] = up
	b.classA++
	return up, nil
}

func (c *StubR2Client) CompleteMultipartUpload(_ context.Context, bucket, key, uploadID string, parts []CompletedPart) (ObjectHead, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	if _, ok := b.uploads[uploadID]; !ok {
		return ObjectHead{}, fmt.Errorf("multipart upload %s not found", uploadID)
	}
	delete(b.uploads, uploadID)
	head := ObjectHead{
		Key: key, ContentType: "application/octet-stream",
		ETag:         fmt.Sprintf("%s-%d", strings.Trim(etagFor(bucket, key, uploadID), "\""), len(parts)),
		LastModified: time.Now().UTC(), Metadata: map[string]string{},
	}
	b.objects[key] = stubObject{head: head}
	b.classA++
	return head, nil
}

func (c *StubR2Client) AbortMultipartUpload(_ context.Context, bucket, _, uploadID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.ensureLocked(bucket)
	delete(b.uploads, uploadID)
	return nil
}

// adapterBridge keeps the Batch 1 R2Adapter contract working on top of R2Client.
type adapterBridge struct{ client R2Client }

func (a adapterBridge) PresignPutObject(bucketName, objectKey, contentType string, ttl time.Duration) (string, time.Time, string) {
	p, _ := a.client.PresignPutObject(context.Background(), bucketName, objectKey, contentType, ttl)
	return p.URL, p.ExpiresAt, etagFor(bucketName, objectKey, contentType)
}

// NewStubR2Adapter preserves the Batch 1 constructor.
func NewStubR2Adapter(endpoint, secret string) R2Adapter {
	return adapterBridge{client: NewStubR2Client(endpoint, "", "", secret)}
}
