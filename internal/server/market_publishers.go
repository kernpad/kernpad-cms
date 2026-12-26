package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/ids"
	"kernpad/internal/store"
)

type marketPublisher struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Contact   string `json:"contact"`
	Website   string `json:"website"`
	Status    string `json:"status"`
	Notes     string `json:"notes"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type marketEntryMeta struct {
	EntryID       string `json:"entry_id"`
	PublisherID   string `json:"publisher_id"`
	ScreenshotURL string `json:"screenshot_url"`
	VerifiedAt    string `json:"verified_at"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

func (s *Server) marketCenterPublicRoutes(api chi.Router) {
	api.Get("/market/center/entries/{id}/screenshot.svg", s.handleMarketEntryScreenshot)
}

func (s *Server) marketCenterRoutes(priv chi.Router) {
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/admin/publishers", s.apiMarketPublishers)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/admin/publishers", s.apiMarketPublisherCreate)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Put("/market/center/admin/publishers/{id}", s.apiMarketPublisherUpdate)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Delete("/market/center/admin/publishers/{id}", s.apiMarketPublisherDelete)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/admin/publishers/{id}/verify", s.apiMarketPublisherVerify)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/admin/entries/{id}/meta", s.apiMarketEntryMetaGet)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/admin/entries/{id}/meta", s.apiMarketEntryMetaSet)
}

func validPublisherWebsite(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return true
}

func (s *Server) marketPublisherByID(ctx context.Context, id string) (*marketPublisher, error) {
	var p marketPublisher
	err := s.Store.DB.QueryRowContext(ctx,
		`SELECT id, name, contact, website, status, notes, created_at, updated_at FROM kp_market_publishers WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Contact, &p.Website, &p.Status, &p.Notes, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Server) apiMarketPublishers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.QueryContext(r.Context(),
		`SELECT id, name, contact, website, status, notes, created_at, updated_at FROM kp_market_publishers ORDER BY created_at DESC`)
	if err != nil {
		storeErr(w, err)
		return
	}
	defer rows.Close()
	items := []marketPublisher{}
	for rows.Next() {
		var p marketPublisher
		if err := rows.Scan(&p.ID, &p.Name, &p.Contact, &p.Website, &p.Status, &p.Notes, &p.CreatedAt, &p.UpdatedAt); err != nil {
			storeErr(w, err)
			return
		}
		items = append(items, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiMarketPublisherCreate(w http.ResponseWriter, r *http.Request) {
	var req marketPublisher
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "请求内容不合法")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Contact = strings.TrimSpace(req.Contact)
	req.Website = strings.TrimSpace(req.Website)
	req.Notes = strings.TrimSpace(req.Notes)
	if req.Name == "" || len(req.Name) > 120 {
		writeError(w, http.StatusBadRequest, "invalid_name", "发布者名称不能为空且不超过 120 字")
		return
	}
	if !validPublisherWebsite(req.Website) {
		writeError(w, http.StatusBadRequest, "invalid_website", "网站必须是 http/https 地址")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	req.ID = ids.New()
	req.Status = "pending"
	if req.Status == "" {
		req.Status = "pending"
	}
	if _, err := s.Store.DB.ExecContext(r.Context(),
		`INSERT INTO kp_market_publishers (id, name, contact, website, status, notes, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
		req.ID, req.Name, req.Contact, req.Website, req.Status, req.Notes, now, now); err != nil {
		storeErr(w, err)
		return
	}
	req.CreatedAt, req.UpdatedAt = now, now
	s.audit(r, "market.publisher_create", "market", req.ID, req.Name)
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) apiMarketPublisherUpdate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cur, err := s.marketPublisherByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	var req marketPublisher
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "请求内容不合法")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		if len(strings.TrimSpace(req.Name)) > 120 {
			writeError(w, http.StatusBadRequest, "invalid_name", "发布者名称不超过 120 字")
			return
		}
		cur.Name = strings.TrimSpace(req.Name)
	}
	if req.Contact != "" {
		cur.Contact = strings.TrimSpace(req.Contact)
	}
	if req.Website != "" {
		if !validPublisherWebsite(req.Website) {
			writeError(w, http.StatusBadRequest, "invalid_website", "网站必须是 http/https 地址")
			return
		}
		cur.Website = strings.TrimSpace(req.Website)
	}
	if req.Notes != "" {
		cur.Notes = strings.TrimSpace(req.Notes)
	}
	if req.Status != "" {
		switch req.Status {
		case "pending", "verified", "suspended":
			cur.Status = req.Status
		default:
			writeError(w, http.StatusBadRequest, "invalid_status", "状态只能是 pending/verified/suspended")
			return
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.Store.DB.ExecContext(r.Context(),
		`UPDATE kp_market_publishers SET name=?, contact=?, website=?, status=?, notes=?, updated_at=? WHERE id=?`,
		cur.Name, cur.Contact, cur.Website, cur.Status, cur.Notes, now, id); err != nil {
		storeErr(w, err)
		return
	}
	cur.UpdatedAt = now
	s.audit(r, "market.publisher_update", "market", id, cur.Name)
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) apiMarketPublisherDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.marketPublisherByID(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	if _, err := s.Store.DB.ExecContext(r.Context(), `DELETE FROM kp_market_publishers WHERE id = ?`, id); err != nil {
		storeErr(w, err)
		return
	}
	if _, err := s.Store.DB.ExecContext(r.Context(), `UPDATE kp_market_entry_meta SET publisher_id = '' WHERE publisher_id = ?`, id); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "market.publisher_delete", "market", id, "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiMarketPublisherVerify(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.marketPublisherByID(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.Store.DB.ExecContext(r.Context(), `UPDATE kp_market_publishers SET status='verified', updated_at=? WHERE id=?`, now, id); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "market.publisher_verify", "market", id, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": "verified"})
}

func (s *Server) marketEntryMetaByID(ctx context.Context, id string) (*marketEntryMeta, error) {
	var m marketEntryMeta
	err := s.Store.DB.QueryRowContext(ctx,
		`SELECT entry_id, publisher_id, screenshot_url, verified_at, created_at, updated_at FROM kp_market_entry_meta WHERE entry_id = ?`, id).
		Scan(&m.EntryID, &m.PublisherID, &m.ScreenshotURL, &m.VerifiedAt, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &marketEntryMeta{EntryID: id}, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Server) apiMarketEntryMetaGet(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.marketEntryByID(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	meta, err := s.marketEntryMetaByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) apiMarketEntryMetaSet(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.marketEntryByID(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	var req marketEntryMeta
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "请求内容不合法")
		return
	}
	req.PublisherID = strings.TrimSpace(req.PublisherID)
	req.ScreenshotURL = strings.TrimSpace(req.ScreenshotURL)
	if req.PublisherID != "" {
		p, err := s.marketPublisherByID(r.Context(), req.PublisherID)
		if err != nil || p.Status != "verified" {
			writeError(w, http.StatusBadRequest, "invalid_publisher", "请先绑定并验证发布者")
			return
		}
	}
	if req.ScreenshotURL != "" {
		if !validPublisherWebsite(req.ScreenshotURL) {
			writeError(w, http.StatusBadRequest, "invalid_screenshot_url", "截图地址必须是 http/https 地址")
			return
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	cur, _ := s.marketEntryMetaByID(r.Context(), id)
	if cur == nil {
		cur = &marketEntryMeta{EntryID: id}
	}
	if req.VerifiedAt != "" {
		cur.VerifiedAt = req.VerifiedAt
	}
	if cur.CreatedAt == "" {
		cur.CreatedAt = now
	}
	if _, err := s.Store.DB.ExecContext(r.Context(), `DELETE FROM kp_market_entry_meta WHERE entry_id = ?`, id); err != nil {
		storeErr(w, err)
		return
	}
	if _, err := s.Store.DB.ExecContext(r.Context(),
		`INSERT INTO kp_market_entry_meta (entry_id, publisher_id, screenshot_url, verified_at, created_at, updated_at)
		 VALUES (?,?,?,?,?,?)`,
		id, req.PublisherID, req.ScreenshotURL, cur.VerifiedAt, cur.CreatedAt, now); err != nil {
		storeErr(w, err)
		return
	}
	cur.PublisherID = req.PublisherID
	cur.ScreenshotURL = req.ScreenshotURL
	cur.UpdatedAt = now
	s.audit(r, "market.entry_meta", "market", id, req.PublisherID)
	writeJSON(w, http.StatusOK, cur)
}

// handleMarketEntryScreenshot returns a self-contained SVG preview for a market
// entry. If an external screenshot URL is set in meta it is referenced/embedded
// via <image>; otherwise a generated branded card is returned.
func (s *Server) handleMarketEntryScreenshot(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	e, err := s.marketEntryByID(r.Context(), id)
	if err != nil || e.Status != "active" {
		http.NotFound(w, r)
		return
	}
	meta, _ := s.marketEntryMetaByID(r.Context(), id)
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	if meta != nil && meta.ScreenshotURL != "" {
		fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720" viewBox="0 0 1280 720"><rect width="1280" height="720" fill="#10131a"/><image href="%s" x="0" y="0" width="1280" height="720" preserveAspectRatio="xMidYMid slice"/></svg>`,
			html.EscapeString(meta.ScreenshotURL))
		return
	}
	name := html.EscapeString(e.Name)
	desc := html.EscapeString(truncateRunes(stripTags(e.Description), 70))
	author := html.EscapeString(e.Author)
	kind := html.EscapeString(strings.ToUpper(e.Kind))
	version := html.EscapeString(e.Version)
	verified := ""
	if meta != nil && meta.VerifiedAt != "" {
		verified = `<g><rect x="1060" y="64" rx="18" width="140" height="40" fill="#22c55e" opacity="0.16"/><text x="1130" y="92" text-anchor="middle" fill="#4ade80" font-size="18" font-family="sans-serif">已验证</text></g>`
	}
	fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720" viewBox="0 0 1280 720">
<defs><linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1b1440"/><stop offset="0.5" stop-color="#2e1a63"/><stop offset="1" stop-color="#0f172a"/></linearGradient><linearGradient id="accent" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#22d3ee"/><stop offset="1" stop-color="#8b5cf6"/></linearGradient></defs>
<rect width="1280" height="720" fill="url(#bg)"/>
<circle cx="1120" cy="120" r="220" fill="#8b5cf6" opacity="0.18"/>
<circle cx="160" cy="640" r="180" fill="#22d3ee" opacity="0.12"/>
<rect x="72" y="72" width="96" height="96" rx="24" fill="url(#accent)"/>
<text x="120" y="142" text-anchor="middle" fill="#ffffff" font-size="58" font-weight="700" font-family="sans-serif">K</text>
<text x="200" y="116" fill="#c4b5fd" font-size="22" font-family="sans-serif" letter-spacing="4">KERNPAD 官方市场 · %s</text>
<text x="200" y="166" fill="#ffffff" font-size="52" font-weight="700" font-family="sans-serif">%s</text>
<text x="72" y="360" fill="#e5e7eb" font-size="30" font-family="sans-serif">%s</text>
<text x="72" y="604" fill="#94a3b8" font-size="24" font-family="sans-serif">作者：%s　·　版本 %s</text>
%s
<rect x="72" y="652" width="1136" height="2" fill="url(#accent)" opacity="0.6"/>
</svg>`, kind, name, desc, author, version, verified)
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch r {
		case '<':
			in = true
		case '>':
			in = false
		default:
			if !in {
				b.WriteRune(r)
			}
		}
	}
	return strings.TrimSpace(strings.ReplaceAll(b.String(), "\n", " "))
}
