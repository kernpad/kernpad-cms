package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/theme"
)

const marketMaxPack = 20 << 20

func (s *Server) themeIndexURL() string {
	return strings.TrimSpace(s.Store.Settings(context.Background())["market.theme_index"])
}

type themeIndex struct {
	Version int          `json:"version"`
	Themes  []themeEntry `json:"themes"`
}

type themeEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Author      string `json:"author"`
	Description string `json:"description"`
	DownloadURL string `json:"download_url"`
	SHA256      string `json:"sha256"`
}

func (s *Server) fetchThemeIndex() (*themeIndex, error) {
	raw := s.themeIndexURL()
	if raw == "" {
		raw = filepath.Join(s.Cfg.DataDir, "market", "index.json")
		if _, statErr := os.Stat(raw); statErr != nil {
			return &themeIndex{Version: 1, Themes: []themeEntry{}}, nil
		}
	}
	var body []byte
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		path := strings.TrimPrefix(raw, "file://")
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		body = b
	} else {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, fmt.Errorf("市场地址必须是 http(s) 或本地文件路径")
		}
		if err := s.checkOutbound(context.Background(), raw); err != nil {
			return nil, err
		}
		client := &http.Client{Timeout: 15 * time.Second}
		resp, err := client.Get(raw)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("市场索引返回 %d", resp.StatusCode)
		}
		body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return nil, err
		}
	}
	var idx themeIndex
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, fmt.Errorf("市场索引不是合法 JSON：%w", err)
	}
	if len(idx.Themes) > 200 {
		idx.Themes = idx.Themes[:200]
	}
	return &idx, nil
}

func (s *Server) apiThemeMarket(w http.ResponseWriter, r *http.Request) {
	idx, err := s.fetchThemeIndex()
	if err != nil {
		writeError(w, http.StatusBadGateway, "market_unavailable", err.Error())
		return
	}
	installed := s.Themes.Versions()
	items := make([]map[string]any, 0, len(idx.Themes))
	for _, t := range idx.Themes {
		if t.ID == "" || t.DownloadURL == "" {
			continue
		}
		cur, ok := installed[t.ID]
		backups, _ := s.themeBackupNames(t.ID)
		items = append(items, map[string]any{
			"id":                t.ID,
			"name":              t.Name,
			"version":           t.Version,
			"author":            t.Author,
			"description":       t.Description,
			"download_url":      t.DownloadURL,
			"sha256":            t.SHA256,
			"installed":         ok,
			"installed_version": cur,
			"has_update":        ok && t.Version != "" && t.Version != cur,
			"backups":           len(backups),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"index_url": strings.TrimSpace(s.Store.Settings(r.Context())["market.theme_index"]),
		"items":     items,
	})
}

func (s *Server) apiThemeMarketInstall(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermThemeManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有管理主题的权限")
		return
	}
	id := chi.URLParam(r, "id")
	idx, err := s.fetchThemeIndex()
	if err != nil {
		writeError(w, http.StatusBadGateway, "market_unavailable", err.Error())
		return
	}
	var pick *themeEntry
	for i := range idx.Themes {
		if idx.Themes[i].ID == id {
			pick = &idx.Themes[i]
			break
		}
	}
	if pick == nil {
		writeError(w, http.StatusNotFound, "not_in_market", "市场里没有这个主题")
		return
	}
	if pick.DownloadURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "bad_entry", "市场条目缺少下载地址")
		return
	}
	mode := "install"
	if _, ok := s.Themes.Versions()[id]; ok {
		if _, err := s.backupTheme(id); err != nil {
			writeError(w, http.StatusInternalServerError, "backup_failed", err.Error())
			return
		}
		data, err := s.downloadThemeEntry(*pick)
		if err != nil {
			writeError(w, http.StatusBadGateway, "download_failed", err.Error())
			return
		}
		if err := s.Themes.ReplaceZip(id, data); err != nil {
			writeThemeErr(w, err)
			return
		}
		mode = "update"
	} else {
		data, err := s.downloadThemeEntry(*pick)
		if err != nil {
			writeError(w, http.StatusBadGateway, "download_failed", err.Error())
			return
		}
		if _, err := s.Themes.ImportZip(data); err != nil {
			writeThemeErr(w, err)
			return
		}
	}
	s.audit(r, "theme.market_"+mode, "theme", id, pick.Name+" "+pick.Version)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "mode": mode, "version": pick.Version})
}

func (s *Server) apiThemeMarketBackups(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" || strings.ContainsAny(id, "/\\") {
		writeError(w, http.StatusBadRequest, "bad_id", "主题 ID 不正确")
		return
	}
	names, err := s.themeBackupNames(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "backups_failed", err.Error())
		return
	}
	if names == nil {
		names = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "backups": names})
}

func (s *Server) apiThemeMarketRollback(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermThemeManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有管理主题的权限")
		return
	}
	id := chi.URLParam(r, "id")
	var req struct {
		Backup string `json:"backup"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	names, err := s.themeBackupNames(id)
	if err != nil || len(names) == 0 {
		writeError(w, http.StatusNotFound, "no_backup", "没有可回滚的主题备份")
		return
	}
	pick := req.Backup
	if pick == "" {
		pick = names[0]
	}
	if err := s.restoreThemeBackup(id, pick); err != nil {
		writeError(w, http.StatusBadRequest, "rollback_failed", err.Error())
		return
	}
	s.audit(r, "theme.rollback", "theme", id, "回滚到备份 "+pick)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "backup": pick})
}

func writeThemeErr(w http.ResponseWriter, err error) {
	switch {
	case err == theme.ErrThemeExists:
		writeError(w, http.StatusConflict, "theme_exists", "主题已存在")
	case strings.Contains(err.Error(), "invalid"):
		writeError(w, http.StatusUnprocessableEntity, "invalid_pack", err.Error())
	default:
		writeError(w, http.StatusBadRequest, "theme_error", err.Error())
	}
}
