// Package storage builds S3-compatible presigned URLs so browsers can upload
// media straight to the bucket without proxying bytes through Kernpad.
//
// Only the subset Kernpad needs is implemented: virtual-host or path-style
// PUT/GET URLs signed with AWS Signature Version 4, using UNSIGNED-PAYLOAD
// (normal for presigned browser uploads). Works with AWS S3, Aliyun OSS,
// MinIO, Cloudflare R2 and other S3-compatible services.
package storage

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Config is the resolved object-storage configuration.
type Config struct {
	Driver           string // "s3" enables direct upload
	Endpoint         string // scheme://host[:port]
	InternalEndpoint string // optional server-side endpoint (e.g. http://minio:9000)
	Region           string
	Bucket           string
	AccessKey        string
	SecretKey        string
	PublicBase       string // CDN/bucket public prefix, no trailing slash
	PathPrefix       string // optional key prefix such as "media"
	ForcePathStyle   bool
	Private          bool // bucket is private: serve via signed proxy
}

// FromSettings reads the storage.* settings written by the admin UI.
func FromSettings(st map[string]string) Config {
	return Config{
		Driver:           strings.TrimSpace(st["storage.driver"]),
		Endpoint:         strings.TrimSpace(st["storage.endpoint"]),
		InternalEndpoint: strings.TrimSpace(st["storage.internal_endpoint"]),
		Region:           strings.TrimSpace(st["storage.region"]),
		Bucket:           strings.TrimSpace(st["storage.bucket"]),
		AccessKey:        strings.TrimSpace(st["storage.access_key"]),
		SecretKey:        st["storage.secret_key"],
		PublicBase:       strings.TrimRight(strings.TrimSpace(st["storage.public_base"]), "/"),
		PathPrefix:       strings.Trim(strings.TrimSpace(st["storage.path_prefix"]), "/"),
		ForcePathStyle:   st["storage.force_path_style"] == "1",
		Private:          st["storage.private"] == "1",
	}
}

// Enabled reports whether direct upload is selected.
func (c Config) Enabled() bool { return c.Driver == "s3" }

// Ready reports whether enough configuration exists to sign requests.
func (c Config) Ready() bool {
	if !c.Enabled() || c.Endpoint == "" || c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
		return false
	}
	return c.Private || c.PublicBase != ""
}

// KeyFor builds a collision-free object key under the configured prefix.
func (c Config) KeyFor(id, name string, now time.Time) string {
	ext := strings.ToLower(path.Ext(name))
	parts := []string{}
	if c.PathPrefix != "" {
		parts = append(parts, c.PathPrefix)
	}
	parts = append(parts, now.UTC().Format("2006/01"), id+ext)
	return strings.Join(parts, "/")
}

// BaseURL is the prefix used when the server builds media URLs.
// Private buckets route through our signed proxy; public buckets use CDN/bucket.
func (c Config) BaseURL() string {
	if c.Private {
		return "/media/proxy"
	}
	return strings.TrimRight(c.PublicBase, "/")
}

// PublicURL returns the browser-facing URL for an object key.
func (c Config) PublicURL(key string) string {
	if c.Private {
		return "/media/proxy/" + strings.TrimLeft(key, "/")
	}
	return strings.TrimRight(c.PublicBase, "/") + "/" + strings.TrimLeft(key, "/")
}

// Presigned describes a browser upload target.
type Presigned struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	Key       string            `json:"key"`
	PublicURL string            `json:"public_url"`
	Expires   int               `json:"expires"`
}

// PresignPut returns a PUT URL valid for ttl seconds.
func (c Config) PresignPut(key, contentType string, ttl time.Duration) (Presigned, error) {
	return c.presignPut(key, contentType, ttl, false)
}

func (c Config) presignPutInternal(key, contentType string, ttl time.Duration) (Presigned, error) {
	return c.presignPut(key, contentType, ttl, true)
}

func (c Config) presignPut(key, contentType string, ttl time.Duration, internal bool) (Presigned, error) {
	_, _, signedURL, err := c.signEndpoint("PUT", key, nil, ttl, time.Now(), internal)
	if err != nil {
		return Presigned{}, err
	}
	return Presigned{
		URL:       signedURL,
		Method:    "PUT",
		Headers:   map[string]string{"Content-Type": contentType},
		Key:       key,
		PublicURL: c.PublicURL(key),
		Expires:   int(ttl.Seconds()),
	}, nil
}

// PresignGet returns a signed GET URL (used for private buckets and tests).
func (c Config) PresignGet(key string, ttl time.Duration) (string, error) {
	_, _, signedURL, err := c.signEndpoint("GET", key, nil, ttl, time.Now(), false)
	return signedURL, err
}

func (c Config) sign(method, key string, extra map[string]string, ttl time.Duration, now time.Time) (*url.URL, string, string, error) {
	return c.signEndpoint(method, key, extra, ttl, now, false)
}

func (c Config) signServer(method, key string, extra map[string]string, ttl time.Duration, now time.Time) (*url.URL, string, string, error) {
	return c.signEndpoint(method, key, extra, ttl, now, true)
}

func (c Config) presignGetInternal(key string, ttl time.Duration) (string, error) {
	_, _, signedURL, err := c.signEndpoint("GET", key, nil, ttl, time.Now(), true)
	return signedURL, err
}

func (c Config) signEndpoint(method, key string, extra map[string]string, ttl time.Duration, now time.Time, internal bool) (*url.URL, string, string, error) {
	if !c.Ready() {
		return nil, "", "", fmt.Errorf("对象存储未配置完整")
	}
	if ttl <= 0 || ttl > 7*24*time.Hour {
		ttl = 15 * time.Minute
	}
	endpoint := c.Endpoint
	if internal && c.InternalEndpoint != "" {
		endpoint = c.InternalEndpoint
	}
	base, err := url.Parse(endpoint)
	if err != nil || base.Host == "" {
		return nil, "", "", fmt.Errorf("对象存储 endpoint 无效")
	}
	scheme := base.Scheme
	if scheme == "" {
		scheme = "https"
	}
	host := base.Host
	canonPath := "/" + escapePath(strings.TrimLeft(key, "/"))
	if c.ForcePathStyle {
		canonPath = "/" + escapePath(c.Bucket) + canonPath
	} else {
		host = c.Bucket + "." + host
	}
	region := c.Region
	if region == "" {
		region = "us-east-1"
	}
	amzDate := now.UTC().Format("20060102T150405Z")
	date := now.UTC().Format("20060102")
	scope := date + "/" + region + "/s3/aws4_request"
	q := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    c.AccessKey + "/" + scope,
		"X-Amz-Date":          amzDate,
		"X-Amz-Expires":       strconv.Itoa(int(ttl.Seconds())),
		"X-Amz-SignedHeaders": "host",
	}
	for k, v := range extra {
		q[k] = v
	}
	canonicalQuery := canonicalQueryString(q)
	canonicalRequest := strings.Join([]string{
		method,
		canonPath,
		canonicalQuery,
		"host:" + host + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")
	hashed := sha256Hex(canonicalRequest)
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, hashed}, "\n")
	signingKey := deriveKey(c.SecretKey, date, region, "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	signedURL := scheme + "://" + host + canonPath + "?" + canonicalQuery + "&X-Amz-Signature=" + signature
	parsed, err := url.Parse(signedURL)
	if err != nil {
		return nil, "", "", err
	}
	return parsed, canonPath, signedURL, nil
}

func deriveKey(secret, date, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), date)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// escapePath percent-encodes every byte outside the RFC 3986 unreserved set,
// keeping "/" separators.
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = escapeSegment(seg)
	}
	return strings.Join(parts, "/")
}

func escapeSegment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' || ch == '~' {
			b.WriteByte(ch)
		} else {
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

func canonicalQueryString(q map[string]string) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, escapeSegment(k)+"="+escapeSegment(q[k]))
	}
	return strings.Join(parts, "&")
}
