package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/media"
	"kernpad/internal/store"
)

// apiMediaBatch deletes or pre-generates WebP variants for multiple media
// items. Files still referenced by content are skipped (never force-deleted)
// so the batch is safe to run on a mixed selection.
func (s *Server) apiMediaBatch(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermMediaManage) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	var req struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "empty_ids", "请选择媒体")
		return
	}
	if len(req.IDs) > 200 {
		req.IDs = req.IDs[:200]
	}
	if req.Action != "delete" && req.Action != "optimize" {
		writeError(w, http.StatusBadRequest, "invalid_action", "不支持的批量操作")
		return
	}
	affected, savedBytes := 0, int64(0)
	skipped := []map[string]string{}
	for _, id := range req.IDs {
		m, err := s.Store.MediaByID(r.Context(), id)
		if err != nil {
			skipped = append(skipped, map[string]string{"id": id, "reason": "not_found"})
			continue
		}
		if req.Action == "delete" {
			deleted, err := s.Store.DeleteMedia(r.Context(), id)
			if err == store.ErrMediaInUse {
				skipped = append(skipped, map[string]string{"id": id, "reason": "in_use"})
				continue
			}
			if err != nil {
				skipped = append(skipped, map[string]string{"id": id, "reason": err.Error()})
				continue
			}
			_ = media.Delete(s.Cfg.MediaDir, deleted.Path)
			_ = media.Delete(s.Cfg.MediaDir, strings.TrimSuffix(deleted.Path, filepath.Ext(deleted.Path))+".thumb.jpg")
			_ = media.Delete(s.Cfg.MediaDir, strings.TrimSuffix(deleted.Path, filepath.Ext(deleted.Path))+".og.jpg")
			if cfg := s.storageConfig(r); cfg.Enabled() && strings.HasPrefix(deleted.Path, strings.Trim(cfg.PathPrefix, "/")+"/") {
				for _, k := range []string{deleted.Path, deleted.Path + ".webp", deleted.Path + ".thumb.jpg"} {
					if _, err := s.Store.CreateJob(r.Context(), "storage.delete",
						map[string]any{"key": k, "attempt": 0}, time.Now()); err != nil {
						s.Logger.Warn("enqueue storage delete failed", "key", k, "err", err)
					}
				}
			}
			affected++
			continue
		}
		// optimize: generate the WebP derivative if this is an image source.
		abs := filepath.Join(s.Cfg.MediaDir, filepath.FromSlash(m.Path))
		if !media.WebPSource(abs) {
			skipped = append(skipped, map[string]string{"id": id, "reason": "not_optimizable"})
			continue
		}
		dst := media.WebPCachePath(abs)
		before := fileSize(abs)
		st, err := media.EnsureWebP(abs, dst)
		if err != nil {
			skipped = append(skipped, map[string]string{"id": id, "reason": err.Error()})
			continue
		}
		if before > st.Size() {
			savedBytes += before - st.Size()
		}
		affected++
	}
	s.audit(r, "media.batch."+req.Action, "media", "", "批量"+req.Action+" "+strconv.Itoa(affected)+" 项")
	writeJSON(w, http.StatusOK, map[string]any{"affected": affected, "saved_bytes": savedBytes, "skipped": skipped})
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}
