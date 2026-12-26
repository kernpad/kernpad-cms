package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

var errReviewNotPending = errors.New("not pending review")

// rejectQueued returns one queued item to draft, records the note as a revision
// and notifies the author. Used by the single and batch reject handlers.
func (s *Server) rejectQueued(ctx context.Context, r *http.Request, c *model.Content, u *model.User, note string) error {
	if c == nil {
		return errReviewNotPending
	}
	if !s.Store.HasReview(ctx, c.ID) {
		return errReviewNotPending
	}
	if !s.reviewCanAct(ctx, u, c.ID) {
		return errReviewForbidden
	}
	if err := s.Store.SetContentStatus(ctx, c.ID, model.ContentDraft); err != nil {
		return err
	}
	_ = s.Store.ClearReview(ctx, c.ID)
	if strings.TrimSpace(note) == "" {
		note = "请修改后重新提交审核。"
	}
	_ = s.Store.AddRevisionNote(ctx, c, u.ID, "审核驳回："+note)
	if c.AuthorID != "" && c.AuthorID != u.ID {
		_ = s.Store.AddNotification(ctx, c.AuthorID, "review.rejected", "内容被驳回", c.Title+"："+note, "/admin/content/"+c.ID)
	}
	s.audit(r, "content.reject", c.Type, c.ID, "驳回："+c.Title)
	s.reviewMail("rejected", c, note)
	return nil
}

// apiReviewBatchReject rejects several queued items with one shared note.
func (s *Server) apiReviewBatchReject(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermContentApprove) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	var req struct {
		IDs  []string `json:"ids"`
		Note string   `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "empty_ids", "至少选择一条内容")
		return
	}
	if len(req.IDs) > 100 {
		writeError(w, http.StatusBadRequest, "too_many", "单次最多 100 条")
		return
	}
	rejected := make([]string, 0, len(req.IDs))
	failed := make([]map[string]string, 0)
	for _, id := range req.IDs {
		c, err := s.Store.ContentByID(r.Context(), id)
		if err != nil {
			failed = append(failed, map[string]string{"id": id, "error": "not_found"})
			continue
		}
		if err := s.rejectQueued(r.Context(), r, c, u, req.Note); err != nil {
			msg := "reject_failed"
			if errors.Is(err, errReviewNotPending) {
				msg = "not_pending"
			}
			failed = append(failed, map[string]string{"id": id, "error": msg})
			continue
		}
		rejected = append(rejected, id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rejected": rejected, "failed": failed})
}

// apiReviewActivity lists review events (submit/approve/reject) from the audit log.
func (s *Server) apiReviewActivity(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermContentApprove) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	actions := []string{"content.submit_review", "content.approve", "content.reject"}
	if action != "" {
		actions = []string{action}
	}
	f := store.AuditFilter{
		Actions: actions,
		Actor:   strings.TrimSpace(r.URL.Query().Get("actor")),
		Page:    page,
		Size:    size,
	}
	items, total, err := s.Store.ListAudit(r.Context(), f)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

// apiContentRejectCompat keeps the old single-reject endpoint semantics.
func (s *Server) rejectOne(w http.ResponseWriter, r *http.Request, note string) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermContentApprove) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if err := s.rejectQueued(r.Context(), r, c, u, note); err != nil {
		if errors.Is(err, errReviewNotPending) {
			writeError(w, http.StatusBadRequest, "not_pending", "这条内容不在待审核状态")
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": c.ID, "status": model.ContentDraft})
}
