package storage

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ---- lifecycle (S3-compatible ?lifecycle) ----

type lifecycleXML struct {
	XMLName xml.Name `xml:"LifecycleConfiguration"`
	Rules   []struct {
		ID     string `xml:"ID"`
		Status string `xml:"Status"`
		Filter struct {
			Prefix string `xml:"Prefix"`
		} `xml:"Filter"`
		Expiration *struct {
			Days int `xml:"Days"`
		} `xml:"Expiration,omitempty"`
		Abort *struct {
			Days int `xml:"DaysAfterInitiation"`
		} `xml:"AbortIncompleteMultipartUpload,omitempty"`
		Transition *struct {
			Days         int    `xml:"Days"`
			StorageClass string `xml:"StorageClass"`
		} `xml:"Transition,omitempty"`
	} `xml:"Rule"`
}

func (c *CloudflareR2Client) GetBucketLifecycle(ctx context.Context, name string) ([]LifecycleRule, error) {
	req, err := c.BuildS3Request(ctx, http.MethodGet, name, "", url.Values{"lifecycle": {""}})
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return []LifecycleRule{}, nil
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("get bucket lifecycle returned %d", resp.StatusCode)
	}
	var doc lifecycleXML
	if err := xml.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return []LifecycleRule{}, nil
	}
	rules := []LifecycleRule{}
	for _, r := range doc.Rules {
		lr := LifecycleRule{ID: r.ID, Enabled: r.Status == "Enabled", Prefix: r.Filter.Prefix}
		if r.Expiration != nil {
			lr.ExpireDays = r.Expiration.Days
		}
		if r.Abort != nil {
			lr.AbortMultipartDays = r.Abort.Days
		}
		if r.Transition != nil {
			lr.TransitionToInfrequentAccessDays = r.Transition.Days
		}
		rules = append(rules, lr)
	}
	return rules, nil
}

// BuildLifecycleBody renders lifecycle rules as S3 LifecycleConfiguration XML.
func BuildLifecycleBody(rules []LifecycleRule) ([]byte, error) {
	var b strings.Builder
	b.WriteString(`<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	for i, r := range rules {
		id := r.ID
		if id == "" {
			id = "rule-" + strconv.Itoa(i+1)
		}
		status := "Disabled"
		if r.Enabled {
			status = "Enabled"
		}
		b.WriteString("<Rule><ID>" + xmlEscape(id) + "</ID><Status>" + status + "</Status><Filter><Prefix>" + xmlEscape(r.Prefix) + "</Prefix></Filter>")
		if r.ExpireDays > 0 {
			b.WriteString("<Expiration><Days>" + strconv.Itoa(r.ExpireDays) + "</Days></Expiration>")
		}
		if r.AbortMultipartDays > 0 {
			b.WriteString("<AbortIncompleteMultipartUpload><DaysAfterInitiation>" + strconv.Itoa(r.AbortMultipartDays) + "</DaysAfterInitiation></AbortIncompleteMultipartUpload>")
		}
		if r.TransitionToInfrequentAccessDays > 0 {
			b.WriteString("<Transition><Days>" + strconv.Itoa(r.TransitionToInfrequentAccessDays) + "</Days><StorageClass>STANDARD_IA</StorageClass></Transition>")
		}
		b.WriteString("</Rule>")
	}
	b.WriteString("</LifecycleConfiguration>")
	return []byte(b.String()), nil
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func (c *CloudflareR2Client) PutBucketLifecycle(ctx context.Context, name string, rules []LifecycleRule) ([]LifecycleRule, error) {
	req, err := c.BuildS3Request(ctx, http.MethodPut, name, "", url.Values{"lifecycle": {""}})
	if err != nil {
		return nil, err
	}
	raw, err := BuildLifecycleBody(rules)
	if err != nil {
		return nil, err
	}
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.ContentLength = int64(len(raw))
	req.Header.Set("Content-Type", "application/xml")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("put bucket lifecycle returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return rules, nil
}

// ---- custom domains (Cloudflare REST) ----

func (c *CloudflareR2Client) AttachCustomDomain(ctx context.Context, name string, d CustomDomain) (CustomDomain, error) {
	body := map[string]any{"domain": d.Domain, "enabled": true}
	if d.ZoneID != "" {
		body["zoneId"] = d.ZoneID
	}
	if d.MinTLS != "" {
		body["minTLS"] = d.MinTLS
	}
	var out struct {
		Domain  string `json:"domain"`
		Enabled bool   `json:"enabled"`
		Status  struct {
			Ownership string `json:"ownership"`
			SSL       string `json:"ssl"`
		} `json:"status"`
		MinTLS string `json:"minTLS"`
	}
	if err := c.doREST(ctx, http.MethodPost, "/"+url.PathEscape(name)+"/domains/custom", body, "", &out); err != nil {
		return CustomDomain{}, err
	}
	res := d
	if out.Domain != "" {
		res.Domain = out.Domain
	}
	res.Enabled = true
	res.Status = "initializing"
	if out.Status.SSL == "active" && out.Status.Ownership == "active" {
		res.Status = "active"
	}
	if out.MinTLS != "" {
		res.MinTLS = out.MinTLS
	}
	return res, nil
}

func (c *CloudflareR2Client) RemoveCustomDomain(ctx context.Context, name, domain string) error {
	return c.doREST(ctx, http.MethodDelete, "/"+url.PathEscape(name)+"/domains/custom/"+url.PathEscape(domain), nil, "", nil)
}

func (c *CloudflareR2Client) ListCustomDomains(ctx context.Context, name string) ([]CustomDomain, error) {
	var out struct {
		Domains []struct {
			Domain  string `json:"domain"`
			Enabled bool   `json:"enabled"`
			Status  struct {
				SSL string `json:"ssl"`
			} `json:"status"`
			MinTLS string `json:"minTLS"`
		} `json:"domains"`
	}
	if err := c.doREST(ctx, http.MethodGet, "/"+url.PathEscape(name)+"/domains/custom", nil, "", &out); err != nil {
		return nil, err
	}
	res := []CustomDomain{}
	for _, d := range out.Domains {
		st := d.Status.SSL
		if st == "" {
			st = "pending"
		}
		res = append(res, CustomDomain{Domain: d.Domain, Enabled: d.Enabled, Status: st, MinTLS: d.MinTLS})
	}
	return res, nil
}

// GetBucketMetrics combines bucket usage with the R2 analytics shape. Cloudflare exposes
// operation analytics via GraphQL (r2OperationsAdaptiveGroups); the skeleton reports the
// usage-derived storage numbers and empty operation maps until analytics are wired.
func (c *CloudflareR2Client) GetBucketMetrics(ctx context.Context, name string) (BucketMetrics, error) {
	usage, err := c.GetBucketUsage(ctx, name)
	if err != nil {
		return BucketMetrics{}, err
	}
	var m BucketMetrics
	m.BucketName = name
	m.Storage.StandardObjects = usage.ObjectCount
	m.Storage.StandardPayloadBytes = usage.PayloadBytes
	m.Storage.StandardMetadataBytes = usage.MetadataBytes
	m.Operations.ClassA = map[string]int64{}
	m.Operations.ClassB = map[string]int64{}
	m.Operations.Free = map[string]int64{}
	m.MeasuredAt = time.Now().UTC()
	return m, nil
}

// ---- direct object I/O (S3-compatible) ----

func (c *CloudflareR2Client) PutObject(ctx context.Context, bucket string, in PutObjectInput) (ObjectHead, error) {
	req, err := c.BuildS3Request(ctx, http.MethodPut, bucket, in.Key, nil)
	if err != nil {
		return ObjectHead{}, err
	}
	req.Body = io.NopCloser(bytes.NewReader(in.Body))
	req.ContentLength = int64(len(in.Body))
	if in.ContentType != "" {
		req.Header.Set("Content-Type", in.ContentType)
	}
	if in.CacheControl != "" {
		req.Header.Set("Cache-Control", in.CacheControl)
	}
	if in.StorageClass != "" {
		req.Header.Set("x-amz-storage-class", in.StorageClass)
	}
	for k, v := range in.Metadata {
		req.Header.Set("x-amz-meta-"+strings.ToLower(k), v)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return ObjectHead{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return ObjectHead{}, fmt.Errorf("put object returned %d", resp.StatusCode)
	}
	md := map[string]string{}
	for k, v := range in.Metadata {
		md[strings.ToLower(k)] = v
	}
	ct := in.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	return ObjectHead{Key: in.Key, ContentLength: int64(len(in.Body)), ContentType: ct, ETag: resp.Header.Get("ETag"), LastModified: time.Now().UTC(), Metadata: md}, nil
}

func (c *CloudflareR2Client) GetObject(ctx context.Context, bucket, key string) (GetObjectOutput, error) {
	req, err := c.BuildS3Request(ctx, http.MethodGet, bucket, key, nil)
	if err != nil {
		return GetObjectOutput{}, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return GetObjectOutput{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return GetObjectOutput{}, ErrR2ObjectNotFound
	}
	if resp.StatusCode >= 300 {
		return GetObjectOutput{}, fmt.Errorf("get object returned %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return GetObjectOutput{}, err
	}
	lm, _ := http.ParseTime(resp.Header.Get("Last-Modified"))
	md := map[string]string{}
	for k, vals := range resp.Header {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "x-amz-meta-") && len(vals) > 0 {
			md[strings.TrimPrefix(lk, "x-amz-meta-")] = vals[0]
		}
	}
	return GetObjectOutput{Body: body, Head: ObjectHead{Key: key, ContentLength: int64(len(body)), ContentType: resp.Header.Get("Content-Type"), ETag: resp.Header.Get("ETag"), LastModified: lm, Metadata: md}}, nil
}

func (c *CloudflareR2Client) UploadPart(ctx context.Context, in UploadPartInput) (UploadedPart, error) {
	q := url.Values{"partNumber": {strconv.Itoa(in.PartNumber)}, "uploadId": {in.UploadID}}
	req, err := c.BuildS3Request(ctx, http.MethodPut, in.Bucket, in.Key, q)
	if err != nil {
		return UploadedPart{}, err
	}
	req.Body = io.NopCloser(bytes.NewReader(in.Body))
	req.ContentLength = int64(len(in.Body))
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return UploadedPart{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return UploadedPart{}, fmt.Errorf("upload part returned %d", resp.StatusCode)
	}
	return UploadedPart{PartNumber: in.PartNumber, ETag: resp.Header.Get("ETag"), Size: int64(len(in.Body))}, nil
}

var _ R2ExtendedClient = (*CloudflareR2Client)(nil)
