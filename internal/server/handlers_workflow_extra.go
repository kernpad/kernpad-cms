package server

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
)

// apiReviewList lists content waiting for editorial approval.
func (s *Server) apiReviewList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermContentApprove) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	limit, offset := 50, 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	overdue, _ := strconv.Atoi(r.URL.Query().Get("overdue"))
	items, total, err := s.Store.ListReviews(r.Context(), limit, offset,
		r.URL.Query().Get("q"), r.URL.Query().Get("author"), r.URL.Query().Get("type"), overdue)
	if err != nil {
		storeErr(w, err)
		return
	}
	authors, _ := s.Store.ReviewAuthors(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"items": s.smartReviewItems(r.Context(), items), "total": total, "limit": limit, "offset": offset, "authors": authors})
}

// apiContentSubmit queues an article for editorial review.
func (s *Server) apiContentSubmit(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !auth.CanEditContent(u, c.AuthorID) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	if c.Status == model.ContentPublished {
		writeError(w, http.StatusBadRequest, "already_published", "内容已经发布，无需送审")
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = decodeJSON(r, &req)
	if err := s.beginReview(r.Context(), u, c, req.Note); err != nil {
		storeErr(w, err)
		return
	}
	s.pushToAdmins("内容待审核", c.Title, "/admin/review?focus="+c.ID)
	s.audit(r, "content.submit_review", c.Type, c.ID, "提交审核："+c.Title)
	s.notifyIMEvent(r.Context(), "review", c.Title)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": c.ID, "review": true})
}

// apiContentReject returns a queued article to draft with an optional note.
func (s *Server) apiContentReject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	_ = decodeJSON(r, &req)
	s.rejectOne(w, r, req.Note)
}
