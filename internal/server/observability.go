package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/metrics"
	"kernpad/internal/storage"
	"kernpad/internal/update"
)

type obsAlert struct {
	Key      string `json:"key"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Since    string `json:"since,omitempty"`
}

// backlogPoint is one sampled point of queue backlog and latency trend data.
type backlogPoint struct {
	At                  string  `json:"at"`
	JobsPending         int     `json:"jobs_pending"`
	JobsFailed          int     `json:"jobs_failed"`
	JobsRunning         int     `json:"jobs_running"`
	CompensationPending int     `json:"compensation_pending"`
	CompensationFailed  int     `json:"compensation_failed"`
	AlertsActive        int     `json:"alerts_active"`
	P95Ms               float64 `json:"p95_ms"`
}

func (s *Server) observabilityRoutes(priv chi.Router) {
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/observability", s.apiObservability)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/observability/alerts/test", s.apiObservabilityAlertTest)
	priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/reliability", s.apiReliabilityStatus)
	priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/reliability/self-heal", s.apiReliabilitySelfHeal)
}

// apiObservability returns aggregated service status, job/backup state and
// active alert list for the operations screen and external monitoring.
func (s *Server) apiObservability(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out, err := s.buildObservability(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "observability_failed", err.Error())
		return
	}
	if alerts, ok := out["alerts"].([]obsAlert); ok {
		s.updateAlertGauges(out, alerts)
	}
	writeJSON(w, http.StatusOK, out)
}

// runObservability is called by the minute worker to refresh Prometheus gauges
// and fire transition-based IM alerts.
func (s *Server) runObservability(ctx context.Context) {
	out, err := s.buildObservability(ctx)
	if err != nil {
		s.Logger.Warn("observability refresh failed", "err", err)
		return
	}
	alerts, _ := out["alerts"].([]obsAlert)
	s.updateAlertGauges(out, alerts)
	s.processAlertTransitions(ctx, alerts)
}

func (s *Server) updateAlertGauges(out map[string]any, alerts []obsAlert) {
	setNum := func(name string, v any) { metrics.SetGauge(name, toFloat(v)) }
	if counts, ok := out["job_counts"].(map[string]int); ok {
		setNum("jobs_pending", counts["pending"])
		setNum("jobs_failed", counts["failed"])
		setNum("jobs_running", counts["running"])
	}
	if counts, ok := out["compensation_counts"].(map[string]int); ok {
		setNum("compensation_pending", counts["pending"])
		setNum("compensation_failed", counts["failed"])
		setNum("compensation_running", counts["running"])
	}
	setNum("alerts_active", len(alerts))
	if restore, ok := out["restore"].(map[string]any); ok {
		if st, _ := restore["status"].(string); st == "failed" {
			metrics.SetGauge("restore_failed", 1)
		} else {
			metrics.SetGauge("restore_failed", 0)
		}
	}
	if age, ok := out["last_backup_age_seconds"].(int64); ok && age > 0 {
		metrics.SetGauge("last_backup_age_seconds", float64(age))
	} else {
		metrics.SetGauge("last_backup_age_seconds", 0)
	}
	s.recordBacklogTrend(out, alerts)
}

// recordBacklogTrend samples queue backlog every 30 seconds (max 2880 points =
// 24 hours at 30s cadence) and stores p95 latency alongside it.
func (s *Server) recordBacklogTrend(out map[string]any, alerts []obsAlert) {
	s.backlogMu.Lock()
	defer s.backlogMu.Unlock()
	now := time.Now()
	if !s.backlogLastAt.IsZero() && now.Sub(s.backlogLastAt) < 30*time.Second {
		return
	}
	s.backlogLastAt = now
	pt := backlogPoint{At: now.UTC().Format(time.RFC3339), AlertsActive: len(alerts)}
	if counts, ok := out["job_counts"].(map[string]int); ok {
		pt.JobsPending = counts["pending"]
		pt.JobsFailed = counts["failed"]
		pt.JobsRunning = counts["running"]
	}
	if counts, ok := out["compensation_counts"].(map[string]int); ok {
		pt.CompensationPending = counts["pending"]
		pt.CompensationFailed = counts["failed"]
	}
	if ms, ok := metrics.Snapshot()["p95_ms"].(float64); ok {
		pt.P95Ms = ms
	}
	s.backlogPoints = append(s.backlogPoints, pt)
	if len(s.backlogPoints) > 2880 {
		s.backlogPoints = append([]backlogPoint(nil), s.backlogPoints[len(s.backlogPoints)-2880:]...)
	}
}

func (s *Server) backlogHistory() []backlogPoint {
	s.backlogMu.Lock()
	defer s.backlogMu.Unlock()
	out := make([]backlogPoint, len(s.backlogPoints))
	copy(out, s.backlogPoints)
	return out
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	default:
		return 0
	}
}

func (s *Server) processAlertTransitions(ctx context.Context, alerts []obsAlert) {
	s.alertMu.Lock()
	if s.alertStates == nil {
		s.alertStates = map[string]string{}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	prev := make(map[string]string, len(s.alertStates))
	for k, v := range s.alertStates {
		prev[k] = v
	}
	active := map[string]bool{}
	var newlyActive []obsAlert
	for i := range alerts {
		a := &alerts[i]
		active[a.Key] = true
		if _, seen := prev[a.Key]; !seen {
			a.Since = now
			newlyActive = append(newlyActive, *a)
		} else {
			a.Since = prev[a.Key]
		}
	}
	stateMap := map[string]string{}
	for _, a := range alerts {
		stateMap[a.Key] = a.Since
	}
	s.alertStates = stateMap
	s.alertMu.Unlock()
	for _, a := range newlyActive {
		if s.Store.Settings(ctx)["ops.alert_im"] == "0" {
			continue
		}
		text := fmt.Sprintf("[%s] %s", a.Severity, a.Message)
		s.notifyIMAsync(text)
		if _, err := s.Store.RecordFinishedJob(ctx, "alert.notify", a, "done", "", time.Now()); err != nil {
			s.Logger.Debug("record alert job failed", "err", err)
		}
	}
}

func (s *Server) buildObservability(ctx context.Context) (map[string]any, error) {
	st := s.Store.Settings(ctx)
	dbOK := true
	var dbErr string
	if err := s.DB.PingContext(ctx); err != nil {
		dbOK = false
		dbErr = err.Error()
	}
	jobCounts := map[string]int{}
	if s.DB != nil {
		if rows, err := s.Store.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM kp_jobs GROUP BY status`); err == nil {
			for rows.Next() {
				var status string
				var n int
				if rows.Scan(&status, &n) == nil {
					jobCounts[status] = n
				}
			}
			rows.Close()
		}
	}
	compCounts, _ := s.Store.CompensationCounts(ctx)
	latestBackup, hasBackup := s.latestBackupTime()
	age := int64(0)
	if hasBackup {
		age = int64(time.Since(latestBackup).Seconds())
	}
	rec := s.loadRestoreRecord()
	pendingMarker := fileExists(filepath.Join(s.Cfg.DataDir, "restore.pending"))

	// service probes with short timeouts so the endpoint stays responsive
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	services := map[string]any{
		"db": map[string]any{"ok": dbOK, "error": dbErr},
	}
	if cfg := redisConfigFromSettings(st); cfg.Addr != "" || (cfg.Mode == "sentinel" && len(cfg.SentinelAddrs) > 0) || strings.TrimSpace(st["session.backend"]) == "redis" || strings.TrimSpace(st["cache.backend"]) == "redis" {
		services["redis"] = s.redisStatus(probeCtx)
	} else {
		services["redis"] = map[string]any{"configured": false}
	}
	meili := s.meiliCfg(ctx)
	if meili.Host != "" {
		m := map[string]any{"configured": true, "ok": false, "index": meili.Index}
		if code, _, err := s.meiliRequest(probeCtx, http.MethodGet, meili.Host, meili.Key, "/health", nil); err == nil && code/100 == 2 {
			m["ok"] = true
		}
		services["meili"] = m
	} else {
		services["meili"] = map[string]any{"configured": false}
	}
	kms := s.Store.KMSStatus()
	kms["setting_enabled"] = st["security.kms_enabled"] == "1"
	services["kms"] = kms
	services["storage"] = map[string]any{"ready": storage.FromSettings(st).Ready()}

	alerts := s.computeAlerts(st, jobCounts, compCounts, hasBackup, age, rec, pendingMarker, services)
	var updateRecovery any
	if urec, uerr := update.ReadRecoveryState(s.Cfg.DataDir); uerr == nil {
		updateRecovery = urec
	}
	out := map[string]any{
		"generated_at":            time.Now().UTC().Format(time.RFC3339),
		"version":                 s.Version,
		"go_version":              runtime.Version(),
		"goos":                    runtime.GOOS,
		"goarch":                  runtime.GOARCH,
		"uptime_seconds":          int64(time.Since(s.StartedAt).Seconds()),
		"db":                      services["db"],
		"services":                services,
		"jobs":                    jobCounts,
		"job_counts":              jobCounts,
		"compensation_counts":     compCounts,
		"last_backup":             strings.TrimSpace(st["ops.backup_last"]),
		"last_backup_age_seconds": age,
		"has_backup":              hasBackup,
		"backup_interval_hours":   st["ops.backup_interval_hours"],
		"drill_last":              st["ops.drill_last"],
		"drill_status":            st["ops.drill_last_status"],
		"restore":                 map[string]any{"record": rec, "pending_marker": pendingMarker},
		"alerts":                  alerts,
		"metrics":                 metrics.Snapshot(),
		"backlog_history":         s.backlogHistory(),
		"alert_channels":          s.alertChannelView(ctx),
		"update_recovery":         updateRecovery,
		"external_scheduler": map[string]any{
			"configured": strings.TrimSpace(st["ops.scheduler_token"]) != "",
			"endpoint":   "/api/v1/cron/{task}",
			"tolerance":  "外部调度令牌缺失或请求失败时，内置分钟 worker 独立运行，内容读写与发布不依赖外部调度",
		},
		"settings": map[string]any{
			"alert_enabled": st["alert.enabled"] == "1",
		},
	}
	return out, nil
}

func (s *Server) computeAlerts(st map[string]string, jobCounts, compCounts map[string]int, hasBackup bool, age int64, rec restoreRecord, pendingMarker bool, services map[string]any) []obsAlert {
	alerts := []obsAlert{}
	add := func(key, severity, msg string) {
		alerts = append(alerts, obsAlert{Key: key, Severity: severity, Message: msg})
	}
	if db, ok := services["db"].(map[string]any); ok && !toBool(db["ok"]) {
		add("db_down", "critical", "数据库连接失败")
	}
	interval := 0
	interval = atoiSafe(st["ops.backup_interval_hours"])
	if interval > 0 {
		if !hasBackup {
			add("backup_missing", "warning", "尚未生成任何备份文件")
		} else if age > int64(2*interval*3600) {
			add("backup_stale", "warning", fmt.Sprintf("最近备份已 %.1f 小时未更新", float64(age)/3600))
		}
	}
	if rec.Status == "failed" {
		add("restore_failed", "critical", "最近一次恢复失败："+rec.Message)
	}
	if pendingMarker {
		add("restore_pending", "warning", "存在等待重启应用的恢复任务")
	}
	if v := atoiSafe(st["ops.alert_job_failed"]); v > 0 && jobCounts["failed"] >= v {
		add("jobs_failed", "warning", fmt.Sprintf("存在 %d 个失败后台任务", jobCounts["failed"]))
	}
	if v := atoiSafe(st["ops.alert_compensation_backlog"]); v > 0 && compCounts["pending"] >= v {
		add("compensation_backlog", "warning", fmt.Sprintf("补偿队列积压 %d 个待重试任务", compCounts["pending"]))
	}
	if compCounts["failed"] > 0 {
		add("compensation_failed", "warning", fmt.Sprintf("有 %d 个补偿任务已耗尽重试", compCounts["failed"]))
	}
	if st["ops.drill_alert_fail"] != "0" {
		ds := st["ops.drill_last_status"]
		if ds != "" && ds != "ok" && ds != "no_backup" {
			add("drill_failed", "warning", "最近恢复演练失败："+st["ops.drill_result"])
		}
	}
	if svc, ok := services["redis"].(map[string]any); ok && toBool(svc["configured"]) && !toBool(svc["connected"]) {
		add("redis_down", "warning", "Redis 已配置但连接失败")
	}
	if svc, ok := services["meili"].(map[string]any); ok && toBool(svc["configured"]) && !toBool(svc["ok"]) {
		add("meili_down", "warning", "Meilisearch 已配置但不可用")
	}
	return alerts
}

func toBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *Server) apiObservabilityAlertTest(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	results, err := s.sendIMDetailed(ctx, "[test] Kernpad 告警通道测试", true)
	out := map[string]any{
		"ok":         err == nil,
		"configured": len(results) > 0,
		"results":    results,
		"tested_at":  time.Now().UTC().Format(time.RFC3339),
	}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) apiReliabilityStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rec := s.loadRestoreRecord()
	before := []string{}
	for _, dir := range []string{s.Cfg.DataDir, s.Cfg.MediaDir, s.Cfg.ThemeDir, s.Cfg.PluginDir} {
		if dir == "" {
			continue
		}
		if matches, err := filepath.Glob(filepath.Join(dir, "before-restore-*")); err == nil {
			for _, m := range matches {
				before = append(before, filepath.Base(m))
			}
		}
	}
	sort.Strings(before)
	pendingParts := []string{}
	if matches, err := filepath.Glob(filepath.Join(s.backupDir(), "*.part-*")); err == nil {
		pendingParts = matches
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"restore":             map[string]any{"record": rec, "pending_marker": fileExists(filepath.Join(s.Cfg.DataDir, "restore.pending"))},
		"before_restore_dirs": before,
		"stale_part_files":    len(pendingParts),
		"compensation_counts": func() map[string]int { m, _ := s.Store.CompensationCounts(ctx); return m }(),
		"backup_dir":          s.backupDir(),
	})
}

// apiReliabilitySelfHeal performs safe cleanup: stale .part/drill temp files
// older than 24h and records a job entry. It never deletes backups or data.
func (s *Server) apiReliabilitySelfHeal(w http.ResponseWriter, r *http.Request) {
	removed := 0
	dir := s.backupDir()
	entries, _ := os.ReadDir(dir)
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			continue
		}
		if !(strings.Contains(name, ".part-") || strings.HasPrefix(name, ".drill-")) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if os.Remove(filepath.Join(dir, name)) == nil {
			removed++
		}
	}
	s.audit(r, "ops.reliability_self_heal", "system", "", fmt.Sprintf("清理过期临时备份文件 %d 个", removed))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

// helper used by both observability and tests
func marshalJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
