package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/ids"
	"kernpad/internal/store"
)

type marketEntry struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Author      string `json:"author"`
	PackageURL  string `json:"package_url"`
	File        string `json:"file"`
	SHA256      string `json:"sha256"`
	Downloads   int    `json:"downloads"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type marketReport struct {
	ID         string `json:"id"`
	EntryID    string `json:"entry_id"`
	Reason     string `json:"reason"`
	Contact    string `json:"contact"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at"`
	ResolvedAt string `json:"resolved_at"`
}

func (s *Server) marketEntriesList(ctx context.Context, kind string, onlyActive bool) ([]marketEntry, error) {
	q := "SELECT id, kind, name, version, description, author, package_url, file, sha256, downloads, status, created_at, updated_at FROM kp_market_entries"
	args := []any{}
	where := []string{}
	if kind != "" {
		where = append(where, "kind = ?")
		args = append(args, kind)
	}
	if onlyActive {
		where = append(where, "status = 'active'")
	}
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY created_at DESC"
	rows, err := s.Store.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []marketEntry{}
	for rows.Next() {
		var e marketEntry
		if err := rows.Scan(&e.ID, &e.Kind, &e.Name, &e.Version, &e.Description, &e.Author,
			&e.PackageURL, &e.File, &e.SHA256, &e.Downloads, &e.Status, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Server) marketEntryByID(ctx context.Context, id string) (*marketEntry, error) {
	var e marketEntry
	err := s.Store.DB.QueryRowContext(ctx,
		"SELECT id, kind, name, version, description, author, package_url, file, sha256, downloads, status, created_at, updated_at FROM kp_market_entries WHERE id = ?", id).
		Scan(&e.ID, &e.Kind, &e.Name, &e.Version, &e.Description, &e.Author, &e.PackageURL, &e.File, &e.SHA256, &e.Downloads, &e.Status, &e.CreatedAt, &e.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Server) marketCenterURL(ctx context.Context) string {
	return strings.TrimRight(s.baseURLFor(ctx), "/")
}

func (s *Server) apiMarketEntriesPublic(w http.ResponseWriter, r *http.Request) {
	items, err := s.marketEntriesList(r.Context(), strings.TrimSpace(r.URL.Query().Get("kind")), true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiMarketEntriesAdmin(w http.ResponseWriter, r *http.Request) {
	items, err := s.marketEntriesList(r.Context(), "", false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func validMarketID(id string) bool {
	if len(id) < 2 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func (s *Server) apiMarketEntryCreate(w http.ResponseWriter, r *http.Request) {
	var req marketEntry
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		req.ID = ids.New()
	}
	if !validMarketID(req.ID) {
		writeError(w, http.StatusBadRequest, "bad_id", "ID 只能包含字母、数字、-、_、.")
		return
	}
	if req.Kind != "plugin" && req.Kind != "theme" {
		writeError(w, http.StatusBadRequest, "bad_kind", "类型必须是 plugin 或 theme")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Version) == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "名称与版本不能为空")
		return
	}
	if _, err := s.marketEntryByID(r.Context(), req.ID); err == nil {
		writeError(w, http.StatusConflict, "already_exists", "该条目已存在")
		return
	}
	if req.Status == "" {
		req.Status = "active"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.Store.DB.ExecContext(r.Context(),
		"INSERT INTO kp_market_entries (id, kind, name, version, description, author, package_url, file, sha256, downloads, status, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)",
		req.ID, req.Kind, strings.TrimSpace(req.Name), strings.TrimSpace(req.Version), req.Description, req.Author,
		req.PackageURL, filepath.Base(req.File), req.SHA256, 0, req.Status, now, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "market.entry_create", "market", req.ID, "创建市场条目 "+req.Name)
	writeJSON(w, http.StatusCreated, map[string]any{"entry": req})
}

func (s *Server) apiMarketEntryUpdate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cur, err := s.marketEntryByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Version     *string `json:"version"`
		Description *string `json:"description"`
		Author      *string `json:"author"`
		PackageURL  *string `json:"package_url"`
		File        *string `json:"file"`
		SHA256      *string `json:"sha256"`
		Status      *string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Name != nil {
		cur.Name = strings.TrimSpace(*req.Name)
	}
	if req.Version != nil {
		cur.Version = strings.TrimSpace(*req.Version)
	}
	if req.Description != nil {
		cur.Description = *req.Description
	}
	if req.Author != nil {
		cur.Author = *req.Author
	}
	if req.PackageURL != nil {
		cur.PackageURL = *req.PackageURL
	}
	if req.File != nil {
		cur.File = filepath.Base(*req.File)
	}
	if req.SHA256 != nil {
		cur.SHA256 = *req.SHA256
	}
	if req.Status != nil {
		if *req.Status != "active" && *req.Status != "hidden" && *req.Status != "takedown" {
			writeError(w, http.StatusBadRequest, "bad_status", "状态必须是 active/隐藏/takedown")
			return
		}
		cur.Status = *req.Status
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.Store.DB.ExecContext(r.Context(),
		"UPDATE kp_market_entries SET name=?, version=?, description=?, author=?, package_url=?, file=?, sha256=?, status=?, updated_at=? WHERE id=?",
		cur.Name, cur.Version, cur.Description, cur.Author, cur.PackageURL, cur.File, cur.SHA256, cur.Status, now, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "market.entry_update", "market", id, "更新市场条目 "+cur.Name)
	writeJSON(w, http.StatusOK, map[string]any{"entry": cur})
}

func (s *Server) apiMarketEntryDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.marketEntryByID(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	if _, err := s.Store.DB.ExecContext(r.Context(), "DELETE FROM kp_market_entries WHERE id = ?", id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "market.entry_delete", "market", id, "删除市场条目")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMarketIndex(w http.ResponseWriter, r *http.Request) {
	items, err := s.marketEntriesList(r.Context(), "plugin", true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	base := s.marketCenterURL(r.Context())
	out := make([]map[string]any, 0, len(items))
	for _, e := range items {
		pkg := e.PackageURL
		if e.File != "" {
			pkg = base + "/api/v1/market/center/files/" + e.File
		}
		out = append(out, map[string]any{
			"id": e.ID, "name": e.Name, "version": e.Version, "description": e.Description,
			"author": e.Author, "downloads": e.Downloads, "verified": e.SHA256 != "",
			"package_url": pkg, "sha256": e.SHA256, "file": e.File,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMarketThemes(w http.ResponseWriter, r *http.Request) {
	items, err := s.marketEntriesList(r.Context(), "theme", true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	base := s.marketCenterURL(r.Context())
	themes := make([]map[string]any, 0, len(items))
	for _, e := range items {
		dl := e.PackageURL
		if e.File != "" {
			dl = base + "/api/v1/market/center/files/" + e.File
		}
		themes = append(themes, map[string]any{
			"id": e.ID, "name": e.Name, "version": e.Version, "author": e.Author,
			"description": e.Description, "download_url": dl, "sha256": e.SHA256,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": 1, "themes": themes})
}

func (s *Server) handleMarketFile(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(chi.URLParam(r, "name"))
	if name == "" || name == "." || name == ".." {
		writeError(w, http.StatusBadRequest, "bad_file", "文件名非法")
		return
	}
	items, err := s.marketEntriesList(r.Context(), "", false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var found *marketEntry
	for i := range items {
		if items[i].File == name {
			found = &items[i]
			break
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "not_found", "文件不存在")
		return
	}
	if found.Status != "active" {
		writeError(w, http.StatusForbidden, "taken_down", "该条目已下架")
		return
	}
	path := filepath.Join(s.Cfg.DataDir, "market-center", name)
	if _, err := os.Stat(path); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "文件不存在")
		return
	}
	_, _ = s.Store.DB.ExecContext(r.Context(), "UPDATE kp_market_entries SET downloads = downloads + 1 WHERE id = ?", found.ID)
	http.ServeFile(w, r, path)
}

func (s *Server) apiMarketReport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EntryID string `json:"entry_id"`
		Reason  string `json:"reason"`
		Contact string `json:"contact"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req.EntryID = strings.TrimSpace(req.EntryID)
	if req.EntryID == "" || strings.TrimSpace(req.Reason) == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "请填写举报对象与原因")
		return
	}
	if _, err := s.marketEntryByID(r.Context(), req.EntryID); err != nil {
		storeErr(w, err)
		return
	}
	id := ids.New()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.Store.DB.ExecContext(r.Context(),
		"INSERT INTO kp_market_reports (id, entry_id, reason, contact, status, created_at, resolved_at) VALUES (?,?,?,?,?,?,?)",
		id, req.EntryID, req.Reason, req.Contact, "open", now, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "market.report", "market", req.EntryID, "举报条目："+req.Reason)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": id})
}

func (s *Server) apiMarketReports(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.DB.QueryContext(r.Context(),
		"SELECT id, entry_id, reason, contact, status, created_at, resolved_at FROM kp_market_reports ORDER BY created_at DESC LIMIT 200")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []marketReport{}
	for rows.Next() {
		var m marketReport
		if err := rows.Scan(&m.ID, &m.EntryID, &m.Reason, &m.Contact, &m.Status, &m.CreatedAt, &m.ResolvedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) apiMarketReportResolve(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Takedown bool   `json:"takedown"`
		Note     string `json:"note"`
	}
	_ = decodeJSON(r, &req)
	var entryID string
	err := s.Store.DB.QueryRowContext(r.Context(), "SELECT entry_id FROM kp_market_reports WHERE id = ?", id).Scan(&entryID)
	if err != nil {
		storeErr(w, err)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = s.Store.DB.ExecContext(r.Context(), "UPDATE kp_market_reports SET status = 'resolved', resolved_at = ? WHERE id = ?", now, id)
	if req.Takedown && entryID != "" {
		_, _ = s.Store.DB.ExecContext(r.Context(), "UPDATE kp_market_entries SET status = 'takedown', updated_at = ? WHERE id = ?", now, entryID)
	}
	s.audit(r, "market.report_resolve", "market", entryID, "处理举报："+req.Note)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
