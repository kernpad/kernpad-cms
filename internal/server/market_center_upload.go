package server

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

var marketUploadExts = map[string]bool{
	".kpkg": true, ".zip": true, ".json": true,
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".svg": true,
}

// apiMarketCenterUpload accepts a package/artwork file for the official market
// center. The returned file name can be stored on an entry as its file field.
func (s *Server) apiMarketCenterUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 101<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_form", "上传表单解析失败："+err.Error())
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择要上传的文件")
		return
	}
	defer f.Close()
	name := filepath.Base(strings.TrimSpace(hdr.Filename))
	name = strings.ReplaceAll(name, " ", "-")
	if name == "" || name == "." || name == ".." || len(name) > 160 {
		writeError(w, http.StatusBadRequest, "bad_file", "文件名非法")
		return
	}
	ext := strings.ToLower(filepath.Ext(name))
	if !marketUploadExts[ext] {
		writeError(w, http.StatusBadRequest, "bad_file_type", "仅支持 .kpkg、.zip、.json 或图片文件")
		return
	}
	if hdr.Size > 100<<20 {
		writeError(w, http.StatusBadRequest, "too_large", "文件不能超过 100MB")
		return
	}
	dir := filepath.Join(s.Cfg.DataDir, "market-center")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		storeErr(w, err)
		return
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		storeErr(w, err)
		return
	}
	tmpName := tmp.Name()
	hasher := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(tmp, hasher), f)
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpName)
		if copyErr != nil {
			writeError(w, http.StatusInternalServerError, "write_failed", copyErr.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "write_failed", closeErr.Error())
		}
		return
	}
	final := filepath.Join(dir, name)
	_ = os.Remove(final)
	if err := os.Rename(tmpName, final); err != nil {
		_ = os.Remove(tmpName)
		storeErr(w, err)
		return
	}
	sum := hex.EncodeToString(hasher.Sum(nil))
	s.audit(r, "market.center_upload", "market", name, "上传市场文件 "+name)
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok": true, "file": name, "sha256": sum, "size": size,
		"url": "/api/v1/market/center/files/" + name,
	})
}
