package storage

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// stubBucketExt holds Batch 6 state for the stub client (kept separately so the
// Batch 2 stubBucket layout is untouched).
type stubBucketExt struct {
	lifecycle []LifecycleRule
	domains   map[string]CustomDomain
	ops       map[string]int64
	parts     map[string]map[int][]byte
	bodies    map[string]stubBody
}

type stubBody struct {
	body     []byte
	metadata map[string]string
}

func (c *StubR2Client) ext(name string) *stubBucketExt {
	c.extMu.Lock()
	defer c.extMu.Unlock()
	if c.exts == nil {
		c.exts = map[string]*stubBucketExt{}
	}
	e, ok := c.exts[name]
	if !ok {
		e = &stubBucketExt{lifecycle: []LifecycleRule{}, domains: map[string]CustomDomain{}, ops: map[string]int64{}, parts: map[string]map[int][]byte{}, bodies: map[string]stubBody{}}
		c.exts[name] = e
	}
	return e
}

func contentETag(body []byte) string {
	sum := md5.Sum(body)
	return "\"" + hex.EncodeToString(sum[:]) + "\""
}

func (c *StubR2Client) GetBucketLifecycle(_ context.Context, name string) ([]LifecycleRule, error) {
	c.mu.Lock()
	b := c.ensureLocked(name)
	b.classB++
	c.mu.Unlock()
	e := c.ext(name)
	return append([]LifecycleRule{}, e.lifecycle...), nil
}

func (c *StubR2Client) PutBucketLifecycle(_ context.Context, name string, rules []LifecycleRule) ([]LifecycleRule, error) {
	for i, r := range rules {
		if r.ExpireDays < 0 || r.AbortMultipartDays < 0 || r.TransitionToInfrequentAccessDays < 0 {
			return nil, fmt.Errorf("lifecycle rule %d: day counts must be >= 0", i)
		}
		if r.ExpireDays == 0 && r.AbortMultipartDays == 0 && r.TransitionToInfrequentAccessDays == 0 {
			return nil, fmt.Errorf("lifecycle rule %d: at least one action is required", i)
		}
	}
	out := make([]LifecycleRule, 0, len(rules))
	for i, r := range rules {
		if r.ID == "" {
			r.ID = fmt.Sprintf("rule-%d", i+1)
		}
		out = append(out, r)
	}
	c.mu.Lock()
	c.ensureLocked(name).classA++
	c.mu.Unlock()
	e := c.ext(name)
	e.lifecycle = out
	return append([]LifecycleRule{}, out...), nil
}

func (c *StubR2Client) AttachCustomDomain(_ context.Context, name string, d CustomDomain) (CustomDomain, error) {
	d.Domain = strings.ToLower(strings.TrimSpace(d.Domain))
	if d.Domain == "" || !strings.Contains(d.Domain, ".") {
		return CustomDomain{}, fmt.Errorf("invalid custom domain %q", d.Domain)
	}
	d.Enabled = true
	if d.Status == "" {
		d.Status = "active"
	}
	if d.MinTLS == "" {
		d.MinTLS = "1.2"
	}
	e := c.ext(name)
	e.domains[d.Domain] = d
	c.mu.Lock()
	b := c.ensureLocked(name)
	found := false
	for _, x := range b.public.CustomDomains {
		if x == d.Domain {
			found = true
		}
	}
	if !found {
		b.public.CustomDomains = append(b.public.CustomDomains, d.Domain)
	}
	b.public.UpdatedAt = time.Now().UTC()
	b.classA++
	c.mu.Unlock()
	return d, nil
}

func (c *StubR2Client) RemoveCustomDomain(_ context.Context, name, domain string) error {
	domain = strings.ToLower(strings.TrimSpace(domain))
	e := c.ext(name)
	if _, ok := e.domains[domain]; !ok {
		c.mu.RLock()
		b := c.buckets[name]
		listed := false
		if b != nil {
			for _, x := range b.public.CustomDomains {
				listed = listed || x == domain
			}
		}
		c.mu.RUnlock()
		if !listed {
			return fmt.Errorf("custom domain %s not attached to bucket %s", domain, name)
		}
	}
	delete(e.domains, domain)
	c.mu.Lock()
	b := c.ensureLocked(name)
	kept := []string{}
	for _, x := range b.public.CustomDomains {
		if x != domain {
			kept = append(kept, x)
		}
	}
	b.public.CustomDomains = kept
	b.public.UpdatedAt = time.Now().UTC()
	c.mu.Unlock()
	return nil
}

func (c *StubR2Client) ListCustomDomains(ctx context.Context, name string) ([]CustomDomain, error) {
	e := c.ext(name)
	out := []CustomDomain{}
	c.mu.RLock()
	if b := c.buckets[name]; b != nil {
		for _, x := range b.public.CustomDomains {
			if d, ok := e.domains[x]; ok {
				out = append(out, d)
			} else {
				out = append(out, CustomDomain{Domain: x, Enabled: true, Status: "active", MinTLS: "1.2"})
			}
		}
	}
	c.mu.RUnlock()
	_ = ctx
	return out, nil
}

func (c *StubR2Client) GetBucketMetrics(_ context.Context, name string) (BucketMetrics, error) {
	c.mu.Lock()
	b := c.ensureLocked(name)
	var payload, metadata int64
	ia := strings.EqualFold(b.info.StorageClass, "InfrequentAccess")
	for k, o := range b.objects {
		payload += o.head.ContentLength
		metadata += int64(len(k)) + 64
	}
	count := int64(len(b.objects))
	uploads := int64(len(b.uploads))
	classA, classB := b.classA, b.classB
	c.mu.Unlock()
	e := c.ext(name)
	var m BucketMetrics
	m.BucketName = name
	if ia {
		m.Storage.InfrequentAccessObjects = count
		m.Storage.InfrequentAccessBytes = payload
	} else {
		m.Storage.StandardObjects = count
		m.Storage.StandardPayloadBytes = payload
		m.Storage.StandardMetadataBytes = metadata
	}
	m.Operations.ClassA = map[string]int64{"PutObject": e.ops["PutObject"], "UploadPart": e.ops["UploadPart"], "ListBuckets": 0, "other": classA}
	m.Operations.ClassB = map[string]int64{"GetObject": e.ops["GetObject"], "HeadObject": e.ops["HeadObject"], "other": classB}
	m.Operations.Free = map[string]int64{"DeleteObject": e.ops["DeleteObject"]}
	m.IncompleteMultipartUploads = uploads
	m.MeasuredAt = time.Now().UTC()
	return m, nil
}

func (c *StubR2Client) PutObject(_ context.Context, bucket string, in PutObjectInput) (ObjectHead, error) {
	if strings.TrimSpace(in.Key) == "" {
		return ObjectHead{}, fmt.Errorf("object key is required")
	}
	ct := in.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	md := map[string]string{}
	for k, v := range in.Metadata {
		md[strings.ToLower(k)] = v
	}
	head := ObjectHead{Key: in.Key, ContentLength: int64(len(in.Body)), ContentType: ct, ETag: contentETag(in.Body), LastModified: time.Now().UTC(), Metadata: md}
	c.mu.Lock()
	b := c.ensureLocked(bucket)
	b.objects[in.Key] = stubObject{head: head}
	b.classA++
	c.mu.Unlock()
	e := c.ext(bucket)
	e.bodies[in.Key] = stubBody{body: append([]byte{}, in.Body...), metadata: md}
	e.ops["PutObject"]++
	return head, nil
}

func (c *StubR2Client) GetObject(_ context.Context, bucket, key string) (GetObjectOutput, error) {
	c.mu.Lock()
	b := c.ensureLocked(bucket)
	o, ok := b.objects[key]
	b.classB++
	c.mu.Unlock()
	if !ok {
		return GetObjectOutput{}, ErrR2ObjectNotFound
	}
	e := c.ext(bucket)
	e.ops["GetObject"]++
	body := []byte{}
	if sb, ok := e.bodies[key]; ok {
		body = append([]byte{}, sb.body...)
	}
	return GetObjectOutput{Head: o.head, Body: body}, nil
}

func (c *StubR2Client) UploadPart(_ context.Context, in UploadPartInput) (UploadedPart, error) {
	if in.PartNumber < 1 || in.PartNumber > 10000 {
		return UploadedPart{}, fmt.Errorf("part number must be between 1 and 10000")
	}
	c.mu.Lock()
	b := c.ensureLocked(bucket(in.Bucket))
	_, ok := b.uploads[in.UploadID]
	b.classA++
	c.mu.Unlock()
	if !ok {
		return UploadedPart{}, fmt.Errorf("multipart upload %s not found", in.UploadID)
	}
	e := c.ext(in.Bucket)
	if e.parts[in.UploadID] == nil {
		e.parts[in.UploadID] = map[int][]byte{}
	}
	e.parts[in.UploadID][in.PartNumber] = append([]byte{}, in.Body...)
	e.ops["UploadPart"]++
	return UploadedPart{PartNumber: in.PartNumber, ETag: contentETag(in.Body), Size: int64(len(in.Body))}, nil
}

func bucket(s string) string { return s }

var (
	_ R2ExtendedClient = (*StubR2Client)(nil)
)
