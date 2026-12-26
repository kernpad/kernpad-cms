package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const incChunkSize = 4 << 20 // 4 MiB

type incManifest struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	ChunkSize int       `json:"chunk_size"`
	Chunks    []string  `json:"chunks"`
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) incPrefix(r *http.Request) string {
	p := strings.TrimSpace(s.Store.Settings(r.Context())["backup.prefix"])
	if p == "" {
		p = "backups/kernpad"
	}
	return strings.TrimSuffix(p, "/")
}

// apiBackupRemoteIncremental creates a local backup, uploads only chunks not
// already present in the bucket, and writes a manifest describing the file.
func (s *Server) apiBackupRemoteIncremental(w http.ResponseWriter, r *http.Request) {
	cfg := s.storageConfig(r)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_disabled", "对象存储未配置")
		return
	}
	name, _, _, err := s.createBackup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "backup_failed", "备份失败："+err.Error())
		return
	}
	local := filepath.Join(s.backupDir(), name)
	data, err := os.ReadFile(local)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	prefix := s.incPrefix(r)
	existing, _ := cfg.List(r.Context(), prefix+"/chunks/")
	have := make(map[string]bool, len(existing))
	for _, o := range existing {
		have[filepath.Base(o.Key)] = true
	}
	var chunks []string
	for off := 0; off < len(data); off += incChunkSize {
		end := off + incChunkSize
		if end > len(data) {
			end = len(data)
		}
		sum := sha256.Sum256(data[off:end])
		cs := hex.EncodeToString(sum[:])
		chunks = append(chunks, cs)
	}
	uploaded, upErr := s.uploadChunks(r.Context(), cfg, prefix, data, chunks, have)
	if upErr != nil {
		writeError(w, http.StatusBadGateway, "chunk_upload_failed", upErr.Error())
		return
	}
	total := sha256.Sum256(data)
	m := incManifest{
		ID:        "inc-" + time.Now().Format("20060102-150405"),
		Name:      name,
		Size:      int64(len(data)),
		SHA256:    hex.EncodeToString(total[:]),
		ChunkSize: incChunkSize,
		Chunks:    chunks,
		Version:   s.Version,
		CreatedAt: time.Now(),
	}
	raw, _ := json.MarshalIndent(m, "", "  ")
	key := prefix + "/manifests/" + m.ID + ".json"
	if err := cfg.PutObject(r.Context(), key, "application/json", raw); err != nil {
		writeError(w, http.StatusBadGateway, "manifest_upload_failed", err.Error())
		return
	}
	s.audit(r, "backup.remote_incremental", "backup", name,
		fmt.Sprintf("增量上传 %s（%d 个分片，新传 %d）", name, len(chunks), uploaded))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "manifest": m.ID, "key": key, "file": name,
		"size": len(data), "chunks": len(chunks), "uploaded": uploaded,
		"skipped": len(chunks) - uploaded,
	})
}

// apiBackupRemoteIncrementalList lists manifests in the bucket.
func (s *Server) apiBackupRemoteManifests(w http.ResponseWriter, r *http.Request) {
	cfg := s.storageConfig(r)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_disabled", "对象存储未配置")
		return
	}
	prefix := s.incPrefix(r)
	objs, err := cfg.List(r.Context(), prefix+"/manifests/")
	if err != nil {
		writeError(w, http.StatusBadGateway, "list_failed", err.Error())
		return
	}
	items := []map[string]any{}
	for _, o := range objs {
		data, _, err := cfg.GetObject(r.Context(), o.Key)
		if err != nil {
			continue
		}
		var m incManifest
		if json.Unmarshal(data, &m) != nil || m.ID == "" {
			continue
		}
		items = append(items, map[string]any{
			"key": o.Key, "id": m.ID, "name": m.Name, "size": m.Size,
			"sha256": m.SHA256, "chunks": len(m.Chunks), "created_at": m.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "prefix": prefix, "count": len(items)})
}

// apiBackupRemoteManifestFetch reassembles a manifest into the local backup dir
// so the normal two-step restore can be used.
func (s *Server) apiBackupRemoteManifestFetch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "请求格式错误")
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" || strings.Contains(key, "..") || strings.HasPrefix(key, "/") {
		writeError(w, http.StatusBadRequest, "invalid_key", "manifest key 不合法")
		return
	}
	cfg := s.storageConfig(r)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_disabled", "对象存储未配置")
		return
	}
	raw, _, err := cfg.GetObject(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusBadGateway, "download_failed", err.Error())
		return
	}
	var m incManifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Name == "" || len(m.Chunks) == 0 {
		writeError(w, http.StatusBadRequest, "bad_manifest", "清单无效")
		return
	}
	if m.Size < 0 || m.Size > 1<<33 {
		writeError(w, http.StatusBadRequest, "too_large", "备份过大")
		return
	}
	buf := make([]byte, 0, m.Size)
	for _, cs := range m.Chunks {
		if len(cs) != 64 {
			writeError(w, http.StatusBadRequest, "bad_manifest", "分片哈希无效")
			return
		}
		data, _, err := cfg.GetObject(r.Context(), s.incPrefix(r)+"/chunks/"+cs+".bin")
		if err != nil {
			writeError(w, http.StatusBadGateway, "chunk_missing", "缺少分片 "+cs)
			return
		}
		buf = append(buf, data...)
	}
	sum := sha256.Sum256(buf)
	if m.SHA256 != "" && hex.EncodeToString(sum[:]) != m.SHA256 {
		writeError(w, http.StatusBadRequest, "checksum_mismatch", "下载后的校验和不一致")
		return
	}
	name := filepath.Base(m.Name)
	if strings.Contains(name, "..") || !strings.HasSuffix(name, ".db") && !strings.HasSuffix(name, ".db.enc") &&
		!strings.HasSuffix(name, ".kpjson") && !strings.HasSuffix(name, ".kpjson.enc") {
		writeError(w, http.StatusBadRequest, "invalid_name", "备份文件名不合法")
		return
	}
	dest := filepath.Join(s.backupDir(), name)
	tmp := dest + ".part"
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "write_failed", err.Error())
		return
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		writeError(w, http.StatusInternalServerError, "write_failed", err.Error())
		return
	}
	s.audit(r, "backup.remote_manifest_fetch", "backup", name, "从增量清单还原 "+m.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file": name, "size": len(buf), "manifest": m.ID})
}
