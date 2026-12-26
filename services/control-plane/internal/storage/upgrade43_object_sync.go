package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const defaultObjectContentType = "application/octet-stream"

type liveObjectSyncStore interface {
	SyncLiveObject(ctx context.Context, obj domain.R2Object, previous *domain.R2Object, authoritative bool) error
}

func knownContentType(ct string) bool {
	ct = strings.TrimSpace(ct)
	return ct != "" && !strings.EqualFold(ct, defaultObjectContentType)
}

func normalizeObjectETag(etag string) string {
	return strings.Trim(strings.TrimPrefix(strings.TrimSpace(etag), "W/"), "\"")
}

func objectVersion(etag string, size int64) string {
	return fmt.Sprintf("%s:%d", normalizeObjectETag(etag), size)
}

// rememberGenericContentType records that R2 itself confirmed an object is
// generic binary data, so later listings do not repeat the same HeadObject.
func (h *Handler) rememberGenericContentType(bucketID, key, etag string, size int64, ct string) {
	k := pendingKey(bucketID, key)
	if knownContentType(ct) {
		h.genericTypes.Delete(k)
		return
	}
	if h.genericTypeCount.Load() >= 20000 {
		h.genericTypes.Range(func(key, _ any) bool {
			h.genericTypes.Delete(key)
			return true
		})
		h.genericTypeCount.Store(0)
	}
	if _, loaded := h.genericTypes.Swap(k, objectVersion(etag, size)); !loaded {
		h.genericTypeCount.Add(1)
	}
}

func (h *Handler) isCachedGenericContentType(bucketID string, o ObjectSummary) bool {
	v, ok := h.genericTypes.Load(pendingKey(bucketID, o.Key))
	return ok && v.(string) == objectVersion(o.ETag, o.Size)
}

// syncLiveObjects mirrors objects that exist in Cloudflare R2 (bounded to 20
// pages of 1000) into the control-plane store so listings and usage include
// objects uploaded outside PopDeploy. Errors are ignored: the stored view is
// still served.
//
// ListObjectsV2 carries no Content-Type. Known stored types are preserved while
// the object is unchanged. New or changed objects, and rows left as
// application/octet-stream by older syncs, are resolved with HeadObject.
func (h *Handler) syncLiveObjects(ctx context.Context, bucket domain.R2Bucket) {
	if !h.liveMode() {
		return
	}
	stored, err := h.Store.ListObjects(ctx, bucket.ID)
	if err != nil {
		return
	}
	existing := make(map[string]domain.R2Object, len(stored))
	for _, o := range stored {
		existing[o.ObjectKey] = o
	}
	client := h.client()
	var denied atomic.Bool

	token := ""
	for page := 0; page < 20; page++ {
		out, err := client.ListObjectsV2(ctx, bucket.Name, ListObjectsInput{ContinuationToken: token, MaxKeys: 1000})
		if err != nil {
			return
		}

		type resolved struct {
			contentType   string
			authoritative bool
			skip          bool
		}
		results := make([]resolved, len(out.Contents))
		jobs := make(chan int)
		workers := 8
		if len(out.Contents) < workers {
			workers = len(out.Contents)
		}
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					o := out.Contents[i]
					prev, exists := existing[o.Key]
					changed := exists && objectVersion(prev.ETag, prev.SizeBytes) != objectVersion(o.ETag, o.Size)
					if exists && !changed {
						if knownContentType(prev.ContentType) {
							results[i] = resolved{contentType: strings.TrimSpace(prev.ContentType)}
							continue
						}
						if h.isCachedGenericContentType(bucket.ID, o) {
							results[i] = resolved{contentType: defaultObjectContentType}
							continue
						}
					}

					var head ObjectHead
					var herr error
					if denied.Load() {
						herr = ErrR2AccessDenied
					} else if ctx.Err() != nil {
						herr = ctx.Err()
					} else {
						head, herr = client.HeadObject(ctx, bucket.Name, o.Key)
						if errors.Is(herr, ErrR2AccessDenied) {
							denied.Store(true)
						}
					}
					if herr == nil {
						if ct := strings.TrimSpace(head.ContentType); ct != "" {
							results[i] = resolved{contentType: ct, authoritative: true}
							h.rememberGenericContentType(bucket.ID, o.Key, o.ETag, o.Size, ct)
							continue
						}
					} else if changed {
						// Keep the previous version so the next listing retries HeadObject.
						results[i] = resolved{skip: true}
						continue
					}

					ct := ""
					if p, ok := h.lookupPendingUpload(bucket.ID, o.Key); ok {
						ct = strings.TrimSpace(p.ContentType)
					}
					if !knownContentType(ct) && exists && knownContentType(prev.ContentType) {
						ct = strings.TrimSpace(prev.ContentType)
					}
					if ct == "" {
						ct = defaultObjectContentType
					}
					results[i] = resolved{contentType: ct}
				}
			}()
		}
	dispatch:
		for i := range out.Contents {
			select {
			case jobs <- i:
			case <-ctx.Done():
				break dispatch
			}
		}
		close(jobs)
		wg.Wait()
		if ctx.Err() != nil {
			return
		}

		for i, o := range out.Contents {
			res := results[i]
			if res.skip {
				continue
			}
			obj := domain.R2Object{
				BucketID: bucket.ID, ObjectKey: o.Key, ContentType: res.contentType,
				SizeBytes: o.Size, ETag: o.ETag, UploadedAt: o.LastModified,
			}
			var previous *domain.R2Object
			if p, ok := existing[o.Key]; ok {
				cp := p
				previous = &cp
				// Avoid rewriting unchanged rows on every listing.
				if !res.authoritative && p.ContentType == obj.ContentType &&
					p.SizeBytes == obj.SizeBytes && p.ETag == obj.ETag {
					continue
				}
			}
			if syncer, ok := h.Store.(liveObjectSyncStore); ok {
				_ = syncer.SyncLiveObject(ctx, obj, previous, res.authoritative)
			} else {
				if previous != nil {
					obj.ID = previous.ID
					obj.UploadedBy = previous.UploadedBy
				}
				_, _ = h.Store.UpsertObject(ctx, obj)
			}
			existing[o.Key] = obj
		}
		if !out.IsTruncated || out.NextContinuationToken == "" {
			return
		}
		token = out.NextContinuationToken
	}
}
