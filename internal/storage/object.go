package storage

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ObjectInfo is a listed object under the configured bucket/prefix.
type ObjectInfo struct {
	Key  string
	Size int64
}

type listBucketResult struct {
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
	Contents              []struct {
		Key  string `xml:"Key"`
		Size int64  `xml:"Size"`
	} `xml:"Contents"`
}

// ListObjects lists every object under prefix using S3 ListObjectsV2.
func (c Config) ListObjects(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("对象存储未配置完整")
	}
	var out []ObjectInfo
	token := ""
	for page := 0; page < 100; page++ {
		extra := map[string]string{"list-type": "2", "max-keys": "1000"}
		if prefix != "" {
			extra["prefix"] = prefix
		}
		if token != "" {
			extra["continuation-token"] = token
		}
		_, _, signedURL, err := c.signServer("GET", "", extra, 5*time.Minute, time.Now())
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
		if err != nil {
			return nil, err
		}
		client := &http.Client{Timeout: 60 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if rerr != nil {
			return nil, rerr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("storage list %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
		}
		var pageRes listBucketResult
		if err := xml.Unmarshal(data, &pageRes); err != nil {
			return nil, fmt.Errorf("storage list parse: %w", err)
		}
		for _, obj := range pageRes.Contents {
			if obj.Key != "" {
				out = append(out, ObjectInfo{Key: obj.Key, Size: obj.Size})
			}
		}
		if !pageRes.IsTruncated || pageRes.NextContinuationToken == "" {
			return out, nil
		}
		token = pageRes.NextContinuationToken
	}
	return out, nil
}

// OpenObject streams a stored object through a short-lived presigned GET.
// The caller owns closing the returned reader.
func (c Config) OpenObject(ctx context.Context, key string) (io.ReadCloser, string, int64, error) {
	if !c.Enabled() {
		return nil, "", 0, fmt.Errorf("存储未启用")
	}
	signed, err := c.presignGetInternal(key, 5*time.Minute)
	if err != nil {
		return nil, "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signed, nil)
	if err != nil {
		return nil, "", 0, err
	}
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		resp.Body.Close()
		return nil, "", 0, fmt.Errorf("storage get %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return resp.Body, resp.Header.Get("Content-Type"), resp.ContentLength, nil
}

// GetObject downloads a stored object through a short-lived presigned GET.
func (c Config) GetObject(ctx context.Context, key string) ([]byte, string, error) {
	rc, ct, _, err := c.OpenObject(ctx, key)
	if err != nil {
		return nil, "", err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 40<<20))
	if err != nil {
		return nil, "", err
	}
	return data, ct, nil
}

// PutObject uploads bytes with a presigned PUT (used by derivative jobs).
func (c Config) PutObject(ctx context.Context, key, contentType string, data []byte) error {
	if !c.Enabled() {
		return fmt.Errorf("存储未启用")
	}
	presigned, err := c.presignPutInternal(key, contentType, 10*time.Minute)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, presigned.URL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	for k, v := range presigned.Headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("storage put %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
