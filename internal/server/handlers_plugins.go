package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/model"
	"kernpad/internal/plugin"
)

func (s *Server) pluginDTO(p model.Plugin) map[string]any {
	var mf struct {
		Description string   `json:"description"`
		Author      string   `json:"author"`
		Hooks       []string `json:"hooks"`
	}
	_ = json.Unmarshal([]byte(p.Manifest), &mf)
	faults := 0
	if s.Plugins != nil {
		faults = s.Plugins.Faults(p.ID)
	}
	return map[string]any{
		"id": p.ID, "name": p.Name, "version": p.Version,
		"description": mf.Description, "author": mf.Author, "hooks": mf.Hooks,
		"enabled": p.Enabled, "status": p.Status, "last_error": p.LastError,
		"signature": p.Signature, "checksum": p.Checksum, "faults": faults,
		"installed_at":    p.InstalledAt,
		"has_backup":      s.Plugins != nil && s.Plugins.HasBackup(p.ID),
		"backup_versions": s.Plugins.BackupVersions(p.ID),
		"backup_version": func() string {
			if s.Plugins == nil {
				return ""
			}
			return s.Plugins.BackupVersion(p.ID)
		}(),
	}
}

func (s *Server) apiPluginList(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListPlugins(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, p := range items {
		out = append(out, s.pluginDTO(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) apiPluginInstall(w http.ResponseWriter, r *http.Request) {
	if s.Plugins == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_disabled", "插件运行时未启用")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_upload", "上传失败，请确认是 .kpkg 文件")
		return
	}
	f, fh, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择 .kpkg 插件包")
		return
	}
	defer f.Close()
	if !strings.HasSuffix(strings.ToLower(fh.Filename), ".kpkg") {
		writeError(w, http.StatusBadRequest, "bad_type", "插件包必须是 .kpkg 格式")
		return
	}
	p, err := s.Plugins.Install(r.Context(), fh.Filename, f)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "plugin_invalid", err.Error())
		return
	}
	s.audit(r, "plugin.install", "plugin", p.ID, "安装插件 "+p.Name)
	deps := s.installPluginDeps(r.Context(), p.ID, 0)
	resp := s.pluginDTO(*p)
	resp["dependencies"] = deps
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) apiPluginUpgrade(w http.ResponseWriter, r *http.Request) {
	if s.Plugins == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_disabled", "插件运行时未启用")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_upload", "上传失败，请确认是 .kpkg 文件")
		return
	}
	f, fh, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择 .kpkg 插件包")
		return
	}
	defer f.Close()
	if !strings.HasSuffix(strings.ToLower(fh.Filename), ".kpkg") {
		writeError(w, http.StatusBadRequest, "bad_type", "插件包必须是 .kpkg 格式")
		return
	}
	p, from, err := s.Plugins.Upgrade(r.Context(), fh.Filename, f)
	if err != nil {
		switch {
		case errors.Is(err, plugin.ErrVersionNotNewer):
			writeError(w, http.StatusConflict, "version_not_newer", err.Error()+"（当前 "+from+"）")
		case errors.Is(err, plugin.ErrSignatureInvalid):
			writeError(w, http.StatusUnprocessableEntity, "signature_invalid", err.Error())
		default:
			writeError(w, http.StatusUnprocessableEntity, "plugin_invalid", err.Error())
		}
		return
	}
	s.audit(r, "plugin.upgrade", "plugin", p.ID, "升级插件 "+p.Name+" "+from+" → "+p.Version)
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin": s.pluginDTO(*p), "from_version": from, "version": p.Version,
	})
}

func (s *Server) apiPluginRollback(w http.ResponseWriter, r *http.Request) {
	if s.Plugins == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_disabled", "插件运行时未启用")
		return
	}
	id := chi.URLParam(r, "id")
	p, err := s.Plugins.Rollback(r.Context(), id)
	if err != nil {
		if errors.Is(err, plugin.ErrNoBackup) {
			writeError(w, http.StatusNotFound, "no_backup", err.Error())
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "plugin_error", err.Error())
		return
	}
	s.audit(r, "plugin.rollback", "plugin", id, "回滚插件到 "+p.Version)
	writeJSON(w, http.StatusOK, map[string]any{"plugin": s.pluginDTO(*p), "version": p.Version})
}

func (s *Server) apiPluginEnable(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Plugins.Enable(r.Context(), id); err != nil {
		s.Store.NotifyRoles(r.Context(), []string{"admin", "editor"}, "plugin", "插件启用失败", id+": "+err.Error(), "/admin/plugins")
		writeError(w, http.StatusUnprocessableEntity, "plugin_error", err.Error())
		return
	}
	s.audit(r, "plugin.enable", "plugin", id, "启用插件")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiPluginDisable(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Plugins.Disable(r.Context(), id); err != nil {
		writeError(w, http.StatusBadRequest, "plugin_error", err.Error())
		return
	}
	s.audit(r, "plugin.disable", "plugin", id, "停用插件")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiPluginDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Plugins.Delete(r.Context(), id); err != nil {
		writeError(w, http.StatusBadRequest, "plugin_error", err.Error())
		return
	}
	s.audit(r, "plugin.delete", "plugin", id, "删除插件")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiPluginLogs(w http.ResponseWriter, r *http.Request) {
	if s.Plugins == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []string{}})
		return
	}
	items := s.Plugins.Logs(chi.URLParam(r, "id"))
	if items == nil {
		items = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiPluginCatalog(w http.ResponseWriter, r *http.Request) {
	if s.Plugins == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	items, err := s.Plugins.Catalog(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiPluginCatalogInstall(w http.ResponseWriter, r *http.Request) {
	if s.Plugins == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_disabled", "插件运行时未启用")
		return
	}
	id := chi.URLParam(r, "id")
	p, err := s.Plugins.InstallFromCatalog(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "plugin_invalid", err.Error())
		return
	}
	s.audit(r, "plugin.install", "plugin", p.ID, "从市场安装 "+p.Name)
	writeJSON(w, http.StatusCreated, s.pluginDTO(*p))
}

func (s *Server) apiPluginCatalogUpgrade(w http.ResponseWriter, r *http.Request) {
	if s.Plugins == nil {
		writeError(w, http.StatusServiceUnavailable, "plugins_disabled", "插件运行时未启用")
		return
	}
	id := chi.URLParam(r, "id")
	p, from, err := s.Plugins.UpgradeFromCatalog(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, plugin.ErrVersionNotNewer):
			writeError(w, http.StatusConflict, "version_not_newer", err.Error())
		case errors.Is(err, plugin.ErrSignatureInvalid):
			writeError(w, http.StatusUnprocessableEntity, "signature_invalid", err.Error())
		default:
			writeError(w, http.StatusUnprocessableEntity, "plugin_invalid", err.Error())
		}
		return
	}
	s.audit(r, "plugin.upgrade", "plugin", p.ID, "从市场升级 "+p.Name+" "+from+" → "+p.Version)
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin": s.pluginDTO(*p), "from_version": from, "version": p.Version,
	})
}

func (s *Server) apiPluginSourcesGet(w http.ResponseWriter, r *http.Request) {
	raw := s.Store.Settings(r.Context())["plugins.sources"]
	var urls []string
	_ = json.Unmarshal([]byte(raw), &urls)
	if urls == nil {
		urls = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"urls": urls})
}

func (s *Server) apiPluginSourcesPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URLs []string `json:"urls"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	clean := make([]string, 0, len(req.URLs))
	for _, u := range req.URLs {
		u = strings.TrimSpace(u)
		if !safePluginSource(u) {
			writeError(w, http.StatusBadRequest, "bad_source", "插件源必须是公网 https 地址")
			return
		}
		clean = append(clean, u)
		if len(clean) >= 10 {
			break
		}
	}
	raw, _ := json.Marshal(clean)
	if err := s.Store.SetSettings(r.Context(), map[string]string{"plugins.sources": string(raw)}); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "plugin.sources", "settings", "", "更新插件源")
	writeJSON(w, http.StatusOK, map[string]any{"urls": clean})
}

// safePluginSource rejects non-HTTPS and obvious private hosts (SSRF guard).
func safePluginSource(u string) bool {
	if !strings.HasPrefix(u, "https://") || len(u) > 300 {
		return false
	}
	rest := strings.TrimPrefix(u, "https://")
	host := strings.ToLower(strings.SplitN(rest, "/", 2)[0])
	host = strings.SplitN(host, ":", 2)[0]
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if strings.HasPrefix(host, "127.") || strings.HasPrefix(host, "10.") || strings.HasPrefix(host, "192.168.") ||
		strings.HasPrefix(host, "169.254.") || strings.HasPrefix(host, "[") {
		return false
	}
	if strings.HasPrefix(host, "172.") {
		parts := strings.Split(host, ".")
		if len(parts) == 4 {
			if b, err := strconv.Atoi(parts[1]); err == nil && b >= 16 && b <= 31 {
				return false
			}
		}
	}
	return true
}
