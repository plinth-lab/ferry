package sync

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// S3Provider implements Provider using lightweight AWS SigV4 over pure net/http
// (compatible with Cloudflare R2, Aliyun OSS, MinIO, AWS S3).
type S3Provider struct {
	endpoint  string
	bucket    string
	region    string
	prefix    string
	accessKey string
	secretKey string
	client    *http.Client
}

func NewS3Provider(endpoint, bucket, region, prefix, accessKey, secretKey string) (*S3Provider, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	bucket = strings.Trim(strings.TrimSpace(bucket), "/")
	region = strings.TrimSpace(region)
	if region == "" {
		region = "auto"
	}
	if endpoint == "" || bucket == "" {
		return nil, errors.New("S3/R2 的 Endpoint 和 Bucket 不能为空")
	}
	if accessKey == "" || secretKey == "" {
		return nil, errors.New("S3/R2 的 AccessKey 和 SecretKey 不能为空")
	}
	return &S3Provider{
		endpoint:  endpoint,
		bucket:    bucket,
		region:    region,
		prefix:    strings.Trim(strings.TrimSpace(prefix), "/"),
		accessKey: strings.TrimSpace(accessKey),
		secretKey: strings.TrimSpace(secretKey),
		client:    &http.Client{Timeout: 25 * time.Second},
	}, nil
}

func (s *S3Provider) fullKey(key string) string {
	k := cleanKey(key)
	if s.prefix == "" {
		return k
	}
	if k == "" {
		return s.prefix
	}
	return s.prefix + "/" + k
}

func (s *S3Provider) signAndDo(ctx context.Context, method, objectKey string, query url.Values, body []byte) (*http.Response, error) {
	u, err := url.Parse(s.endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid S3 endpoint: %w", err)
	}
	basePath := strings.TrimRight(u.Path, "/")
	canonPath := basePath + "/" + s.bucket
	if objectKey != "" {
		canonPath += "/" + escapeS3Path(objectKey)
	}
	u.Path = canonPath
	if len(query) > 0 {
		u.RawQuery = canonicalQuery(query)
	}

	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), r)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(body)

	req.Header.Set("Host", u.Host)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}

	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", u.Host, payloadHash, amzDate)
	canonicalReq := strings.Join([]string{
		method,
		canonPath,
		u.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.secretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(s.region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	sig := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))

	auth := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.accessKey, scope, signedHeaders, sig)
	req.Header.Set("Authorization", auth)
	return s.client.Do(req)
}

func (s *S3Provider) Get(ctx context.Context, key string) ([]byte, error) {
	resp, err := s.signAndDo(ctx, http.MethodGet, s.fullKey(key), nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("S3 GET %s failed: HTTP %d %s", key, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

func (s *S3Provider) Put(ctx context.Context, key string, data []byte) error {
	resp, err := s.signAndDo(ctx, http.MethodPut, s.fullKey(key), nil, data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("S3 PUT %s failed: HTTP %d %s", key, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (s *S3Provider) List(ctx context.Context, prefix string) ([]string, error) {
	q := url.Values{}
	q.Set("list-type", "2")
	fp := s.fullKey(prefix)
	if fp != "" && !strings.HasSuffix(fp, "/") {
		fp += "/"
	}
	if fp != "" {
		q.Set("prefix", fp)
	}
	resp, err := s.signAndDo(ctx, http.MethodGet, "", q, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("S3 List failed: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Contents []struct {
			Key string `xml:"Key"`
		} `xml:"Contents"`
	}
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse S3 list XML: %w", err)
	}
	strip := ""
	if s.prefix != "" {
		strip = s.prefix + "/"
	}
	out := make([]string, 0, len(parsed.Contents))
	for _, c := range parsed.Contents {
		k := strings.TrimPrefix(c.Key, strip)
		if k != "" {
			out = append(out, k)
		}
	}
	return out, nil
}

func (s *S3Provider) Test(ctx context.Context) error {
	q := url.Values{}
	q.Set("list-type", "2")
	q.Set("max-keys", "1")
	if s.prefix != "" {
		q.Set("prefix", s.prefix+"/")
	}
	resp, err := s.signAndDo(ctx, http.MethodGet, "", q, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("S3 连接认证失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(data)
	return mac.Sum(nil)
}

func escapeS3Path(p string) string {
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	for i, seg := range segs {
		segs[i] = awsURIEscape(seg)
	}
	return strings.Join(segs, "/")
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, awsURIEscape(k)+"="+awsURIEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

func awsURIEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
