package storage

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// Object is one key in the bucket.
type Object struct {
	Key          string    `xml:"Key"`
	Size         int64     `xml:"Size"`
	LastModified time.Time `xml:"LastModified"`
}

// List returns objects under prefix (single page, up to 1000 keys).
func (c Config) List(ctx context.Context, prefix string) ([]Object, error) {
	_, _, signed, err := c.signServer("GET", "", map[string]string{
		"list-type": "2",
		"prefix":    prefix,
		"max-keys":  "1000",
	}, 5*time.Minute, time.Now())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signed, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return nil, fmt.Errorf("storage list %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out struct {
		Contents []Object `xml:"Contents"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("解析对象列表失败: %w", err)
	}
	sort.Slice(out.Contents, func(i, j int) bool { return out.Contents[i].Key < out.Contents[j].Key })
	return out.Contents, nil
}

// PutFile streams a local file to key with a presigned PUT.
func (c Config) PutFile(ctx context.Context, key, contentType, local string) error {
	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	presigned, err := c.presignPutInternal(key, contentType, 30*time.Minute)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, presigned.URL, io.LimitReader(f, st.Size()))
	if err != nil {
		return err
	}
	req.ContentLength = st.Size()
	for k, v := range presigned.Headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("storage put %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

// Retention keeps the newest n objects under prefix and deletes the rest.
// It returns the deleted keys.
func (c Config) Retention(ctx context.Context, prefix string, n int) ([]string, error) {
	objs, err := c.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	if n < 1 {
		n = 1
	}
	// Newest first by LastModified, fallback key order (names embed timestamps).
	sort.Slice(objs, func(i, j int) bool {
		if objs[i].LastModified.Equal(objs[j].LastModified) {
			return objs[i].Key > objs[j].Key
		}
		return objs[i].LastModified.After(objs[j].LastModified)
	})
	var deleted []string
	for i, o := range objs {
		if i < n {
			continue
		}
		if err := c.DeleteObject(ctx, o.Key); err != nil {
			return deleted, err
		}
		deleted = append(deleted, o.Key)
	}
	return deleted, nil
}

// BackupKey builds the object key for a backup file name.
func BackupKey(prefix, name string) string {
	prefix = strings.Trim(path.Clean("/"+prefix), "/")
	if prefix == "" || prefix == "." {
		return "backups/" + name
	}
	return prefix + "/" + name
}
