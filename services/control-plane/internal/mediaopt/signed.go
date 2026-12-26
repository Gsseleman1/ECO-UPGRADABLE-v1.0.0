package mediaopt

import (
	"bytes"
	"container/list"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/storage"
	"github.com/eco-upgradable/control-plane/internal/store"
)

var (
	ErrInvalidToken      = errors.New("invalid or tampered signed token")
	ErrTokenExpired      = errors.New("signed token has expired")
	ErrTokenAlreadyUsed  = errors.New("signed upload token has already been used")
	ErrTokenAction       = errors.New("signed token action mismatch")
	ErrContentTypeDenied = errors.New("content type is not allowed")
	ErrObjectNotFound    = errors.New("object not found in storage")
)

var allowedContentTypePrefixes = []string{
	"image/",
	"application/pdf",
	"application/json",
	"application/octet-stream",
	"text/plain",
	"text/csv",
	"video/",
	"audio/",
}

// StoredBlob holds raw object bytes and its content type.
type StoredBlob struct {
	Bytes       []byte
	ContentType string
	UpdatedAt   time.Time
}

var (
	// ErrObjectTooLarge is returned when an object exceeds STORAGE_MAX_OBJECT_BYTES.
	ErrObjectTooLarge = errors.New("object exceeds maximum allowed size")
	// ErrStorageBackend is returned when the live R2/S3 backend rejects or fails an operation.
	ErrStorageBackend = errors.New("object storage backend error")
)

// Upgrade 38: bounded object sizes + bounded in-memory cache.
//   - STORAGE_MAX_OBJECT_BYTES: strict per-object cap (default 25 MiB).
//   - STORAGE_MEMORY_CACHE_BYTES: total in-memory blob cache budget (default 256 MiB), LRU eviction.
func MaxObjectBytes() int64 {
	if v := strings.TrimSpace(os.Getenv("STORAGE_MAX_OBJECT_BYTES")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 25 << 20
}

func memoryCacheBudget() int64 {
	if v := strings.TrimSpace(os.Getenv("STORAGE_MEMORY_CACHE_BYTES")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 256 << 20
}

// BlobStore persists object bytes in a bounded in-memory LRU cache (and forwards to live
// Cloudflare R2 when configured).
type BlobStore struct {
	mu         sync.Mutex
	blobs      map[string]StoredBlob
	order      *list.List               // front = most recently used
	elems      map[string]*list.Element // key -> element holding key string
	cacheBytes int64
	budget     int64
	R2         storage.R2Client
	HTTP       *http.Client
}

func NewBlobStore(r2 storage.R2Client) *BlobStore {
	return &BlobStore{
		blobs:  make(map[string]StoredBlob),
		order:  list.New(),
		elems:  make(map[string]*list.Element),
		budget: memoryCacheBudget(),
		R2:     r2,
		HTTP:   &http.Client{Timeout: 15 * time.Second},
	}
}

func blobKey(projectID, bucket, key string) string {
	return projectID + "/" + bucket + "/" + strings.TrimLeft(key, "/")
}

func (b *BlobStore) liveR2() bool {
	if b.R2 == nil {
		return false
	}
	m := strings.ToLower(b.R2.Mode())
	// NewR2Client returns Mode() "live" for Cloudflare R2; accept "cloudflare" for compatibility.
	return m == "live" || m == "cloudflare"
}

// cachePutLocked inserts/updates a blob and evicts least-recently-used entries over budget.
func (b *BlobStore) cachePutLocked(k string, blob StoredBlob) {
	if b.budget <= 0 {
		b.budget = memoryCacheBudget()
	}
	if old, ok := b.blobs[k]; ok {
		b.cacheBytes -= int64(len(old.Bytes))
		if el, ok := b.elems[k]; ok {
			b.order.MoveToFront(el)
		}
	} else {
		b.elems[k] = b.order.PushFront(k)
	}
	b.blobs[k] = blob
	b.cacheBytes += int64(len(blob.Bytes))
	for b.cacheBytes > b.budget && b.order.Len() > 0 {
		back := b.order.Back()
		if back == nil {
			break
		}
		vk := back.Value.(string)
		if vk == k && b.order.Len() == 1 {
			break // never evict the entry just written if it alone exceeds budget
		}
		if vk == k {
			b.order.MoveToFront(back)
			continue
		}
		b.order.Remove(back)
		delete(b.elems, vk)
		if old, ok := b.blobs[vk]; ok {
			b.cacheBytes -= int64(len(old.Bytes))
			delete(b.blobs, vk)
		}
	}
}

func (b *BlobStore) cacheDeleteLocked(k string) {
	if old, ok := b.blobs[k]; ok {
		b.cacheBytes -= int64(len(old.Bytes))
		delete(b.blobs, k)
	}
	if el, ok := b.elems[k]; ok {
		b.order.Remove(el)
		delete(b.elems, k)
	}
}

// CacheStats reports current in-memory cache usage (tests / diagnostics).
func (b *BlobStore) CacheStats() (entries int, bytes int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.blobs), b.cacheBytes
}

// Put stores an object. In live R2 mode the object is written to R2 first and any backend error is
// returned (never silently swallowed). Objects above STORAGE_MAX_OBJECT_BYTES are rejected.
func (b *BlobStore) Put(ctx context.Context, projectID, bucket, key, contentType string, data []byte) error {
	if int64(len(data)) > MaxObjectBytes() {
		return fmt.Errorf("%w: %d > %d bytes", ErrObjectTooLarge, len(data), MaxObjectBytes())
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	if contentType == "" {
		contentType = http.DetectContentType(cp)
	}

	if b.liveR2() {
		if err := b.r2Put(ctx, bucket, key, contentType, cp); err != nil {
			return fmt.Errorf("%w: %v", ErrStorageBackend, err)
		}
	}

	b.mu.Lock()
	b.cachePutLocked(blobKey(projectID, bucket, key), StoredBlob{
		Bytes:       cp,
		ContentType: contentType,
		UpdatedAt:   time.Now().UTC(),
	})
	b.mu.Unlock()
	return nil
}

func (b *BlobStore) r2Put(ctx context.Context, bucket, key, contentType string, data []byte) error {
	if ext, ok := b.R2.(storage.R2ExtendedClient); ok {
		_, err := ext.PutObject(ctx, bucket, storage.PutObjectInput{Key: key, Body: data, ContentType: contentType})
		return err
	}
	pre, err := b.R2.PresignPutObject(ctx, bucket, key, contentType, 5*time.Minute)
	if err != nil {
		return err
	}
	if pre.URL == "" {
		return errors.New("r2 presigned upload url unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, pre.URL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := b.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("r2 upload returned %d", resp.StatusCode)
	}
	return nil
}

// Delete removes an object from the cache and, in live mode, from R2. R2 errors are surfaced.
func (b *BlobStore) Delete(ctx context.Context, projectID, bucket, key string) error {
	if b.liveR2() {
		if err := b.R2.DeleteObject(ctx, bucket, key); err != nil {
			return fmt.Errorf("%w: %v", ErrStorageBackend, err)
		}
	}
	b.mu.Lock()
	b.cacheDeleteLocked(blobKey(projectID, bucket, key))
	b.mu.Unlock()
	return nil
}

func (b *BlobStore) Get(ctx context.Context, projectID, bucket, key string) (StoredBlob, error) {
	k := blobKey(projectID, bucket, key)
	b.mu.Lock()
	blob, ok := b.blobs[k]
	if ok {
		if el, ok := b.elems[k]; ok {
			b.order.MoveToFront(el)
		}
	}
	b.mu.Unlock()
	if ok {
		return blob, nil
	}

	// Fall back to real Cloudflare R2 if running in live mode.
	if b.liveR2() {
		if pre, err := b.R2.PresignGetObject(ctx, bucket, key, 5*time.Minute); err == nil && pre.URL != "" {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, pre.URL, nil)
			if reqErr == nil {
				resp, doErr := b.HTTP.Do(req)
				if doErr == nil {
					defer resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						limit := MaxObjectBytes()
						raw, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
						if readErr == nil && len(raw) > 0 && int64(len(raw)) <= limit {
							ct := resp.Header.Get("Content-Type")
							if ct == "" {
								ct = http.DetectContentType(raw)
							}
							loaded := StoredBlob{Bytes: raw, ContentType: ct, UpdatedAt: time.Now().UTC()}
							b.mu.Lock()
							b.cachePutLocked(k, loaded)
							b.mu.Unlock()
							return loaded, nil
						}
					}
				}
			}
		}
	}
	return StoredBlob{}, ErrObjectNotFound
}

// SignedService issues and verifies HMAC-SHA256 signed upload/download tokens.
type SignedService struct {
	Store  store.Store
	Secret string
}

type IssueSignedURLInput struct {
	OrgID          string
	ProjectID      string
	BucketName     string
	ObjectKey      string
	Action         string // "upload" | "download"
	ContentType    string
	MaxBytes       int64
	ExpiresSeconds int
	CreatedBy      string
}

type IssuedSignedURL struct {
	Token  domain.StorageSignedToken
	RawTok string
}

func IsContentTypeAllowed(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if ct == "" {
		return true
	}
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	for _, p := range allowedContentTypePrefixes {
		if strings.HasPrefix(ct, p) {
			return true
		}
	}
	return false
}

func (s *SignedService) signingKey() []byte {
	sec := strings.TrimSpace(s.Secret)
	if sec == "" {
		sec = "popdeploy-signed-r2-default-dev-secret"
	}
	return []byte(sec)
}

func (s *SignedService) computeMAC(id, projectID, action, bucket, key string, expUnix int64) string {
	mac := hmac.New(sha256.New, s.signingKey())
	fmt.Fprintf(mac, "%s|%s|%s|%s|%s|%d", id, projectID, action, bucket, key, expUnix)
	return hex.EncodeToString(mac.Sum(nil))
}

func HashSignedToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func (s *SignedService) Issue(ctx context.Context, in IssueSignedURLInput) (IssuedSignedURL, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action != "upload" && action != "download" {
		return IssuedSignedURL{}, errors.New("action must be 'upload' or 'download'")
	}
	bucket := strings.TrimSpace(in.BucketName)
	key := strings.TrimLeft(strings.TrimSpace(in.ObjectKey), "/")
	if bucket == "" || key == "" || strings.Contains(key, "..") {
		return IssuedSignedURL{}, errors.New("valid bucket_name and object_key are required")
	}
	if !IsContentTypeAllowed(in.ContentType) {
		return IssuedSignedURL{}, ErrContentTypeDenied
	}
	ttlSec := in.ExpiresSeconds
	if ttlSec <= 0 {
		ttlSec = 900
	}
	if ttlSec > 86400 {
		ttlSec = 86400
	}
	maxBytes := in.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 25 << 20
	}
	if maxBytes > 100<<20 {
		maxBytes = 100 << 20
	}

	var randBuf [8]byte
	_, _ = rand.Read(randBuf[:])
	id := "stok_" + hex.EncodeToString(randBuf[:])
	now := time.Now().UTC()
	exp := now.Add(time.Duration(ttlSec) * time.Second).Truncate(time.Second)

	sig := s.computeMAC(id, in.ProjectID, action, bucket, key, exp.Unix())
	rawTok := id + "." + sig
	tokHash := HashSignedToken(rawTok)

	rec, err := s.Store.CreateStorageSignedToken(ctx, domain.StorageSignedToken{
		ID:          id,
		OrgID:       in.OrgID,
		ProjectID:   in.ProjectID,
		BucketName:  bucket,
		ObjectKey:   key,
		Action:      action,
		TokenHash:   tokHash,
		ContentType: strings.TrimSpace(in.ContentType),
		MaxBytes:    maxBytes,
		ExpiresAt:   exp,
		CreatedBy:   in.CreatedBy,
		CreatedAt:   now,
	})
	if err != nil {
		return IssuedSignedURL{}, err
	}
	return IssuedSignedURL{Token: rec, RawTok: rawTok}, nil
}

func (s *SignedService) Verify(ctx context.Context, projectID, expectedAction, rawTok string) (domain.StorageSignedToken, error) {
	parts := strings.Split(strings.TrimSpace(rawTok), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return domain.StorageSignedToken{}, ErrInvalidToken
	}
	rec, err := s.Store.GetStorageSignedTokenByHash(ctx, HashSignedToken(rawTok))
	if err != nil {
		return domain.StorageSignedToken{}, ErrInvalidToken
	}
	if rec.ProjectID != projectID {
		return domain.StorageSignedToken{}, ErrInvalidToken
	}
	if rec.Action != expectedAction {
		return domain.StorageSignedToken{}, ErrTokenAction
	}
	expectedSig := s.computeMAC(rec.ID, rec.ProjectID, rec.Action, rec.BucketName, rec.ObjectKey, rec.ExpiresAt.Unix())
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return domain.StorageSignedToken{}, ErrInvalidToken
	}
	if time.Now().UTC().After(rec.ExpiresAt) {
		return domain.StorageSignedToken{}, ErrTokenExpired
	}
	if expectedAction == "upload" && rec.UsedAt != nil {
		return domain.StorageSignedToken{}, ErrTokenAlreadyUsed
	}
	return rec, nil
}

// GenerateSamplePNG creates a real gradient PNG image for testing and interactive demos.
func GenerateSamplePNG(w, h int) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r := uint8((x * 225) / max(1, w))
			g := uint8(29 + (y*80)/max(1, h))
			b := uint8(72 + ((x+y)*120)/max(1, w+h))
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
