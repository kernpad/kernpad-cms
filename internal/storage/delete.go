package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// PresignDelete returns a signed URL that deletes the object with HTTP DELETE.
// S3, R2, MinIO and OSS all accept a presigned DELETE with UNSIGNED-PAYLOAD.
func (c Config) PresignDelete(key string, ttl time.Duration) (string, error) {
	_, _, signedURL, err := c.sign("DELETE", key, nil, ttl, time.Now())
	return signedURL, err
}

// DeleteObject removes an uploaded object. It is best effort: callers log and
// move on when the remote side is unreachable, because the local row is the
// source of truth for the admin list.
func (c Config) DeleteObject(ctx context.Context, key string) error {
	if !c.Enabled() {
		return nil
	}
	_, _, url, err := c.signServer("DELETE", key, nil, 5*time.Minute, time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("storage delete %d: %s", resp.StatusCode, msg)
	}
	return nil
}
