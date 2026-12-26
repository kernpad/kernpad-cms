package server

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/model"
)

// ownReply reports whether the current user may edit/withdraw this reply.
func ownReply(u *model.User, c *model.Comment) bool {
	if u == nil || c == nil || c.ParentID == "" {
		return false
	}
	if u.Role == model.RoleSuperAdmin {
		return true
	}
	return c.Author == u.Name()
}

// apiCommentReplyUpdate edits an admin reply body.
func (s *Server) apiCommentReplyUpdate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求体不是合法 JSON")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || utf8.RuneCountInString(body) > 2000 {
		writeError(w, http.StatusBadRequest, "invalid_body", "回复内容需为 1–2000 字")
		return
	}
	id := chi.URLParam(r, "id")
	c, err := s.Store.CommentByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !ownReply(u, c) {
		writeError(w, http.StatusForbidden, "forbidden", "只能编辑自己发布的回复")
		return
	}
	if err := s.Store.UpdateCommentBody(r.Context(), id, body); err != nil {
		storeErr(w, err)
		return
	}
	c.Body = body
	s.audit(r, "comment.reply.update", "comment", id, "编辑回复")
	writeJSON(w, http.StatusOK, map[string]any{"comment": c})
}

// apiCommentWithdraw hides a reply by moving it to the trash.
func (s *Server) apiCommentWithdraw(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	id := chi.URLParam(r, "id")
	c, err := s.Store.CommentByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !ownReply(u, c) {
		writeError(w, http.StatusForbidden, "forbidden", "只能撤回自己发布的回复")
		return
	}
	if err := s.Store.SetCommentStatus(r.Context(), id, "trash"); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "comment.reply.withdraw", "comment", id, "撤回回复")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiCommentReplies lists replies for the moderation UI.
func (s *Server) apiCommentReplies(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	items, total, err := s.Store.ListReplies(r.Context(), page, size)
	if err != nil {
		storeErr(w, err)
		return
	}
	if items == nil {
		items = []model.Comment{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}
