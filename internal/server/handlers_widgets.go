package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"kernpad/internal/auth"
	"kernpad/internal/widgets"
)

const maxWidgetsJSON = 32 * 1024

func (s *Server) apiWidgetsGet(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"footer":  widgets.Parse(st["widgets.footer"]),
		"sidebar": widgets.Parse(st["widgets.sidebar"]),
	})
}

func (s *Server) apiWidgetsPut(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermSettingsWrite) {
		writeError(w, http.StatusForbidden, "forbidden", "没有修改站点设置的权限")
		return
	}
	var req struct {
		Footer  []widgets.Widget `json:"footer"`
		Sidebar []widgets.Widget `json:"sidebar"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWidgetsJSON))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "配置格式不正确")
		return
	}
	clean := func(in []widgets.Widget) []widgets.Widget {
		if len(in) > 8 {
			in = in[:8]
		}
		for i := range in {
			in[i].Title = strings.TrimSpace(in[i].Title)
			if len([]rune(in[i].Title)) > 40 {
				in[i].Title = string([]rune(in[i].Title)[:40])
			}
			switch in[i].Type {
			case "text":
				in[i].Text = strings.TrimSpace(in[i].Text)
				if len(in[i].Text) > 4000 {
					in[i].Text = in[i].Text[:4000]
				}
			case "links":
				if len(in[i].Links) > 12 {
					in[i].Links = in[i].Links[:12]
				}
			case "recent":
				if in[i].Limit <= 0 || in[i].Limit > 10 {
					in[i].Limit = 5
				}
			case "tags":
			default:
				in[i].Type = "text"
			}
		}
		return in
	}
	req.Footer = clean(req.Footer)
	req.Sidebar = clean(req.Sidebar)
	fj, _ := json.Marshal(req.Footer)
	sj, _ := json.Marshal(req.Sidebar)
	if err := s.Store.SetSettings(r.Context(), map[string]string{
		"widgets.footer":  string(fj),
		"widgets.sidebar": string(sj),
	}); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "settings.widgets", "settings", "", "更新小工具")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
