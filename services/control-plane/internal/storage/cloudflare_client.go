package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CloudflareR2Client is the live implementation skeleton. It builds real
// Cloudflare REST API requests (/accounts/{account_id}/r2/buckets/...) and
// S3-compatible requests ({account}.r2.cloudflarestorage.com). Every call fails
// fast with ErrR2CredentialsMissing when credentials are absent.
type CloudflareR2Client struct {
	AccountID  string
	APIToken   string
	AccessKey  string
	SecretKey  string
	Endpoint   string
	APIBase    string
	HTTPClient *http.Client
	signer     *SigV4Signer
}

func NewCloudflareR2Client(accountID, apiToken, accessKey, secretKey, endpoint string) *CloudflareR2Client {
	if endpoint == "" && accountID != "" {
		endpoint = "https://" + accountID + ".r2.cloudflarestorage.com"
	}
	return &CloudflareR2Client{
		AccountID: accountID, APIToken: apiToken, AccessKey: accessKey, SecretKey: secretKey,
		Endpoint:   strings.TrimRight(endpoint, "/"),
		APIBase:    "https://api.cloudflare.com/client/v4",
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
		signer:     NewSigV4Signer(endpoint, accessKey, secretKey),
	}
}

func (c *CloudflareR2Client) Mode() string { return "live" }

func (c *CloudflareR2Client) hasRESTCreds() bool { return c.AccountID != "" && c.APIToken != "" }
func (c *CloudflareR2Client) hasS3Creds() bool {
	return c.AccessKey != "" && c.SecretKey != "" && c.Endpoint != ""
}

// BuildRESTRequest constructs a Cloudflare API request for R2 bucket management.
func (c *CloudflareR2Client) BuildRESTRequest(ctx context.Context, method, path string, body any, jurisdiction string) (*http.Request, error) {
	if !c.hasRESTCreds() {
		return nil, ErrR2CredentialsMissing
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.APIBase+"/accounts/"+c.AccountID+"/r2/buckets"+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIToken)
	req.Header.Set("Content-Type", "application/json")
	if jurisdiction != "" && jurisdiction != "default" && jurisdiction != "auto" {
		req.Header.Set("cf-r2-jurisdiction", jurisdiction)
	}
	return req, nil
}

// BuildS3Request constructs a SigV4 query-presigned S3 request against R2 with
// all query parameters included in the SigV4 canonical query string.
func (c *CloudflareR2Client) BuildS3Request(ctx context.Context, method, bucket, key string, query url.Values) (*http.Request, error) {
	if !c.hasS3Creds() {
		return nil, ErrR2CredentialsMissing
	}
	signed := c.signer.PresignWithQuery(method, bucket, key, query, 5*time.Minute, time.Now())
	return http.NewRequestWithContext(ctx, method, signed.URL, nil)
}

func (c *CloudflareR2Client) doREST(ctx context.Context, method, path string, body any, jurisdiction string, out any) error {
	req, err := c.BuildRESTRequest(ctx, method, path, body, jurisdiction)
	if err != nil {
		return err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("cloudflare r2 api request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return ErrR2BucketNotFound
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("cloudflare r2 api returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		var env struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(raw, &env); err == nil && len(env.Result) > 0 {
			return json.Unmarshal(env.Result, out)
		}
	}
	return nil
}

type cfBucket struct {
	Name         string `json:"name"`
	Location     string `json:"location"`
	StorageClass string `json:"storage_class"`
	CreationDate string `json:"creation_date"`
}

func (b cfBucket) info(jurisdiction string) BucketInfo {
	created, _ := time.Parse(time.RFC3339, b.CreationDate)
	sc := b.StorageClass
	if sc == "" {
		sc = "Standard"
	}
	return BucketInfo{Name: b.Name, Location: b.Location, StorageClass: sc, Jurisdiction: normalizeJurisdiction(jurisdiction), CreationDate: created}
}

func (c *CloudflareR2Client) CreateBucket(ctx context.Context, spec BucketSpec) (BucketInfo, error) {
	var out cfBucket
	body := map[string]string{"name": spec.Name}
	if spec.LocationHint != "" {
		body["locationHint"] = spec.LocationHint
	}
	if spec.StorageClass != "" {
		body["storageClass"] = spec.StorageClass
	}
	if err := c.doREST(ctx, http.MethodPost, "", body, spec.Jurisdiction, &out); err != nil {
		return BucketInfo{}, err
	}
	if out.Name == "" {
		out.Name = spec.Name
	}
	return out.info(spec.Jurisdiction), nil
}

func (c *CloudflareR2Client) GetBucket(ctx context.Context, name string) (BucketInfo, error) {
	var out cfBucket
	if err := c.doREST(ctx, http.MethodGet, "/"+url.PathEscape(name), nil, "", &out); err != nil {
		return BucketInfo{}, err
	}
	return out.info(""), nil
}

func (c *CloudflareR2Client) ListBuckets(ctx context.Context) ([]BucketInfo, error) {
	var out struct {
		Buckets []cfBucket `json:"buckets"`
	}
	if err := c.doREST(ctx, http.MethodGet, "", nil, "", &out); err != nil {
		return nil, err
	}
	res := make([]BucketInfo, 0, len(out.Buckets))
	for _, b := range out.Buckets {
		res = append(res, b.info(""))
	}
	return res, nil
}

func (c *CloudflareR2Client) DeleteBucket(ctx context.Context, name string) error {
	return c.doREST(ctx, http.MethodDelete, "/"+url.PathEscape(name), nil, "", nil)
}

type corsXML struct {
	XMLName xml.Name `xml:"CORSConfiguration"`
	Rules   []struct {
		ID             string   `xml:"ID,omitempty"`
		AllowedOrigins []string `xml:"AllowedOrigin"`
		AllowedMethods []string `xml:"AllowedMethod"`
		AllowedHeaders []string `xml:"AllowedHeader,omitempty"`
		ExposeHeaders  []string `xml:"ExposeHeader,omitempty"`
		MaxAgeSeconds  int      `xml:"MaxAgeSeconds,omitempty"`
	} `xml:"CORSRule"`
}

func (c *CloudflareR2Client) GetBucketCORS(ctx context.Context, name string) ([]CORSRule, error) {
	// Prefer the S3-compatible endpoint when R2 S3 keys are configured. R2 answers
	// 404 both for "no CORS policy" (NoSuchCORSConfiguration) and "no bucket"
	// (NoSuchBucket); only the latter is an error.
	if c.hasS3Creds() {
		req, err := c.BuildS3Request(ctx, http.MethodGet, name, "", url.Values{"cors": {""}})
		if err != nil {
			return nil, err
		}
		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode == http.StatusNotFound {
			if strings.Contains(string(raw), "NoSuchBucket") {
				return nil, ErrR2BucketNotFound
			}
			return []CORSRule{}, nil
		}
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("get bucket cors returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var doc corsXML
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := xml.Unmarshal(raw, &doc); err != nil {
				return nil, err
			}
		}
		rules := []CORSRule{}
		for _, r := range doc.Rules {
			rules = append(rules, CORSRule{ID: r.ID, AllowedOrigins: r.AllowedOrigins, AllowedMethods: r.AllowedMethods, AllowedHeaders: r.AllowedHeaders, ExposeHeaders: r.ExposeHeaders, MaxAgeSeconds: r.MaxAgeSeconds})
		}
		return rules, nil
	}
	// Fall back to the Cloudflare REST API (works with only CLOUDFLARE_API_TOKEN).
	return c.getBucketCORSREST(ctx, name)
}

type cfCORSPolicy struct {
	Rules []struct {
		ID      string `json:"id"`
		Allowed struct {
			Origins []string `json:"origins"`
			Methods []string `json:"methods"`
			Headers []string `json:"headers"`
		} `json:"allowed"`
		ExposeHeaders []string `json:"exposeHeaders"`
		MaxAgeSeconds int      `json:"maxAgeSeconds"`
	} `json:"rules"`
}

func (c *CloudflareR2Client) getBucketCORSREST(ctx context.Context, name string) ([]CORSRule, error) {
	var policy cfCORSPolicy
	if err := c.doREST(ctx, http.MethodGet, "/"+url.PathEscape(name)+"/cors", nil, "", &policy); err != nil {
		if errors.Is(err, ErrR2BucketNotFound) {
			// 404: either the bucket is missing or it simply has no CORS policy.
			if _, gerr := c.GetBucket(ctx, name); gerr != nil {
				return nil, gerr
			}
			return []CORSRule{}, nil
		}
		return nil, err
	}
	rules := []CORSRule{}
	for _, r := range policy.Rules {
		rules = append(rules, CORSRule{ID: r.ID, AllowedOrigins: r.Allowed.Origins, AllowedMethods: r.Allowed.Methods, AllowedHeaders: r.Allowed.Headers, ExposeHeaders: r.ExposeHeaders, MaxAgeSeconds: r.MaxAgeSeconds})
	}
	return rules, nil
}

func (c *CloudflareR2Client) UpdateBucketCORS(ctx context.Context, name string, rules []CORSRule) ([]CORSRule, error) {
	var doc corsXML
	for _, r := range rules {
		doc.Rules = append(doc.Rules, struct {
			ID             string   `xml:"ID,omitempty"`
			AllowedOrigins []string `xml:"AllowedOrigin"`
			AllowedMethods []string `xml:"AllowedMethod"`
			AllowedHeaders []string `xml:"AllowedHeader,omitempty"`
			ExposeHeaders  []string `xml:"ExposeHeader,omitempty"`
			MaxAgeSeconds  int      `xml:"MaxAgeSeconds,omitempty"`
		}{r.ID, r.AllowedOrigins, r.AllowedMethods, r.AllowedHeaders, r.ExposeHeaders, r.MaxAgeSeconds})
	}
	raw, err := xml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	req, err := c.BuildS3Request(ctx, http.MethodPut, name, "", url.Values{"cors": {""}})
	if err != nil {
		return nil, err
	}
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.ContentLength = int64(len(raw))
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("put bucket cors returned %d", resp.StatusCode)
	}
	return rules, nil
}

func (c *CloudflareR2Client) GetBucketPublicAccess(ctx context.Context, name string) (PublicAccessConfig, error) {
	var managed struct {
		Enabled bool   `json:"enabled"`
		Domain  string `json:"domain"`
	}
	if err := c.doREST(ctx, http.MethodGet, "/"+url.PathEscape(name)+"/domains/managed", nil, "", &managed); err != nil {
		return PublicAccessConfig{}, err
	}
	var custom struct {
		Domains []struct {
			Domain string `json:"domain"`
		} `json:"domains"`
	}
	_ = c.doREST(ctx, http.MethodGet, "/"+url.PathEscape(name)+"/domains/custom", nil, "", &custom)
	cfg := PublicAccessConfig{R2DevEnabled: managed.Enabled, CustomDomains: []string{}, UpdatedAt: time.Now().UTC()}
	if managed.Domain != "" {
		cfg.R2DevDomain = "https://" + managed.Domain
	}
	for _, d := range custom.Domains {
		cfg.CustomDomains = append(cfg.CustomDomains, d.Domain)
	}
	return cfg, nil
}

func (c *CloudflareR2Client) UpdateBucketPublicAccess(ctx context.Context, name string, cfg PublicAccessConfig) (PublicAccessConfig, error) {
	if err := c.doREST(ctx, http.MethodPut, "/"+url.PathEscape(name)+"/domains/managed", map[string]bool{"enabled": cfg.R2DevEnabled}, "", nil); err != nil {
		return PublicAccessConfig{}, err
	}
	for _, d := range cfg.CustomDomains {
		_ = c.doREST(ctx, http.MethodPost, "/"+url.PathEscape(name)+"/domains/custom", map[string]any{"domain": d, "enabled": true}, "", nil)
	}
	return c.GetBucketPublicAccess(ctx, name)
}

func (c *CloudflareR2Client) GetBucketUsage(ctx context.Context, name string) (BucketUsage, error) {
	var out struct {
		PayloadSize  string `json:"payloadSize"`
		MetadataSize string `json:"metadataSize"`
		ObjectCount  string `json:"objectCount"`
	}
	err := c.doREST(ctx, http.MethodGet, "/"+url.PathEscape(name)+"/usage", nil, "", &out)
	if err != nil && !errors.Is(err, ErrR2CredentialsMissing) {
		// The per-bucket /usage route is undocumented and may answer 404 even for a
		// bucket that exists. Only report "not found" when the bucket itself is
		// missing; otherwise derive usage by listing the bucket's objects.
		if _, gerr := c.GetBucket(ctx, name); gerr != nil {
			if errors.Is(gerr, ErrR2BucketNotFound) {
				return BucketUsage{}, ErrR2BucketNotFound
			}
			return BucketUsage{}, err
		}
		if usage, lerr := c.usageFromListing(ctx, name); lerr == nil {
			return usage, nil
		}
		if errors.Is(err, ErrR2BucketNotFound) {
			// Bucket exists but usage is unavailable (and no S3 keys to list objects).
			return BucketUsage{BucketName: name, StorageClass: "Standard", MeasuredAt: time.Now().UTC()}, nil
		}
		return BucketUsage{}, err
	}
	if err != nil {
		return BucketUsage{}, err
	}
	var payload, meta, count int64
	fmt.Sscan(out.PayloadSize, &payload)
	fmt.Sscan(out.MetadataSize, &meta)
	fmt.Sscan(out.ObjectCount, &count)
	return BucketUsage{BucketName: name, ObjectCount: count, PayloadBytes: payload, MetadataBytes: meta, StorageClass: "Standard", MeasuredAt: time.Now().UTC()}, nil
}

// usageFromListing sums object sizes via S3 ListObjectsV2 (bounded to 50 pages).
func (c *CloudflareR2Client) usageFromListing(ctx context.Context, name string) (BucketUsage, error) {
	if !c.hasS3Creds() {
		return BucketUsage{}, ErrR2CredentialsMissing
	}
	usage := BucketUsage{BucketName: name, StorageClass: "Standard", MeasuredAt: time.Now().UTC()}
	token := ""
	for page := 0; page < 50; page++ {
		out, err := c.ListObjectsV2(ctx, name, ListObjectsInput{ContinuationToken: token, MaxKeys: 1000})
		if err != nil {
			return BucketUsage{}, err
		}
		for _, o := range out.Contents {
			usage.ObjectCount++
			usage.PayloadBytes += o.Size
			usage.MetadataBytes += int64(len(o.Key)) + 64
		}
		if !out.IsTruncated || out.NextContinuationToken == "" {
			break
		}
		token = out.NextContinuationToken
	}
	return usage, nil
}

type listXML struct {
	Contents []struct {
		Key          string `xml:"Key"`
		Size         int64  `xml:"Size"`
		ETag         string `xml:"ETag"`
		StorageClass string `xml:"StorageClass"`
		LastModified string `xml:"LastModified"`
	} `xml:"Contents"`
	CommonPrefixes []struct {
		Prefix string `xml:"Prefix"`
	} `xml:"CommonPrefixes"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

func (c *CloudflareR2Client) ListObjectsV2(ctx context.Context, bucket string, in ListObjectsInput) (ListObjectsOutput, error) {
	q := url.Values{"list-type": {"2"}}
	if in.Prefix != "" {
		q.Set("prefix", in.Prefix)
	}
	if in.Delimiter != "" {
		q.Set("delimiter", in.Delimiter)
	}
	if in.ContinuationToken != "" {
		q.Set("continuation-token", in.ContinuationToken)
	}
	if in.MaxKeys > 0 {
		q.Set("max-keys", fmt.Sprintf("%d", in.MaxKeys))
	}
	req, err := c.BuildS3Request(ctx, http.MethodGet, bucket, "", q)
	if err != nil {
		return ListObjectsOutput{}, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return ListObjectsOutput{}, err
	}
	defer resp.Body.Close()
	var doc listXML
	if err := xml.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return ListObjectsOutput{}, err
	}
	out := ListObjectsOutput{Name: bucket, Prefix: in.Prefix, Delimiter: in.Delimiter, MaxKeys: in.MaxKeys, IsTruncated: doc.IsTruncated, NextContinuationToken: doc.NextContinuationToken, Contents: []ObjectSummary{}, CommonPrefixes: []string{}}
	for _, o := range doc.Contents {
		lm, _ := time.Parse(time.RFC3339, o.LastModified)
		out.Contents = append(out.Contents, ObjectSummary{Key: o.Key, Size: o.Size, ETag: o.ETag, StorageClass: o.StorageClass, LastModified: lm})
	}
	for _, p := range doc.CommonPrefixes {
		out.CommonPrefixes = append(out.CommonPrefixes, p.Prefix)
	}
	out.KeyCount = len(out.Contents) + len(out.CommonPrefixes)
	return out, nil
}

func (c *CloudflareR2Client) HeadObject(ctx context.Context, bucket, key string) (ObjectHead, error) {
	req, err := c.BuildS3Request(ctx, http.MethodHead, bucket, key, nil)
	if err != nil {
		return ObjectHead{}, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return ObjectHead{}, err
	}
	defer resp.Body.Close()
	// Upgrade 42: only 2xx means the object exists. Previously every non-404 status
	// (notably 403 AccessDenied from R2 when the S3 token lacks object permissions or
	// the signature is rejected) was reported as a successful HEAD with empty metadata.
	if err := headStatusError(resp.StatusCode); err != nil {
		return ObjectHead{}, err
	}
	lm, _ := http.ParseTime(resp.Header.Get("Last-Modified"))
	return ObjectHead{Key: key, ContentLength: resp.ContentLength, ContentType: resp.Header.Get("Content-Type"), ETag: resp.Header.Get("ETag"), LastModified: lm, Metadata: map[string]string{}}, nil
}

func (c *CloudflareR2Client) DeleteObject(ctx context.Context, bucket, key string) error {
	req, err := c.BuildS3Request(ctx, http.MethodDelete, bucket, key, nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("abort multipart upload returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (c *CloudflareR2Client) DeleteObjects(ctx context.Context, bucket string, keys []string) ([]string, []string, error) {
	deleted, failed := []string{}, []string{}
	for _, k := range keys {
		if err := c.DeleteObject(ctx, bucket, k); err != nil {
			failed = append(failed, k)
			continue
		}
		deleted = append(deleted, k)
	}
	return deleted, failed, nil
}

func (c *CloudflareR2Client) PresignPutObject(_ context.Context, bucket, key, contentType string, ttl time.Duration) (PresignedRequest, error) {
	if !c.hasS3Creds() {
		return PresignedRequest{}, ErrR2CredentialsMissing
	}
	p := c.signer.Presign("PUT", bucket, key, ttl, time.Now())
	if contentType != "" {
		p.Headers = map[string]string{"Content-Type": contentType}
	}
	return p, nil
}

func (c *CloudflareR2Client) PresignGetObject(_ context.Context, bucket, key string, ttl time.Duration) (PresignedRequest, error) {
	if !c.hasS3Creds() {
		return PresignedRequest{}, ErrR2CredentialsMissing
	}
	return c.signer.Presign("GET", bucket, key, ttl, time.Now()), nil
}

func (c *CloudflareR2Client) CreateMultipartUpload(ctx context.Context, bucket, key, _ string) (MultipartUpload, error) {
	req, err := c.BuildS3Request(ctx, http.MethodPost, bucket, key, url.Values{"uploads": {""}})
	if err != nil {
		return MultipartUpload{}, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return MultipartUpload{}, err
	}
	defer resp.Body.Close()
	var doc struct {
		UploadID string `xml:"UploadId"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return MultipartUpload{}, err
	}
	return MultipartUpload{Bucket: bucket, Key: key, UploadID: doc.UploadID, Initiated: time.Now().UTC()}, nil
}

func (c *CloudflareR2Client) CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []CompletedPart) (ObjectHead, error) {
	type partXML struct {
		PartNumber int    `xml:"PartNumber"`
		ETag       string `xml:"ETag"`
	}
	var doc struct {
		XMLName xml.Name  `xml:"CompleteMultipartUpload"`
		Parts   []partXML `xml:"Part"`
	}
	for _, p := range parts {
		doc.Parts = append(doc.Parts, partXML{p.PartNumber, p.ETag})
	}
	raw, _ := xml.Marshal(doc)
	req, err := c.BuildS3Request(ctx, http.MethodPost, bucket, key, url.Values{"uploadId": {uploadID}})
	if err != nil {
		return ObjectHead{}, err
	}
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.ContentLength = int64(len(raw))
	req.Header.Set("Content-Type", "application/xml")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return ObjectHead{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ObjectHead{}, fmt.Errorf("complete multipart upload returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var res struct {
		ETag string `xml:"ETag"`
	}
	_ = xml.NewDecoder(resp.Body).Decode(&res)
	return ObjectHead{Key: key, ETag: res.ETag, LastModified: time.Now().UTC(), Metadata: map[string]string{}}, nil
}

func (c *CloudflareR2Client) AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) error {
	req, err := c.BuildS3Request(ctx, http.MethodDelete, bucket, key, url.Values{"uploadId": {uploadID}})
	if err != nil {
		return err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// NewR2Client selects the stub or live client from configuration.
// live mode is only used when R2_MODE=live; otherwise the safe stub is used.
func NewR2Client(mode, endpoint, accountID, apiToken, accessKey, secretKey string) R2Client {
	if strings.EqualFold(mode, "live") {
		return NewCloudflareR2Client(accountID, apiToken, accessKey, secretKey, endpoint)
	}
	return NewStubR2Client(endpoint, accountID, accessKey, secretKey)
}
