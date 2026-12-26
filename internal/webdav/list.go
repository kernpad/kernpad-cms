package webdav

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

// File is a remote collection entry.
type File struct {
	Name    string
	Size    int64
	ModTime time.Time
}

// List returns files under rel (PROPFIND depth 1). Directories are skipped.
func (c *Client) List(ctx context.Context, rel string) ([]File, error) {
	body := `<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:"><D:prop><D:getcontentlength/><D:getlastmodified/><D:resourcetype/></D:prop></D:propfind>`
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", c.urlFor(rel), strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	if c.User != "" {
		req.SetBasicAuth(c.User, c.Pass)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMultiStatus && resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("propfind list: %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return ParseMultiStatus(raw, rel)
}

type multiStatus struct {
	Responses []struct {
		Href  string `xml:"href"`
		Props []struct {
			Length       string `xml:"getcontentlength"`
			LastModified string `xml:"getlastmodified"`
			ResourceType struct {
				Collection *struct{} `xml:"collection"`
			} `xml:"resourcetype"`
		} `xml:"propstat>prop"`
	} `xml:"response"`
}

// ParseMultiStatus extracts files from a PROPFIND response. rel is the
// collection path used to strip the server prefix.
func ParseMultiStatus(raw []byte, rel string) ([]File, error) {
	var ms multiStatus
	if err := xml.Unmarshal(raw, &ms); err != nil {
		return nil, fmt.Errorf("parse propfind: %w", err)
	}
	base := "/" + strings.Trim(rel, "/")
	out := make([]File, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		href := r.Href
		if u, err := url.PathUnescape(href); err == nil {
			href = u
		}
		if href == "" || strings.HasSuffix(href, "/") {
			continue
		}
		if !strings.HasPrefix(href, base+"/") && base != "/" {
			// Some servers return absolute URLs; match on suffix.
			if !strings.Contains(href, base+"/") {
				continue
			}
		}
		f := File{Name: path.Base(href)}
		for _, p := range r.Props {
			if p.ResourceType.Collection != nil {
				f.Name = ""
				break
			}
			fmt.Sscanf(p.Length, "%d", &f.Size)
			if t, err := http.ParseTime(p.LastModified); err == nil {
				f.ModTime = t
			}
			break
		}
		if f.Name != "" {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Stat returns the size and ETag of one file (PROPFIND depth 0).
func (c *Client) Stat(ctx context.Context, rel string) (int64, string, error) {
	body := `<?xml version="1.0"?><D:propfind xmlns:D="DAV:"><D:prop><D:getcontentlength/><D:getetag/></D:prop></D:propfind>`
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", c.urlFor(rel), strings.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Depth", "0")
	if c.User != "" {
		req.SetBasicAuth(c.User, c.Pass)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusMultiStatus && resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("propfind stat: %s", resp.Status)
	}
	var ms struct {
		Responses []struct {
			Props []struct {
				Length string `xml:"getcontentlength"`
				ETag   string `xml:"getetag"`
			} `xml:"propstat>prop"`
		} `xml:"response"`
	}
	if err := xml.Unmarshal(raw, &ms); err != nil {
		return 0, "", err
	}
	if len(ms.Responses) == 0 || len(ms.Responses[0].Props) == 0 {
		return 0, "", fmt.Errorf("propfind stat: empty response")
	}
	var size int64
	fmt.Sscanf(ms.Responses[0].Props[0].Length, "%d", &size)
	return size, strings.Trim(ms.Responses[0].Props[0].ETag, `"`), nil
}

// Get downloads a file.
func (c *Client) Get(ctx context.Context, rel string) ([]byte, error) {
	resp, err := c.do(ctx, http.MethodGet, rel, nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("get %s: %s", rel, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 512<<20))
}

// Delete removes a file.
func (c *Client) Delete(ctx context.Context, rel string) error {
	resp, err := c.do(ctx, http.MethodDelete, rel, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("delete %s: %s", rel, resp.Status)
	}
	return nil
}

// Prune removes old backup archives, keeping the newest keepCount files and
// dropping files older than keepDays (when > 0). Only kernpad-*.db[.enc]
// names are touched.
func Prune(files []File, keepCount, keepDays int, now time.Time) []string {
	type item struct {
		name string
		mod  time.Time
	}
	var backups []item
	for _, f := range files {
		n := f.Name
		if !strings.HasPrefix(n, "kernpad-") {
			continue
		}
		if !strings.HasSuffix(n, ".db") && !strings.HasSuffix(n, ".db.enc") {
			continue
		}
		backups = append(backups, item{name: n, mod: f.ModTime})
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].name > backups[j].name })
	var remove []string
	for i, b := range backups {
		if keepCount > 0 && i >= keepCount {
			remove = append(remove, b.name)
			continue
		}
		if keepDays > 0 && !b.mod.IsZero() && now.Sub(b.mod) > time.Duration(keepDays)*24*time.Hour {
			remove = append(remove, b.name)
		}
	}
	return remove
}
