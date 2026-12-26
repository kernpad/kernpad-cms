package server

import (
	"net/http"

	"kernpad/internal/auth"
)

// apiReviewBatchApprove approves several queued items at once.
func (s *Server) apiReviewBatchApprove(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermContentApprove) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "参数格式不正确")
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 100 {
		writeError(w, http.StatusBadRequest, "bad_ids", "一次最多处理 100 条")
		return
	}
	approved := []string{}
	pending := []map[string]string{}
	failed := []map[string]string{}
	for _, id := range req.IDs {
		c, err := s.Store.ContentByID(r.Context(), id)
		if err != nil {
			failed = append(failed, map[string]string{"id": id, "error": "内容不存在"})
			continue
		}
		if !s.Store.HasReview(r.Context(), id) {
			failed = append(failed, map[string]string{"id": id, "error": "不在待审核状态"})
			continue
		}
		status, stepName, err := s.approveReview(r.Context(), c, u, "")
		if err != nil {
			msg := err.Error()
			if err == errReviewForbidden {
				msg = "not_assigned"
			}
			failed = append(failed, map[string]string{"id": id, "error": msg})
			continue
		}
		if status == StatusPendingReview {
			pending = append(pending, map[string]string{"id": id, "step": stepName})
			s.audit(r, "content.approve_stage", c.Type, c.ID, "批量通过审核阶段「"+stepName+"」："+c.Title)
			continue
		}
		s.audit(r, "content.approve", c.Type, c.ID, "批量审核通过："+c.Title)
		if s.Plugins != nil {
			s.Plugins.AfterPublish(r.Context(), c)
		}
		approved = append(approved, id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "approved": approved, "pending": pending, "failed": failed})
}
