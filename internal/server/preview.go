package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
)

const previewTTL = 7 * 24 * time.Hour

// previewToken derives a short, stateless share token for one content item.
// It only unlocks rendering of that item; it grants no API powers.
func (s *Server) previewToken(id string, exp int64) string {
	mac := hmac.New(sha256.New, []byte(s.Cfg.Secret))
	mac.Write([]byte("preview:" + id + ":" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func (s *Server) validPreview(r *http.Request, id string) bool {
	q := r.URL.Query()
	expRaw := q.Get("exp")
	token := q.Get("preview")
	if expRaw == "" || token == "" {
		return false
	}
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	want := s.previewToken(id, exp)
	return hmac.Equal([]byte(want), []byte(token))
}

// apiContentPreviewLink issues a shareable preview URL for drafts and
// scheduled posts. Only users who can edit content may create one.
func (s *Server) apiContentPreviewLink(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, err := s.Store.ContentByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermContentUpdateAny) && !(auth.Can(u.Role, auth.PermContentUpdateOwn) && auth.CanEditContent(u, c.AuthorID)) {
		writeError(w, http.StatusForbidden, "forbidden", "没有编辑这篇内容的权限")
		return
	}
	days := int(previewTTL.Hours() / 24)
	var req struct {
		Days int `json:"days"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "bad_request", "请求体需为 JSON")
			return
		}
	}
	if req.Days > 0 {
		if req.Days > 90 {
			req.Days = 90
		}
		days = req.Days
	}
	ttl := time.Duration(days) * 24 * time.Hour
	exp := time.Now().Add(ttl).Unix()
	token := s.previewToken(c.ID, exp)
	base := s.siteBase(r)
	var link string
	if c.Type == "page" {
		link = base + "/" + c.Slug + "?preview=" + token + "&exp=" + strconv.FormatInt(exp, 10)
	} else {
		link = base + "/posts/" + c.Slug + "?preview=" + token + "&exp=" + strconv.FormatInt(exp, 10)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"url":             link,
		"expires_at":      time.Unix(exp, 0).UTC().Format(time.RFC3339),
		"expires_in":      int(ttl.Seconds()),
		"expires_in_days": days,
	})
}
