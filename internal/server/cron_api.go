package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
)

// apiCronRun lets an external scheduler (system cron, Kubernetes CronJob, 1Panel
// planned tasks, ...) trigger maintenance jobs with a static bearer token.
// POST /api/v1/cron/{task} with X-Kernpad-Cron-Token or ?token=.
func (s *Server) apiCronRun(w http.ResponseWriter, r *http.Request) {
	set := s.Store.Settings(r.Context())
	want := strings.TrimSpace(set["ops.scheduler_token"])
	if want == "" {
		writeError(w, http.StatusForbidden, "cron_disabled", "外部调度未启用，请先设置 ops.scheduler_token")
		return
	}
	got := strings.TrimSpace(r.Header.Get("X-Kernpad-Cron-Token"))
	if got == "" {
		got = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		writeError(w, http.StatusUnauthorized, "cron_unauthorized", "调度令牌无效")
		return
	}
	task := strings.TrimSpace(r.PathValue("task"))
	if task == "" {
		task = strings.TrimPrefix(r.URL.Path, "/api/v1/cron/")
	}
	task = strings.TrimSuffix(task, "/")
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	var result any
	var err error
	switch task {
	case "backup":
		var name string
		var size int64
		var encrypted bool
		name, size, encrypted, err = s.createBackup(ctx)
		result = map[string]any{"file": name, "size": size, "encrypted": encrypted}
	case "pitr":
		var name string
		var size int64
		name, size, err = s.runPITRSnapshot(ctx)
		result = map[string]any{"file": name, "size": size}
	case "incremental":
		var m *siteIncManifest
		m, err = s.runSiteIncremental(ctx)
		if m != nil {
			result = m
		}
	case "drill":
		err = s.runScheduledDrill(ctx)
		result = map[string]any{"status": s.Store.Settings(ctx)["ops.drill_last"], "detail": s.Store.Settings(ctx)["ops.drill_result"]}
	case "restore-point":
		var name string
		var size int64
		name, size, err = s.createRestorePoint(ctx)
		result = map[string]any{"file": name, "size": size}
	case "cache-cleanup":
		s.cleanupSharedCache(ctx)
		result = map[string]any{"ok": true}
	default:
		writeError(w, http.StatusNotFound, "unknown_task", "未知任务："+task)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cron_failed", err.Error())
		return
	}
	s.audit(r, "cron.run", "ops", task, "外部调度触发任务 "+task)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "task": task, "result": result})
}
