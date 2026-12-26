package server

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
)

// StatusPendingReview is exposed as review_state; it is not stored in
// kp_content.status (the schema CHECK only allows the five content states).
const StatusPendingReview = "pending_review"

// wantReview reports whether a publish request should enter the review queue.
func (s *Server) wantReview(ctx context.Context, u *model.User, requested string) bool {
	if u == nil || requested != model.ContentPublished {
		return false
	}
	if s.Store.Settings(ctx)["workflow.enabled"] != "1" {
		return false
	}
	return !auth.Can(u.Role, auth.PermContentApprove)
}

func (s *Server) apiContentApprove(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.Store.HasReview(r.Context(), c.ID) {
		writeError(w, http.StatusBadRequest, "not_pending", "这条内容不在待审核状态")
		return
	}
	if lock, conflict := s.contentLockConflict(r.Context(), r, c.ID); conflict {
		writeLockConflict(w, lock)
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = decodeJSON(r, &req)
	status, stepName, err := s.approveReview(r.Context(), c, u, req.Note)
	if err != nil {
		if err == errReviewForbidden {
			writeError(w, http.StatusForbidden, "not_assigned", "当前审核步骤没有分配给该账号")
			return
		}
		storeErr(w, err)
		return
	}
	if status == StatusPendingReview {
		s.audit(r, "content.approve_stage", c.Type, c.ID, "通过审核阶段「"+stepName+"」："+c.Title)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": c.ID, "status": StatusPendingReview, "pending": true, "step": stepName, "reviewer": u.ID})
		return
	}
	s.audit(r, "content.approve", c.Type, c.ID, "审核通过："+c.Title)
	if s.Plugins != nil {
		s.Plugins.AfterPublish(r.Context(), c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": c.ID, "status": c.Status, "pending": false, "step": stepName, "reviewer": u.ID})
}
