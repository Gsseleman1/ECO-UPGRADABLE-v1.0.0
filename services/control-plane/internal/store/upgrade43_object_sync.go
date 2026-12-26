package store

import (
	"context"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// Upgrade 43: atomic writes used by live R2 object synchronization.
// R2 ListObjectsV2 does not include Content-Type. Synchronization must therefore
// preserve stored content types unless HeadObject supplied an authoritative value.

func specificContentType(ct string) bool {
	ct = strings.TrimSpace(ct)
	return ct != "" && !strings.EqualFold(ct, "application/octet-stream")
}

func prepareSyncedObject(obj domain.R2Object) domain.R2Object {
	if obj.ID == "" {
		obj.ID = NewID("obj")
	}
	if obj.UploadedAt.IsZero() {
		obj.UploadedAt = time.Now().UTC()
	}
	obj.ContentType = strings.TrimSpace(obj.ContentType)
	return obj
}

// SyncLiveObject records an object seen in R2. previous is the row observed
// before contacting R2 (nil if there was none). If another writer changed the
// row in the meantime, the newer stored metadata is kept.
func (s *PostgresStore) SyncLiveObject(ctx context.Context, obj domain.R2Object, previous *domain.R2Object, authoritative bool) error {
	obj = prepareSyncedObject(obj)
	insertType := obj.ContentType
	if insertType == "" {
		insertType = "application/octet-stream"
	}
	var prevType, prevETag string
	var prevSize int64
	if previous != nil {
		prevType, prevETag, prevSize = previous.ContentType, previous.ETag, previous.SizeBytes
	}
	const unchanged = `($10::boolean AND r2_objects.content_type=$11 AND r2_objects.etag=$12 AND r2_objects.size_bytes=$13)`
	_, err := s.pool.Exec(ctx, `INSERT INTO r2_objects (id, bucket_id, object_key, content_type, size_bytes, etag, uploaded_by, uploaded_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (bucket_id, object_key) DO UPDATE SET
 content_type = CASE
   WHEN NOT `+unchanged+` THEN
     CASE WHEN BTRIM(r2_objects.content_type) <> '' THEN r2_objects.content_type ELSE EXCLUDED.content_type END
   WHEN $9::boolean AND $14::text <> '' THEN $14::text
   WHEN BTRIM(r2_objects.content_type) <> '' AND LOWER(BTRIM(r2_objects.content_type)) <> 'application/octet-stream' THEN r2_objects.content_type
   WHEN $14::text <> '' THEN $14::text
   WHEN BTRIM(r2_objects.content_type) <> '' THEN r2_objects.content_type
   ELSE 'application/octet-stream'
 END,
 size_bytes = CASE WHEN `+unchanged+` THEN EXCLUDED.size_bytes ELSE r2_objects.size_bytes END,
 etag = CASE WHEN `+unchanged+` THEN EXCLUDED.etag ELSE r2_objects.etag END,
 uploaded_at = CASE WHEN `+unchanged+` THEN EXCLUDED.uploaded_at ELSE r2_objects.uploaded_at END`,
		obj.ID, obj.BucketID, obj.ObjectKey, insertType, obj.SizeBytes, obj.ETag, obj.UploadedBy, obj.UploadedAt,
		authoritative, previous != nil, prevType, prevETag, prevSize, obj.ContentType)
	if err != nil {
		return mapPGError(err)
	}
	_, _ = s.pool.Exec(ctx, `UPDATE r2_buckets SET object_count=(SELECT COUNT(*) FROM r2_objects WHERE bucket_id=$1), total_size_bytes=COALESCE((SELECT SUM(size_bytes) FROM r2_objects WHERE bucket_id=$1),0) WHERE id=$1`, obj.BucketID)
	return nil
}

// SyncLiveObject is the in-memory equivalent of PostgresStore.SyncLiveObject.
func (s *MemoryStore) SyncLiveObject(_ context.Context, obj domain.R2Object, previous *domain.R2Object, authoritative bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.buckets[obj.BucketID]
	if !ok {
		return ErrNotFound
	}
	if s.objects[obj.BucketID] == nil {
		s.objects[obj.BucketID] = make(map[string]domain.R2Object)
	}
	obj = prepareSyncedObject(obj)
	if current, exists := s.objects[obj.BucketID][obj.ObjectKey]; exists {
		unchanged := previous != nil && current.ContentType == previous.ContentType &&
			current.ETag == previous.ETag && current.SizeBytes == previous.SizeBytes
		if !unchanged {
			return nil
		}
		merged := current
		merged.SizeBytes = obj.SizeBytes
		merged.ETag = obj.ETag
		merged.UploadedAt = obj.UploadedAt
		switch {
		case authoritative && obj.ContentType != "":
			merged.ContentType = obj.ContentType
		case specificContentType(current.ContentType):
			// Keep the content type recorded by confirm or an earlier HEAD.
		case obj.ContentType != "":
			merged.ContentType = obj.ContentType
		case strings.TrimSpace(current.ContentType) == "":
			merged.ContentType = "application/octet-stream"
		}
		obj = merged
	} else if obj.ContentType == "" {
		obj.ContentType = "application/octet-stream"
	}
	s.objects[obj.BucketID][obj.ObjectKey] = obj
	var count, size int64
	for _, o := range s.objects[obj.BucketID] {
		count++
		size += o.SizeBytes
	}
	b.ObjectCount = count
	b.TotalSizeBytes = size
	s.buckets[obj.BucketID] = b
	return nil
}
