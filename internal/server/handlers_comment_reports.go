package server

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
)

// handleCommentReport records a reader abuse report. It is intentionally
// available to anonymous readers and rate limited per IP.
func (s *Server) handleCommentReport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, err := s.Store.CommentByID(r.Context(), id)
	if err != nil || c == nil {
		writeError(w, http.StatusNotFound, "not_found", "评论不存在")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	reason := strings.TrimSpace(req.Reason)
	switch reason {
	case "spam", "abuse", "ad", "other":
	default:
		reason = "other"
	}
	if !s.limiter.Allow("comment-report:"+clientIP(r), 0.1, 5) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "操作过于频繁，请稍后再试")
		return
	}
	ip := commentIPHash(clientIP(r))
	if err := s.Store.ReportComment(r.Context(), id, reason, ip); err != nil {
		writeError(w, http.StatusInternalServerError, "report_failed", "举报失败，请稍后再试")
		return
	}
	s.notifyIMEvent(r.Context(), "comment", "收到一条评论举报："+reason)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reason": reason})
}

// apiCommentReports lists abuse reports for the moderation screen.
func (s *Server) apiCommentReports(w http.ResponseWriter, r *http.Request) {
	status := qStr(r, "status")
	if status == "" {
		status = "open"
	}
	page := intParam(r, "page", 1)
	size := intParam(r, "size", 20)
	items, total, err := s.Store.ListCommentReports(r.Context(), status, page, size)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "page_size": size, "open": s.Store.OpenReportCount(r.Context())})
}

// apiCommentReportResolve dismisses a report or removes the reported comment.
func (s *Server) apiCommentReportResolve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	action := strings.TrimSpace(req.Action)
	if action != "dismiss" && action != "remove" {
		writeError(w, http.StatusBadRequest, "bad_action", "action 只能是 dismiss 或 remove")
		return
	}
	id := chi.URLParam(r, "id")
	items, _, err := s.Store.ListCommentReports(r.Context(), "open", 1, 200)
	if err != nil {
		storeErr(w, err)
		return
	}
	var target string
	for _, it := range items {
		if it.ID == id {
			target = it.CommentID
			break
		}
	}
	if target == "" {
		writeError(w, http.StatusNotFound, "not_found", "举报不存在")
		return
	}
	if action == "dismiss" {
		if err := s.Store.ResolveCommentReport(r.Context(), id, "dismissed", userFrom(r).ID); err != nil {
			storeErr(w, err)
			return
		}
		s.audit(r, "comment.report.dismiss", "comment", target, "驳回举报")
	} else {
		if err := s.Store.SetCommentStatus(r.Context(), target, "trash"); err != nil {
			storeErr(w, err)
			return
		}
		if err := s.Store.ResolveCommentReport(r.Context(), id, "removed", userFrom(r).ID); err != nil {
			storeErr(w, err)
			return
		}
		s.audit(r, "comment.report.remove", "comment", target, "举报成立，移入回收站")
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// commentExcerpt keeps report rows readable without shipping whole comments.
func commentExcerpt(body string) string {
	body = strings.TrimSpace(body)
	if utf8.RuneCountInString(body) <= 120 {
		return body
	}
	r := []rune(body)
	return string(r[:120]) + "…"
}
