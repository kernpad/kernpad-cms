package server

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"kernpad/internal/store"
)

// handleCSPReport accepts browser CSP violation reports (report-uri). Reports
// are unauthenticated by design, so they are only logged and size-capped.
func (s *Server) handleCSPReport(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, 64<<10)
	raw, _ := io.ReadAll(body)
	var payload struct {
		Report map[string]any `json:"csp-report"`
	}
	summary := string(raw)
	if err := json.Unmarshal(raw, &payload); err == nil && len(payload.Report) > 0 {
		b, _ := json.Marshal(payload.Report)
		summary = string(b)
	}
	if len(summary) > 2000 {
		summary = summary[:2000]
	}
	s.Logger.Warn("csp violation", "ip", clientIP(r), "report", summary)
	w.WriteHeader(http.StatusNoContent)
}

// apiAuditExport streams the audit log as CSV (UTF-8 BOM so Excel opens it).
func (s *Server) apiAuditExport(w http.ResponseWriter, r *http.Request) {
	f := store.AuditFilter{Action: qStr(r, "action"), Query: qStr(r, "q"), Page: 1, Size: 200}
	s.audit(r, "audit.export", "audit", "", "导出审计 CSV")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kernpad-audit-`+time.Now().Format("20060102-150405")+`.csv"`)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"时间", "用户", "动作", "对象类型", "对象ID", "详情", "IP", "UA"})
	for page := 1; page <= 25; page++ {
		f.Page = page
		items, total, err := s.Store.ListAudit(r.Context(), f)
		if err != nil {
			return
		}
		for _, a := range items {
			_ = cw.Write([]string{
				a.CreatedAt.Local().Format("2006-01-02 15:04:05"),
				a.Username, a.Action, a.ObjectType, a.ObjectID, a.Detail, a.IP, a.UA,
			})
		}
		if page*200 >= total || len(items) == 0 {
			break
		}
	}
	cw.Flush()
}
