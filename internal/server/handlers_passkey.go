package server

import (
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
)

var passkeyMu sync.Mutex

// passkeyManager lazily builds the WebAuthn manager from settings.
func (s *Server) passkeyManager(r *http.Request) *auth.PasskeyManager {
	passkeyMu.Lock()
	defer passkeyMu.Unlock()
	if s.passkeyMgr != nil {
		return s.passkeyMgr
	}
	st := s.Store.Settings(r.Context())
	host := ""
	if u, err := url.Parse(st["site.url"]); err == nil && u.Host != "" {
		host = u.Hostname()
	}
	rpID := st["passkey.rp_id"]
	if rpID == "" {
		rpID = host
	}
	if rpID == "" || rpID == "127.0.0.1" || rpID == "::1" {
		rpID = "localhost"
	}
	origins := []string{}
	for _, o := range strings.Split(st["passkey.origins"], ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	if len(origins) == 0 && st["site.url"] != "" {
		origins = append(origins, strings.TrimRight(st["site.url"], "/"))
	}
	if len(origins) == 0 {
		origins = append(origins, "http://localhost:8080")
	}
	name := pickText(st["site.title"], "Kernpad")
	mgr, err := auth.NewPasskeyManager(rpID, name, origins)
	if err != nil {
		s.Logger.Warn("passkey manager init failed", "err", err)
		return nil
	}
	s.passkeyMgr = mgr
	return mgr
}

func (s *Server) passkeyUser(r *http.Request, uID string) (*auth.PasskeyUser, error) {
	u, err := s.Store.UserByID(r.Context(), uID)
	if err != nil {
		return nil, err
	}
	creds, _ := s.Store.PasskeysByUser(r.Context(), uID)
	pu := &auth.PasskeyUser{ID: u.ID, Name: u.Username, DisplayName: pickText(u.DisplayName, u.Username)}
	for _, p := range creds {
		pu.Creds = append(pu.Creds, p.Credential)
	}
	return pu, nil
}

// apiPasskeyRegisterBegin returns creation options for the current user.
func (s *Server) apiPasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	mgr := s.passkeyManager(r)
	if mgr == nil {
		writeError(w, http.StatusServiceUnavailable, "passkey_unavailable", "Passkey 未配置")
		return
	}
	pu, err := s.passkeyUser(r, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	opts, flow, err := mgr.BeginRegistration(pu)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "passkey_begin_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"publicKey": opts.Response, "flow": flow, "rp_id": mgr.RPID()})
}

// apiPasskeyRegisterFinish stores the credential.
func (s *Server) apiPasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	mgr := s.passkeyManager(r)
	if mgr == nil {
		writeError(w, http.StatusServiceUnavailable, "passkey_unavailable", "Passkey 未配置")
		return
	}
	flow := r.Header.Get("X-Passkey-Flow")
	pu, err := s.passkeyUser(r, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	cred, err := mgr.FinishRegistration(pu, flow, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkey_invalid", err.Error())
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = "Passkey"
	}
	if err := s.Store.SavePasskey(r.Context(), u.ID, name, *cred); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "passkey.add", "user", u.ID, name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// apiPasskeyList lists the current user's credentials.
func (s *Server) apiPasskeyList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	items, err := s.Store.PasskeysByUser(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, p := range items {
		out = append(out, map[string]any{"id": p.ID, "name": p.Name, "created_at": p.CreatedAt, "last_used_at": p.LastUsedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// apiPasskeyDelete removes one credential.
func (s *Server) apiPasskeyDelete(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := s.Store.DeletePasskey(r.Context(), u.ID, chi.URLParam(r, "id")); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "passkey.remove", "user", u.ID, "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// apiPasskeyLoginBegin issues assertion options.
func (s *Server) apiPasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	mgr := s.passkeyManager(r)
	if mgr == nil {
		writeError(w, http.StatusServiceUnavailable, "passkey_unavailable", "Passkey 未配置")
		return
	}
	opts, flow, err := mgr.BeginLogin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "passkey_begin_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"publicKey": opts.Response, "flow": flow})
}

// apiPasskeyLoginFinish verifies the assertion and starts a session.
func (s *Server) apiPasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	mgr := s.passkeyManager(r)
	if mgr == nil {
		writeError(w, http.StatusServiceUnavailable, "passkey_unavailable", "Passkey 未配置")
		return
	}
	flow := r.Header.Get("X-Passkey-Flow")
	cred, pu, err := mgr.FinishLogin(flow, r, func(userID []byte) (*auth.PasskeyUser, error) {
		return s.passkeyUser(r, string(userID))
	})
	if err != nil || pu == nil {
		writeError(w, http.StatusUnauthorized, "passkey_invalid", "Passkey 验证失败")
		return
	}
	u, err := s.Store.UserByID(r.Context(), pu.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	ip := clientIP(r)
	token, sess, err := s.Store.CreateSession(r.Context(), u.ID, ip, r.UserAgent(), SessionTTL)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.redisSessionPut(r.Context(), token, sess, u)
	s.Store.TouchPasskey(r.Context(), u.ID, cred.ID)
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: int(SessionTTL.Seconds())})
	http.SetCookie(w, &http.Cookie{Name: CSRFCookie, Value: sess.CSRF, Path: "/", HttpOnly: false, SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: int(SessionTTL.Seconds())})
	s.Store.TouchLogin(r.Context(), u.ID)
	s.audit(r, "login", "user", u.ID, "Passkey")
	writeJSON(w, http.StatusOK, map[string]any{"user": u, "csrf": sess.CSRF, "permissions": s.permsFor(u)})
}
