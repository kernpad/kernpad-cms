package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/ids"
)

// disasterRecoveryRoutes registers authenticated endpoints: PITR target-time restore,
// disaster-recovery orchestration and market payout CSV/reconciliation.
func (s *Server) disasterRecoveryRoutes(priv chi.Router) {
	priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/pitr/restore", s.apiPITRTargetRestore)
	priv.With(s.RequirePerm(auth.PermBackupRun)).Get("/ops/dr", s.apiDRStatus)
	priv.With(s.RequirePerm(auth.PermBackupRun)).Post("/ops/dr/run", s.apiDRRun)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/admin/payouts/export.csv", s.apiMarketPayoutsExportCSV)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/market/center/admin/payouts/reconcile", s.apiMarketPayoutsReconcile)
}

func parseTargetTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("缺少目标时间")
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("目标时间格式不正确，请使用 RFC3339 或 YYYY-MM-DD HH:MM:SS")
}

// apiPITRTargetRestore restores the newest PITR snapshot taken at or before the
// requested target time. PITR snapshots are full bundles, so recovery
// granularity equals the snapshot interval (ops.pitr_interval_minutes).
func (s *Server) apiPITRTargetRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Time        string `json:"time"`
		Passphrase  string `json:"passphrase"`
		SkipProtect bool   `json:"skip_protect"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	target, err := parseTargetTime(req.Time)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_time", err.Error())
		return
	}
	dir := s.pitrDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeError(w, http.StatusNotFound, "no_pitr", "还没有任何 PITR 时间点快照")
		return
	}
	type cand struct {
		name string
		path string
		mod  time.Time
		kind string
	}
	var list []cand
	for _, e := range entries {
		if e.IsDir() || !isSiteBundleName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, cand{name: e.Name(), path: filepath.Join(dir, e.Name()), mod: info.ModTime(), kind: "bundle"})
	}
	// Second-level SQLite snapshots only cover the database, but restore
	// requests to a target inside the recent window get second precision.
	if s.DB.IsSQLite() {
		for _, sec := range s.listPITRSeconds() {
			list = append(list, cand{
				name: sec.File, path: filepath.Join(s.pitrSecondDir(), sec.File),
				mod: sec.CreatedAt, kind: "second",
			})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	var pick *cand
	for i := range list {
		if !list[i].mod.After(target) {
			pick = &list[i]
			break
		}
	}
	if pick == nil {
		msg := "没有早于目标时间的 PITR 快照"
		if len(list) > 0 {
			oldest := list[len(list)-1].mod
			msg = fmt.Sprintf("目标时间早于最早快照（%s），没有可用快照", oldest.Local().Format("2006-01-02 15:04:05"))
		}
		writeError(w, http.StatusNotFound, "no_pitr_for_time", msg)
		return
	}
	src := pick.path
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	plainPath, cleanup, err := s.decryptRestoreSource(src, pick.name, strings.TrimSpace(req.Passphrase))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_backup", err.Error())
		return
	}
	defer cleanup()
	res, status, code, msg := s.restoreAnyBackup(r.Context(), plainPath, pick.name, !req.SkipProtect)
	if code != "" {
		writeError(w, status, code, msg)
		return
	}
	// Persist the restore record on disk, not in the database: the restored
	// snapshot replaces the database, so settings written before the restart
	// would be lost together with the old database file.
	rec := map[string]string{
		"time":   time.Now().UTC().Format(time.RFC3339),
		"file":   pick.name,
		"kind":   pick.kind,
		"target": target.Format(time.RFC3339),
	}
	if raw, err := json.Marshal(rec); err == nil {
		_ = os.WriteFile(filepath.Join(s.Cfg.DataDir, "pitr.restore.json"), raw, 0o600)
	}
	s.audit(r, "backup.pitr_restore", "backup", pick.name, "按目标时间 "+target.Format(time.RFC3339)+" 恢复到 PITR 快照（"+pick.kind+"）")
	s.Store.NotifyRoles(r.Context(), []string{"owner", "admin"}, "backup", "PITR 恢复",
		pick.name+" 已按目标时间恢复（保护备份："+res.Protect+"）", "/admin/ops?tab=backup")
	writeJSON(w, status, map[string]any{
		"ok": res.OK, "selected": pick.name, "selected_at": pick.mod.UTC().Format(time.RFC3339),
		"selected_type": pick.kind,
		"record":        rec,
		"target":        target.Format(time.RFC3339), "restore": res, "message": msg,
	})
	if res.Restart {
		go func() {
			time.Sleep(700 * time.Millisecond)
			if res.restartMode == "systemd" {
				os.Exit(1)
			}
			os.Exit(0)
		}()
	}
}

// ==================== disaster recovery orchestration ====================

type drStep struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	DurationMs int64  `json:"duration_ms"`
}

type drRun struct {
	ID         string   `json:"id"`
	StartedAt  string   `json:"started_at"`
	DurationMs int64    `json:"duration_ms"`
	Status     string   `json:"status"`
	Message    string   `json:"message"`
	Backup     string   `json:"backup,omitempty"`
	RPOOK      bool     `json:"rpo_ok"`
	TargetOK   *bool    `json:"target_ok,omitempty"`
	Trigger    string   `json:"trigger,omitempty"`
	Steps      []drStep `json:"steps"`
	TargetURL  string   `json:"target_url,omitempty"`
	TargetName string   `json:"target_name,omitempty"`
}

func (s *Server) drHistory(ctx context.Context) []drRun {
	raw := strings.TrimSpace(s.Store.Settings(ctx)["dr.history"])
	var out []drRun
	if raw != "" && json.Unmarshal([]byte(raw), &out) == nil && out != nil {
		return out
	}
	return []drRun{}
}

func (s *Server) saveDRRun(ctx context.Context, run drRun) {
	hist := s.drHistory(ctx)
	hist = append([]drRun{run}, hist...)
	if len(hist) > 20 {
		hist = hist[:20]
	}
	raw, _ := json.Marshal(hist)
	rpo := "0"
	if run.RPOOK {
		rpo = "1"
	}
	_ = s.Store.SetSettings(ctx, map[string]string{
		"dr.history":      string(raw),
		"dr.last_run":     run.StartedAt,
		"dr.last_status":  run.Status,
		"dr.last_message": run.Message,
		"dr.last_rto_ms":  strconv.FormatInt(run.DurationMs, 10),
		"dr.last_rpo_ok":  rpo,
	})
}

func (s *Server) drTargetHealth(ctx context.Context, rawURL string) (bool, int, string) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return false, 0, "未配置灾备目标地址"
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false, 0, "目标地址格式不正确"
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, 0, err.Error()
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, 0, err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return true, resp.StatusCode, "HTTP " + strconv.Itoa(resp.StatusCode)
	}
	return false, resp.StatusCode, "HTTP " + strconv.Itoa(resp.StatusCode)
}

func (s *Server) runDROrchestration(ctx context.Context, trigger string) drRun {
	start := time.Now()
	st := s.Store.Settings(ctx)
	run := drRun{
		ID: ids.New(), StartedAt: start.Format(time.RFC3339), Trigger: trigger,
		TargetURL:  strings.TrimSpace(st["dr.target_url"]),
		TargetName: strings.TrimSpace(st["dr.target_name"]), Steps: []drStep{},
	}
	addStep := func(name, status, detail string, began time.Time) {
		run.Steps = append(run.Steps, drStep{Name: name, Status: status, Detail: detail, DurationMs: time.Since(began).Milliseconds()})
	}
	failMsg := ""
	// 1) Create a fresh full-site backup.
	t0 := time.Now()
	name, size, encrypted, err := s.createSiteBackup(ctx)
	if err != nil {
		addStep("backup", "fail", err.Error(), t0)
		failMsg = "生成整站备份失败：" + err.Error()
	} else {
		run.Backup = name
		detail := fmt.Sprintf("%s（%d 字节", name, size)
		if encrypted {
			detail += "，已加密"
		}
		detail += "）"
		addStep("backup", "ok", detail, t0)
	}
	// 2) Verify the new backup without touching the live database.
	if failMsg == "" {
		t0 = time.Now()
		src := filepath.Join(s.backupDir(), name)
		plain, cleanup, derr := s.decryptRestoreSource(src, name, "")
		if derr != nil {
			addStep("verify", "fail", derr.Error(), t0)
			failMsg = "校验备份失败：" + derr.Error()
		} else {
			_, code, emsg := s.previewBackupFile(ctx, plain, name)
			cleanup()
			if code != "" {
				addStep("verify", "fail", emsg, t0)
				failMsg = "备份校验失败：" + emsg
			} else {
				addStep("verify", "ok", "备份可读且清单校验通过", t0)
			}
		}
	}
	// 3) Replicate to configured offsite targets.
	if failMsg == "" {
		t0 = time.Now()
		var details []string
		okReplication := true
		if st["backup.remote"] == "1" {
			if err := s.uploadBackupRemoteOnce(ctx, filepath.Join(s.backupDir(), name), name); err != nil {
				okReplication = false
				details = append(details, "对象存储失败："+err.Error())
			} else {
				details = append(details, "对象存储已上传")
			}
		}
		if s.webdavClient(ctx) != nil {
			if err := s.uploadBackupToWebDAVQ(ctx, name, false); err != nil {
				okReplication = false
				details = append(details, "WebDAV 失败："+err.Error())
			} else {
				details = append(details, "WebDAV 已上传并校验")
			}
		}
		if len(details) == 0 {
			addStep("replicate", "skipped", "未启用对象存储或 WebDAV 异地复制", t0)
		} else if okReplication {
			addStep("replicate", "ok", strings.Join(details, "；"), t0)
		} else {
			addStep("replicate", "fail", strings.Join(details, "；"), t0)
			failMsg = "异地复制失败：" + strings.Join(details, "；")
		}
	}
	// 4) Secondary-site health check (optional).
	if run.TargetURL != "" {
		t0 = time.Now()
		ok, status, detail := s.drTargetHealth(ctx, run.TargetURL)
		run.TargetOK = &ok
		if ok {
			addStep("target_health", "ok", detail, t0)
		} else {
			addStep("target_health", "fail", fmt.Sprintf("%s（HTTP %d）", detail, status), t0)
			if failMsg == "" {
				failMsg = "灾备目标健康检查失败：" + detail
			}
		}
	}
	// 5) RPO evaluation against dr.rpo_minutes.
	rpoMinutes, _ := strconv.Atoi(strings.TrimSpace(st["dr.rpo_minutes"]))
	if rpoMinutes <= 0 {
		rpoMinutes = 1440
	}
	latest, okLatest := s.latestBackupTime()
	if okLatest {
		run.RPOOK = time.Since(latest) <= time.Duration(rpoMinutes)*time.Minute
	} else {
		run.RPOOK = false
	}
	if !run.RPOOK && failMsg == "" {
		failMsg = fmt.Sprintf("备份超过 RPO 窗口（%d 分钟）", rpoMinutes)
	}
	run.DurationMs = time.Since(start).Milliseconds()
	if failMsg == "" {
		run.Status = "ok"
		run.Message = "灾备编排完成：备份、校验与复制检查通过"
	} else {
		run.Status = "fail"
		run.Message = failMsg
	}
	prevStatus := strings.TrimSpace(st["dr.last_status"])
	s.saveDRRun(ctx, run)
	s.audit(nil, "dr.run", "dr", run.ID, run.Status+"："+run.Message)
	if run.Status != "ok" && st["dr.alert_fail"] != "0" {
		s.notifyIMAsync("Kernpad 灾备编排失败：" + run.Message)
	}
	s.notifyDRFailoverWebhook(ctx, st, run, prevStatus)
	return run
}

func (s *Server) apiDRStatus(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	rpoMinutes, _ := strconv.Atoi(strings.TrimSpace(st["dr.rpo_minutes"]))
	if rpoMinutes <= 0 {
		rpoMinutes = 1440
	}
	latest, okLatest := s.latestBackupTime()
	latestStr := ""
	rpoOK := false
	if okLatest {
		latestStr = latest.UTC().Format(time.RFC3339)
		rpoOK = time.Since(latest) <= time.Duration(rpoMinutes)*time.Minute
	}
	backupCount := 0
	if entries, err := os.ReadDir(s.backupDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() && isBackupFileName(e.Name()) {
				backupCount++
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": st["dr.enabled"] == "1", "target_name": st["dr.target_name"], "target_url": st["dr.target_url"],
		"rpo_minutes": rpoMinutes, "schedule_hours": st["dr.schedule_hours"], "alert_fail": st["dr.alert_fail"] != "0",
		"last_run": st["dr.last_run"], "last_status": st["dr.last_status"], "last_message": st["dr.last_message"],
		"last_rto_ms": st["dr.last_rto_ms"], "last_rpo_ok": st["dr.last_rpo_ok"] == "1",
		"rpo_ok": rpoOK, "latest_backup": latestStr, "backup_count": backupCount,
		"pitr_enabled": st["ops.pitr_enabled"] == "1", "pitr_last": st["ops.pitr_last"],
		"history": s.drHistory(r.Context()),
	})
}

func (s *Server) apiDRRun(w http.ResponseWriter, r *http.Request) {
	var run drRun
	s.runWithLock(r.Context(), "dr:manual", 15*time.Minute, func(ctx context.Context) {
		run = s.runDROrchestration(ctx, "manual")
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": run.Status == "ok", "run": run})
}

func (s *Server) runDRCheck(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["dr.enabled"] != "1" {
		return
	}
	hours, _ := strconv.Atoi(strings.TrimSpace(st["dr.schedule_hours"]))
	if hours <= 0 {
		hours = 6
	}
	last, err := time.Parse(time.RFC3339, strings.TrimSpace(st["dr.last_run"]))
	if err == nil && time.Since(last) < time.Duration(hours)*time.Hour {
		return
	}
	_ = s.runDROrchestration(ctx, "schedule")
}
