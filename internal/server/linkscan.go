package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var hrefRE = regexp.MustCompile(`(?i)<a[^>]+href="([^"#]+)"`)

// scanLinks probes the site's own URLs (home, published content, and one level
// of internal links found on those pages) and stores the results for the admin
// report. It never follows external hosts.
func (s *Server) scanLinks(ctx context.Context, base string) (int, error) {
	base = strings.TrimRight(base, "/")
	if base == "" {
		return 0, fmt.Errorf("empty base url")
	}
	seed := []string{base + "/"}
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT type, slug FROM kp_content
		WHERE status='published' AND deleted_at IS NULL ORDER BY COALESCE(published_at,created_at) DESC LIMIT 300`)
	if err == nil {
		for rows.Next() {
			var typ, slug string
			if rows.Scan(&typ, &slug) == nil {
				if typ == "page" {
					seed = append(seed, base+"/"+url.PathEscape(slug))
				} else {
					seed = append(seed, base+"/posts/"+url.PathEscape(slug))
				}
			}
		}
		rows.Close()
	}
	seen := map[string]bool{}
	queue := make([]string, 0, len(seed)+200)
	for _, u := range seed {
		if !seen[u] {
			seen[u] = true
			queue = append(queue, u)
		}
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	var checked int
	for i := 0; i < len(queue) && checked < 400; i++ {
		batch := queue[i:]
		if len(batch) > 6 {
			batch = batch[:6]
		}
		i += len(batch) - 1
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, u := range batch {
			wg.Add(1)
			go func(target string) {
				defer wg.Done()
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
				if err != nil {
					return
				}
				req.Header.Set("User-Agent", "Kernpad-LinkCheck/1.0")
				resp, err := client.Do(req)
				if err != nil {
					_ = s.Store.RecordLinkCheck(ctx, target, 0, false, err.Error())
					mu.Lock()
					checked++
					mu.Unlock()
					return
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
				resp.Body.Close()
				status := resp.StatusCode
				if status >= 400 {
					_ = s.Store.RecordLinkCheck(ctx, target, status, false, resp.Status)
				} else {
					_ = s.Store.RecordLinkCheck(ctx, target, status, true, "")
				}
				mu.Lock()
				checked++
				if strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
					for _, m := range hrefRE.FindAllStringSubmatch(string(body), 80) {
						href := strings.TrimSpace(m[1])
						if !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") {
							continue
						}
						full := base + href
						if seen[full] || len(seen) >= 400 {
							continue
						}
						seen[full] = true
						queue = append(queue, full)
					}
				}
				mu.Unlock()
			}(u)
		}
		wg.Wait()
	}
	return checked, nil
}
