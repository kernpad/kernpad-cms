package server

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"kernpad/internal/db"
	"kernpad/internal/theme"
)

// apiCommentCaptcha issues an arithmetic challenge for the comment form.
func (s *Server) apiCommentCaptcha(w http.ResponseWriter, r *http.Request) {
	if s.captcha == nil {
		writeError(w, http.StatusServiceUnavailable, "captcha_unavailable", "验证码服务不可用")
		return
	}
	id, q := s.captcha.Issue()
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "question": q})
}

// apiBackupPreview inspects a backup without restoring anything.
func (s *Server) apiBackupPreview(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("file"))
	if name == "" || filepath.Base(name) != name {
		writeError(w, http.StatusBadRequest, "invalid_file", "备份文件名不合法")
		return
	}
	payload, code, msg := s.previewBackupFile(r.Context(), filepath.Join(s.backupDir(), name), name)
	if code != "" {
		status := http.StatusBadRequest
		if code == "not_found" {
			status = http.StatusNotFound
		}
		writeError(w, status, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// previewLogical decodes a .kpjson(.enc already decrypted) dump and builds the
// compatibility report used by both local preview and remote drill.
func (s *Server) previewLogical(ctx context.Context, work, name, driver string, ver int) (map[string]any, string, string) {
	f, err := os.Open(work)
	if err != nil {
		return nil, "open_failed", err.Error()
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, "bad_backup", "不是有效的逻辑备份（gzip）"
	}
	defer gz.Close()
	dec := json.NewDecoder(io.LimitReader(gz, 512<<20))
	dec.UseNumber()
	var dump db.Dump
	if err := dec.Decode(&dump); err != nil {
		return nil, "bad_backup", "解析失败：" + err.Error()
	}
	if dump.Format != db.DumpFormat {
		return nil, "bad_backup", "备份格式不匹配：" + dump.Format
	}
	tables := make([]map[string]any, 0, len(dump.Tables))
	total := 0
	for _, t := range dump.Tables {
		tables = append(tables, map[string]any{"name": t.Name, "rows": len(t.Rows)})
		total += len(t.Rows)
	}
	compatible := dump.SchemaVersion <= ver
	reason := ""
	if !compatible {
		reason = fmt.Sprintf("备份来自更新版本（结构版本 %d > 当前 %d）；请先升级 Kernpad 再恢复", dump.SchemaVersion, ver)
	}
	return map[string]any{
		"file": name, "type": "logical", "driver": dump.Driver, "schema": dump.SchemaVersion,
		"created_at": dump.CreatedAt, "compatible": compatible, "reason": reason,
		"will_convert": dump.Driver != driver, "tables": tables, "total_rows": total,
	}, "", ""
}

// apiThemeInstall accepts a theme zip and installs it via the shared package
// validator (path safety, size limits, manifest and template checks).
func (s *Server) apiThemeInstall(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 21<<20)
	if err := r.ParseMultipartForm(21 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_form", "上传内容过大或格式不正确")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择 .zip 主题包")
		return
	}
	defer file.Close()
	if hdr.Size > 20<<20 {
		writeError(w, http.StatusBadRequest, "too_large", "主题包不能超过 20MB")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, 20<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_failed", "读取主题包失败")
		return
	}
	id, err := s.Themes.ImportZip(data)
	if err != nil {
		s.audit(r, "theme.install", "theme", "", "安装失败："+err.Error())
		switch {
		case errors.Is(err, theme.ErrThemeExists):
			writeError(w, http.StatusConflict, "exists", "同 ID 的主题已存在，请先删除同名目录或换一个 theme.yaml id")
		case errors.Is(err, theme.ErrThemePackInvalid):
			writeError(w, http.StatusUnprocessableEntity, "bad_theme", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "install_failed", err.Error())
		}
		return
	}
	s.audit(r, "theme.install", "theme", id, "安装主题 "+id)
	active := s.activeThemeID(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"installed": id, "themes": s.themeSummaries(active)})
}

// unzipSafe extracts entries while rejecting traversal and oversized payloads.
func unzipSafe(zipPath, dst string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	var total int64
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if strings.HasPrefix(name, "/") || strings.Contains(name, "..") || strings.ContainsRune(name, '\\') {
			return errors.New("包含非法路径 " + f.Name)
		}
		clean := filepath.Clean(filepath.Join(dst, name))
		if !strings.HasPrefix(clean, filepath.Clean(dst)+string(os.PathSeparator)) && clean != filepath.Clean(dst) {
			return errors.New("包含非法路径 " + f.Name)
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") || strings.HasSuffix(f.Name, "\\") {
			if err := os.MkdirAll(clean, 0o755); err != nil {
				return err
			}
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > 60<<20 {
			return errors.New("解压后超过 60MB")
		}
		if err := os.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(clean)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, io.LimitReader(rc, 32<<20))
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// themeRoot finds the directory that actually holds theme.yaml, tolerating the
// common "one wrapper folder" zip layout.
func themeRoot(dir string) (string, error) {
	if _, err := os.Stat(filepath.Join(dir, "theme.yaml")); err == nil {
		return dir, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var found []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(sub, "theme.yaml")); err == nil {
			found = append(found, sub)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	if len(found) == 0 {
		return "", errors.New("主题包缺少 theme.yaml")
	}
	return "", errors.New("主题包包含多个主题目录，请一次只安装一个")
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
