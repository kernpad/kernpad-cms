package server

import (
	"net/http"

	"kernpad/internal/auth"
)

// apiRolesReset clears the role permission overrides, restoring built-in
// defaults from internal/auth.
func (s *Server) apiRolesReset(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有管理用户的权限")
		return
	}
	if err := s.Store.SetSettings(r.Context(), map[string]string{"auth.role_perms": ""}); err != nil {
		storeErr(w, err)
		return
	}
	if err := auth.SetOverrides(""); err != nil {
		writeError(w, http.StatusInternalServerError, "bad_matrix", err.Error())
		return
	}
	s.audit(r, "roles.reset", "settings", "", "恢复默认角色权限")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "matrix": auth.Matrix()})
}
