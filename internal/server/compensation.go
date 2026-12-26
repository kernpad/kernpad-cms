package server

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/storage"
)

// runCompensation processes due compensation tasks (remote replication and
// object-storage deletion retries). Each kind is idempotent.
func (s *Server) runCompensation(ctx context.Context) {
	tasks, err := s.Store.ClaimCompensation(ctx, 10, 10*time.Minute)
	if err != nil {
		s.Logger.Warn("claim compensation failed", "err", err)
		return
	}
	for _, t := range tasks {
		var runErr error
		switch t.Kind {
		case "backup.remote":
			name := strings.TrimSpace(t.Payload)
			if name == "" || strings.ContainsAny(name, `/\`) {
				runErr = fmt.Errorf("invalid backup name")
			} else {
				runErr = s.uploadBackupRemoteOnce(ctx, filepath.Join(s.backupDir(), name), name)
			}
		case "backup.webdav":
			name := strings.TrimSpace(t.Payload)
			if name == "" || strings.ContainsAny(name, `/\`) {
				runErr = fmt.Errorf("invalid backup name")
			} else {
				runErr = s.uploadBackupToWebDAVQ(ctx, name, false)
			}
		case "storage.delete":
			key := strings.TrimSpace(t.Payload)
			cfg := storage.FromSettings(s.Store.Settings(ctx))
			if !cfg.Ready() || key == "" {
				runErr = fmt.Errorf("对象存储未配置或 key 为空")
			} else {
				runErr = cfg.DeleteObject(ctx, key)
			}
		default:
			runErr = fmt.Errorf("未知补偿任务类型 %q", t.Kind)
		}
		if e := s.Store.FinishCompensation(ctx, t.ID, runErr); e != nil {
			s.Logger.Warn("finish compensation failed", "id", t.ID, "err", e)
		}
		if runErr != nil {
			s.Logger.Warn("compensation failed", "id", t.ID, "kind", t.Kind, "err", runErr)
		} else {
			s.Logger.Info("compensation completed", "id", t.ID, "kind", t.Kind)
		}
	}
}

func (s *Server) compensationRoutes(priv chi.Router) {
	perm := auth.PermBackupRun
	priv.With(s.RequirePerm(perm)).Get("/ops/compensation", s.apiCompensationList)
	priv.With(s.RequirePerm(perm)).Post("/ops/compensation/{id}/retry", s.apiCompensationRetry)
	priv.With(s.RequirePerm(perm)).Delete("/ops/compensation/{id}", s.apiCompensationDelete)
}

func (s *Server) apiCompensationList(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	items, err := s.Store.ListCompensation(r.Context(), status, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	counts, _ := s.Store.CompensationCounts(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "counts": counts})
}

func (s *Server) apiCompensationRetry(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ok, err := s.Store.RetryCompensation(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "补偿任务不存在")
		return
	}
	s.audit(r, "ops.compensation_retry", "compensation", id, "重试补偿任务")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiCompensationDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ok, err := s.Store.DeleteCompensation(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "补偿任务不存在")
		return
	}
	s.audit(r, "ops.compensation_delete", "compensation", id, "删除补偿任务")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
