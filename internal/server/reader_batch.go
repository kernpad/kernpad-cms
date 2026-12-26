package server

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/mailer"
)

func (s *Server) apiReaderBatch(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	var req struct {
		IDs         []string `json:"ids"`
		Plan        string   `json:"plan"`
		ExtendDays  int      `json:"extend_days"`
		ExpiresAt   string   `json:"plan_expires_at"`
		ClearExpiry bool     `json:"clear_expiry"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "empty_ids", "请选择读者")
		return
	}
	if len(req.IDs) > 500 {
		req.IDs = req.IDs[:500]
	}
	if req.Plan != "" && req.Plan != "free" && req.Plan != "member" {
		writeError(w, http.StatusBadRequest, "invalid_plan", "套餐只能是 free 或 member")
		return
	}
	if req.ExtendDays < 0 || req.ExtendDays > 3650 {
		writeError(w, http.StatusBadRequest, "invalid_days", "延长天数必须在 0-3650 之间")
		return
	}
	var fixed *time.Time
	if req.ExpiresAt != "" {
		t, err := parseFlexibleTime(req.ExpiresAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "到期时间格式不正确")
			return
		}
		fixed = &t
	}
	affected := 0
	failed := []map[string]string{}
	for _, id := range req.IDs {
		rd, err := s.Store.ReaderByID(r.Context(), id)
		if err != nil {
			failed = append(failed, map[string]string{"id": id, "error": "not_found"})
			continue
		}
		plan := rd.Plan
		if req.Plan != "" {
			plan = req.Plan
		}
		var exp = rd.PlanExpires
		switch {
		case req.ClearExpiry:
			exp = nil
		case fixed != nil:
			e := *fixed
			exp = &e
		case req.ExtendDays > 0:
			base := time.Now()
			if rd.PlanExpires != nil && rd.PlanExpires.After(base) {
				base = *rd.PlanExpires
			}
			e := base.Add(time.Duration(req.ExtendDays) * 24 * time.Hour)
			exp = &e
		}
		if err := s.Store.SetReaderPlan(r.Context(), id, plan, exp); err != nil {
			failed = append(failed, map[string]string{"id": id, "error": err.Error()})
			continue
		}
		affected++
	}
	s.audit(r, "reader.batch", "reader", "", "批量调整读者 "+strconv.Itoa(affected)+" 人")
	writeJSON(w, http.StatusOK, map[string]any{"affected": affected, "failed": failed})
}

func parseFlexibleTime(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, &time.ParseError{Layout: time.RFC3339, Value: v}
}

func (s *Server) apiReaderExportCSV(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	readers, err := s.Store.ListReaders(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"email", "name", "plan", "plan_expires_at", "status", "email_verified", "created_at"})
	for _, rd := range readers {
		if rd == nil {
			continue
		}
		exp := ""
		if rd.PlanExpires != nil {
			exp = rd.PlanExpires.Format(time.RFC3339)
		}
		_ = cw.Write([]string{rd.Email, rd.Name, rd.Plan, exp, rd.Status, strconv.FormatBool(rd.EmailVerified), rd.CreatedAt.Format(time.RFC3339)})
	}
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kernpad-readers.csv"`)
	_, _ = w.Write(buf.Bytes())
}

// runReaderPlanReminders sends one reminder per expiry date to active members
// whose plan ends inside the configured window. Without SMTP configured it is
// a no-op, so the UI setting remains safe for unconfigured sites.
func (s *Server) runReaderPlanReminders(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["newsletter.expiry_remind_enabled"] == "0" {
		return
	}
	days := atoiDefault(st["newsletter.expiry_remind_days"], 7)
	if days < 1 {
		days = 7
	}
	if days > 60 {
		days = 60
	}
	readers, err := s.Store.ListReaders(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	deadline := now.Add(time.Duration(days) * 24 * time.Hour)
	for _, rd := range readers {
		if rd == nil || rd.Status != "active" || rd.Plan != "member" || rd.PlanExpires == nil {
			continue
		}
		if rd.PlanExpires.Before(now) || rd.PlanExpires.After(deadline) {
			continue
		}
		expKey := rd.PlanExpires.UTC().Format(time.RFC3339)
		var sent string
		_ = s.DB.QueryRowContext(ctx, `SELECT sent_at FROM kp_reader_reminders WHERE reader_id=? AND plan_expires_at=?`, rd.ID, expKey).Scan(&sent)
		if sent != "" {
			continue
		}
		text := "你好，" + rd.Name + "：\n\n你的 Kernpad 会员将于 " + rd.PlanExpires.In(time.Local).Format("2006-01-02") + " 到期。如需继续阅读会员内容，请及时续费或联系站点管理员。\n\n—— Kernpad"
		if err := s.sendMail(ctx, rd.Email, mailer.Message{Subject: "你的 Kernpad 会员即将到期", Text: text}); err != nil {
			continue
		}
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_reader_reminders WHERE reader_id=?`, rd.ID)
		_, _ = s.DB.ExecContext(ctx, `INSERT INTO kp_reader_reminders (reader_id,plan_expires_at,sent_at) VALUES (?,?,?)`,
			rd.ID, expKey, time.Now().UTC().Format(time.RFC3339))
	}
}
