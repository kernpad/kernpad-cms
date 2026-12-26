package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// handleCommentLike records an anonymous like (one per IP hash per comment).
func (s *Server) handleCommentLike(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "bad_id", "评论不存在")
		return
	}
	c, err := s.Store.CommentByID(r.Context(), id)
	if err != nil || c == nil || c.Status != "approved" {
		writeError(w, http.StatusNotFound, "not_found", "评论不存在")
		return
	}
	if s.Store.Settings(r.Context())["comments.like_require_login"] == "1" && s.readerFrom(r) == nil {
		writeError(w, http.StatusUnauthorized, "login_required", "登录读者账号后才能点赞")
		return
	}
	if !s.verifyLikeCaptcha(w, r) {
		return
	}
	actor := commentActorHash(s, r)
	if !s.limiter.Allow("like:"+actor, 0.5, 30) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "点赞太频繁，请稍后再试")
		return
	}
	count, inserted, err := s.Store.LikeComment(r.Context(), id, actor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "like_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "count": count, "liked": true, "inserted": inserted})
}

// handleCommentUnlike removes the current IP's like from a comment.
func (s *Server) handleCommentUnlike(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "bad_id", "评论不存在")
		return
	}
	c, err := s.Store.CommentByID(r.Context(), id)
	if err != nil || c == nil || c.Status != "approved" {
		writeError(w, http.StatusNotFound, "not_found", "评论不存在")
		return
	}
	if s.Store.Settings(r.Context())["comments.like_require_login"] == "1" && s.readerFrom(r) == nil {
		writeError(w, http.StatusUnauthorized, "login_required", "登录读者账号后才能取消点赞")
		return
	}
	if !s.verifyLikeCaptcha(w, r) {
		return
	}
	count, err := s.Store.UnlikeComment(r.Context(), id, commentActorHash(s, r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unlike_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "count": count, "liked": false})
}

func commentIPHash(ip string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(ip) + "|kernpad-like"))
	return hex.EncodeToString(sum[:16])
}

// commentActorHash binds likes to the reader account when signed in, so one
// account cannot inflate counts by changing IPs; anonymous visitors use IP.
func commentActorHash(s *Server, r *http.Request) string {
	if rd := s.readerFrom(r); rd != nil && rd.ID != "" {
		sum := sha256.Sum256([]byte("reader:" + rd.ID + "|kernpad-like"))
		return hex.EncodeToString(sum[:16])
	}
	return commentIPHash(clientIP(r))
}

// verifyLikeCaptcha enforces the optional comments.like_captcha switch. The
// challenge is issued by GET /api/v1/comments/captcha and can be supplied in
// the JSON body (captcha_id, captcha) or as query parameters.
func (s *Server) verifyLikeCaptcha(w http.ResponseWriter, r *http.Request) bool {
	st := s.Store.Settings(r.Context())
	if st["comments.like_captcha"] != "1" {
		return true
	}
	cid := r.URL.Query().Get("captcha_id")
	ans := r.URL.Query().Get("captcha")
	if r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		if err == nil && len(raw) > 0 {
			var req struct {
				CaptchaID     string `json:"captcha_id"`
				Captcha       string `json:"captcha"`
				CaptchaAnswer string `json:"captcha_answer"`
			}
			if json.Unmarshal(raw, &req) == nil {
				if req.CaptchaID != "" {
					cid = req.CaptchaID
				}
				if req.Captcha != "" {
					ans = req.Captcha
				} else if req.CaptchaAnswer != "" {
					ans = req.CaptchaAnswer
				}
			}
		}
	}
	if !s.captcha.Verify(cid, ans) {
		writeError(w, http.StatusUnprocessableEntity, "captcha_invalid", "请完成人机验证后再点赞")
		return false
	}
	return true
}
