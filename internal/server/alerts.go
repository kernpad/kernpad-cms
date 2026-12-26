package server

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"kernpad/internal/mailer"
)

// checkAlerts runs at most every 30 minutes and emails the admins when a
// backup is stale, recent jobs failed, or the database is unreachable.
func (s *Server) checkAlerts(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["alert.enabled"] != "1" {
		return
	}
	if time.Since(s.alertLast) < 30*time.Minute {
		return
	}
	s.alertLast = time.Now()

	var issues []string
	if latest, ok := s.latestBackupTime(); !ok {
		issues = append(issues, "还没有任何备份文件")
	} else if age := time.Since(latest); age > 48*time.Hour {
		issues = append(issues, fmt.Sprintf("最近备份已 %.0f 小时未更新", age.Hours()))
	}
	var failed int
	cutoff := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	_ = s.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_jobs WHERE status='failed' AND created_at>=?`, cutoff).Scan(&failed)
	if failed > 0 {
		issues = append(issues, fmt.Sprintf("最近 24 小时有 %d 个后台任务失败", failed))
	}
	if err := s.Store.DB.PingContext(ctx); err != nil {
		issues = append(issues, "数据库连接失败："+err.Error())
	}
	if len(issues) == 0 {
		return
	}
	body := "Kernpad 运行提醒：\n\n- " + strings.Join(issues, "\n- ") + "\n\n请到 运维 / 备份 页面查看。"
	s.Store.NotifyRoles(ctx, []string{"owner", "admin"}, "system", "站点运行提醒", strings.Join(issues, "；"), "/admin/ops")
	cfg := mailer.FromSettings(st)
	if cfg.Host == "" {
		s.Logger.Warn("alert triggered but SMTP is not configured", "issues", len(issues))
		return
	}
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT email FROM kp_users WHERE role IN ('owner','admin') AND status='active'`)
	if err != nil {
		return
	}
	defer rows.Close()
	msg := mailer.Message{Subject: "Kernpad 运行提醒", Text: body}
	base := s.baseURLFor(ctx)
	if base != "" {
		msg.HTML = `<p>` + strings.ReplaceAll(strings.Join(issues, "<br>"), "\n", "<br>") +
			`</p><p><a href="` + base + `/admin/ops">打开运维页</a></p>`
	}
	for rows.Next() {
		var email string
		if rows.Scan(&email) == nil && email != "" {
			if err := s.sendMail(ctx, email, msg); err != nil {
				s.Logger.Warn("alert email failed", "to", email, "err", err)
			}
		}
	}
	s.Logger.Info("alert email sent", "issues", len(issues))
}

// latestBackupTime returns the newest backup file mtime.
func (s *Server) latestBackupTime() (time.Time, bool) {
	entries, err := os.ReadDir(s.backupDir())
	if err != nil {
		return time.Time{}, false
	}
	var latest time.Time
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !isBackupFileName(name) {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	return latest, !latest.IsZero()
}
