package server

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// handleVersion exposes the running build version.
func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{\"version\":\"" + s.Version + "\"}"))
}

// handleManifest serves the Web App Manifest so the site can be installed as
// a standalone app on desktop and mobile.
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	name := pickText(st["site.title"], "Kernpad")
	short := pickText(st["site.short_name"], name)
	desc := pickText(st["site.description"], pickText(st["site.tagline"], "安静地写，长久地存。"))
	if len([]rune(short)) > 12 {
		short = string([]rune(short)[:12])
	}
	logo := st["site.logo"]
	icons := []map[string]string{
		{"src": "/assets/brand/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any maskable"},
		{"src": "/assets/brand/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any maskable"},
	}
	if logo != "" {
		icons = append(icons, map[string]string{"src": logo, "sizes": "any", "type": "image/png"})
	}
	m := map[string]any{
		"name":             name,
		"short_name":       short,
		"description":      desc,
		"lang":             pickText(st["site.language"], "zh-CN"),
		"start_url":        "/?source=pwa",
		"scope":            "/",
		"display":          "standalone",
		"orientation":      "portrait-primary",
		"background_color": "#f9fafe",
		"theme_color":      "#4f46e5",
		"icons":            icons,
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_ = json.NewEncoder(w).Encode(m)
}

// handleSW serves the service worker: cache static assets, network-first for
// pages with an offline fallback.
func (s *Server) handleSW(w http.ResponseWriter, r *http.Request) {
	sw := fmt.Sprintf(`const CACHE = 'kernpad-%s';
const PRECACHE = ['/offline', '/assets/brand/icon-192.png'];
self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(PRECACHE)).then(() => self.skipWaiting()));
});
self.addEventListener('activate', (e) => {
  e.waitUntil(caches.keys().then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k)))).then(() => self.clients.claim()));
});
self.addEventListener('message', (e) => { if (e.data === 'SKIP_WAITING') self.skipWaiting(); });
self.addEventListener('push', (e) => {
  let d = {};
  try { d = e.data ? e.data.json() : {}; } catch (err) {}
  const title = d.title || 'Kernpad';
  const body = d.body || '有新消息';
  e.waitUntil(self.registration.showNotification(title, {
    body: body,
    icon: '/assets/brand/icon-192.png',
    badge: '/assets/brand/icon-192.png',
    data: { url: d.url || '/admin/' }
  }));
});
self.addEventListener('notificationclick', (e) => {
  e.notification.close();
  const url = (e.notification.data && e.notification.data.url) || '/admin/';
  e.waitUntil(clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
    for (const c of list) { if ('focus' in c) { c.navigate(url); return c.focus(); } }
    return clients.openWindow ? clients.openWindow(url) : null;
  }));
});
self.addEventListener('fetch', (e) => {
  const req = e.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.origin !== location.origin) return;
  if (url.pathname.startsWith('/admin') || url.pathname.startsWith('/api/') || url.pathname === '/sw.js') return;
  if (url.pathname.startsWith('/assets/') || url.pathname.startsWith('/themes/')) {
    e.respondWith(caches.match(req).then((hit) => hit || fetch(req).then((res) => {
      const copy = res.clone();
      caches.open(CACHE).then((c) => c.put(req, copy));
      return res;
    })));
    return;
  }
  e.respondWith(fetch(req).then((res) => {
    const copy = res.clone();
    caches.open(CACHE).then((c) => c.put(req, copy));
    return res;
  }).catch(() => caches.match(req).then((hit) => hit || caches.match('/offline'))));
});
`, s.Version)
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(sw))
}

// handleOffline renders a minimal offline page.
func (s *Server) handleOffline(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>离线 · Kernpad</title><style>body{margin:0;font-family:system-ui,-apple-system,"PingFang SC","Microsoft YaHei",sans-serif;background:#f9fafe;color:#1c2033;display:grid;place-items:center;min-height:100vh}main{text-align:center;padding:32px}h1{font-size:64px;margin:0;color:#4f46e5}p{color:#5b6178}a{color:#4f46e5}</style><main><h1>离线</h1><p>网络暂时不可用，已缓存的页面仍可阅读。</p><p><a href="/">返回首页</a></p></main></html>`))
}
