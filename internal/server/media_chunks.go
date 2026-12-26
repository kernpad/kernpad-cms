package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/media"
	"kernpad/internal/model"
)

var chunkIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,64}$`)

func (s *Server) chunkDir(id string) string {
	return filepath.Join(s.Cfg.DataDir, "chunks", id)
}

func (s *Server) apiMediaChunk(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "分片上传数据格式不正确或过大（单分片不超过 8MB）")
		return
	}
	id := r.FormValue("upload_id")
	if !chunkIDRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "bad_upload_id", "upload_id 非法")
		return
	}
	index, err1 := strconv.Atoi(r.FormValue("index"))
	total, err2 := strconv.Atoi(r.FormValue("total"))
	if err1 != nil || err2 != nil || index < 0 || total < 1 || total > 2000 || index >= total {
		writeError(w, http.StatusBadRequest, "bad_range", "分片序号或总数不合法")
		return
	}
	f, _, err := r.FormFile("chunk")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_chunk", "缺少分片文件 chunk")
		return
	}
	defer f.Close()
	dir := s.chunkDir(id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, 8<<20+1))
	if err != nil || len(data) > 8<<20 {
		writeError(w, http.StatusBadRequest, "chunk_too_large", "分片读取失败或超过 8MB")
		return
	}
	tmp := filepath.Join(dir, fmt.Sprintf("%d.part.tmp", index))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	if err := os.Rename(tmp, filepath.Join(dir, fmt.Sprintf("%d.part", index))); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "total"), []byte(strconv.Itoa(total)), 0o644)
	received := countChunks(dir)
	writeJSON(w, http.StatusOK, map[string]any{"upload_id": id, "received": received, "total": total})
}

func countChunks(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".part" {
			n++
		}
	}
	return n
}

func (s *Server) apiMediaChunkStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !chunkIDRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "bad_upload_id", "upload_id 非法")
		return
	}
	dir := s.chunkDir(id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"upload_id": id, "received": []int{}, "total": 0})
		return
	}
	received := []int{}
	total := 0
	for _, e := range entries {
		if e.Name() == "total" {
			if b, err := os.ReadFile(filepath.Join(dir, "total")); err == nil {
				total, _ = strconv.Atoi(string(b))
			}
			continue
		}
		if filepath.Ext(e.Name()) == ".part" {
			if n, err := strconv.Atoi(filepath.Base(e.Name()[:len(e.Name())-5])); err == nil {
				received = append(received, n)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"upload_id": id, "received": received, "total": total})
}

func (s *Server) apiMediaChunkCancel(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !chunkIDRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "bad_upload_id", "upload_id 非法")
		return
	}
	_ = os.RemoveAll(s.chunkDir(id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiMediaChunkComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UploadID string `json:"upload_id"`
		Filename string `json:"filename"`
		Alt      string `json:"alt"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if !chunkIDRe.MatchString(req.UploadID) {
		writeError(w, http.StatusBadRequest, "bad_upload_id", "upload_id 非法")
		return
	}
	dir := s.chunkDir(req.UploadID)
	tb, err := os.ReadFile(filepath.Join(dir, "total"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_chunks", "未找到分片上传记录")
		return
	}
	total, err := strconv.Atoi(string(tb))
	if err != nil || total < 1 || total > 2000 {
		writeError(w, http.StatusBadRequest, "bad_total", "分片总数无效")
		return
	}
	if countChunks(dir) != total {
		writeError(w, http.StatusConflict, "incomplete", fmt.Sprintf("分片不完整：已有 %d / %d", countChunks(dir), total))
		return
	}
	name := filepath.Base(req.Filename)
	if name == "" || name == "." {
		writeError(w, http.StatusBadRequest, "missing_filename", "需要提供文件名")
		return
	}
	if media.KindFor(name) == "" {
		writeError(w, http.StatusUnsupportedMediaType, "bad_type", "不支持该文件类型")
		return
	}
	var size int64
	for i := 0; i < total; i++ {
		st, err := os.Stat(filepath.Join(dir, fmt.Sprintf("%d.part", i)))
		if err != nil {
			writeError(w, http.StatusConflict, "incomplete", fmt.Sprintf("缺少分片 %d", i))
			return
		}
		size += st.Size()
	}
	if size <= 0 || size > media.MaxMediaBytes {
		writeError(w, http.StatusBadRequest, "too_large", "文件为空或超过大小限制")
		return
	}
	if err := s.checkMediaQuota(r.Context(), userFrom(r), size); err != nil {
		writeError(w, http.StatusTooManyRequests, "quota_exceeded", err.Error())
		return
	}
	tmpFile, err := os.CreateTemp(filepath.Join(s.Cfg.DataDir, "chunks"), "assemble-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)
	for i := 0; i < total; i++ {
		part, err := os.Open(filepath.Join(dir, fmt.Sprintf("%d.part", i)))
		if err != nil {
			tmpFile.Close()
			writeError(w, http.StatusInternalServerError, "io_error", err.Error())
			return
		}
		_, err = io.Copy(tmpFile, part)
		part.Close()
		if err != nil {
			tmpFile.Close()
			writeError(w, http.StatusInternalServerError, "io_error", err.Error())
			return
		}
	}
	if _, err := tmpFile.Seek(0, 0); err != nil {
		tmpFile.Close()
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	raw, err := io.ReadAll(io.LimitReader(tmpFile, media.MaxMediaBytes+1))
	tmpFile.Close()
	if err != nil || int64(len(raw)) != size {
		writeError(w, http.StatusBadRequest, "upload_failed", "读取合并文件失败")
		return
	}
	if s.rejectIfUnsafe(w, r, raw) {
		return
	}
	res, err := media.Save(s.Cfg.MediaDir, name, size, bytes.NewReader(raw), time.Now().Format("2006/01"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "upload_failed", err.Error())
		return
	}
	full := filepath.Join(s.Cfg.MediaDir, filepath.FromSlash(res.Rel))
	if res.Mime == "image/jpeg" && res.Size <= 32<<20 {
		if data, err := os.ReadFile(full); err == nil {
			if stripped, changed := media.StripEXIF(data); changed {
				if err := os.WriteFile(full, stripped, 0o644); err == nil {
					res.Size = int64(len(stripped))
				}
			}
		}
	}
	sum := ""
	if res.Size <= 32<<20 {
		if data, err := os.ReadFile(full); err == nil {
			h := sha256.Sum256(data)
			sum = hex.EncodeToString(h[:])
		}
	}
	m := &model.Media{
		Name: res.Name, Path: res.Rel, Mime: res.Mime, Size: res.Size,
		Width: res.Width, Height: res.Height, SHA256: sum,
		Alt: req.Alt, CreatedBy: userFrom(r).ID,
	}
	if err := s.Store.CreateMedia(r.Context(), m); err != nil {
		storeErr(w, err)
		return
	}
	m.URL = "/media/" + m.Path
	_ = os.RemoveAll(dir)
	s.audit(r, "media.upload", "media", m.ID, "分片上传完成 "+m.Name)
	s.enqueueTranscode(r.Context(), m)
	writeJSON(w, http.StatusCreated, m)
}

var _ = json.Marshal
