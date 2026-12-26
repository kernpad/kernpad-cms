// Package webdav is a minimal WebDAV client used to copy backups to a remote
// drive (Nextcloud, 坚果云, Synology, generic WebDAV). It implements only what
// the backup flow needs: create collections and PUT files.
package webdav

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// Client talks to a WebDAV collection.
type Client struct {
	BaseURL string
	User    string
	Pass    string
	HTTP    *http.Client
}

// New builds a client; baseURL may include a path prefix (e.g. /dav/kernpad).
func New(baseURL, user, pass string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		User:    user,
		Pass:    pass,
		HTTP:    &http.Client{Timeout: 2 * time.Minute},
	}
}

func (c *Client) urlFor(rel string) string {
	return c.BaseURL + "/" + strings.TrimLeft(path.Join("/", rel), "/")
}

func (c *Client) do(ctx context.Context, method, rel string, body []byte, contentType string) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.urlFor(rel), r)
	if err != nil {
		return nil, err
	}
	if c.User != "" {
		req.SetBasicAuth(c.User, c.Pass)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// EnsureDir creates the collection and its parents (MKCOL), ignoring 405
// (already exists).
func (c *Client) EnsureDir(ctx context.Context, rel string) error {
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	cur := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		cur = path.Join(cur, p)
		resp, err := c.do(ctx, "MKCOL", cur, nil, "")
		if err != nil {
			return err
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			continue
		}
		// 405 = already exists; some servers answer 301/409 for existing dirs.
		if resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusConflict {
			continue
		}
		return fmt.Errorf("mkcol %s: %s", cur, resp.Status)
	}
	return nil
}

// Put uploads data to rel, creating the parent collection first.
func (c *Client) Put(ctx context.Context, rel string, data []byte) error {
	dir := path.Dir(strings.Trim(rel, "/"))
	if dir != "." && dir != "" {
		if err := c.EnsureDir(ctx, dir); err != nil {
			return err
		}
	}
	resp, err := c.do(ctx, http.MethodPut, rel, data, "application/octet-stream")
	if err != nil {
		return err
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("put %s: %s", rel, resp.Status)
	}
	return nil
}

// Ping verifies the collection is reachable (PROPFIND depth 0).
func (c *Client) Ping(ctx context.Context, rel string) error {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", c.urlFor(rel), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	if c.User != "" {
		req.SetBasicAuth(c.User, c.Pass)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusMultiStatus, http.StatusOK, http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return errors.New("远程目录不存在（可先上传一次自动创建）")
	case http.StatusUnauthorized:
		return errors.New("认证失败（用户名或密码/应用密码）")
	}
	return fmt.Errorf("propfind: %s", resp.Status)
}

// QuickURL validates a base URL shape.
func QuickURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid webdav url")
	}
	return nil
}
