package mediaopt

import (
	"bytes"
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

// BlobStore persists object bytes in memory (and forwards to live Cloudflare R2 when configured).
type BlobStore struct {
	mu    sync.RWMutex
	blobs map[string]StoredBlob
	R2    storage.R2Client
	HTTP  *http.Client
}

func NewBlobStore(r2 storage.R2Client) *BlobStore {
	return &BlobStore{
		blobs: make(map[string]StoredBlob),
		R2:    r2,
		HTTP:  &http.Client{Timeout: 15 * time.Second},
	}
}

func blobKey(projectID, bucket, key string) string {
	return projectID + "/" + bucket + "/" + strings.TrimLeft(key, "/")
}

func (b *BlobStore) Put(ctx context.Context, projectID, bucket, key, contentType string, data []byte) error {
	cp := make([]byte, len(data))
	copy(cp, data)
	if contentType == "" {
		contentType = http.DetectContentType(cp)
	}
	b.mu.Lock()
	b.blobs[blobKey(projectID, bucket, key)] = StoredBlob{
		Bytes:       cp,
		ContentType: contentType,
		UpdatedAt:   time.Now().UTC(),
	}
	b.mu.Unlock()

	// Forward to real Cloudflare R2 when running in live cloudflare mode.
	if b.R2 != nil && b.R2.Mode() == "cloudflare" {
		if pre, err := b.R2.PresignPutObject(ctx, bucket, key, contentType, 5*time.Minute); err == nil && pre.URL != "" {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodPut, pre.URL, bytes.NewReader(cp))
			if reqErr == nil {
				req.Header.Set("Content-Type", contentType)
				if resp, doErr := b.HTTP.Do(req); doErr == nil {
					_ = resp.Body.Close()
				}
			}
		}
	}
	return nil
}

func (b *BlobStore) Get(ctx context.Context, projectID, bucket, key string) (StoredBlob, error) {
	b.mu.RLock()
	blob, ok := b.blobs[blobKey(projectID, bucket, key)]
	b.mu.RUnlock()
	if ok {
		return blob, nil
	}

	// Fall back to real Cloudflare R2 if running in live cloudflare mode.
	if b.R2 != nil && b.R2.Mode() == "cloudflare" {
		if pre, err := b.R2.PresignGetObject(ctx, bucket, key, 5*time.Minute); err == nil && pre.URL != "" {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, pre.URL, nil)
			if reqErr == nil {
				resp, doErr := b.HTTP.Do(req)
				if doErr == nil {
					defer resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
						if readErr == nil && len(raw) > 0 {
							ct := resp.Header.Get("Content-Type")
							if ct == "" {
								ct = http.DetectContentType(raw)
							}
							loaded := StoredBlob{Bytes: raw, ContentType: ct, UpdatedAt: time.Now().UTC()}
							b.mu.Lock()
							b.blobs[blobKey(projectID, bucket, key)] = loaded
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
