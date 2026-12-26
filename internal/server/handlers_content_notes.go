package server

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
)

var mentionPattern = regexp.MustCompile(`@([A-Za-z0-9_.-]{2,40})`)

// apiContentNoteList returns internal collaboration notes for one content item.
func (s *Server) apiContentNoteList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.canEdit(r, c) && !(u != nil && auth.Can(u.Role, auth.PermContentApprove)) {
		writeError(w, http.StatusForbidden, "forbidden", "没有查看该内容协作批注的权限")
		return
	}
	items, err := s.Store.ListContentNotes(r.Context(), c.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

// apiContentNoteCreate adds an internal note and notifies the author and any
// @mentioned teammates. Notes are never rendered on the public site.
func (s *Server) apiContentNoteCreate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if u == nil || !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "没有添加协作批注的权限")
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		writeError(w, http.StatusBadRequest, "empty_note", "批注内容不能为空")
		return
	}
	if len([]rune(body)) > 2000 {
		writeError(w, http.StatusBadRequest, "note_too_long", "单条批注最多 2000 字")
		return
	}
	note, err := s.Store.AddContentNote(r.Context(), c.ID, u.ID, u.Name(), body)
	if err != nil {
		storeErr(w, err)
		return
	}
	// Notify mentioned users plus the content author (unless it is the same
	// person or already covered by a mention).
	notified := map[string]bool{u.ID: true}
	if c.AuthorID != "" && c.AuthorID != u.ID {
		if err := s.Store.AddNotification(r.Context(), c.AuthorID, "content.note", "内容收到新批注", u.Name()+" 在《"+c.Title+"》中留言："+previewText(body, 120), "/content/"+c.ID); err == nil {
			notified[c.AuthorID] = true
		}
	}
	names := mentionPattern.FindAllStringSubmatch(body, -1)
	if len(names) > 0 {
		usernames := make([]string, 0, len(names))
		for _, m := range names {
			usernames = append(usernames, m[1])
		}
		if ids, err := s.Store.UserIDsByUsername(r.Context(), usernames); err == nil {
			for _, id := range ids {
				if notified[id] {
					continue
				}
				notified[id] = true
				_ = s.Store.AddNotification(r.Context(), id, "content.note", "有人在批注中提到了你", u.Name()+" 在《"+c.Title+"》中提到了你："+previewText(body, 120), "/content/"+c.ID)
			}
		}
	}
	s.audit(r, "content.note.create", "content", c.ID, "添加协作批注")
	writeJSON(w, http.StatusCreated, note)
}

func (s *Server) apiContentNoteDelete(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	n, err := s.Store.ContentNoteByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if u == nil || (n.UserID != u.ID && !auth.Can(u.Role, auth.PermContentUpdateAny)) {
		writeError(w, http.StatusForbidden, "forbidden", "只能删除自己的批注")
		return
	}
	if err := s.Store.DeleteContentNote(r.Context(), n.ID); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "content.note.delete", "content", n.ContentID, "删除协作批注")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiContentNoteByID(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.ContentNoteByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func previewText(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
