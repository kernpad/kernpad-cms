package server

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
)

// apiCommentReply lets an admin reply to a comment from the moderation UI.
// The reply is published immediately and the parent author is notified.
func (s *Server) apiCommentReply(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermCommentModerate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有回复评论的权限")
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求体不是合法 JSON")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		writeError(w, http.StatusBadRequest, "empty_body", "回复内容不能为空")
		return
	}
	if utf8.RuneCountInString(body) > 2000 {
		writeError(w, http.StatusBadRequest, "body_too_long", "回复最多 2000 字")
		return
	}
	id := chi.URLParam(r, "id")
	parent, err := s.Store.CommentByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	root := parent.ID
	if parent.ParentID != "" {
		root = parent.ParentID
	}
	cm := &model.Comment{
		ContentID: parent.ContentID,
		ParentID:  root,
		Author:    u.Name(),
		Email:     u.Email,
		Body:      body,
		Status:    "approved",
		IP:        clientIP(r),
		UA:        r.UserAgent(),
	}
	if err := s.Store.CreateComment(r.Context(), cm); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "comment.reply", "comment", cm.ID, "回复评论 "+parent.ID)
	s.notifyVisitorComment(cm.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"comment": cm})
}
