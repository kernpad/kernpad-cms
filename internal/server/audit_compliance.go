package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/store"
)

func (s *Server) auditComplianceRoutes(priv chi.Router) {
	priv.With(s.RequirePerm(auth.PermAuditRead)).Get("/ops/audit/compliance", s.apiAuditCompliance)
}

type complianceReport struct {
	GeneratedAt string         `json:"generated_at"`
	Version     string         `json:"version"`
	BaseURL     string         `json:"base_url"`
	From        string         `json:"from,omitempty"`
	To          string         `json:"to,omitempty"`
	Days        int            `json:"days"`
	Total       int            `json:"total"`
	ByAction    map[string]int `json:"by_action"`
	ByUser      map[string]int `json:"by_user"`
	Chain       map[string]any `json:"chain"`
	Entries     []any          `json:"entries"`
}

// apiAuditCompliance exports an audit/chain verification report for compliance
// review. Supports ?days=N (default 90), ?from=YYYY-MM-DD, ?to=YYYY-MM-DD and
// ?download=1 to add attachment headers.
func (s *Server) apiAuditCompliance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()
	days := 90
	if v := strings.TrimSpace(r.URL.Query().Get("days")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 3650 {
			days = n
		}
	}
	var from, to time.Time
	if v := strings.TrimSpace(r.URL.Query().Get("from")); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, now.Location()); err == nil {
			from = t
		}
	}
	if v := strings.TrimSpace(r.URL.Query().Get("to")); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, now.Location()); err == nil {
			to = t.Add(24*time.Hour - time.Nanosecond)
		}
	}
	if from.IsZero() && to.IsZero() {
		from = now.AddDate(0, 0, -days)
	}

	report := complianceReport{
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Version:     s.Version,
		BaseURL:     s.baseURLFor(ctx),
		Days:        days,
		ByAction:    map[string]int{},
		ByUser:      map[string]int{},
		Entries:     []any{},
	}
	if !from.IsZero() {
		report.From = from.Format(time.RFC3339)
	}
	if !to.IsZero() {
		report.To = to.Format(time.RFC3339)
	}

	// Full-chain verification is always performed over the whole audit log,
	// independent of the export window.
	checked, legacy, broken, err := s.Store.VerifyAuditChain(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "verify_failed", err.Error())
		return
	}
	chain := map[string]any{
		"ok":        broken == "",
		"checked":   checked,
		"legacy":    legacy,
		"broken_at": broken,
	}
	for k, v := range s.auditAnchorSummary(ctx) {
		chain[k] = v
	}
	report.Chain = chain

	filter := store.AuditFilter{Page: 1, Size: 200}
	for page := 1; page <= 500; page++ {
		filter.Page = page
		items, total, err := s.Store.ListAudit(ctx, filter)
		if err != nil {
			storeErr(w, err)
			return
		}
		for _, a := range items {
			if !from.IsZero() && a.CreatedAt.Before(from) {
				continue
			}
			if !to.IsZero() && a.CreatedAt.After(to) {
				continue
			}
			report.Entries = append(report.Entries, a)
			report.ByAction[a.Action]++
			report.ByUser[a.Username]++
		}
		if page*200 >= total || len(items) == 0 {
			break
		}
	}
	report.Total = len(report.Entries)

	// Exporting a compliance report is itself an audited action.
	s.audit(r, "audit.compliance_export", "audit", "", fmt.Sprintf("导出合规审计报告 %d 条", report.Total))

	if d := r.URL.Query().Get("download"); d == "1" || d == "true" {
		w.Header().Set("Content-Disposition", `attachment; filename="kernpad-compliance-`+now.Format("20060102-150405")+`.json"`)
	}
	writeJSON(w, http.StatusOK, report)
}
