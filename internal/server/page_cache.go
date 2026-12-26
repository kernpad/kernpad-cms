package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// pageCache is a small in-memory full-page cache for anonymous HTML GETs.
type cachedPage struct {
	body    []byte
	headers http.Header
	expires time.Time
}

type pageCache struct {
	mu       sync.RWMutex
	items    map[string]*cachedPage
	maxBytes int
	curBytes int
	hits     int64
	misses   int64
	prewarm  prewarmState
	epoch    int64
	epochAt  time.Time
}

type prewarmState struct {
	Running  bool      `json:"running"`
	Total    int       `json:"total"`
	Done     int       `json:"done"`
	LastRun  time.Time `json:"last_run"`
	LastURLs int       `json:"last_urls,omitempty"`
	LastErr  string    `json:"last_err,omitempty"`
}

func newPageCache() *pageCache {
	return &pageCache{items: map[string]*cachedPage{}, maxBytes: 32 << 20}
}

func (c *pageCache) get(key string) (*cachedPage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if !ok {
		c.misses++
		return nil, false
	}
	if time.Now().After(it.expires) {
		c.curBytes -= len(it.body)
		delete(c.items, key)
		c.misses++
		return nil, false
	}
	c.hits++
	return it, true
}

func (c *pageCache) put(key string, body []byte, hdr http.Header, ttl time.Duration) {
	if ttl <= 0 || len(body) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.items[key]; ok {
		c.curBytes -= len(old.body)
		delete(c.items, key)
	}
	for c.curBytes+len(body) > c.maxBytes && len(c.items) > 0 {
		for k, v := range c.items {
			c.curBytes -= len(v.body)
			delete(c.items, k)
			break
		}
	}
	if len(body) > c.maxBytes {
		return
	}
	cp := make(http.Header, len(hdr))
	for k, v := range hdr {
		cp[k] = append([]string(nil), v...)
	}
	c.items[key] = &cachedPage{body: append([]byte(nil), body...), headers: cp, expires: time.Now().Add(ttl)}
	c.curBytes += len(body)
}

func (c *pageCache) purge() {
	c.mu.Lock()
	c.items = map[string]*cachedPage{}
	c.curBytes = 0
	c.mu.Unlock()
}

func (c *pageCache) stats() (items, bytes int, hits, misses int64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.items), c.curBytes, c.hits, c.misses
}

func (c *pageCache) currentEpoch() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.epoch
}

func (s *Server) sharedCacheEnabled(ctx context.Context) bool {
	return s.Store != nil && s.Store.Settings(ctx)["cache.shared"] == "1"
}

func (s *Server) cacheTTL(ctx context.Context) time.Duration {
	raw := strings.TrimSpace(s.Store.Settings(ctx)["cache.page_ttl"])
	if raw == "" {
		return 60 * time.Second
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	if n > 3600 {
		n = 3600
	}
	return time.Duration(n) * time.Second
}

func cacheablePath(p string) bool {
	if p == "/" {
		return true
	}
	for _, skip := range []string{"/admin", "/api/", "/media/", "/assets/", "/themes/", "/uploads/",
		"/healthz", "/metrics", "/preview/", "/reader", "/favicon", "/robots.txt", "/sitemap.xml", "/feed.xml"} {
		if strings.HasPrefix(p, skip) {
			return false
		}
	}
	return true
}

// pageCacheMiddleware serves anonymous full-page HTML from memory when fresh.
func (s *Server) pageCacheMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.syncCacheEpoch(r.Context())
		ttl := s.cacheTTL(r.Context())
		if r.Method != http.MethodGet || ttl <= 0 || s.pageCache == nil || !cacheablePath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		for _, ck := range []string{SessionCookie, ReaderCookie, "kp_preview_theme", "kp_csrf"} {
			if c, err := r.Cookie(ck); err == nil && c.Value != "" {
				next.ServeHTTP(w, r)
				return
			}
		}
		// Full-page cache hits must not bypass the WAF ban list or per-IP
		// budget. Run the gate once here and mark the request so the route
		// middleware below does not charge the budget a second time.
		if !s.wafCheck(w, r) {
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), wafCheckedKey, true))
		key := r.Host + "|" + r.URL.RequestURI()
		shared := s.sharedCacheEnabled(r.Context())
		epoch := s.pageCache.currentEpoch()
		backend := cacheBackendName(r.Context(), s)
		if it, ok := s.pageCache.get(key); ok {
			for k, v := range it.headers {
				w.Header()[k] = v
			}
			w.Header().Set("X-Page-Cache", "HIT")
			w.Header().Set("X-Page-Cache-Store", "memory")
			w.Header().Set("Age", strconv.Itoa(int(time.Since(it.expires.Add(-ttl)).Seconds())))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(it.body)
			return
		}
		if shared && backend == "redis" {
			if it, ok := s.redisPageGet(r.Context(), key, epoch); ok {
				for k, v := range it.headers {
					w.Header()[k] = v
				}
				s.pageCache.put(key, it.body, it.headers, ttl)
				w.Header().Set("X-Page-Cache", "HIT")
				w.Header().Set("X-Page-Cache-Store", "redis")
				age := int(time.Since(it.expires.Add(-ttl)).Seconds())
				if age < 0 {
					age = 0
				}
				w.Header().Set("Age", strconv.Itoa(age))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(it.body)
				return
			}
		}
		if shared && backend == "db" && s.Store != nil {
			if entry, err := s.Store.GetSharedPage(r.Context(), key, epoch, time.Now()); err == nil && entry != nil {
				var hdr http.Header
				if entry.Headers != "" {
					_ = json.Unmarshal([]byte(entry.Headers), &hdr)
				}
				for k, v := range hdr {
					w.Header()[k] = v
				}
				s.pageCache.put(key, entry.Body, hdr, ttl)
				w.Header().Set("X-Page-Cache", "HIT")
				w.Header().Set("X-Page-Cache-Store", "shared")
				w.Header().Set("Age", strconv.Itoa(int(time.Now().Unix()-entry.ExpiresAt+int64(ttl.Seconds()))))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(entry.Body)
				return
			}
		}
		rec := &bufferedResponse{header: make(http.Header), status: http.StatusOK}
		next.ServeHTTP(rec, r)
		rec.header.Set("X-Page-Cache", "MISS")
		ct := rec.header.Get("Content-Type")
		if rec.status == http.StatusOK && strings.HasPrefix(ct, "text/html") && len(rec.body) <= 4<<20 &&
			rec.header.Get("Cache-Control") != "no-store" &&
			!bytes.Contains(rec.body, []byte(`name="csrf"`)) {
			storeHdr := make(http.Header, len(rec.header))
			for k, v := range rec.header {
				if k == "Content-Length" || k == "Set-Cookie" {
					continue
				}
				storeHdr[k] = v
			}
			storeHdr.Set("Content-Type", ct)
			s.pageCache.put(key, rec.body, storeHdr, ttl)
			if shared && s.Store != nil {
				if backend == "redis" {
					s.redisPagePut(r.Context(), key, epoch, rec.body, storeHdr, ttl)
				} else if backend == "db" {
					if hj, jerr := json.Marshal(storeHdr); jerr == nil {
						if perr := s.Store.PutSharedPage(r.Context(), key, rec.body, string(hj),
							time.Now().Add(ttl).Unix(), epoch); perr != nil && s.Logger != nil {
							s.Logger.Debug("shared page cache put failed", "err", perr)
						}
					}
				}
			}
		}
		for k, v := range rec.header {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(rec.body)
		}
	})
}

// syncCacheEpoch purges this instance's cache when another instance bumped
// the shared cache epoch in the database (multi-instance deployments).
func (s *Server) syncCacheEpoch(ctx context.Context) {
	if s.pageCache == nil || s.Store == nil {
		return
	}
	s.pageCache.mu.RLock()
	due := time.Since(s.pageCache.epochAt) >= time.Second
	cur := s.pageCache.epoch
	s.pageCache.mu.RUnlock()
	if !due {
		return
	}
	ep, err := s.Store.CacheEpoch(ctx)
	if err != nil {
		return
	}
	s.pageCache.mu.Lock()
	s.pageCache.epochAt = time.Now()
	if cur != 0 && ep != cur {
		s.pageCache.items = map[string]*cachedPage{}
		s.pageCache.curBytes = 0
	}
	s.pageCache.epoch = ep
	s.pageCache.mu.Unlock()
}

type bufferedResponse struct {
	header http.Header
	status int
	body   []byte
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) WriteHeader(code int) {
	b.status = code
}
func (b *bufferedResponse) Write(p []byte) (int, error) {
	b.body = append(b.body, p...)
	return len(p), nil
}
func (b *bufferedResponse) Flush() {}

// gzipMiddleware compresses text responses when the client accepts gzip.
func (s *Server) gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Method == http.MethodHead ||
			strings.Contains(r.URL.Path, "/stream") || strings.Contains(r.URL.Path, "/media/") {
			next.ServeHTTP(w, r)
			return
		}
		if s.Store.Settings(r.Context())["cache.gzip"] == "0" {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w, req: r}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	req         *http.Request
	gz          *gzip.Writer
	wroteHeader bool
	skip        bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	g.Header().Add("Vary", "Accept-Encoding")
	ct := g.Header().Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(nil)
	}
	if code != http.StatusOK || g.Header().Get("Content-Encoding") != "" || !compressibleType(ct) {
		g.skip = true
		g.ResponseWriter.WriteHeader(code)
		return
	}
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	g.ResponseWriter.WriteHeader(code)
	g.gz = gzip.NewWriter(g.ResponseWriter)
}

func compressibleType(ct string) bool {
	ct = strings.ToLower(ct)
	for _, p := range []string{"text/", "application/json", "application/javascript", "application/xml",
		"image/svg+xml", "application/manifest+json", "application/rss+xml"} {
		if strings.Contains(ct, p) {
			return true
		}
	}
	return false
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.skip || g.gz == nil {
		return g.ResponseWriter.Write(p)
	}
	return g.gz.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) close() {
	if g.gz != nil {
		_ = g.gz.Close()
		g.gz = nil
	}
}

// purgeCacheOnAudit invalidates the page cache after mutations.
func (s *Server) purgeCacheOnAudit(action string) {
	s.purgeCacheOnAuditCtx(context.Background(), action)
}

func (s *Server) purgeCacheOnAuditCtx(ctx context.Context, action string) {
	if s.pageCache == nil {
		return
	}
	for _, p := range []string{"content.", "settings.", "theme.", "comment.", "page.", "taxonomy.",
		"menu.", "redirect.", "widget.", "form.", "newsletter.", "market.", "reader.", "review.", "media."} {
		if strings.HasPrefix(action, p) {
			s.pageCache.purge()
			if s.Store != nil {
				if ep, err := s.Store.BumpCacheEpoch(ctx); err == nil {
					s.pageCache.mu.Lock()
					s.pageCache.epoch = ep
					s.pageCache.epochAt = time.Now()
					s.pageCache.mu.Unlock()
					s.redisPublishInvalidation(ctx, ep)
				}
				_ = s.Store.PurgeSharedPages(ctx)
			}
			return
		}
	}
}

// apiCachePrewarm warms the page cache in the background.
func (s *Server) apiCachePrewarm(w http.ResponseWriter, r *http.Request) {
	if s.pageCache == nil {
		writeError(w, http.StatusServiceUnavailable, "cache_disabled", "页面缓存未启用")
		return
	}
	s.pageCache.mu.Lock()
	if s.pageCache.prewarm.Running {
		s.pageCache.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "running": true, "note": "预热正在进行"})
		return
	}
	s.pageCache.prewarm.Running = true
	s.pageCache.mu.Unlock()
	base := strings.TrimRight(s.baseURLFor(r.Context()), "/")
	ctx := r.Context()
	go func() {
		defer func() {
			s.pageCache.mu.Lock()
			s.pageCache.prewarm.Running = false
			s.pageCache.prewarm.LastRun = time.Now()
			s.pageCache.mu.Unlock()
		}()
		urls := s.prewarmURLs(ctx, base)
		s.pageCache.mu.Lock()
		s.pageCache.prewarm.Total = len(urls)
		s.pageCache.prewarm.Done = 0
		s.pageCache.prewarm.LastURLs = len(urls)
		s.pageCache.mu.Unlock()
		cl := &http.Client{Timeout: 20 * time.Second}
		for _, u := range urls {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err == nil {
				req.Header.Set("User-Agent", "Kernpad-Prewarm/"+s.Version)
				if resp, err2 := cl.Do(req); err2 == nil {
					_, _ = bytes.NewBuffer(nil).ReadFrom(resp.Body)
					resp.Body.Close()
				}
			}
			s.pageCache.mu.Lock()
			s.pageCache.prewarm.Done++
			s.pageCache.mu.Unlock()
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "started": true})
}

func (s *Server) prewarmURLs(ctx context.Context, base string) []string {
	if base == "" {
		return nil
	}
	urls := []string{base + "/", base + "/archives", base + "/categories", base + "/tags", base + "/search"}
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT type, slug FROM kp_content WHERE status = 'published' ORDER BY created_at DESC LIMIT 200")
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var typ, slug string
			if rows.Scan(&typ, &slug) == nil && slug != "" {
				if typ == "page" {
					urls = append(urls, base+"/"+slug)
				} else {
					urls = append(urls, base+"/posts/"+slug)
				}
			}
		}
	}
	return urls
}

func (s *Server) apiCacheStats(w http.ResponseWriter, r *http.Request) {
	if s.pageCache == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	items, bytes, hits, misses := s.pageCache.stats()
	s.pageCache.mu.RLock()
	state := s.pageCache.prewarm
	s.pageCache.mu.RUnlock()
	resp := map[string]any{
		"enabled": true, "items": items, "bytes": bytes, "hits": hits, "misses": misses,
		"ttl_seconds": int(s.cacheTTL(r.Context()).Seconds()),
		"gzip":        s.Store.Settings(r.Context())["cache.gzip"] != "0",
		"prewarm":     state,
		"shared":      s.sharedCacheEnabled(r.Context()),
	}
	if resp["shared"].(bool) {
		if sc, sb, err := s.Store.SharedPageStats(r.Context(), time.Now().Unix()); err == nil {
			resp["shared_items"] = sc
			resp["shared_bytes"] = sb
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// cleanupSharedCache removes expired entries from the shared page cache table.
func (s *Server) cleanupSharedCache(ctx context.Context) {
	if s.Store == nil || s.Store.Settings(ctx)["cache.shared"] != "1" {
		return
	}
	if _, err := s.Store.CleanupSharedPages(ctx, time.Now().Unix()); err != nil && s.Logger != nil {
		s.Logger.Debug("shared page cache cleanup failed", "err", err)
	}
}
